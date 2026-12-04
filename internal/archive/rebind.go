package archive

import (
	"context"
	"errors"
	"os"
	"time"
)

type StorageRebind struct {
	ID           int64  `json:"id"`
	StorageID    int64  `json:"storage_id"`
	PreviousRoot string `json:"previous_root_path"`
	NewRoot      string `json:"new_root_path"`
	ConfirmedAt  string `json:"confirmed_at"`
}

// RebindStorage 只支持原目录身份观察值一致的显式换路径。
// 不依据目录名、少量文件或用户断言跨设备继承历史，不移动原件。
func (s *Store) RebindStorage(ctx context.Context, id int64, path string) (StorageRebind, error) {
	var out StorageRebind
	if id <= 0 {
		return out, errors.New("存储 ID 无效")
	}
	canonical, err := CanonicalDir(path)
	if err != nil {
		return out, err
	}
	if Overlap(canonical, s.dataDir) {
		return out, errors.New("目标根与管理目录重叠")
	}
	var previous, expectedKey string
	if err = s.db.QueryRowContext(ctx, "SELECT root_path,root_key FROM storage_location WHERE id=?", id).Scan(&previous, &expectedKey); err != nil {
		return out, err
	}
	if previous == canonical {
		return out, errors.New("目标路径与当前根相同")
	}
	root, err := os.OpenRoot(canonical)
	if err != nil {
		return out, err
	}
	defer root.Close()
	f, err := root.Open(".")
	if err != nil {
		return out, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return out, err
	}
	key, err := observedKey(f, info)
	if err != nil || key != expectedKey {
		return out, errors.New("根身份观察值不同，拒绝重新绑定")
	}
	checkPaths := func() error {
		// 旧路径存在（包括链接）、权限错误或其他异常均拒绝。
		if _, e := os.Lstat(previous); !os.IsNotExist(e) {
			return errors.New("旧根仍存在或无法确认不可见")
		}
		p, e := CanonicalDir(canonical)
		if e != nil || p != canonical {
			return errors.New("目标根规范路径已变化")
		}
		current, e := os.Stat(canonical)
		if e != nil || !os.SameFile(info, current) {
			return errors.New("目标根身份已变化")
		}
		management, e := os.Stat(s.dataDir)
		if e != nil || os.SameFile(info, management) {
			return errors.New("管理目录边界异常")
		}
		return nil
	}
	if err = checkPaths(); err != nil {
		return out, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	// 获取写锁，同时拒绝任务竞争及旧观察变化。
	res, err := tx.ExecContext(ctx, `UPDATE storage_location SET scan_state=scan_state WHERE id=? AND root_path=? AND root_key=?
 AND NOT EXISTS (SELECT 1 FROM scan_run WHERE storage_id=? AND state='running')`, id, previous, expectedKey, id)
	if err != nil {
		return out, err
	}
	if err = exactlyOne(res); err != nil {
		return out, err
	}
	if err = rejectVirtualMountOverlap(ctx, tx, canonical, key); err != nil {
		return out, err
	}
	rows, err := tx.QueryContext(ctx, "SELECT root_path,root_key FROM storage_location WHERE id<>?", id)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var p, k string
		if err = rows.Scan(&p, &k); err != nil {
			rows.Close()
			return out, err
		}
		if Overlap(p, canonical) || k == key {
			rows.Close()
			return out, errors.New("目标与其他登记根重叠或身份观察值相同")
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return out, err
	}
	if err = checkPaths(); err != nil {
		return out, err
	}
	stamp := time.Now().UTC().Format(time.RFC3339Nano)
	res, err = tx.ExecContext(ctx, "INSERT INTO storage_rebind(storage_id,previous_root_path,new_root_path,root_key,confirmed_at) VALUES(?,?,?,?,?)", id, previous, canonical, key, stamp)
	if err != nil {
		return out, err
	}
	historyID, err := res.LastInsertId()
	if err != nil {
		return out, err
	}
	res, err = tx.ExecContext(ctx, "UPDATE storage_location SET root_path=?,scan_state='rebind_pending' WHERE id=?", canonical, id)
	if err != nil {
		return out, err
	}
	if err = exactlyOne(res); err != nil {
		return out, err
	}
	if err = tx.Commit(); err != nil {
		return out, err
	}
	return StorageRebind{ID: historyID, StorageID: id, PreviousRoot: previous, NewRoot: canonical, ConfirmedAt: stamp}, nil
}

func (s *Store) Rebinds(ctx context.Context, after int64, limit int) ([]StorageRebind, error) {
	if after < 0 || limit < 1 || limit > 500 {
		return nil, errors.New("分页参数无效")
	}
	rows, err := s.db.QueryContext(ctx, "SELECT id,storage_id,previous_root_path,new_root_path,confirmed_at FROM storage_rebind WHERE id>? ORDER BY id LIMIT ?", after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]StorageRebind, 0)
	for rows.Next() {
		var r StorageRebind
		if err = rows.Scan(&r.ID, &r.StorageID, &r.PreviousRoot, &r.NewRoot, &r.ConfirmedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

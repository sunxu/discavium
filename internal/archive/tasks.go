package archive

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

func exactlyOne(res sql.Result) error {
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return errors.New("记录已变化或不存在")
	}
	return nil
}

// 先获得 SQLite 写锁并验证任务仍有效。与观察提交处于同一事务，
// 即使旧进程仍运行，终止后也无法覆盖后续扫描状态或提交文件变化。
func requireRunning(ctx context.Context, tx *sql.Tx, scanID, storageID int64) error {
	res, err := tx.ExecContext(ctx, "UPDATE scan_run SET state=state WHERE id=? AND storage_id=? AND state='running'", scanID, storageID)
	if err != nil {
		return err
	}
	return exactlyOne(res)
}

type ScanTask struct {
	ID         int64   `json:"id"`
	StorageID  int64   `json:"storage_id"`
	State      string  `json:"state"`
	StartedAt  string  `json:"started_at"`
	FinishedAt *string `json:"finished_at"`
	Error      *string `json:"error"`
}

func (s *Store) Tasks(ctx context.Context, after int64, limit int) ([]ScanTask, error) {
	if after < 0 || limit < 1 || limit > 500 {
		return nil, errors.New("分页参数无效")
	}
	rows, err := s.db.QueryContext(ctx, "SELECT id,storage_id,state,started_at,finished_at,error FROM scan_run WHERE id>? ORDER BY id LIMIT ?", after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]ScanTask, 0)
	for rows.Next() {
		var x ScanTask
		if err = rows.Scan(&x.ID, &x.StorageID, &x.State, &x.StartedAt, &x.FinishedAt, &x.Error); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// 显式终止指定任务，不宣布缺失、不回滚已完成的独立观察；重试重新遍历并复用仍有效的记录。
func (s *Store) AbandonScan(ctx context.Context, scanID int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, "UPDATE scan_run SET state='abandoned',finished_at=?,error='operator abandoned' WHERE id=? AND state='running'", time.Now().UTC().Format(time.RFC3339Nano), scanID)
	if err != nil {
		return err
	}
	if err = exactlyOne(res); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "UPDATE storage_location SET scan_state='abandoned' WHERE id=(SELECT storage_id FROM scan_run WHERE id=?)", scanID)
	if err != nil {
		return err
	}
	return tx.Commit()
}

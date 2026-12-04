package archive

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

var ErrVirtualMountPath = errors.New("虚拟挂载路径不安全或已保留")

type virtualMountReservation struct {
	path, token, key string
	absent           bool
}

func directoryKey(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", ErrVirtualMountPath
	}
	return observedKey(f, info)
}

// Linux/macOS 使用已存在的空目录；WinFsp 使用不存在的目录路径，
// 不自动创建目录或覆盖现有文件。规范父路径不能在保留期间发生变化。
func inspectMountPath(path string, absent bool) (string, string, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || filepath.Dir(path) == path {
		return "", "", ErrVirtualMountPath
	}
	if absent {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			return "", "", ErrVirtualMountPath
		}
		parent, err := CanonicalDir(filepath.Dir(path))
		if err != nil || filepath.Join(parent, filepath.Base(path)) != path {
			return "", "", ErrVirtualMountPath
		}
		key, err := directoryKey(parent)
		return path, key, err
	}
	canonical, err := CanonicalDir(path)
	if err != nil || canonical != path {
		return "", "", ErrVirtualMountPath
	}
	f, err := os.Open(path)
	if err != nil {
		return "", "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.IsDir() {
		return "", "", ErrVirtualMountPath
	}
	if names, err := f.Readdirnames(1); err != io.EOF || len(names) != 0 {
		return "", "", ErrVirtualMountPath
	}
	key, err := observedKey(f, info)
	return canonical, key, err
}

func mountAncestorKeys(path string, absent bool) (map[string]bool, error) {
	keys := make(map[string]bool)
	if absent {
		path = filepath.Dir(path)
	}
	for {
		key, err := directoryKey(path)
		if err != nil {
			return nil, err
		}
		keys[key] = true
		parent := filepath.Dir(path)
		if parent == path {
			return keys, nil
		}
		path = parent
	}
}

func readMountReservation(ctx context.Context, tx *sql.Tx) (virtualMountReservation, error) {
	var r virtualMountReservation
	err := tx.QueryRowContext(ctx, "SELECT path,token,base_key,absent FROM virtual_mount_reservation WHERE singleton=1").Scan(&r.path, &r.token, &r.key, &r.absent)
	return r, err
}

// 必须与扫描登记/重绑在同一事务检查；跨进程竞争由 SQLite 写事务
// 拒绝升级或保留冲突。额外观察当前挂载根设备，拒绝明显的挂载别名。
// 不将设备/路径观察宣传为任意恶意别名检测。
func rejectVirtualMountOverlap(ctx context.Context, tx *sql.Tx, path, key string) error {
	r, err := readMountReservation(ctx, tx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if Overlap(path, r.path) {
		return ErrVirtualMountPath
	}
	current, err := directoryKey(r.path)
	if r.absent && os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		// 挂载状态不明时不允许扫描登记新根。
		return errors.Join(ErrVirtualMountPath, err)
	}
	if (r.absent || current != r.key) && deviceKey(current) == deviceKey(key) {
		return ErrVirtualMountPath
	}
	return nil
}

// ReserveVirtualMount 保留路径，且与其它进程使用同一管理库的登记/重绑互斥。
// 仅在确认正常卸载、原空目录身份恢复（或 Windows 路径消失）后释放。
// 进程异常退出留下安全栅栏，不自动猜测挂载是否已经消失。
func (s *Store) ReserveVirtualMount(ctx context.Context, path string) (string, func() error, error) {
	absent := runtime.GOOS == "windows"
	canonical, key, err := inspectMountPath(path, absent)
	if err != nil {
		return "", nil, err
	}
	keys, err := mountAncestorKeys(canonical, absent)
	if err != nil {
		return "", nil, err
	}
	management, err := directoryKey(s.dataDir)
	if err != nil {
		return "", nil, err
	}
	if Overlap(canonical, s.dataDir) || keys[management] {
		return "", nil, ErrVirtualMountPath
	}
	var nonce [16]byte
	if _, err = rand.Read(nonce[:]); err != nil {
		return "", nil, err
	}
	r := virtualMountReservation{path: canonical, token: hex.EncodeToString(nonce[:]), key: key, absent: absent}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", nil, err
	}
	defer tx.Rollback()
	// 写入优先取得写锁；若根检查失败，事务回滚，不留下保留记录。
	if _, err = tx.ExecContext(ctx, "INSERT INTO virtual_mount_reservation VALUES(1,?,?,?,?)", r.path, r.token, r.key, r.absent); err != nil {
		return "", nil, errors.Join(ErrVirtualMountPath, err)
	}
	rows, err := tx.QueryContext(ctx, "SELECT root_path,root_key FROM storage_location")
	if err != nil {
		return "", nil, err
	}
	for rows.Next() {
		var p, k string
		if err = rows.Scan(&p, &k); err != nil {
			rows.Close()
			return "", nil, err
		}
		if Overlap(canonical, p) || keys[k] {
			rows.Close()
			return "", nil, ErrVirtualMountPath
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return "", nil, err
	}
	if err = r.check(); err != nil {
		return "", nil, err
	}
	if err = tx.Commit(); err != nil {
		return "", nil, err
	}
	return canonical, func() error {
		if err := r.check(); err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		res, err := s.db.ExecContext(ctx, "DELETE FROM virtual_mount_reservation WHERE singleton=1 AND token=?", r.token)
		if err != nil {
			return err
		}
		return exactlyOne(res)
	}, nil
}

func (r virtualMountReservation) check() error {
	_, key, err := inspectMountPath(r.path, r.absent)
	if err != nil || key != r.key {
		return errors.Join(ErrVirtualMountPath, err)
	}
	return nil
}

// 启动实际平台会话前再核对原空目录/父目录身份及持久保留。
func (s *Store) CheckReservedVirtualMount(ctx context.Context, path string) error {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	r, err := readMountReservation(ctx, tx)
	if err != nil || r.path != path {
		return errors.Join(ErrVirtualMountPath, err)
	}
	if err = r.check(); err != nil {
		return err
	}
	return tx.Commit()
}

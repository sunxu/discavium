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
	"strings"
	"time"
	"unicode/utf8"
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

// MountPathError 仅描述实际路径失败类型及可执行的恢复动作，不回显内部路径。
type MountPathError struct{ Reason, Message string }

func (e *MountPathError) Error() string           { return "挂载路径/" + e.Reason + ": " + e.Message }
func (e *MountPathError) Unwrap() error           { return ErrVirtualMountPath }
func mountPathError(reason, message string) error { return &MountPathError{reason, message} }

// MountPathIdentity 只移除平台认定的尾分隔符；绝不清理内部 .、..、空格或 POSIX 反斜杠。
// 保留卷根、UNC 根自身，后续 inspect 继续拒绝把根目录作为挂载点。
func MountPathIdentity(path string) string {
	floor := len(filepath.VolumeName(path)) + 1
	for len(path) > floor && os.IsPathSeparator(path[len(path)-1]) {
		path = path[:len(path)-1]
	}
	return path
}
func mountPathIOError(err error, parent bool) error {
	if errors.Is(err, os.ErrPermission) {
		return mountPathError("permission", "没有访问目标目录的权限；请选择当前账号可访问的位置。")
	}
	if errors.Is(err, os.ErrNotExist) {
		if parent {
			return mountPathError("parent_missing", "目标父目录不存在；请先选择一个已存在的父目录。")
		}
		return mountPathError("missing", "目标目录不存在；请先创建空目录，或选择已有空目录。")
	}
	return mountPathError("unknown", "无法核实目标目录；请检查路径、存储是否在线和目录权限后重试。")
}

// Linux/macOS 使用已存在的空目录；WinFsp 使用不存在的目录路径，
// 不自动创建目录或覆盖现有文件。规范父路径不能在保留期间发生变化。
func inspectMountPath(path string, absent bool) (string, string, error) {
	path = MountPathIdentity(path)
	if !utf8.ValidString(path) || strings.ContainsRune(path, 0) || !filepath.IsAbs(path) || filepath.Clean(path) != path || filepath.Dir(path) == path {
		return "", "", mountPathError("format", "请输入规范的绝对目录路径；不能使用根目录、相对路径、. 或 ..。")
	}
	if absent {
		if _, err := os.Lstat(path); err == nil {
			return "", "", mountPathError("exists", "Windows 挂载目标必须尚不存在；请选择新目录名，不要清空现有文件。")
		} else if !os.IsNotExist(err) {
			return "", "", mountPathIOError(err, false)
		}
		parentPath := filepath.Dir(path)
		pi, err := os.Lstat(parentPath)
		if err != nil {
			return "", "", mountPathIOError(err, true)
		}
		if !pi.IsDir() {
			return "", "", mountPathError("parent_invalid", "目标父路径不是普通目录；请选择已存在的规范父目录。")
		}
		parent, err := CanonicalDir(parentPath)
		if err != nil {
			return "", "", mountPathIOError(err, true)
		}
		if filepath.Join(parent, filepath.Base(path)) != path {
			return "", "", mountPathError("unsafe", "父路径含链接或不是当前规范位置；请选择真实目录。")
		}
		key, err := directoryKey(parent)
		if err != nil {
			return "", "", mountPathIOError(err, true)
		}
		return path, key, nil
	}
	pi, err := os.Lstat(path)
	if err != nil {
		return "", "", mountPathIOError(err, false)
	}
	if !pi.IsDir() {
		return "", "", mountPathError("not_directory", "目标不是普通目录；请选择真实的空目录，不要使用文件或链接。")
	}
	canonical, err := CanonicalDir(path)
	if err != nil {
		return "", "", mountPathIOError(err, false)
	}
	if canonical != path {
		return "", "", mountPathError("unsafe", "目标路径含链接或不是当前规范位置；请选择真实空目录。")
	}
	f, err := os.Open(path)
	if err != nil {
		return "", "", mountPathIOError(err, false)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", "", mountPathIOError(err, false)
	}
	if !info.IsDir() || !os.SameFile(pi, info) {
		return "", "", mountPathError("changed", "目标目录已变化；重新核实目标位置后重试。")
	}
	names, err := f.Readdirnames(1)
	if len(names) != 0 {
		return "", "", mountPathError("not_empty", "目标目录非空；请选择另一个空目录，不要清空原目录。")
	}
	if err != io.EOF {
		return "", "", mountPathIOError(err, false)
	}
	key, err := observedKey(f, info)
	if err != nil {
		return "", "", mountPathIOError(err, false)
	}
	now, err := os.Lstat(path)
	if err != nil || !os.SameFile(now, info) {
		return "", "", mountPathError("changed", "目标目录已变化；重新核实目标位置后重试。")
	}
	return canonical, key, nil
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

func readMountReservations(ctx context.Context, db metadataQuerier) ([]virtualMountReservation, error) {
	rows, err := db.QueryContext(ctx, "SELECT path,token,base_key,absent FROM virtual_mount_reservation ORDER BY singleton")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []virtualMountReservation
	for rows.Next() {
		var r virtualMountReservation
		if err := rows.Scan(&r.path, &r.token, &r.key, &r.absent); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// 必须与扫描登记/重绑在同一事务检查；跨进程竞争由 SQLite 写事务
// 拒绝升级或保留冲突。额外观察当前挂载根设备，拒绝明显的挂载别名。
// 不将设备/路径观察宣传为任意恶意别名检测。
func rejectVirtualMountOverlap(ctx context.Context, tx *sql.Tx, path, key string) error {
	reservations, err := readMountReservations(ctx, tx)
	if err != nil {
		return err
	}
	for _, r := range reservations {
		if Overlap(path, r.path) {
			return ErrVirtualMountPath
		}
		current, err := directoryKey(r.path)
		if r.absent && os.IsNotExist(err) {
			continue
		}
		if err != nil {
			// 任何挂载栅栏状态不明时禁止登记新根。
			return errors.Join(ErrVirtualMountPath, err)
		}
		if (r.absent || current != r.key) && deviceKey(current) == deviceKey(key) {
			return ErrVirtualMountPath
		}
	}
	return nil
}

// PreflightVirtualMountPath 只读验证，供耗时快照准备前使用；最终保留仍独立重验且原子检查。
func (s *Store) PreflightVirtualMountPath(ctx context.Context, path, ownPath string) error {
	path, ownPath = MountPathIdentity(path), MountPathIdentity(ownPath)
	canonical, _, err := inspectMountPath(path, runtime.GOOS == "windows")
	if err != nil {
		return err
	}
	keys, err := mountAncestorKeys(canonical, runtime.GOOS == "windows")
	if err != nil {
		return mountPathIOError(err, true)
	}
	management, err := directoryKey(s.dataDir)
	if err != nil {
		return mountPathIOError(err, false)
	}
	conflict := mountPathError("conflict", "目标与原始档案、管理目录或已保留的挂载位置冲突；请选择独立位置。")
	if Overlap(canonical, s.dataDir) || keys[management] {
		return conflict
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	reservations, err := readMountReservations(ctx, tx)
	if err != nil {
		return err
	}
	for _, r := range reservations {
		if r.path != ownPath || (canonical != ownPath && Overlap(canonical, r.path)) {
			return conflict
		}
	}
	rows, err := tx.QueryContext(ctx, "SELECT root_path,root_key FROM storage_location")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var p, k string
		if err = rows.Scan(&p, &k); err != nil {
			return err
		}
		if Overlap(canonical, p) || keys[k] {
			return conflict
		}
	}
	if err = rows.Err(); err != nil {
		return err
	}
	return nil
}

// ReserveVirtualMount 保留路径，且与其它进程使用同一管理库的登记/重绑互斥。
// 仅在确认正常卸载、原空目录身份恢复（或 Windows 路径消失）后释放。
// 进程异常退出留下安全栅栏，不自动猜测挂载是否已经消失。
func (s *Store) ReserveVirtualMount(ctx context.Context, path string) (string, func() error, error) {
	return s.reserveVirtualMount(ctx, "", path)
}

// ReserveVirtualMountTransition 仅由拥有旧实际会话的 Manager 在操作锁内调用。
// 保留拟用根先于卸载；普通首挂载仍拒绝库内任何已有栅栏。
func (s *Store) ReserveVirtualMountTransition(ctx context.Context, oldPath, path string) (string, func() error, error) {
	oldPath, path = MountPathIdentity(oldPath), MountPathIdentity(path)
	if oldPath == "" || Overlap(oldPath, path) {
		return "", nil, ErrVirtualMountPath
	}
	return s.reserveVirtualMount(ctx, oldPath, path)
}

func (s *Store) reserveVirtualMount(ctx context.Context, oldPath, path string) (string, func() error, error) {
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
		return "", nil, mountPathError("conflict", "目标与原始档案、管理目录或已保留的挂载位置冲突；请选择独立位置。")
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
	// 首次挂载只允许空栅栏。切换仅允许一条确切旧根记录。
	// INSERT 在同一写事务获取锁，失败不得改变旧根保留。
	reservations, err := readMountReservations(ctx, tx)
	if err != nil {
		return "", nil, err
	}
	slot := 1
	if oldPath == "" {
		if len(reservations) != 0 {
			return "", nil, mountPathError("conflict", "目标与原始档案、管理目录或已保留的挂载位置冲突；请选择独立位置。")
		}
	} else {
		if len(reservations) != 1 || reservations[0].path != oldPath || Overlap(canonical, oldPath) {
			return "", nil, mountPathError("conflict", "目标与原始档案、管理目录或已保留的挂载位置冲突；请选择独立位置。")
		}
		if err := rejectVirtualMountOverlap(ctx, tx, canonical, key); err != nil {
			return "", nil, err
		}
		slot = 2
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO virtual_mount_reservation VALUES(?,?,?,?,?)", slot, r.path, r.token, r.key, r.absent); err != nil {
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
			return "", nil, mountPathError("conflict", "目标与原始档案、管理目录或已保留的挂载位置冲突；请选择独立位置。")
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
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		res, err := tx.ExecContext(ctx, "DELETE FROM virtual_mount_reservation WHERE token=?", r.token)
		if err != nil {
			return err
		}
		if err = exactlyOne(res); err != nil {
			return err
		}
		// 旧根安全解除后才把拟用根提升为当前唯一根。
		if _, err = tx.ExecContext(ctx, "UPDATE virtual_mount_reservation SET singleton=1 WHERE singleton=2 AND NOT EXISTS(SELECT 1 FROM virtual_mount_reservation WHERE singleton=1)"); err != nil {
			return err
		}
		return tx.Commit()
	}, nil
}

func (r virtualMountReservation) check() error {
	_, key, err := inspectMountPath(r.path, r.absent)
	if err != nil {
		return err
	}
	if key != r.key {
		return mountPathError("changed", "目标目录身份已变化；请核实实际位置，不要强制卸载或清空。")
	}
	return nil
}

// 启动实际平台会话前再核对原空目录/父目录身份及持久保留。
func (s *Store) CheckReservedVirtualMount(ctx context.Context, path string) error {
	path = MountPathIdentity(path)
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var r virtualMountReservation
	err = tx.QueryRowContext(ctx, "SELECT path,token,base_key,absent FROM virtual_mount_reservation WHERE singleton=1").Scan(&r.path, &r.token, &r.key, &r.absent)
	if err != nil || r.path != path {
		return errors.Join(ErrVirtualMountPath, err)
	}
	if err = r.check(); err != nil {
		return err
	}
	return tx.Commit()
}

package archive

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

// 恢复仅支持当前程序创建的可信备份。校验值用于检测损坏，
// 不证明外部不可信数据库的真实性或安全性。
func checkBackupSchema(ctx context.Context, db *sql.DB) (int, error) {
	var integrity string
	if err := db.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&integrity); err != nil || integrity != "ok" {
		return 0, fmt.Errorf("备份完整性异常: %v", err)
	}
	rows, err := db.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return 0, err
	}
	hasViolation := rows.Next()
	err = errors.Join(rows.Err(), rows.Close())
	if err != nil || hasViolation {
		return 0, errors.Join(errors.New("备份外键检查异常"), err)
	}
	return checkMigrationRecords(ctx, db)
}

// 只恢复当前世代、完整 Schema 的备份，不迁移旧库。
func compatibleBackupVersion(version int) bool {
	return version == len(schemaMigrations())
}

func checkMigrationRecords(ctx context.Context, db *sql.DB) (int, error) {
	var applicationID int64
	if err := db.QueryRowContext(ctx, "PRAGMA application_id").Scan(&applicationID); err != nil || applicationID != currentDatabaseApplicationID {
		return 0, errors.Join(ErrLegacyDatabase, err)
	}
	scripts := schemaMigrations()
	var err error
	var version, count int
	if err = db.QueryRowContext(ctx, "SELECT coalesce(max(version),0),count(*) FROM schema_migrations").Scan(&version, &count); err != nil || count != version || !compatibleBackupVersion(version) {
		return 0, errors.Join(errors.New("不支持的备份迁移版本"), err)
	}
	for i, script := range scripts[:version] {
		var checksum string
		sum := sha256.Sum256([]byte(script))
		if err = db.QueryRowContext(ctx, "SELECT checksum FROM schema_migrations WHERE version=?", i+1).Scan(&checksum); err != nil || checksum != hex.EncodeToString(sum[:]) {
			return 0, errors.Join(errors.New("备份迁移校验值不一致"), err)
		}
	}
	return count, nil
}

type backupReader struct {
	ctx context.Context
	r   io.Reader
}

func (r backupReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(p)
}

func verifyBackupBytes(ctx context.Context, path string, m BackupManifest, dst io.Writer) error {
	if err := checkManagementFile(path); err != nil {
		return err
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || !singleLink(f, info) || info.Size() != m.DatabaseBytes {
		return errors.Join(errors.New("备份大小或文件身份异常"), err)
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(dst, h), backupReader{ctx, f})
	if err != nil {
		return err
	}
	if n != m.DatabaseBytes || hex.EncodeToString(h.Sum(nil)) != m.DatabaseSHA256 {
		return errors.New("备份字节校验失败")
	}
	return nil
}

func openVerifiedBackup(ctx context.Context, dir string) (BackupManifest, *sql.DB, error) {
	var m BackupManifest
	path := filepath.Join(dir, "manifest.json")
	if err := checkManagementFile(path); err != nil {
		return m, nil, err
	}
	f, err := os.Open(path)
	if err != nil {
		return m, nil, err
	}
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || !singleLink(f, info) || info.Size() > 4096 {
		f.Close()
		return m, nil, errors.Join(errors.New("备份清单大小或身份异常"), err)
	}
	d := json.NewDecoder(io.LimitReader(f, 4097))
	d.DisallowUnknownFields()
	err = d.Decode(&m)
	if err == nil && d.Decode(new(any)) != io.EOF {
		err = errors.New("备份清单存在额外数据")
	}
	err = errors.Join(err, f.Close())
	if err != nil {
		return m, nil, err
	}
	_, dateErr := time.Parse(time.RFC3339Nano, m.CreatedAt)
	sum, sumErr := hex.DecodeString(m.DatabaseSHA256)
	if m.FormatVersion != 1 || m.DatabaseBytes <= 0 || dateErr != nil || sumErr != nil || len(sum) != 32 {
		return m, nil, errors.New("备份格式或清单字段不兼容")
	}
	if !compatibleBackupVersion(m.SchemaVersion) {
		return m, nil, ErrLegacyDatabase
	}
	path = filepath.Join(dir, "discavium.db")
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		if _, err = os.Lstat(path + suffix); !os.IsNotExist(err) {
			return m, nil, errors.New("备份存在日志附属文件或状态不明")
		}
	}
	if err = checkCurrentDatabaseHeader(path); err != nil {
		return m, nil, err
	}
	if err = verifyBackupBytes(ctx, path, m, io.Discard); err != nil {
		return m, nil, err
	}
	// 完成清单对应独立数据库；验证时禁止创建日志或修改备份。
	db, err := sql.Open("sqlite", backupURI(path, "ro")+"&immutable=1")
	if err != nil {
		return m, nil, err
	}
	db.SetMaxOpenConns(1)
	version, err := checkBackupSchema(ctx, db)
	if err != nil || version != m.SchemaVersion {
		db.Close()
		return m, nil, errors.Join(errors.New("备份数据库校验失败"), err)
	}
	return m, db, nil
}

// VerifyBackup 只验证可信备份，不执行升级、恢复或源路径变更。
func VerifyBackup(ctx context.Context, backupDir string) (BackupManifest, error) {
	dir, err := CanonicalDir(backupDir)
	if err != nil {
		return BackupManifest{}, err
	}
	m, db, err := openVerifiedBackup(ctx, dir)
	if err != nil {
		return m, err
	}
	return m, db.Close()
}

func checkRestoreParent(ctx context.Context, db *sql.DB, parent string) error {
	return checkRegisteredRootBoundary(ctx, db, parent, true)
}

func checkRegisteredRootBoundary(ctx context.Context, db *sql.DB, parent string, requireInspection bool) error {
	keys, err := mountAncestorKeys(parent, false)
	if err != nil {
		return err
	}
	parentKey, err := directoryKey(parent)
	if err != nil {
		return err
	}
	rows, err := db.QueryContext(ctx, "SELECT root_path,root_key FROM storage_location")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var path, key string
		if err = rows.Scan(&path, &key); err != nil {
			return err
		}
		if !filepath.IsAbs(path) || Overlap(path, parent) || keys[key] {
			return errors.New("恢复目录与登记原件范围冲突或跨平台路径未核验")
		}
		current, err := CanonicalDir(path)
		if os.IsNotExist(err) || err != nil && !requireInspection {
			continue // 离线根仍保留原路径与历史观察，不自动重绑。
		}
		if err != nil || Overlap(current, parent) {
			return errors.Join(errors.New("原件目录身份或路径冲突"), err)
		}
		rootKeys, err := mountAncestorKeys(current, false)
		if err != nil || rootKeys[parentKey] {
			return errors.Join(errors.New("恢复目录存在可观察的原件目录别名"), err)
		}
	}
	return rows.Err()
}

// RestoreBackup 在显式授权的独立父目录中新建私有恢复目录。
// 只发布已验证且清理历史运行状态的数据库；绝不覆盖任何有效库。
// 可信目录约束与 Store 一致，不承诺抵抗恶意并发文件替换。
func RestoreBackup(ctx context.Context, backupDir, parentDir string) (string, error) {
	return restoreBackup(ctx, backupDir, parentDir, "")
}

func restoreBackup(ctx context.Context, backupDir, parentDir, expectedSHA256 string) (string, error) {
	source, err := CanonicalDir(backupDir)
	if err != nil {
		return "", err
	}
	parent, err := CanonicalDir(parentDir)
	if err != nil {
		return "", err
	}
	if Overlap(source, parent) {
		return "", errors.New("恢复父目录必须独立于备份目录")
	}
	m, db, err := openVerifiedBackup(ctx, source)
	if err != nil {
		return "", err
	}
	defer db.Close()
	if expectedSHA256 != "" && expectedSHA256 != m.DatabaseSHA256 {
		return "", errors.New("备份与已验证摘要不一致")
	}
	if err = checkRestoreParent(ctx, db, parent); err != nil {
		return "", err
	}
	// 保守处理旧挂载栅栏：只有原路径已确认无挂载且身份仍一致时，
	// 才可在恢复副本中移除；不卸载、不清除原数据库的保留。
	var reservation virtualMountReservation
	err = db.QueryRowContext(ctx, "SELECT path,token,base_key,absent FROM virtual_mount_reservation").Scan(&reservation.path, &reservation.token, &reservation.key, &reservation.absent)
	if err == nil {
		if Overlap(parent, reservation.path) || reservation.check() != nil {
			return "", errors.New("备份旧挂载状态未安全确认，拒绝恢复")
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	stage, err := os.MkdirTemp(parent, "restore-")
	if err != nil {
		return "", err
	}
	success := false
	defer func() {
		if !success {
			_ = os.RemoveAll(stage)
		}
	}()
	path := filepath.Join(stage, "restore.tmp")
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return "", err
	}
	err = verifyBackupBytes(ctx, filepath.Join(source, "discavium.db"), m, f)
	err = errors.Join(err, f.Sync(), f.Close())
	if err != nil {
		return "", err
	}
	if err = prepareRestoredDatabase(ctx, path, stage); err != nil {
		return "", err
	}
	if _, err = validateBackupDatabase(ctx, path); err != nil {
		return "", err
	}
	if err = ctx.Err(); err != nil {
		return "", err
	}
	if err = os.Rename(path, filepath.Join(stage, "discavium.db")); err != nil {
		return "", err
	}
	success = true
	return stage, nil
}

func prepareRestoredDatabase(ctx context.Context, path, stage string) error {
	db, err := sql.Open("sqlite", backupURI(path, "rw"))
	if err != nil {
		return err
	}
	db.SetMaxOpenConns(1)
	defer db.Close()
	if _, err = checkBackupSchema(ctx, db); err != nil {
		return err
	}
	if err = checkRestoreParent(ctx, db, stage); err != nil {
		return err
	}
	if _, err = db.ExecContext(ctx, "PRAGMA foreign_keys=ON"); err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	r, err := readMountReservation(ctx, tx)
	if err == nil {
		if Overlap(stage, r.path) || r.check() != nil {
			return errors.New("恢复时旧挂载状态变化")
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	stamp := time.Now().UTC().Format(time.RFC3339Nano)
	// 不将备份中的进行中任务视为真实运行，也不推断任何未观察文件缺失。
	if _, err = tx.ExecContext(ctx, "UPDATE storage_location SET scan_state='abandoned' WHERE id IN (SELECT storage_id FROM scan_run WHERE state='running')"); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE scan_run SET state='abandoned',finished_at=?,error='interrupted by backup restore' WHERE state='running'", stamp); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM virtual_mount_reservation"); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM virtual_track_attribute"); err != nil {
		return err
	}
	// 备份中的派生观察不能证明当前外部原件状态；与旧属性一致，
	// 恢复副本清空可重建投影，保留业务事实和代际，绝不修改原库或备份。
	if _, err = tx.ExecContext(ctx, "DELETE FROM virtual_projection_manifest"); err != nil {
		return err
	}
	return tx.Commit()
}

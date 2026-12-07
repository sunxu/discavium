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
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"modernc.org/sqlite"
)

type BackupManifest struct {
	FormatVersion  int    `json:"format_version"`
	SchemaVersion  int    `json:"schema_version"`
	CreatedAt      string `json:"created_at"`
	DatabaseBytes  int64  `json:"database_bytes"`
	DatabaseSHA256 string `json:"database_sha256"`
}

func backupURI(path, mode string) string {
	p := filepath.ToSlash(path)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	u := url.URL{Scheme: "file", Path: p}
	q := u.Query()
	q.Set("mode", mode)
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "recursive_triggers(1)")
	u.RawQuery = q.Encode()
	return u.String()
}

// CreateBackup 在可信管理目录内生成独立快照；清单最后发布。
// 不读取原始音频，不接收任意输出路径，不覆盖已有备份。
// 备份含管理数据及原始运行状态记录，尚不能直接作为活动管理库打开。
func (s *Store) CreateBackup(ctx context.Context) (string, BackupManifest, error) {
	dir, err := CanonicalDir(s.dataDir)
	if err != nil || dir != s.dataDir {
		return "", BackupManifest{}, errors.Join(errors.New("管理目录身份不明"), err)
	}
	return BackupDirectory(ctx, dir)
}

// BackupDirectory 不调用 Open，不创建或升级源管理库；仅接受当前新版完整 Schema。
func BackupDirectory(ctx context.Context, dataDir string) (string, BackupManifest, error) {
	var manifest BackupManifest
	if err := ctx.Err(); err != nil {
		return "", manifest, err
	}
	dir, err := CanonicalDir(dataDir)
	if err != nil {
		return "", manifest, err
	}
	source := filepath.Join(dir, "discavium.db")
	for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
		if err = checkManagementFile(source + suffix); err != nil {
			return "", manifest, err
		}
	}
	// 先只读核对源管理库，避免路径错误或旧版本时写入备份目录。
	if err = checkBackupSource(ctx, source, dir); err != nil {
		return "", manifest, err
	}
	stage, err := os.MkdirTemp(dir, "backup-")
	if err != nil {
		return "", manifest, err
	}
	success := false
	defer func() {
		if !success {
			// 仅清理由本次调用新建的可信私有目录。
			_ = os.RemoveAll(stage)
		}
	}()
	path := filepath.Join(stage, "discavium.db")
	if err = copySQLiteBackup(ctx, source, path); err != nil {
		return "", manifest, err
	}
	version, err := validateBackupDatabase(ctx, path)
	if err != nil {
		return "", manifest, err
	}
	f, err := os.OpenFile(path, os.O_RDWR, 0600)
	if err != nil {
		return "", manifest, err
	}
	h := sha256.New()
	n, err := io.Copy(h, backupReader{ctx, f})
	err = errors.Join(err, f.Sync(), f.Close())
	if err != nil {
		return "", manifest, err
	}
	if err = ctx.Err(); err != nil {
		return "", manifest, err
	}
	manifest = BackupManifest{
		FormatVersion:  1,
		SchemaVersion:  version,
		CreatedAt:      time.Now().UTC().Format(time.RFC3339Nano),
		DatabaseBytes:  n,
		DatabaseSHA256: hex.EncodeToString(h.Sum(nil)),
	}
	body, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return "", manifest, err
	}
	tmp := filepath.Join(stage, "manifest.tmp")
	mf, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return "", manifest, err
	}
	_, err = mf.Write(body)
	err = errors.Join(err, mf.Sync(), mf.Close())
	if err != nil {
		return "", manifest, err
	}
	if err = os.Rename(tmp, filepath.Join(stage, "manifest.json")); err != nil {
		return "", manifest, err
	}
	success = true
	return stage, manifest, nil
}

// 使用锁定驱动的在线备份接口，独立只读源连接不占用 Store 的单连接池。
// 分页复制可响应取消；若并发写入导致备份不能完成，调用方可取消。
func copySQLiteBackup(ctx context.Context, source, target string) error {
	db, err := sql.Open("sqlite", backupURI(source, "ro"))
	if err != nil {
		return err
	}
	defer db.Close()
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	return conn.Raw(func(raw any) (retErr error) {
		driver, ok := raw.(interface {
			NewBackup(string) (*sqlite.Backup, error)
		})
		if !ok {
			return errors.New("SQLite 驱动不支持在线备份")
		}
		b, err := driver.NewBackup(backupURI(target, "rwc"))
		if err != nil {
			return err
		}
		defer func() { retErr = errors.Join(retErr, b.Finish()) }()
		for {
			if err = ctx.Err(); err != nil {
				return err
			}
			more, err := b.Step(128)
			if err != nil || !more {
				return err
			}
		}
	})
}

// 对独立副本关闭 WAL，核查完整性和外键；不迁移或修改任何业务值。
func validateBackupDatabase(ctx context.Context, path string) (int, error) {
	db, err := sql.Open("sqlite", backupURI(path, "rw"))
	if err != nil {
		return 0, err
	}
	db.SetMaxOpenConns(1)
	defer db.Close()
	var mode string
	if err = db.QueryRowContext(ctx, "PRAGMA journal_mode=DELETE").Scan(&mode); err != nil || mode != "delete" {
		return 0, fmt.Errorf("备份日志模式异常 %s: %v", mode, err)
	}
	version, err := checkBackupSchema(ctx, db)
	if err != nil {
		return 0, err
	}
	if err = db.Close(); err != nil {
		return 0, err
	}
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		if _, err = os.Lstat(path + suffix); !os.IsNotExist(err) {
			return 0, errors.New("备份仍存在日志附属文件")
		}
	}
	return version, nil
}

func checkBackupSource(ctx context.Context, source, dir string) error {
	if err := checkCurrentDatabaseHeader(source); err != nil {
		return err
	}
	db, err := sql.Open("sqlite", backupURI(source, "ro"))
	if err != nil {
		return err
	}
	db.SetMaxOpenConns(1)
	defer db.Close()
	if _, err = checkMigrationRecords(ctx, db); err != nil {
		return err
	}
	// 原件离线不阻止管理数据备份；保留已登记路径和观察身份保护。
	return checkRegisteredRootBoundary(ctx, db, dir, false)
}

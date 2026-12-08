package archive

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// Web 仅接受当前可信管理目录内由 MkdirTemp 创建的备份名称，不接受路径。
func validLocalBackupName(name string) bool {
	if !strings.HasPrefix(name, "backup-") || len(name) <= len("backup-") || len(name) > 32 {
		return false
	}
	for _, c := range name[len("backup-"):] {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func (s *Store) localBackupDir(name string) (string, error) {
	if !validLocalBackupName(name) {
		return "", ErrInvalidReleaseData
	}
	dir, err := CanonicalDir(s.dataDir)
	if err != nil || dir != s.dataDir {
		return "", errors.New("管理目录身份不明")
	}
	path := filepath.Join(dir, name)
	actual, err := CanonicalDir(path)
	if err != nil || actual != path {
		return "", errors.New("备份目录身份不明")
	}
	return path, nil
}

// 仅列出候选；存在完成清单不代表完整性已验证。
func (s *Store) LocalBackups(ctx context.Context, after string, limit int) ([]string, error) {
	if (after != "" && !validLocalBackupName(after)) || limit < 1 || limit > 100 {
		return nil, ErrInvalidReleaseData
	}
	dir, err := CanonicalDir(s.dataDir)
	if err != nil || dir != s.dataDir {
		return nil, errors.New("管理目录身份不明")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	items := make([]string, 0, limit)
	for _, entry := range entries {
		if err = ctx.Err(); err != nil {
			return nil, err
		}
		name := entry.Name()
		if name <= after || !entry.IsDir() || !validLocalBackupName(name) {
			continue
		}
		info, err := os.Lstat(filepath.Join(dir, name, "manifest.json"))
		if err == nil && info.Mode().IsRegular() {
			items = append(items, name)
			if len(items) == limit {
				break
			}
		}
	}
	return items, nil
}

func (s *Store) VerifyLocalBackup(ctx context.Context, name string) (string, BackupManifest, error) {
	path, err := s.localBackupDir(name)
	if err != nil {
		return "", BackupManifest{}, err
	}
	m, err := VerifyBackup(ctx, path)
	return path, m, err
}

// 仅在当前管理目录内固定子目录新建隔离库，禁止覆盖、接管或重启。
func (s *Store) RestoreLocalBackup(ctx context.Context, name, expectedSHA256 string) (string, error) {
	if len(expectedSHA256) != 64 {
		return "", ErrInvalidReleaseData
	}
	path, err := s.localBackupDir(name)
	if err != nil {
		return "", err
	}
	// 先核查当前源库已登记根（包括备份生成后新登记的根）。
	if err = checkRegisteredRootBoundary(ctx, s.db, s.dataDir, true); err != nil {
		return "", err
	}
	parent := filepath.Join(s.dataDir, "restores")
	if err = os.Mkdir(parent, 0700); err != nil && !os.IsExist(err) {
		return "", err
	}
	actual, err := CanonicalDir(parent)
	if err != nil || actual != parent {
		return "", errors.New("隔离恢复父目录身份不明")
	}
	if err = checkRegisteredRootBoundary(ctx, s.db, parent, true); err != nil {
		return "", err
	}
	return restoreBackup(ctx, path, parent, expectedSHA256)
}

// LocalBackupObservation 仅描述目录观察，不代表校验、恢复或独立故障域。
type LocalBackupObservation struct {
	Name  string `json:"name"`
	State string `json:"state"`
}

// LocalBackupInventory 显式列出未完成目录和异常对象，不读取清单内容，不删除任何对象。
func (s *Store) LocalBackupInventory(ctx context.Context, after string, limit int) ([]LocalBackupObservation, error) {
	if (after != "" && !validLocalBackupName(after)) || limit < 1 || limit > 100 {
		return nil, ErrInvalidReleaseData
	}
	dir, err := CanonicalDir(s.dataDir)
	if err != nil || dir != s.dataDir {
		return nil, errors.New("管理目录身份不明")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	items := make([]LocalBackupObservation, 0, limit)
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		name := entry.Name()
		if name <= after || !validLocalBackupName(name) {
			continue
		}
		item := LocalBackupObservation{Name: name, State: "unsafe_directory"}
		if entry.IsDir() {
			if path, err := s.localBackupDir(name); err == nil {
				item.State = "unverified"
				for _, filename := range []string{"manifest.json", "discavium.db"} {
					info, err := os.Lstat(filepath.Join(path, filename))
					if os.IsNotExist(err) {
						item.State = "incomplete"
						break
					}
					if err != nil || !info.Mode().IsRegular() {
						item.State = "unsafe_entry"
						break
					}
				}
			}
		}
		items = append(items, item)
		if len(items) == limit {
			break
		}
	}
	return items, nil
}

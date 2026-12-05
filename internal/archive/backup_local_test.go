package archive

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestLocalBackupSelection(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	_, err = s.CreateRelease(ctx, Release{Title: "before"})
	check(t, err)
	dir, manifest, err := s.CreateBackup(ctx)
	check(t, err)
	name := filepath.Base(dir)
	check(t, os.Mkdir(filepath.Join(s.dataDir, "backup-0"), 0700))
	items, err := s.LocalBackups(ctx, "", 100)
	check(t, err)
	if !reflect.DeepEqual(items, []string{name}) {
		t.Fatal("候选列表包含未完成备份", items)
	}
	items, err = s.LocalBackups(ctx, name, 1)
	check(t, err)
	if len(items) != 0 {
		t.Fatal("备份游标错误", items)
	}
	for _, invalid := range []string{"../" + name, dir, "backup-../escape", "backup-", "restores"} {
		if _, _, err = s.VerifyLocalBackup(ctx, invalid); !errors.Is(err, ErrInvalidReleaseData) {
			t.Fatal("接受任意路径", invalid, err)
		}
	}
	if err = os.Symlink(dir, filepath.Join(s.dataDir, "backup-00")); err == nil {
		if _, _, err = s.VerifyLocalBackup(ctx, "backup-00"); err == nil {
			t.Fatal("接受目录符号链接")
		}
	}
	got, verified, err := s.VerifyLocalBackup(ctx, name)
	check(t, err)
	if got != dir || verified != manifest {
		t.Fatal("备份验证凭据不一致", got, verified)
	}
	_, err = s.CreateRelease(ctx, Release{Title: "after"})
	check(t, err)
	if _, err = s.RestoreLocalBackup(ctx, name, strings.Repeat("0", 64)); err == nil {
		t.Fatal("接受过期摘要")
	}
	restored, err := s.RestoreLocalBackup(ctx, name, manifest.DatabaseSHA256)
	check(t, err)
	if filepath.Dir(restored) != filepath.Join(s.dataDir, "restores") {
		t.Fatal("恢复目录越界", restored)
	}
	copy, err := Open(ctx, restored)
	check(t, err)
	defer copy.Close()
	var liveCount, copyCount int
	check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM release").Scan(&liveCount))
	check(t, copy.db.QueryRowContext(ctx, "SELECT count(*) FROM release").Scan(&copyCount))
	if liveCount != 2 || copyCount != 1 {
		t.Fatal("源库或恢复副本不正确", liveCount, copyCount)
	}
	again, err := VerifyBackup(ctx, dir)
	check(t, err)
	if again != manifest {
		t.Fatal("原备份被恢复改变", again)
	}
}

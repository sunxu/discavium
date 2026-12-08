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

// 盘点不将目录存在等同备份可用，也不清理未完成目录。
func TestLocalBackupInventory(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	dir, manifest, err := s.CreateBackup(ctx)
	check(t, err)
	name := filepath.Base(dir)
	check(t, os.Mkdir(filepath.Join(s.dataDir, "backup-0"), 0700))
	check(t, os.WriteFile(filepath.Join(s.dataDir, "backup-00"), []byte("not a directory"), 0600))
	check(t, os.Mkdir(filepath.Join(s.dataDir, "backup-000"), 0700))
	check(t, os.Mkdir(filepath.Join(s.dataDir, "backup-000", "manifest.json"), 0700))
	check(t, os.Mkdir(filepath.Join(s.dataDir, "backup-0000"), 0700))
	check(t, os.WriteFile(filepath.Join(s.dataDir, "backup-0000", "manifest.json"), []byte("{}"), 0600))
	items, err := s.LocalBackupInventory(ctx, "", 2)
	check(t, err)
	if !reflect.DeepEqual(items, []LocalBackupObservation{{Name: "backup-0", State: "incomplete"}, {Name: "backup-00", State: "unsafe_directory"}}) {
		t.Fatal(items)
	}
	items, err = s.LocalBackupInventory(ctx, "backup-00", 100)
	check(t, err)
	if !reflect.DeepEqual(items, []LocalBackupObservation{{Name: "backup-000", State: "unsafe_entry"}, {Name: "backup-0000", State: "incomplete"}, {Name: name, State: "unverified"}}) {
		t.Fatal(items)
	}
	if _, err := s.LocalBackupInventory(ctx, "../other", 100); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal(err)
	}
	if _, err := s.LocalBackupInventory(ctx, "", 101); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal(err)
	}
	// 目录盘点之后，真实备份及所有异常目录保持原状。
	for _, n := range []string{"backup-0", "backup-00", "backup-000", "backup-0000", name} {
		_, err := os.Lstat(filepath.Join(s.dataDir, n))
		check(t, err)
	}
	again, err := VerifyBackup(ctx, dir)
	check(t, err)
	if again != manifest {
		t.Fatal(again)
	}
	t.Log("V050_BACKUP_INVENTORY_PASS incomplete_visible=true unsafe_visible=true paged=true no_cleanup=true unverified_not_healthy=true")
}

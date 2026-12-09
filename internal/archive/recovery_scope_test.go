package archive

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestRecoveryScope(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	s, err := Open(ctx, dir)
	check(t, err)
	first, err := s.RecoveryScope()
	check(t, err)
	if len(first) != 64 {
		t.Fatal("恢复域格式错误")
	}
	markerPath := filepath.Join(dir, recoveryScopeName)
	marker, err := os.ReadFile(markerPath)
	check(t, err)
	_, err = s.CreateGroup(ctx, "same instance")
	check(t, err)
	check(t, s.Close())
	s, err = Open(ctx, dir)
	check(t, err)
	defer s.Close()
	reopened, err := s.RecoveryScope()
	check(t, err)
	if reopened != first {
		t.Fatal("同一管理库重启改变恢复域")
	}
	backup, _, err := s.CreateBackup(ctx)
	check(t, err)
	if _, err = os.Stat(filepath.Join(backup, recoveryScopeName)); !os.IsNotExist(err) {
		t.Fatal("恢复标识被复制到备份", err)
	}
	target, err := RestoreBackup(ctx, backup, t.TempDir())
	check(t, err)
	restored, err := Open(ctx, target)
	check(t, err)
	defer restored.Close()
	other, err := restored.RecoveryScope()
	check(t, err)
	if other == first {
		t.Fatal("独立恢复库复用原恢复域")
	}
	fresh, err := Open(ctx, t.TempDir())
	check(t, err)
	defer fresh.Close()
	third, err := fresh.RecoveryScope()
	check(t, err)
	if third == first || third == other {
		t.Fatal("独立新库复用恢复域")
	}
	unchanged, err := os.ReadFile(markerPath)
	check(t, err)
	if !bytes.Equal(marker, unchanged) {
		t.Fatal("重启或备份改写原标识")
	}
	check(t, os.WriteFile(markerPath, []byte("invalid"), 0600))
	if _, err = s.RecoveryScope(); err == nil {
		t.Fatal("损坏标识未拒绝")
	}
	got, err := os.ReadFile(markerPath)
	check(t, err)
	if string(got) != "invalid" {
		t.Fatal("损坏标识被自动改写")
	}
	t.Log("V070_RECOVERY_SCOPE_PASS restart=true restore_isolated=true fresh_isolated=true backup_unchanged=true corrupt_rejected=true")
}

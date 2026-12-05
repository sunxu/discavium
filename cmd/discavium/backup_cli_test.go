package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/sunxu/discavium/internal/archive"
)

func TestBackupCLI(t *testing.T) {
	ctx := context.Background()
	data, parent := t.TempDir(), t.TempDir()
	if err := run(ctx, []string{"-backup", "-data-dir", data}); err == nil {
		t.Fatal("空目录被创建为管理库")
	}
	if entries, err := os.ReadDir(data); err != nil || len(entries) != 0 {
		t.Fatal("空目录发生变化", err, entries)
	}
	s, err := archive.Open(ctx, data)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, args := range [][]string{
		{"-backup", "-data-dir", data, "-scan", parent},
		{"-backup", "-data-dir", data, "-port", "18599"},
		{"-restore-backup", data},
		{"-verify-backup", data, "-data-dir", parent},
	} {
		if err = run(ctx, args); err == nil {
			t.Fatal("接受冲突管理参数", args)
		}
	}
	if err = run(ctx, []string{"-backup", "-data-dir", data}); err != nil {
		t.Fatal(err)
	}
	backups, err := filepath.Glob(filepath.Join(data, "backup-*"))
	if err != nil || len(backups) != 1 {
		t.Fatal("备份目录数量异常", err, backups)
	}
	if err = run(ctx, []string{"-verify-backup", backups[0]}); err != nil {
		t.Fatal(err)
	}
	if err = run(ctx, []string{"-restore-backup", backups[0], "-restore-parent", parent}); err != nil {
		t.Fatal(err)
	}
	restored, err := filepath.Glob(filepath.Join(parent, "restore-*"))
	if err != nil || len(restored) != 1 {
		t.Fatal("恢复目录数量异常", err, restored)
	}
	r, err := archive.Open(ctx, restored[0])
	if err != nil {
		t.Fatal(err)
	}
	if err = r.Close(); err != nil {
		t.Fatal(err)
	}
}

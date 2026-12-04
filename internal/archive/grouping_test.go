package archive

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestDirectoryPreviewAndBatchConfirmation(t *testing.T) {
	ctx := context.Background()
	data, root := t.TempDir(), t.TempDir()
	for _, name := range []string{"album", "album/disc2", "album-other"} {
		check(t, os.Mkdir(filepath.Join(root, filepath.FromSlash(name)), 0700))
	}
	for _, name := range []string{"album/a.flac", "album/disc2/b.log", "album-other/c.log"} {
		check(t, os.WriteFile(filepath.Join(root, filepath.FromSlash(name)), []byte(name), 0600))
	}
	s, err := Open(ctx, data)
	check(t, err)
	defer s.Close()
	scan, err := s.Scan(ctx, root, false)
	check(t, err)
	preview, err := s.ListDirectory(ctx, scan.StorageID, "album", 0, 1)
	check(t, err)
	if len(preview) != 1 || preview[0].Path != "album/a.flac" {
		t.Fatal(preview)
	}
	next, err := s.ListDirectory(ctx, scan.StorageID, "album", preview[0].ID, 500)
	check(t, err)
	if len(next) != 1 || next[0].Path != "album/disc2/b.log" {
		t.Fatal(next)
	}
	if _, err := s.ListDirectory(ctx, scan.StorageID, "../", 0, 100); err == nil {
		t.Fatal("接受非法相对目录")
	}
	groups, err := s.Groups(ctx, 0, 100)
	check(t, err)
	if len(groups) != 0 {
		t.Fatal("预览创建了档案")
	}
	g, err := s.CreateGroup(ctx, "人工确认")
	check(t, err)
	a, b := preview[0].OriginalFileID, next[0].OriginalFileID
	if err := s.AddMembers(ctx, g.ID, []int64{a, 999999}); err == nil {
		t.Fatal("接受无效成员")
	}
	m, err := s.Members(ctx, g.ID, 0, 100)
	check(t, err)
	if len(m) != 0 {
		t.Fatal("失败批次未回滚", m)
	}
	check(t, s.AddMembers(ctx, g.ID, []int64{a, b, a}))
	check(t, s.AddMembers(ctx, g.ID, []int64{a, b}))
	m, err = s.Members(ctx, g.ID, 0, 100)
	check(t, err)
	if len(m) != 2 || m[0].OriginalFileID != a || m[1].OriginalFileID != b {
		t.Fatal(m)
	}
	all, err := s.ListDirectory(ctx, scan.StorageID, ".", 0, 500)
	check(t, err)
	if len(all) != 3 {
		t.Fatal(all)
	}
	for _, f := range all {
		got, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(f.Path)))
		check(t, err)
		if string(got) != f.Path {
			t.Fatal("原件被修改")
		}
	}
}

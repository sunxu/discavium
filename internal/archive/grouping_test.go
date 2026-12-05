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

func TestListUngrouped(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	for _, dir := range []string{"album", "album/disc2", "album-other"} {
		check(t, os.Mkdir(filepath.Join(root, filepath.FromSlash(dir)), 0700))
	}
	for _, name := range []string{"album/a.log", "album/disc2/b.log", "album-other/c.log"} {
		check(t, os.WriteFile(filepath.Join(root, filepath.FromSlash(name)), []byte(name), 0600))
	}
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	scan, err := s.Scan(ctx, root, false)
	check(t, err)
	first, err := s.ListUngrouped(ctx, scan.StorageID, "album", 0, 1)
	check(t, err)
	if len(first) != 1 || first[0].Path != "album/a.log" {
		t.Fatal(first)
	}
	next, err := s.ListUngrouped(ctx, scan.StorageID, "album", first[0].ID, 1)
	check(t, err)
	if len(next) != 1 || next[0].Path != "album/disc2/b.log" {
		t.Fatal(next)
	}
	last, err := s.ListUngrouped(ctx, scan.StorageID, "album", next[0].ID, 1)
	check(t, err)
	if len(last) != 0 {
		t.Fatal(last)
	}
	all, err := s.ListUngrouped(ctx, 0, "", 0, 500)
	check(t, err)
	if len(all) != 3 {
		t.Fatal(all)
	}
	groups, err := s.Groups(ctx, 0, 500)
	check(t, err)
	if len(groups) != 0 {
		t.Fatal("预览创建了档案")
	}
	a, err := s.CreateGroup(ctx, "A")
	check(t, err)
	b, err := s.CreateGroup(ctx, "B")
	check(t, err)
	id := first[0].OriginalFileID
	check(t, s.AddMember(ctx, a.ID, id))
	check(t, s.AddMember(ctx, b.ID, id))
	check(t, s.RemoveMember(ctx, a.ID, id))
	remaining, err := s.ListUngrouped(ctx, 0, "", 0, 500)
	check(t, err)
	if len(remaining) != 2 {
		t.Fatal(remaining)
	}
	for _, file := range remaining {
		if file.OriginalFileID == id {
			t.Fatal("仍有活动关系的文件进入未归组列表")
		}
	}
	check(t, s.RemoveMember(ctx, b.ID, id))
	remaining, err = s.ListUngrouped(ctx, 0, "", 0, 500)
	check(t, err)
	if len(remaining) != 3 {
		t.Fatal(remaining)
	}
	for _, dir := range []string{"../", "/album", ""} {
		if _, err := s.ListUngrouped(ctx, scan.StorageID, dir, 0, 100); err == nil {
			t.Fatal("接受无效目录", dir)
		}
	}
	if _, err := s.ListUngrouped(ctx, 0, ".", 0, 100); err == nil {
		t.Fatal("接受缺失存储的目录筛选")
	}
	for _, file := range all {
		got, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(file.Path)))
		check(t, err)
		if string(got) != file.Path {
			t.Fatal("原件被修改", file.Path)
		}
	}
}

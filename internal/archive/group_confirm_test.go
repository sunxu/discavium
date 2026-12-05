package archive

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestConfirmUngroupedArchive(t *testing.T) {
	ctx := context.Background()
	root, data := t.TempDir(), t.TempDir()
	for _, name := range []string{"a.log", "b.log", "c.log"} {
		check(t, os.WriteFile(filepath.Join(root, name), []byte(name), 0600))
	}
	s, err := Open(ctx, data)
	check(t, err)
	defer func() { s.Close() }()
	scan, err := s.Scan(ctx, root, false)
	check(t, err)
	files, err := s.ListUngrouped(ctx, 0, "", 0, 50)
	check(t, err)
	if len(files) != 3 {
		t.Fatal(files)
	}
	var sources []UngroupedSource
	for _, f := range files {
		sources = append(sources, UngroupedSource{LocationID: f.ID, OriginalFileID: f.OriginalFileID, VersionID: f.VersionID})
	}
	input := ReviewedArchive{RequestKey: "archive-confirm-0001", Name: "Reviewed album", Sources: sources[:2]}
	bad := input
	bad.Sources = append([]UngroupedSource(nil), input.Sources...)
	bad.Sources[1].VersionID = sources[2].VersionID
	if _, err := s.ConfirmUngroupedArchive(ctx, bad); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("接受过期版本", err)
	}
	_, err = s.db.ExecContext(ctx, "UPDATE storage_location SET scan_state='running' WHERE id=?", scan.StorageID)
	check(t, err)
	if _, err := s.ConfirmUngroupedArchive(ctx, input); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("扫描中仍确认", err)
	}
	_, err = s.db.ExecContext(ctx, "UPDATE storage_location SET scan_state='complete' WHERE id=?", scan.StorageID)
	check(t, err)
	groups, err := s.Groups(ctx, 0, 50)
	check(t, err)
	if len(groups) != 0 {
		t.Fatal("失败留下档案", groups)
	}
	receipt, err := s.ConfirmUngroupedArchive(ctx, input)
	check(t, err)
	if receipt.Archive.ID <= 0 || receipt.Archive.SourceKind != "unknown" || receipt.Archive.CollectionState != "unknown" || len(receipt.Sources) != 2 {
		t.Fatal(receipt)
	}
	for i, v := range receipt.Sources {
		if v.MemberID <= 0 || v.UngroupedSource != input.Sources[i] {
			t.Fatal(receipt)
		}
	}
	replay, err := s.ConfirmUngroupedArchive(ctx, input)
	check(t, err)
	if !reflect.DeepEqual(receipt, replay) {
		t.Fatal("重试凭据变化", replay)
	}
	bad = input
	bad.Name = "Changed"
	if _, err := s.ConfirmUngroupedArchive(ctx, bad); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("同键异内容未拒绝", err)
	}
	bad = input
	bad.RequestKey = "archive-confirm-0002"
	if _, err := s.ConfirmUngroupedArchive(ctx, bad); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("重复归组未拒绝", err)
	}
	check(t, s.EndMember(ctx, receipt.Archive.ID, receipt.Sources[0].MemberID))
	check(t, s.Close())
	s, err = Open(ctx, data)
	check(t, err)
	replay, err = s.ConfirmUngroupedArchive(ctx, input)
	check(t, err)
	if !reflect.DeepEqual(receipt, replay) {
		t.Fatal("重启后凭据变化", replay)
	}
	members, err := s.Members(ctx, receipt.Archive.ID, 0, 50)
	check(t, err)
	if len(members) != 2 || members[0].EndedAt == nil || members[1].EndedAt != nil {
		t.Fatal("重试修改成员历史", members)
	}
	groups, err = s.Groups(ctx, 0, 50)
	check(t, err)
	if len(groups) != 1 {
		t.Fatal("重复建档", groups)
	}
	releases, err := s.Releases(ctx, 0, 50)
	check(t, err)
	if len(releases) != 0 {
		t.Fatal("自动创建发行版", releases)
	}
	backup, _, err := s.CreateBackup(ctx)
	check(t, err)
	restored, err := RestoreBackup(ctx, backup, t.TempDir())
	check(t, err)
	r, err := Open(ctx, restored)
	check(t, err)
	defer r.Close()
	replay, err = r.ConfirmUngroupedArchive(ctx, input)
	check(t, err)
	if !reflect.DeepEqual(receipt, replay) {
		t.Fatal("隔离恢复后凭据变化", replay)
	}
	for _, f := range files {
		got, err := os.ReadFile(filepath.Join(root, f.Path))
		check(t, err)
		if string(got) != f.Path {
			t.Fatal("原件被修改", f.Path)
		}
	}
}

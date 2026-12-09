package archive

import (
	"context"
	"errors"
	"fmt"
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

// 真实扫描登记后覆盖旧边界、当前预算及超限；拒绝不能遗留任何档案。
func TestReviewedArchiveMemberBudget(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	for i := 0; i <= maxReviewedArchiveMembers; i++ {
		name := fmt.Sprintf("%03d.log", i)
		check(t, os.WriteFile(filepath.Join(root, name), []byte(name), 0600))
	}
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	_, err = s.Scan(ctx, root, false)
	check(t, err)
	files, err := s.ListUngrouped(ctx, 0, "", 0, 500)
	check(t, err)
	if len(files) != maxReviewedArchiveMembers+1 {
		t.Fatal("登记样本数量不符", len(files))
	}
	sources := make([]UngroupedSource, 0, len(files))
	for _, f := range files {
		sources = append(sources, UngroupedSource{LocationID: f.ID, OriginalFileID: f.OriginalFileID, VersionID: f.VersionID})
	}
	for _, n := range []int{50, 51, maxReviewedArchiveMembers} {
		rows, err := s.UngroupedSuggestions(ctx, sources[:n])
		check(t, err)
		if len(rows) != n {
			t.Fatal("候选被截断", n, len(rows))
		}
	}
	if _, err := s.UngroupedSuggestions(ctx, sources); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("超限预览未拒绝", err)
	}
	input := ReviewedArchive{RequestKey: "archive-budget-0001", Name: "大档案", Sources: sources}
	if _, err := s.ConfirmUngroupedArchive(ctx, input); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("超限建档未拒绝", err)
	}
	input.Sources = append([]UngroupedSource(nil), sources[:maxReviewedArchiveMembers]...)
	input.Sources[len(input.Sources)-1].VersionID = sources[len(sources)-1].VersionID
	if _, err := s.ConfirmUngroupedArchive(ctx, input); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("陈旧末成员未拒绝", err)
	}
	groups, err := s.Groups(ctx, 0, 100)
	check(t, err)
	if len(groups) != 0 {
		t.Fatal("拒绝后遗留档案", groups)
	}
	input.Sources = sources[:maxReviewedArchiveMembers]
	receipt, err := s.ConfirmUngroupedArchive(ctx, input)
	check(t, err)
	if len(receipt.Sources) != maxReviewedArchiveMembers {
		t.Fatal("原子确认成员数量不符", len(receipt.Sources))
	}
	replay, err := s.ConfirmUngroupedArchive(ctx, input)
	check(t, err)
	if !reflect.DeepEqual(receipt, replay) {
		t.Fatal("大档案重放凭据变化")
	}
	input.RequestKey = "archive-budget-0002"
	if _, err := s.ConfirmUngroupedArchive(ctx, input); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("重复归组未拒绝", err)
	}
	members, err := s.Members(ctx, receipt.Archive.ID, 0, 500)
	check(t, err)
	if len(members) != maxReviewedArchiveMembers {
		t.Fatal("实际成员数量不符", len(members))
	}
	for _, f := range files {
		data, err := os.ReadFile(filepath.Join(root, f.Path))
		check(t, err)
		if string(data) != f.Path {
			t.Fatal("原件变化", f.Path)
		}
	}
	t.Log("V070_ARCHIVE_MEMBER_BUDGET_PASS preview50=true preview51=true confirmed200=true rejected201=true stale_atomic=true replay=true source_unchanged=true")
}

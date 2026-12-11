package archive

import (
	"errors"
	"reflect"
	"testing"
)

func TestReleaseDetailEditAtomic(t *testing.T) {
	ctx := t.Context()
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	r, err := s.CreateRelease(ctx, Release{Title: "原发行标题"})
	check(t, err)
	original, err := s.ReleaseDetailEdit(ctx, r.ID)
	check(t, err)
	next := original
	next.Release.Title = "新发行标题"
	next.Genres = []string{"Rock"}
	bad := " "
	next.Details.Barcode = &bad
	if err = s.SetReleaseDetailEdit(ctx, r.ID, ReleaseDetailEditRequest{Expected: &original, Value: &next}); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("应拒绝不合格条码", err)
	}
	got, err := s.ReleaseDetailEdit(ctx, r.ID)
	check(t, err)
	history, err := s.MetadataChanges(ctx, "release", r.ID, 0, 100)
	check(t, err)
	if !reflect.DeepEqual(got, original) || len(history) != 0 {
		t.Fatal("部分提交或产生历史", got, history)
	}
	// 与表单无关的字段在实际事务中保留。
	note, barcode := "其他入口登记的备注", "00123"
	check(t, s.SetMetadataFields(ctx, "release", r.ID, MetadataFields{Comment: &note}))
	next.Details.Barcode = &barcode
	check(t, s.SetReleaseDetailEdit(ctx, r.ID, ReleaseDetailEditRequest{Expected: &original, Value: &next}))
	got, err = s.ReleaseDetailEdit(ctx, r.ID)
	check(t, err)
	if !reflect.DeepEqual(got, next) {
		t.Fatal(got)
	}
	fields, err := s.MetadataFields(ctx, "release", r.ID)
	check(t, err)
	if fields.Comment == nil || *fields.Comment != note {
		t.Fatal("覆盖了未编辑的备注")
	}
	if err = s.SetReleaseDetailEdit(ctx, r.ID, ReleaseDetailEditRequest{Expected: &original, Value: &original}); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("陈旧草稿未拒绝", err)
	}
	got, err = s.ReleaseDetailEdit(ctx, r.ID)
	check(t, err)
	if !reflect.DeepEqual(got, next) {
		t.Fatal("拒绝后改变资料")
	}
	t.Log("P301_DETAIL_EDIT_ATOMIC_PASS rollback=true stale_rejected=true unrelated_preserved=true exact_identity=true")
}

package archive

import (
	"errors"
	"reflect"
	"testing"
)

func TestReleaseEditionDetailsHistory(t *testing.T) {
	ctx := t.Context()
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	r, err := s.CreateRelease(ctx, Release{Title: "版本资料"})
	check(t, err)
	other, err := s.CreateRelease(ctx, Release{Title: r.Title})
	check(t, err)
	region, barcode, medium := "Japan", "001234567890", "CD"
	v := ReleaseEditionDetails{Region: &region, Barcode: &barcode, Medium: &medium}
	empty, err := s.ReleaseEditionDetails(ctx, r.ID)
	check(t, err)
	if !reflect.DeepEqual(empty, ReleaseEditionDetails{}) {
		t.Fatal(empty)
	}
	check(t, s.SetReleaseEditionDetails(ctx, r.ID, v))
	check(t, s.SetReleaseEditionDetails(ctx, r.ID, v))
	history, err := s.MetadataChanges(ctx, "release", r.ID, 0, 100)
	check(t, err)
	if len(history) != 3 || history[1].Field != "barcode" || string(history[1].Previous) != "null" || string(history[1].Value) != "\"001234567890\"" || history[1].Source != nil {
		t.Fatal(history)
	}
	// 既有基础资料更新不可覆盖新字段。
	check(t, s.SetMetadataFields(ctx, "release", r.ID, MetadataFields{Genres: []string{"Rock"}}))
	got, err := s.ReleaseEditionDetails(ctx, r.ID)
	check(t, err)
	if !reflect.DeepEqual(v, got) {
		t.Fatal(got)
	}
	empty, err = s.ReleaseEditionDetails(ctx, other.ID)
	check(t, err)
	if !reflect.DeepEqual(empty, ReleaseEditionDetails{}) {
		t.Fatal("跨发行修改", empty)
	}
	if err = s.RestoreMetadata(ctx, "release", other.ID, MetadataRestoreRequest{HistoryID: history[1].ID, Side: "value"}); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal(err)
	}
	check(t, s.SetMetadataMode(ctx, "release", r.ID, MetadataModeRequest{Field: "barcode", Mode: "cleared"}))
	effective, err := s.EffectiveMetadata(ctx, "release", r.ID)
	check(t, err)
	f := effectiveByField(t, effective, "barcode")
	if f.State != "cleared" || string(f.Value) != "null" || string(f.Managed) != "\"001234567890\"" {
		t.Fatal(f)
	}
	check(t, s.RestoreMetadata(ctx, "release", r.ID, MetadataRestoreRequest{HistoryID: history[1].ID, Side: "baseline"}))
	got, err = s.ReleaseEditionDetails(ctx, r.ID)
	check(t, err)
	if got.Barcode != nil || !reflect.DeepEqual(got.Region, v.Region) || !reflect.DeepEqual(got.Medium, v.Medium) {
		t.Fatal(got)
	}
	check(t, s.RestoreMetadata(ctx, "release", r.ID, MetadataRestoreRequest{HistoryID: history[1].ID, Side: "value"}))
	got, err = s.ReleaseEditionDetails(ctx, r.ID)
	check(t, err)
	if !reflect.DeepEqual(v, got) {
		t.Fatal(got)
	}
	invalid := " "
	if err = s.SetReleaseEditionDetails(ctx, r.ID, ReleaseEditionDetails{Barcode: &invalid}); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal(err)
	}
	got, err = s.ReleaseEditionDetails(ctx, r.ID)
	check(t, err)
	if !reflect.DeepEqual(v, got) {
		t.Fatal("拒绝后改变字段", got)
	}
	backup, manifest, err := s.CreateBackup(ctx)
	check(t, err)
	if manifest.SchemaVersion != len(schemaMigrations()) {
		t.Fatal(manifest)
	}
	target, err := RestoreBackup(ctx, backup, t.TempDir())
	check(t, err)
	restored, err := Open(ctx, target)
	check(t, err)
	defer restored.Close()
	got, err = restored.ReleaseEditionDetails(ctx, r.ID)
	check(t, err)
	if !reflect.DeepEqual(v, got) {
		t.Fatal("同代备份恢复改变字段", got)
	}
	t.Logf("P301_EDITION_DETAILS_PASS schema=%d isolated=true history=true leading_zero=true cleared=true restore=true current_backup=true", manifest.SchemaVersion)
}

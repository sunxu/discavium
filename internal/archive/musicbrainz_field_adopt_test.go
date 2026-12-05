package archive

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/sunxu/discavium/internal/musicbrainz"
)

func TestReviewedMusicBrainzFields(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	source := musicbrainz.Release{
		ID: "11111111-1111-4111-8111-111111111111", Title: "Album", Date: mbTestPtr("2020"),
		LabelInfo: []musicbrainz.LabelInfo{{CatalogNumber: mbTestPtr("A01")}},
		Media: []musicbrainz.Medium{{Position: mbTestPtr(1), TrackCount: mbTestPtr(1), Tracks: []musicbrainz.Track{
			{ID: "22222222-2222-4222-8222-222222222222", Position: mbTestPtr(1), Recording: &musicbrainz.Recording{ID: "33333333-3333-4333-8333-333333333333", Title: "Recording"}},
		}}},
	}
	snapshot := musicbrainz.SourceResult[musicbrainz.Release]{Value: source, FetchedAt: "2026-01-01T00:00:00Z"}
	initial, err := BuildMusicBrainzImportPreview(snapshot)
	check(t, err)
	imported, err := s.ConfirmMusicBrainzImport(ctx, ReviewedMusicBrainzImport{RequestKey: "mb-adopt-initial-fixture", ReleaseMBID: source.ID, EvidenceKey: initial.EvidenceKey}, &snapshot)
	check(t, err)
	id := imported.Release.ID
	next := snapshot
	next.FetchedAt = "2026-01-02T00:00:00Z"
	next.Value.Title = "Changed title"
	next.Value.Date = mbTestPtr("2020-04")
	next.Value.LabelInfo = []musicbrainz.LabelInfo{{CatalogNumber: mbTestPtr("A01"), Label: &musicbrainz.Label{ID: "44444444-4444-4444-8444-444444444444", Name: "New label"}}}
	check(t, s.SetMetadataMode(ctx, "release", id, MetadataModeRequest{Field: "catalog_number", Mode: "cleared"}))
	preview, err := s.PreviewMusicBrainzFields(ctx, id, next)
	check(t, err)
	input := ReviewedMusicBrainzFields{RequestKey: "mb-field-adopt-fixture", ReleaseMBID: source.ID, Token: preview.Token, Fields: []string{"release_date", "catalog_number"}}
	if _, err := s.ConfirmMusicBrainzFields(ctx, id, input, nil); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("未审核可信缓存也接受新写入", err)
	}
	changed := next
	changed.Value.Title = "Another source revision"
	if _, err := s.ConfirmMusicBrainzFields(ctx, id, input, &changed); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("来源已变化仍写入", err)
	}
	local, err := s.Release(ctx, id)
	check(t, err)
	local.Title = "Manual title"
	check(t, s.UpdateRelease(ctx, local))
	if _, err := s.ConfirmMusicBrainzFields(ctx, id, input, &next); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("本地已变化仍写入", err)
	}
	preview, err = s.PreviewMusicBrainzFields(ctx, id, next)
	check(t, err)
	input.Token = preview.Token
	invalid := input
	invalid.Fields = []string{"release_date", "edition"}
	if _, err := s.ConfirmMusicBrainzFields(ctx, id, invalid, &next); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("不支持字段被采用", err)
	}
	receipt, err := s.ConfirmMusicBrainzFields(ctx, id, input, &next)
	check(t, err)
	if len(receipt.Adopted) != 2 || receipt.Adopted[0].Field != "catalog_number" || receipt.Adopted[1].Field != "release_date" {
		t.Fatal(receipt)
	}
	current, err := s.Release(ctx, id)
	check(t, err)
	if current.Title != "Manual title" || current.Label != nil || *current.Date != "2020-04" || *current.CatalogNumber != "A01" {
		t.Fatal("未选字段被更改", current)
	}
	fields, err := s.EffectiveMetadata(ctx, "release", id)
	check(t, err)
	count := 0
	for _, field := range fields.Fields {
		if field.MusicBrainzRequestKey != nil {
			count++
			if *field.MusicBrainzRequestKey != input.RequestKey || field.Origin != "musicbrainz" || field.Mode != "default" {
				t.Fatal(field)
			}
		}
	}
	if count != 2 {
		t.Fatal("生效来源引用不完整", fields)
	}
	current.Date = mbTestPtr("2021")
	check(t, s.UpdateRelease(ctx, current))
	replay, err := s.ConfirmMusicBrainzFields(ctx, id, input, nil)
	check(t, err)
	if !reflect.DeepEqual(receipt, replay) {
		t.Fatal("离线重放变化", replay)
	}
	current, err = s.Release(ctx, id)
	check(t, err)
	if *current.Date != "2021" {
		t.Fatal("重放覆盖人工值", current)
	}
	bad := input
	bad.Fields = []string{"title"}
	if _, err := s.ConfirmMusicBrainzFields(ctx, id, bad, nil); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("同请求键接受不同选择", err)
	}
	check(t, s.RestoreMetadata(ctx, "release", id, MetadataRestoreRequest{HistoryID: receipt.Adopted[1].ValueHistoryID, Side: "value"}))
	current, err = s.Release(ctx, id)
	check(t, err)
	if *current.Date != "2020-04" {
		t.Fatal("历史恢复失败", current)
	}
	history, err := s.MetadataCurrentChanges(ctx, "release", id)
	check(t, err)
	found := false
	for _, row := range history {
		if row.Field == "release_date" {
			found = row.MusicBrainzRequestKey != nil && *row.MusicBrainzRequestKey == input.RequestKey && row.RestoredFromID != nil
		}
	}
	if !found {
		t.Fatal("恢复丢失外部来源", history)
	}
	backup, _, err := s.CreateBackup(ctx)
	check(t, err)
	restored, err := RestoreBackup(ctx, backup, t.TempDir())
	check(t, err)
	rs, err := Open(ctx, restored)
	check(t, err)
	defer rs.Close()
	saved, err := rs.MusicBrainzFieldAdoptionReceipt(ctx, id, input.RequestKey)
	check(t, err)
	if !reflect.DeepEqual(receipt, saved) {
		t.Fatal("恢复丢失采用凭据", saved)
	}
	t.Log("N03_FIELD_ADOPTION_PASS explicit_fields=true source_stale_rejected=true local_stale_rejected=true unselected_protected=true cleared_explicit=true offline_replay=true manual_protected=true provenance_restored=true backup=true")
}

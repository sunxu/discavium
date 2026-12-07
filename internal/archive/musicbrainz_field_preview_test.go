package archive

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/sunxu/discavium/internal/musicbrainz"
)

func TestMusicBrainzFieldPreview(t *testing.T) {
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
	imported, err := s.ConfirmMusicBrainzImport(ctx, ReviewedMusicBrainzImport{RequestKey: "musicbrainz-field-fixture", ReleaseMBID: source.ID, EvidenceKey: initial.EvidenceKey}, &snapshot)
	check(t, err)
	id := imported.Release.ID
	manual, err := s.CreateRelease(ctx, Release{Title: "Album"})
	check(t, err)
	// 只读比较不因同名绑定另一个本地发行版。
	if _, err := s.PreviewMusicBrainzFields(ctx, manual.ID, snapshot); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("同名对象被自动映射", err)
	}
	next := snapshot
	next.FetchedAt = "2026-01-02T00:00:00Z"
	next.Value.Title = "Album revised"
	next.Value.Date = mbTestPtr("2020-04")
	next.Value.LabelInfo = []musicbrainz.LabelInfo{
		{CatalogNumber: mbTestPtr("A02"), Label: &musicbrainz.Label{ID: "44444444-4444-4444-8444-444444444444", Name: "Label One"}},
		{CatalogNumber: mbTestPtr("B02"), Label: &musicbrainz.Label{ID: "55555555-5555-4555-8555-555555555555", Name: "Label Two"}},
	}
	p, err := s.PreviewMusicBrainzFields(ctx, id, next)
	check(t, err)
	if len(p.Fields) != 5 || len(p.Token) != 64 || p.Fields[0].State != "different" || !p.Fields[0].Selectable ||
		p.Fields[1].State != "source_more_precise" || !p.Fields[1].Selectable || p.Fields[2].State != "ambiguous" ||
		p.Fields[3].State != "ambiguous" || p.Fields[2].Selectable || p.Fields[3].Selectable ||
		p.Fields[4].TrackID != imported.Discs[0].Tracks[0].ID || p.Fields[4].State != "source_unknown" || p.Fields[4].Selectable || p.Fields[4].SourceValue != nil {
		t.Fatal(p)
	}
	again, err := s.PreviewMusicBrainzFields(ctx, id, next)
	check(t, err)
	if !reflect.DeepEqual(again, p) {
		t.Fatal("只读比较不稳定")
	}
	current, err := s.Release(ctx, id)
	check(t, err)
	if !reflect.DeepEqual(current, imported.Release) {
		t.Fatal("预览修改本地值", current)
	}
	// 即使人工值往返到同一内容，历史令牌也必须失效。
	current.Title = "Manual change"
	check(t, s.UpdateRelease(ctx, current))
	current.Title = imported.Release.Title
	check(t, s.UpdateRelease(ctx, current))
	edited, err := s.PreviewMusicBrainzFields(ctx, id, next)
	check(t, err)
	if edited.Token == p.Token || edited.Fields[0].ValueHistoryID == nil {
		t.Fatal("人工往返修改未绑定", edited)
	}
	check(t, s.SetMetadataMode(ctx, "release", id, MetadataModeRequest{Field: "catalog_number", Mode: "cleared"}))
	cleared, err := s.PreviewMusicBrainzFields(ctx, id, snapshot)
	check(t, err)
	if cleared.Fields[3].Mode != "cleared" || cleared.Fields[3].State != "equal" || !cleared.Fields[3].Selectable || cleared.Fields[3].ModeHistoryID == nil {
		t.Fatal("明确清除状态丢失", cleared)
	}
	// 低精度不退化本地值，缺失不清除，未支持格式不猜测。
	for _, tc := range []struct {
		field  string
		local  *string
		source *string
		state  string
	}{
		{"release_date", mbTestPtr("2020-04-03"), mbTestPtr("2020"), "source_less_precise"},
		{"release_date", mbTestPtr("2020"), mbTestPtr("2021"), "different"},
		{"release_date", mbTestPtr("2020"), mbTestPtr("2020-99"), "unsupported"},
		{"label", mbTestPtr("Label"), nil, "source_unknown"},
		{"title", mbTestPtr("Album"), mbTestPtr(" Album "), "equivalent_expression"},
		{"label", nil, mbTestPtr("Label"), "local_unknown"},
	} {
		if row := musicBrainzDifference(tc.field, tc.local, tc.source, ""); row.State != tc.state {
			t.Fatal(tc, row)
		}
	}
	wrong := next
	wrong.Value.ID = "66666666-6666-4666-8666-666666666666"
	if _, err := s.PreviewMusicBrainzFields(ctx, id, wrong); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("外部发行版范围不一致仍通过", err)
	}
	t.Log("N03_FIELD_PREVIEW_PASS exact_identity=true precision=true ambiguity=true unknown=true manual_revision=true cleared=true read_only=true")
}

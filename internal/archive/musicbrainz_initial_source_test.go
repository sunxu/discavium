package archive

import (
	"context"
	"testing"

	"github.com/sunxu/discavium/internal/musicbrainz"
)

func TestMusicBrainzInitialScalarProvenance(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	source := musicbrainz.SourceResult[musicbrainz.Release]{
		FetchedAt: "2026-01-01T00:00:00Z",
		Value: musicbrainz.Release{ID: "11111111-1111-4111-8111-111111111111", Title: "Imported", Date: mbTestPtr("2020"),
			LabelInfo: []musicbrainz.LabelInfo{{CatalogNumber: mbTestPtr("A01")}},
			Media: []musicbrainz.Medium{{Position: mbTestPtr(1), TrackCount: mbTestPtr(1), Tracks: []musicbrainz.Track{
				{ID: "22222222-2222-4222-8222-222222222222", Position: mbTestPtr(1), Number: mbTestPtr("A1"), Title: mbTestPtr("Track"), Recording: &musicbrainz.Recording{ID: "33333333-3333-4333-8333-333333333333", Title: "Recording"}},
			}}},
		},
	}
	p, err := BuildMusicBrainzImportPreview(source)
	check(t, err)
	receipt, err := s.ConfirmMusicBrainzImport(ctx, ReviewedMusicBrainzImport{RequestKey: "initial-provenance-test", ReleaseMBID: source.Value.ID, EvidenceKey: p.EvidenceKey}, &source)
	check(t, err)
	id := receipt.Release.ID
	track := receipt.Discs[0].Tracks[0]
	assertOrigin := func(store *Store, kind string, target int64, name, origin string) {
		t.Helper()
		out, err := store.EffectiveMetadata(ctx, kind, target)
		check(t, err)
		for _, row := range out.Fields {
			if row.Field != name {
				continue
			}
			if row.Origin != origin {
				t.Fatal(name, row.Origin, origin)
			}
			if origin == "musicbrainz_import" {
				if row.MusicBrainzInitial == nil || row.MusicBrainzInitial.ReleaseID != id || row.MusicBrainzInitial.RequestKey != receipt.RequestKey {
					t.Fatal(row)
				}
			} else if row.MusicBrainzInitial != nil {
				t.Fatal("不适用的初始来源", row)
			}
			return
		}
		t.Fatal("缺字段", name)
	}
	for _, field := range []string{"album_title", "release_date", "catalog_number", "disc_number", "track_title", "track_number", "track_raw_number"} {
		assertOrigin(s, "track", track.ID, field, "musicbrainz_import")
	}
	assertOrigin(s, "release", id, "label", "unknown")
	history, err := s.MetadataChanges(ctx, "release", id, 0, 50)
	check(t, err)
	if len(history) != 0 {
		t.Fatal("补造了初始历史", history)
	}
	current, err := s.Release(ctx, id)
	check(t, err)
	current.Title = "Manual"
	check(t, s.UpdateRelease(ctx, current))
	current.Title = "Imported"
	check(t, s.UpdateRelease(ctx, current))
	assertOrigin(s, "release", id, "album_title", "manual")
	history, err = s.MetadataChanges(ctx, "release", id, 0, 50)
	check(t, err)
	if len(history) != 2 || history[1].MusicBrainzInitial != nil {
		t.Fatal(history)
	}
	// 人工改回同值与明确恢复初始来源不同；相同恢复重复执行仍幂等。
	restore := MetadataRestoreRequest{HistoryID: history[0].ID, Side: "baseline"}
	check(t, s.RestoreMetadata(ctx, "release", id, restore))
	check(t, s.RestoreMetadata(ctx, "release", id, restore))
	assertOrigin(s, "release", id, "album_title", "musicbrainz_import")
	history, err = s.MetadataChanges(ctx, "release", id, 0, 50)
	check(t, err)
	if len(history) != 3 || history[2].MusicBrainzInitial == nil || history[1].MusicBrainzInitial != nil {
		t.Fatal(history)
	}
	current.Title = "Later"
	check(t, s.UpdateRelease(ctx, current))
	check(t, s.RestoreMetadata(ctx, "release", id, MetadataRestoreRequest{HistoryID: history[2].ID, Side: "value"}))
	assertOrigin(s, "release", id, "album_title", "musicbrainz_import")
	sources, err := s.MetadataCurrentChanges(ctx, "release", id)
	check(t, err)
	if len(sources) != 1 || sources[0].MusicBrainzInitial == nil {
		t.Fatal(sources)
	}
	check(t, s.SetMetadataMode(ctx, "release", id, MetadataModeRequest{Field: "title", Mode: "cleared"}))
	assertOrigin(s, "release", id, "album_title", "suppressed")
	check(t, s.SetMetadataMode(ctx, "release", id, MetadataModeRequest{Field: "title", Mode: "default"}))
	assertOrigin(s, "track", track.ID, "album_title", "musicbrainz_import")
	// 后来人工添加的曲目不能仅因值相同被归为导入。
	added, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: track.DiscID, Number: mbTestPtr(int64(2)), Title: track.Title})
	check(t, err)
	assertOrigin(s, "track", added.ID, "track_title", "registered")
	backup, _, err := s.CreateBackup(ctx)
	check(t, err)
	restored, err := RestoreBackup(ctx, backup, t.TempDir())
	check(t, err)
	rs, err := Open(ctx, restored)
	check(t, err)
	defer rs.Close()
	assertOrigin(rs, "track", track.ID, "album_title", "musicbrainz_import")
	assertOrigin(rs, "track", track.ID, "track_title", "musicbrainz_import")
	t.Log("N03_INITIAL_PROVENANCE_PASS scalar_fields=true inherited=true no_fabricated_history=true manual_same_value_protected=true restore_chain=true cleared=true new_track_protected=true backup=true")
}

package archive

import (
	"errors"
	"reflect"
	"strconv"
	"testing"

	"github.com/sunxu/discavium/internal/musicbrainz"
)

func TestReviewedMusicBrainzMappedTrackFields(t *testing.T) {
	ctx := t.Context()
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	artist := musicbrainz.Credit{Artist: musicbrainz.Artist{ID: "44444444-4444-4444-8444-444444444444", Name: "Artist"}, Name: mbTestPtr("External artist"), JoinPhrase: mbTestPtr("")}
	importSource := musicbrainz.SourceResult[musicbrainz.Release]{
		FetchedAt: "2026-01-01T00:00:00Z",
		Value: musicbrainz.Release{ID: "11111111-1111-4111-8111-111111111111", Title: "Artist identity edition",
			ArtistCredit: []musicbrainz.Credit{artist},
			Media: []musicbrainz.Medium{{Position: mbTestPtr(1), TrackCount: mbTestPtr(1), Tracks: []musicbrainz.Track{
				{ID: "22222222-2222-4222-8222-222222222222", Position: mbTestPtr(1), Recording: &musicbrainz.Recording{ID: "33333333-3333-4333-8333-333333333333", Title: "Recording"}},
			}}},
		},
	}
	initial, err := BuildMusicBrainzImportPreview(importSource)
	check(t, err)
	imported, err := s.ConfirmMusicBrainzImport(ctx, ReviewedMusicBrainzImport{RequestKey: "mapped-fields-artist-import", ReleaseMBID: importSource.Value.ID, EvidenceKey: initial.EvidenceKey}, &importSource)
	check(t, err)
	artists, err := s.ReleaseCredits(ctx, imported.Release.ID)
	check(t, err)
	if len(artists) != 1 {
		t.Fatal("缺少精确Artist身份", artists)
	}
	artistID := artists[0].ArtistID
	source := importSource
	source.Value.ID = "55555555-5555-4555-8555-555555555555"
	source.Value.Title = "External edition"
	source.Value.Media = append([]musicbrainz.Medium(nil), importSource.Value.Media...)
	source.Value.Media[0].Tracks = []musicbrainz.Track{
		{ID: "66666666-6666-4666-8666-666666666666", Position: mbTestPtr(1), Title: mbTestPtr("External title"), ArtistCredit: []musicbrainz.Credit{artist}, Recording: importSource.Value.Media[0].Tracks[0].Recording},
		{ID: "77777777-7777-4777-8777-777777777777", Position: mbTestPtr(2), Title: mbTestPtr("Unmapped external title"), ArtistCredit: []musicbrainz.Credit{artist}, Recording: importSource.Value.Media[0].Tracks[0].Recording},
	}
	source.Value.Media[0].TrackCount = mbTestPtr(2)
	local, err := s.CreateRelease(ctx, Release{Title: "Local edition"})
	check(t, err)
	disc, err := s.CreateDisc(ctx, Disc{ReleaseID: local.ID, Number: mbTestPtr(int64(1))})
	check(t, err)
	first, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: disc.ID, Number: mbTestPtr(int64(1)), Title: mbTestPtr("Local title")})
	check(t, err)
	second, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: disc.ID, Number: mbTestPtr(int64(2)), Title: mbTestPtr("Unmapped local title")})
	check(t, err)
	manualCredits := []ArtistCredit{{ArtistID: artistID, CreditedName: "Local artist"}}
	check(t, s.SetTrackCredits(ctx, first.ID, manualCredits))
	p, err := s.PreviewMusicBrainzBinding(ctx, local.ID, source)
	check(t, err)
	binding, err := s.ConfirmMusicBrainzBinding(ctx, local.ID, ReviewedMusicBrainzBinding{RequestKey: "mapped-fields-parent-bind", ReleaseMBID: source.Value.ID, Token: p.Token}, &source)
	check(t, err)
	preview, err := s.PreviewMusicBrainzFields(ctx, local.ID, source)
	check(t, err)
	for _, row := range preview.Fields {
		if row.TrackID != 0 {
			t.Fatal("未明确对应即产生曲目采用候选", row)
		}
	}
	p, err = s.PreviewMusicBrainzBoundTracks(ctx, local.ID, binding.ID, source)
	check(t, err)
	_, err = s.ConfirmMusicBrainzTrackMapping(ctx, local.ID, ReviewedMusicBrainzTrackMapping{RequestKey: "mapped-fields-confirm-pair", ReleaseMBID: source.Value.ID, BindingID: binding.ID, Token: p.Token, Pairs: []MusicBrainzTrackPair{{TrackID: first.ID, MBID: source.Value.Media[0].Tracks[0].ID}}}, &source)
	check(t, err)
	titleKey, creditKey := "track_title:"+strconv.FormatInt(first.ID, 10), "track_credits:"+strconv.FormatInt(first.ID, 10)
	preview, err = s.PreviewMusicBrainzFields(ctx, local.ID, source)
	check(t, err)
	var identityID int64
	n := 0
	for _, row := range preview.Fields {
		if row.TrackID == 0 {
			continue
		}
		if row.TrackID != first.ID || !row.Selectable || row.MappingIdentityID <= 0 || row.ExternalTrack != source.Value.Media[0].Tracks[0].ID {
			t.Fatal("曲目采用不受固定对应保护", row)
		}
		if identityID != 0 && identityID != row.MappingIdentityID {
			t.Fatal("标题与署名引用不同对应身份", row)
		}
		identityID = row.MappingIdentityID
		n++
	}
	if n != 2 {
		t.Fatal("缺少对应曲目资料", preview.Fields)
	}
	input := ReviewedMusicBrainzFields{RequestKey: "mapped-fields-adopt-both", ReleaseMBID: source.Value.ID, Token: preview.Token, Fields: []string{titleKey, creditKey}}
	bad := input
	bad.Fields = []string{titleKey, "track_title:" + strconv.FormatInt(second.ID, 10)}
	if _, err = s.ConfirmMusicBrainzFields(ctx, local.ID, bad, &source); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("未映射曲目可批量采用", err)
	}
	receipt, err := s.ConfirmMusicBrainzFields(ctx, local.ID, input, &source)
	check(t, err)
	var titleHistory int64
	var creditHistory []int64
	for _, item := range receipt.Adopted {
		switch item.Field {
		case titleKey:
			titleHistory = item.ValueHistoryID
		case creditKey:
			creditHistory = item.CreditHistoryIDs
		}
	}
	if titleHistory <= 0 || len(creditHistory) != 1 {
		t.Fatal("采用缺少固定历史", receipt)
	}
	got, err := s.ReleaseTrack(ctx, first.ID)
	check(t, err)
	gotCredits, err := s.TrackCredits(ctx, first.ID)
	check(t, err)
	if got.Title == nil || *got.Title != "External title" || len(gotCredits) != 1 || gotCredits[0].CreditedName != "External artist" {
		t.Fatal("明确采用值不符", got, gotCredits)
	}
	check(t, s.EndMusicBrainzBinding(ctx, local.ID, binding.ID))
	afterEnd, err := s.ReleaseTrack(ctx, first.ID)
	check(t, err)
	afterCredits, err := s.TrackCredits(ctx, first.ID)
	check(t, err)
	if !reflect.DeepEqual(afterEnd, got) || !reflect.DeepEqual(afterCredits, gotCredits) {
		t.Fatal("解除身份改变已采用值")
	}
	bad = input
	bad.RequestKey = "mapped-fields-ended-new-adoption"
	if _, err = s.ConfirmMusicBrainzFields(ctx, local.ID, bad, &source); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("已解除对应可重新采用", err)
	}
	first.Title = mbTestPtr("Manual after unbind")
	check(t, s.UpdateReleaseTrack(ctx, first))
	check(t, s.SetTrackCredits(ctx, first.ID, manualCredits))
	replay, err := s.ConfirmMusicBrainzFields(ctx, local.ID, input, nil)
	check(t, err)
	got, err = s.ReleaseTrack(ctx, first.ID)
	check(t, err)
	gotCredits, err = s.TrackCredits(ctx, first.ID)
	check(t, err)
	if !reflect.DeepEqual(replay, receipt) || !reflect.DeepEqual(got, first) || !reflect.DeepEqual(gotCredits, manualCredits) {
		t.Fatal("历史重放改写人工值")
	}
	check(t, s.RestoreMetadata(ctx, "track", first.ID, MetadataRestoreRequest{HistoryID: titleHistory, Side: "value"}))
	check(t, s.RestoreCredits(ctx, "track", first.ID, CreditRestoreRequest{HistoryIDs: creditHistory}))
	got, err = s.ReleaseTrack(ctx, first.ID)
	check(t, err)
	gotCredits, err = s.TrackCredits(ctx, first.ID)
	check(t, err)
	if got.Title == nil || *got.Title != "External title" || len(gotCredits) != 1 || gotCredits[0].CreditedName != "External artist" {
		t.Fatal("解除后不能恢复明确采用历史", got, gotCredits)
	}
	history, err := s.CreditHistory(ctx, "track", first.ID, 0, 100)
	check(t, err)
	found := false
	for _, row := range history {
		if row.EndedAt == nil && row.ExternalRequestKey != nil && *row.ExternalRequestKey == input.RequestKey && row.RestoredFromID != nil {
			found = true
		}
	}
	if !found {
		t.Fatal("历史恢复丢失外部凭据", history)
	}
	unchanged, err := s.ReleaseTrack(ctx, second.ID)
	check(t, err)
	if !reflect.DeepEqual(unchanged, second) {
		t.Fatal("未选曲目被改写", unchanged)
	}
	backup, _, err := s.CreateBackup(ctx)
	check(t, err)
	dir, err := RestoreBackup(ctx, backup, t.TempDir())
	check(t, err)
	restored, err := Open(ctx, dir)
	check(t, err)
	defer restored.Close()
	saved, err := restored.MusicBrainzFieldAdoptionReceipt(ctx, local.ID, input.RequestKey)
	check(t, err)
	if !reflect.DeepEqual(saved, receipt) {
		t.Fatal("独立恢复丢失固定对应采用凭据", saved)
	}
	t.Log("V050_MB_MAPPED_TRACK_FIELDS_PASS explicit=true fixed_identity=true unmapped_rejected=true end_preserved=true offline_replay=true restore_after_end=true backup=true")
}

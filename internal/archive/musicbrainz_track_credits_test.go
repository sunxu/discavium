package archive

import (
	"errors"
	"reflect"
	"strconv"
	"testing"

	"github.com/sunxu/discavium/internal/musicbrainz"
)

func TestReviewedMusicBrainzTrackCredits(t *testing.T) {
	ctx := t.Context()
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	artist := musicbrainz.Credit{Artist: musicbrainz.Artist{ID: "44444444-4444-4444-8444-444444444444", Name: "Artist"}, Name: mbTestPtr("Original artist"), JoinPhrase: mbTestPtr("")}
	source := musicbrainz.Release{
		ID: "11111111-1111-4111-8111-111111111111", Title: "Album",
		ArtistCredit: []musicbrainz.Credit{artist},
		Media: []musicbrainz.Medium{{Position: mbTestPtr(1), TrackCount: mbTestPtr(1), Tracks: []musicbrainz.Track{
			{ID: "22222222-2222-4222-8222-222222222222", Position: mbTestPtr(1), ArtistCredit: []musicbrainz.Credit{artist}, Recording: &musicbrainz.Recording{ID: "33333333-3333-4333-8333-333333333333", Title: "Recording"}},
		}}},
	}
	snapshot := musicbrainz.SourceResult[musicbrainz.Release]{Value: source, FetchedAt: "2026-01-01T00:00:00Z"}
	initial, err := BuildMusicBrainzImportPreview(snapshot)
	check(t, err)
	imported, err := s.ConfirmMusicBrainzImport(ctx, ReviewedMusicBrainzImport{RequestKey: "mb-track-credit-import", ReleaseMBID: source.ID, EvidenceKey: initial.EvidenceKey}, &snapshot)
	check(t, err)
	id, trackID := imported.Release.ID, imported.Discs[0].Tracks[0].ID
	field := "track_credits:" + strconv.FormatInt(trackID, 10)
	original, err := s.TrackCredits(ctx, trackID)
	check(t, err)
	releaseCredits, err := s.ReleaseCredits(ctx, id)
	check(t, err)
	if len(original) != 1 || len(releaseCredits) != 1 {
		t.Fatal(original, releaseCredits)
	}
	findRow := func(p MusicBrainzFieldPreview) MusicBrainzFieldDifference {
		t.Helper()
		for _, v := range p.Fields {
			if v.Field == field {
				return v
			}
		}
		t.Fatal("缺失曲目署名审核", p)
		return MusicBrainzFieldDifference{}
	}
	check(t, s.SetMetadataMode(ctx, "track", trackID, MetadataModeRequest{Field: "credits", Mode: "inherit"}))
	p, err := s.PreviewMusicBrainzFields(ctx, id, snapshot)
	check(t, err)
	row := findRow(p)
	if row.State != "equal" || !row.Selectable || row.Mode != "inherit" {
		t.Fatal("明确继承不可单独解除", row)
	}
	manual := append([]ArtistCredit(nil), original...)
	manual[0].CreditedName = "Manual track artist"
	check(t, s.SetTrackCredits(ctx, trackID, manual))
	input := ReviewedMusicBrainzFields{RequestKey: "mb-track-credit-review", ReleaseMBID: source.ID, Token: p.Token, Fields: []string{field}}
	if _, err = s.ConfirmMusicBrainzFields(ctx, id, input, &snapshot); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("陈旧曲目署名审核仍写入", err)
	}
	// 实际采用前再次明确继承，验证确认确实解除该状态，而不只是允许预览。
	check(t, s.SetMetadataMode(ctx, "track", trackID, MetadataModeRequest{Field: "credits", Mode: "inherit"}))
	p, err = s.PreviewMusicBrainzFields(ctx, id, snapshot)
	check(t, err)
	if findRow(p).Mode != "inherit" || !findRow(p).Selectable {
		t.Fatal("采用前未固定继承状态")
	}
	input.Token = p.Token
	receipt, err := s.ConfirmMusicBrainzFields(ctx, id, input, &snapshot)
	check(t, err)
	ids := receipt.Adopted[0].CreditHistoryIDs
	current, err := s.TrackCredits(ctx, trackID)
	check(t, err)
	if len(ids) != 1 || !reflect.DeepEqual(current, original) {
		t.Fatal(receipt, current)
	}
	p, err = s.PreviewMusicBrainzFields(ctx, id, snapshot)
	check(t, err)
	if row := findRow(p); row.Mode != "default" || row.State != "equal" || row.Selectable {
		t.Fatal("采用没有解除继承", row)
	}
	gotRelease, err := s.ReleaseCredits(ctx, id)
	check(t, err)
	if !reflect.DeepEqual(gotRelease, releaseCredits) {
		t.Fatal("曲目采用改变发行署名", gotRelease)
	}
	check(t, s.SetTrackCredits(ctx, trackID, manual))
	replay, err := s.ConfirmMusicBrainzFields(ctx, id, input, nil)
	check(t, err)
	current, err = s.TrackCredits(ctx, trackID)
	check(t, err)
	if !reflect.DeepEqual(replay, receipt) || !reflect.DeepEqual(current, manual) {
		t.Fatal("重放改变人工署名", current)
	}
	check(t, s.RestoreCredits(ctx, "track", trackID, CreditRestoreRequest{HistoryIDs: ids}))
	history, err := s.CreditHistory(ctx, "track", trackID, 0, 100)
	check(t, err)
	found := false
	for _, v := range history {
		if v.EndedAt == nil && v.ExternalRequestKey != nil && *v.ExternalRequestKey == input.RequestKey && v.RestoredFromID != nil {
			found = true
		}
	}
	if !found {
		t.Fatal("恢复丢失曲目署名来源", history)
	}
	other, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: imported.Discs[0].Disc.ID, Number: mbTestPtr(int64(2))})
	check(t, err)
	if _, err = s.db.ExecContext(ctx, "INSERT INTO track_artist_credit(track_id,artist_id,position,credited_name,join_phrase,confirmed_at,external_request_key) VALUES(?,?,1,'Artist','','now',?)", other.ID, original[0].ArtistID, input.RequestKey); err == nil {
		t.Fatal("未映射曲目可引用外部采用凭据")
	}
	changed := snapshot
	changed.Value.Media = append([]musicbrainz.Medium(nil), snapshot.Value.Media...)
	changed.Value.Media[0].Tracks = append([]musicbrainz.Track(nil), snapshot.Value.Media[0].Tracks...)
	changed.Value.Media[0].Tracks[0].Position = mbTestPtr(2)
	p, err = s.PreviewMusicBrainzFields(ctx, id, changed)
	check(t, err)
	row = findRow(p)
	if row.Selectable || row.State != "position_conflict" {
		t.Fatal("冲突曲目署名可采用", row)
	}
	backup, _, err := s.CreateBackup(ctx)
	check(t, err)
	dir, err := RestoreBackup(ctx, backup, t.TempDir())
	check(t, err)
	restored, err := Open(ctx, dir)
	check(t, err)
	defer restored.Close()
	saved, err := restored.MusicBrainzFieldAdoptionReceipt(ctx, id, input.RequestKey)
	check(t, err)
	restoredHistory, err := restored.CreditHistory(ctx, "track", trackID, 0, 100)
	check(t, err)
	if !reflect.DeepEqual(saved, receipt) || !reflect.DeepEqual(restoredHistory, history) {
		t.Fatal("独立恢复丢失曲目署名历史", saved, restoredHistory)
	}
	roleCredits := append([]ArtistCredit(nil), original...)
	roleCredits[0].Role = mbTestPtr("performer")
	check(t, s.SetTrackCredits(ctx, trackID, roleCredits))
	p, err = s.PreviewMusicBrainzFields(ctx, id, snapshot)
	check(t, err)
	if row := findRow(p); row.Selectable || row.State != "local_role_present" {
		t.Fatal("不可表达的本地角色可被覆盖", row)
	}
	check(t, s.SetTrackCredits(ctx, trackID, original))
	unknown := snapshot
	unknown.Value.Media = append([]musicbrainz.Medium(nil), snapshot.Value.Media...)
	unknown.Value.Media[0].Tracks = append([]musicbrainz.Track(nil), snapshot.Value.Media[0].Tracks...)
	unknown.Value.Media[0].Tracks[0].ArtistCredit = append([]musicbrainz.Credit(nil), snapshot.Value.Media[0].Tracks[0].ArtistCredit...)
	unknown.Value.Media[0].Tracks[0].ArtistCredit[0].Artist.ID = "66666666-6666-4666-8666-666666666666"
	p, err = s.PreviewMusicBrainzFields(ctx, id, unknown)
	check(t, err)
	if row := findRow(p); row.Selectable || row.State != "artist_unmapped" {
		t.Fatal("未映射 Artist 可采用", row)
	}
	t.Log("V050_MB_TRACK_CREDITS_PASS exact_identity=true explicit=true stale=true inherit=true replay=true restore=true backup=true position_conflict=true unmapped_rejected=true release_preserved=true local_role_protected=true unknown_artist_rejected=true")
}

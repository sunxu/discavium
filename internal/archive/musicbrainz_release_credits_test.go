package archive

import (
	"errors"
	"reflect"
	"testing"

	"github.com/sunxu/discavium/internal/musicbrainz"
)

func TestReviewedMusicBrainzReleaseCredits(t *testing.T) {
	ctx := t.Context()
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	source := musicbrainz.Release{
		ID: "11111111-1111-4111-8111-111111111111", Title: "Album",
		ArtistCredit: []musicbrainz.Credit{
			{Artist: musicbrainz.Artist{ID: "44444444-4444-4444-8444-444444444444", Name: "Same name"}, Name: mbTestPtr("First"), JoinPhrase: mbTestPtr(" & ")},
			{Artist: musicbrainz.Artist{ID: "55555555-5555-4555-8555-555555555555", Name: "Same name"}, Name: mbTestPtr("Second"), JoinPhrase: mbTestPtr("")},
		},
		Media: []musicbrainz.Medium{{Position: mbTestPtr(1), TrackCount: mbTestPtr(1), Tracks: []musicbrainz.Track{
			{ID: "22222222-2222-4222-8222-222222222222", Position: mbTestPtr(1), Recording: &musicbrainz.Recording{ID: "33333333-3333-4333-8333-333333333333", Title: "Recording"}},
		}}},
	}
	snapshot := musicbrainz.SourceResult[musicbrainz.Release]{Value: source, FetchedAt: "2026-01-01T00:00:00Z"}
	initial, err := BuildMusicBrainzImportPreview(snapshot)
	check(t, err)
	imported, err := s.ConfirmMusicBrainzImport(ctx, ReviewedMusicBrainzImport{RequestKey: "mb-credit-import-test", ReleaseMBID: source.ID, EvidenceKey: initial.EvidenceKey}, &snapshot)
	check(t, err)
	id := imported.Release.ID
	original, err := s.ReleaseCredits(ctx, id)
	check(t, err)
	if len(original) != 2 || original[0].ArtistID == original[1].ArtistID {
		t.Fatal("同名Artist被合并", original)
	}
	snapshot.Value.ArtistCredit = []musicbrainz.Credit{source.ArtistCredit[1], source.ArtistCredit[0]}
	snapshot.Value.ArtistCredit[0].JoinPhrase = mbTestPtr(" / ")
	snapshot.Value.ArtistCredit[1].JoinPhrase = mbTestPtr("")
	preview, err := s.PreviewMusicBrainzFields(ctx, id, snapshot)
	check(t, err)
	row := preview.Fields[len(preview.Fields)-1]
	if row.Field != "release_credits" || !row.Selectable || row.SourceCredits[0].ArtistID != original[1].ArtistID {
		t.Fatal(row)
	}
	input := ReviewedMusicBrainzFields{RequestKey: "mb-credit-review-test", ReleaseMBID: source.ID, Token: preview.Token, Fields: []string{"release_credits"}}
	manual := append([]ArtistCredit(nil), original...)
	manual[0].CreditedName = "Manual first"
	check(t, s.SetReleaseCredits(ctx, id, manual))
	if _, err := s.ConfirmMusicBrainzFields(ctx, id, input, &snapshot); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("陈旧署名审核仍写入", err)
	}
	preview, err = s.PreviewMusicBrainzFields(ctx, id, snapshot)
	check(t, err)
	input.Token = preview.Token
	receipt, err := s.ConfirmMusicBrainzFields(ctx, id, input, &snapshot)
	check(t, err)
	ids := receipt.Adopted[0].CreditHistoryIDs
	current, err := s.ReleaseCredits(ctx, id)
	check(t, err)
	if len(ids) != 2 || !reflect.DeepEqual(current, row.SourceCredits) {
		t.Fatal(receipt, current)
	}
	check(t, s.SetReleaseCredits(ctx, id, manual))
	replay, err := s.ConfirmMusicBrainzFields(ctx, id, input, nil)
	check(t, err)
	current, err = s.ReleaseCredits(ctx, id)
	check(t, err)
	if !reflect.DeepEqual(receipt, replay) || !reflect.DeepEqual(current, manual) {
		t.Fatal("重放修改人工署名", current)
	}
	check(t, s.RestoreCredits(ctx, "release", id, CreditRestoreRequest{HistoryIDs: ids}))
	history, err := s.CreditHistory(ctx, "release", id, 0, 100)
	check(t, err)
	n := 0
	for _, v := range history {
		if v.EndedAt == nil && v.ExternalRequestKey != nil && *v.ExternalRequestKey == input.RequestKey && v.RestoredFromID != nil {
			n++
		}
	}
	if n != 2 {
		t.Fatal("恢复丢失署名来源", history)
	}
	// 新的来源快照须与已确认凭据的切片独立，避免测试修改内存中的历史证据。
	unknown := snapshot
	unknown.Value.ArtistCredit = append([]musicbrainz.Credit(nil), snapshot.Value.ArtistCredit...)
	unknown.Value.ArtistCredit[0].Artist.ID = "66666666-6666-4666-8666-666666666666"
	preview, err = s.PreviewMusicBrainzFields(ctx, id, unknown)
	check(t, err)
	row = preview.Fields[len(preview.Fields)-1]
	if row.Selectable || row.State != "artist_unmapped" {
		t.Fatal("未知Artist可采用", row)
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
	restoredHistory, err := restored.CreditHistory(ctx, "release", id, 0, 100)
	check(t, err)
	if !reflect.DeepEqual(saved, receipt) {
		t.Fatal("独立恢复丢失固定采用凭据", saved, receipt)
	}
	if !reflect.DeepEqual(restoredHistory, history) {
		t.Fatal("独立恢复丢失署名历史", restoredHistory, history)
	}
	t.Log("V050_MB_RELEASE_CREDITS_PASS ordered=true exact_artist=true stale=true replay=true restore=true backup=true unmapped_rejected=true")
}

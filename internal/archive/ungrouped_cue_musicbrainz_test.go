package archive

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/sunxu/discavium/internal/cue"
	"github.com/sunxu/discavium/internal/musicbrainz"
)

func TestUngroupedCUEMusicBrainzAtomicImport(t *testing.T) {
	ctx := t.Context()
	s, registered, root, _, audio, raw := cueAuthorizedFixtureText(t, cue.EncodingUTF8, "TITLE \"Album\"\nFILE \"A.flac\" WAVE\nTRACK 01 AUDIO\nTITLE \"First\"\nINDEX 01 00:00:00\nTRACK 02 AUDIO\nTITLE \"Second\"\nINDEX 01 00:00:01\n")
	check(t, s.EndMember(ctx, registered.ArchiveID, registered.CUE.MemberID))
	check(t, s.EndMember(ctx, registered.ArchiveID, registered.Audio.MemberID))
	files, err := s.ListUngrouped(ctx, 0, "", 0, 100)
	check(t, err)
	req := UngroupedCUEPlanRequest{Mode: cue.AppendGap}
	for _, f := range files {
		source := UngroupedSource{LocationID: f.ID, OriginalFileID: f.OriginalFileID, VersionID: f.VersionID}
		switch f.Path {
		case "A.cue":
			req.CUE = source
		case "A.flac":
			req.Audio = source
		}
	}
	plan, err := s.PreviewUngroupedCUEPlan(ctx, req)
	check(t, err)
	recording := musicbrainz.Recording{ID: "22222222-2222-4222-8222-222222222222", Title: "Recording"}
	firstID := "55555555-5555-4555-8555-555555555555"
	secondID := "66666666-6666-4666-8666-666666666666"
	thirdID := "77777777-7777-4777-8777-777777777777"
	snapshot := musicbrainz.SourceResult[musicbrainz.Release]{FetchedAt: "2026-01-01T00:00:00Z", Value: musicbrainz.Release{
		ID: "33333333-3333-4333-8333-333333333333", Title: "External album", Date: mbTestPtr("2020"), Barcode: mbTestPtr("000123"), Country: mbTestPtr("CN"),
		Media: []musicbrainz.Medium{
			{Position: mbTestPtr(1), Format: mbTestPtr("CD"), TrackCount: mbTestPtr(1), Tracks: []musicbrainz.Track{
				{ID: firstID, Position: mbTestPtr(1), Number: mbTestPtr("1"), Title: mbTestPtr("Other disc"), Recording: &recording},
			}},
			{Position: mbTestPtr(2), Format: mbTestPtr("DVD"), TrackCount: mbTestPtr(2), Tracks: []musicbrainz.Track{
				{ID: secondID, Position: mbTestPtr(1), Number: mbTestPtr("1"), Title: mbTestPtr("First"), Recording: &recording},
				{ID: thirdID, Position: mbTestPtr(2), Number: mbTestPtr("2"), Title: mbTestPtr("Second"), Recording: &recording},
			}},
		},
	}}
	p, err := s.PreviewUngroupedCUEMusicBrainz(ctx, plan, snapshot)
	check(t, err)
	if p.PlanToken != plan.Token || len(p.ReviewKey) != 64 || len(p.Comparisons) != 2 || p.ExistingReleaseID != nil || p.Comparisons[1].Rows[0].ExternalID != secondID || p.Comparisons[1].Rows[1].ExternalID != thirdID {
		t.Fatal(p)
	}
	choice := ReviewedCUEMusicBrainz{ReleaseMBID: snapshot.Value.ID, EvidenceKey: p.Import.EvidenceKey, ReviewKey: p.ReviewKey, MediumPosition: 2, Mappings: []ReviewedCUEMusicBrainzTrack{{Number: 1, TrackMBID: secondID}}}
	input := ReviewedArchive{RequestKey: "atomic-cue-mb-000001", Name: "External CUE archive", Holding: "held", Sources: []UngroupedSource{req.CUE, req.Audio}, CUE: &ReviewedUngroupedCUE{Ack: true, Plan: req, Token: plan.Token, Coverage: "partial", External: &choice}}
	calls := 0
	use := func(ctx context.Context, id string, fn func(musicbrainz.SourceResult[musicbrainz.Release]) error) error {
		calls++
		if id != snapshot.Value.ID {
			t.Fatal("外部身份不匹配", id)
		}
		return fn(snapshot)
	}
	assertEmpty := func() {
		t.Helper()
		for _, table := range []string{"release", "external_identity", "external_confirmation", "audio_asset", "track_asset_link", "archive_creation", "cue_confirmation"} {
			var n int
			check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&n))
			if n != 0 {
				t.Fatal("失败后残留业务记录", table, n)
			}
		}
		groups, err := s.Groups(ctx, 0, 10)
		check(t, err)
		if len(groups) != 1 {
			t.Fatal("失败后残留档案", groups)
		}
	}
	assertEmpty()
	input.CUE.Ack = false
	if _, err := s.ConfirmUngroupedArchiveWithCUEMusicBrainz(ctx, input, use); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("缺少明确外部 CUE ACK 未拒绝", err)
	}
	if calls != 0 {
		t.Fatal("缺少 ACK 不应读取外部快照", calls)
	}
	assertEmpty()
	input.CUE.Ack = true
	if _, err := s.ConfirmUngroupedArchive(ctx, input); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("无可信缓存未拒绝", err)
	}
	choice.Mappings[0].TrackMBID = firstID
	if _, err := s.ConfirmUngroupedArchiveWithCUEMusicBrainz(ctx, input, use); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("跨碟轨位未拒绝", err)
	}
	choice.Mappings[0].TrackMBID = recording.ID
	if _, err := s.ConfirmUngroupedArchiveWithCUEMusicBrainz(ctx, input, use); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("Recording ID 未拒绝", err)
	}
	choice.Mappings[0].TrackMBID = thirdID
	if _, err := s.ConfirmUngroupedArchiveWithCUEMusicBrainz(ctx, input, use); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("不符合既有 CUE 规范轨位合同的映射未拒绝", err)
	}
	choice.Mappings[0].ManualCorrespondence = true
	for _, invalid := range []string{firstID, recording.ID} {
		choice.Mappings[0].TrackMBID = invalid
		if _, err := s.ConfirmUngroupedArchiveWithCUEMusicBrainz(ctx, input, use); !errors.Is(err, ErrReleaseConflict) {
			t.Fatal("人工标记不能绕过外部目标身份", invalid, err)
		}
	}
	choice.Mappings[0].TrackMBID = thirdID
	choice.Mappings = append(choice.Mappings, ReviewedCUEMusicBrainzTrack{Number: 2, TrackMBID: thirdID, ManualCorrespondence: true})
	if _, err := s.ConfirmUngroupedArchiveWithCUEMusicBrainz(ctx, input, use); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("人工重复目标未拒绝", err)
	}
	choice.Mappings = choice.Mappings[:1]
	snapshot.FetchedAt = "2026-01-02T00:00:00Z"
	if _, err := s.ConfirmUngroupedArchiveWithCUEMusicBrainz(ctx, input, use); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("陈旧外部详情未拒绝", err)
	}
	snapshot.FetchedAt = "2026-01-01T00:00:00Z"
	assertEmpty()
	choice.EditionFields = []string{"medium"}
	if _, err := s.ConfirmUngroupedArchiveWithCUEMusicBrainz(ctx, input, use); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("混合介质被擅自折叠", err)
	}
	assertEmpty()
	choice.EditionFields = []string{"barcode"}
	receipt, err := s.ConfirmUngroupedArchiveWithCUEMusicBrainz(ctx, input, use)
	check(t, err)
	if receipt.MusicBrainz == nil || receipt.CUE == nil || receipt.CUEReviewToken != plan.Token || receipt.CUE.Preview.Target == nil || receipt.CUE.Preview.Target.Release.ID != receipt.MusicBrainz.Release.ID || receipt.CUE.Preview.Target.Disc.ID != receipt.MusicBrainz.Discs[1].Disc.ID || len(receipt.CUE.Mappings) != 1 || receipt.CUE.Mappings[0].TrackID != receipt.MusicBrainz.Discs[1].Tracks[1].ID || !receipt.CUE.Mappings[0].ManualCorrespondence || receipt.Archive.CollectionState != "held" {
		t.Fatal(receipt)
	}
	details, err := s.ReleaseEditionDetails(ctx, receipt.MusicBrainz.Release.ID)
	check(t, err)
	if !reflect.DeepEqual(details, ReleaseEditionDetails{Barcode: mbTestPtr("000123")}) || receipt.MusicBrainz.Release.Date != nil {
		t.Fatal("资料采用范围不一致", details, receipt.MusicBrainz.Release)
	}
	stored, err := s.MusicBrainzImportReceipt(ctx, receipt.MusicBrainz.Release.ID)
	check(t, err)
	if !reflect.DeepEqual(stored, *receipt.MusicBrainz) {
		t.Fatal("外部来源凭据不一致")
	}
	var assets int
	check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM track_asset_link WHERE ended_at IS NULL").Scan(&assets))
	if assets != 1 {
		t.Fatal("非所选音源被固定", assets)
	}
	for name, want := range map[string][]byte{"A.flac": audio, "A.cue": raw} {
		got, err := os.ReadFile(filepath.Join(root, name))
		check(t, err)
		if !bytes.Equal(got, want) {
			t.Fatal("原件变化", name)
		}
	}
	check(t, os.Remove(filepath.Join(root, "A.cue")))
	before := calls
	replay, err := s.ConfirmUngroupedArchiveWithCUEMusicBrainz(ctx, input, nil)
	check(t, err)
	if !reflect.DeepEqual(replay, receipt) || calls != before {
		t.Fatal("无原件无缓存历史重放不一致", replay)
	}
	input.Holding = "unknown"
	if _, err := s.ConfirmUngroupedArchiveWithCUEMusicBrainz(ctx, input, nil); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("同键不同内容未拒绝", err)
	}
	t.Log("V070_ATOMIC_CUE_MB_IMPORT_PASS exact_medium=true track_mbid=true no_early_write=true stale_rejected=true atomic=true offline_replay=true originals_unchanged=true")
}

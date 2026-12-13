package archive

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/sunxu/discavium/internal/cue"
)

func TestUngroupedCUEAtomicImport(t *testing.T) {
	ctx := t.Context()
	s, registered, root, _, audio, raw := cueAuthorizedFixtureText(t, cue.EncodingUTF8, "TITLE \"Album\"\nFILE \"A.flac\" WAVE\nTRACK 01 AUDIO\nTITLE \"First\"\nINDEX 01 00:00:00\nTRACK 02 AUDIO\nTITLE \"Second\"\nINDEX 01 00:00:01\n")
	check(t, s.EndMember(ctx, registered.ArchiveID, registered.CUE.MemberID))
	check(t, s.EndMember(ctx, registered.ArchiveID, registered.Audio.MemberID))
	files, err := s.ListUngrouped(ctx, 0, "", 0, 100)
	check(t, err)
	req := UngroupedCUEPlanRequest{Mode: cue.AppendGap}
	for _, f := range files {
		source := UngroupedSource{LocationID: f.ID, OriginalFileID: f.OriginalFileID, VersionID: f.VersionID}
		if f.Path == "A.cue" {
			req.CUE = source
		} else if f.Path == "A.flac" {
			req.Audio = source
		}
	}
	p, err := s.PreviewUngroupedCUEPlan(ctx, req)
	check(t, err)
	draft := CUERegistrationInput{NewRelease: p.DraftRelease, NewDisc: p.DraftDisc, Additions: []ReleaseTrack{*p.Tracks[0].Draft, *p.Tracks[1].Draft}}
	input := ReviewedArchive{RequestKey: "atomic-cue-import-0001", Name: "Reviewed CUE", Holding: "held", Sources: []UngroupedSource{req.CUE, req.Audio}, CUE: &ReviewedUngroupedCUE{Ack: true, Plan: req, Token: p.Token, Coverage: "whole", Registration: &draft}}
	assertEmpty := func() {
		t.Helper()
		for _, table := range []string{"release", "audio_asset", "track_asset_link", "archive_creation", "cue_confirmation"} {
			var n int
			check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&n))
			if n != 0 {
				t.Fatal("失败后残留业务记录", table, n)
			}
		}
		groups, err := s.Groups(ctx, 0, 10)
		check(t, err)
		if len(groups) != 1 {
			t.Fatal("失败后残留新档案", groups)
		}
	}
	assertEmpty()
	input.CUE.Ack = false
	if _, err := s.ConfirmUngroupedArchive(ctx, input); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("缺少明确 ACK 未拒绝", err)
	}
	assertEmpty()
	input.CUE.Ack = true
	input.CUE.Token = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	if _, err := s.ConfirmUngroupedArchive(ctx, input); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("过期令牌未拒绝", err)
	}
	input.CUE.Token = p.Token
	input.Sources = []UngroupedSource{req.CUE}
	if _, err := s.ConfirmUngroupedArchive(ctx, input); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("范围外音源未拒绝", err)
	}
	input.Sources = []UngroupedSource{req.CUE, req.Audio}
	// 真实写事务内出现不支持的正式轨号，档案及持有也须回滚。
	n := int64(3)
	draft.Additions[1].Number = &n
	if _, err := s.ConfirmUngroupedArchive(ctx, input); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("不支持轨位未拒绝", err)
	}
	assertEmpty()
	draft.Additions[1] = *p.Tracks[1].Draft
	receipt, err := s.ConfirmUngroupedArchive(ctx, input)
	check(t, err)
	if receipt.CUE == nil || receipt.CUE.Registration == nil || len(receipt.CUE.Mappings) != 2 || receipt.Archive.CollectionState != "held" || receipt.CUE.Coverage != "whole" || receipt.CUE.ReleaseTrackCount == nil || *receipt.CUE.ReleaseTrackCount != 2 {
		t.Fatal(receipt)
	}
	actual := receipt.CUE.Preview.Request
	if actual.ArchiveID != receipt.Archive.ID || actual.CUE.MemberID != receipt.Sources[0].MemberID || actual.Audio.MemberID != receipt.Sources[1].MemberID || actual.CUE.MemberID <= 0 || actual.Audio.MemberID <= 0 || receipt.CUE.Preview.Token == p.Token {
		t.Fatal("未使用真实正式成员身份", receipt)
	}
	// 正式预览令牌与已存在的采样算法一致，旧虚拟消费方无需特例。
	again, err := s.PreviewCUE(ctx, actual)
	check(t, err)
	if again.Token != receipt.CUE.Preview.Token || !reflect.DeepEqual(again.Tracks, p.Samples) {
		t.Fatal("正式凭据与既有预览算法不一致", again)
	}
	for name, want := range map[string][]byte{"A.flac": audio, "A.cue": raw} {
		got, err := os.ReadFile(filepath.Join(root, name))
		check(t, err)
		if !bytes.Equal(got, want) {
			t.Fatal("原件变化", name)
		}
	}
	// 已提交历史不依赖原件可读，也不重新创建关系。
	check(t, os.Remove(filepath.Join(root, "A.cue")))
	replay, err := s.ConfirmUngroupedArchive(ctx, input)
	check(t, err)
	if !reflect.DeepEqual(replay, receipt) {
		t.Fatal("历史重放不一致", replay)
	}
	input.Holding = "unknown"
	if _, err := s.ConfirmUngroupedArchive(ctx, input); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("同键变更未拒绝", err)
	}
	t.Log("V070_ATOMIC_CUE_IMPORT_PASS real_member_ids=true exact_samples=true rollback=true held=true whole_explicit=true replay_without_source=true original_unchanged=true")
}

func TestUngroupedCUEAdoptExistingEdition(t *testing.T) {
	ctx := t.Context()
	s, registered, _, _, audio, raw := cueAuthorizedFixtureText(t, cue.EncodingUTF8, "TITLE \"Album\"\nFILE \"A.flac\" WAVE\nTRACK 01 AUDIO\nTITLE \"First\"\nINDEX 01 00:00:00\nTRACK 02 AUDIO\nTITLE \"Second\"\nINDEX 01 00:00:01\n")
	release, err := s.CreateRelease(ctx, Release{Title: "Album"})
	check(t, err)
	one, two := int64(1), int64(2)
	disc, err := s.CreateDisc(ctx, Disc{ReleaseID: release.ID, Number: &one})
	check(t, err)
	firstTitle, secondTitle := "First", "Second"
	first, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: disc.ID, Number: &one, Title: &firstTitle})
	check(t, err)
	second, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: disc.ID, Number: &two, Title: &secondTitle})
	check(t, err)
	// 同一目标碟保留一个本地 CUE 未覆盖曲位，另有独立第二碟。
	three := int64(3)
	third, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: disc.ID, Number: &three})
	check(t, err)
	other, err := s.CreateDisc(ctx, Disc{ReleaseID: release.ID, Number: &two})
	check(t, err)
	otherTrack, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: other.ID, Number: &one})
	check(t, err)
	registered.TargetDiscID = disc.ID
	p, err := s.PreviewCUE(ctx, registered)
	check(t, err)
	original, err := s.ConfirmCUE(ctx, ReviewedCUE{RequestKey: "existing-cue-original-01", Preview: registered, Token: p.Token, Coverage: "partial", Mappings: []CUETrackMapping{{Number: 1, TrackID: first.ID}}})
	check(t, err)
	observe := func() UngroupedCUEPlanRequest {
		t.Helper()
		root := t.TempDir()
		check(t, os.WriteFile(filepath.Join(root, "A.flac"), audio, 0600))
		check(t, os.WriteFile(filepath.Join(root, "A.cue"), raw, 0600))
		_, err := s.Scan(ctx, root, false)
		check(t, err)
		files, err := s.ListUngrouped(ctx, 0, "", 0, 100)
		check(t, err)
		if len(files) != 2 {
			t.Fatal(files)
		}
		req := UngroupedCUEPlanRequest{Mode: cue.AppendGap, TargetDiscID: disc.ID}
		for _, f := range files {
			source := UngroupedSource{LocationID: f.ID, OriginalFileID: f.OriginalFileID, VersionID: f.VersionID}
			if f.Path == "A.cue" {
				req.CUE = source
			} else if f.Path == "A.flac" {
				req.Audio = source
			}
		}
		return req
	}
	req := observe()
	plan, err := s.PreviewUngroupedCUEPlan(ctx, req)
	check(t, err)
	if plan.Target == nil || plan.Tracks[0].State != "occupied" || plan.Tracks[1].State != "existing" {
		t.Fatal(plan)
	}
	input := ReviewedArchive{RequestKey: "existing-cue-second-01", Name: "Second copy", Sources: []UngroupedSource{req.CUE, req.Audio}, CUE: &ReviewedUngroupedCUE{Ack: true, Plan: req, Token: plan.Token, Coverage: "partial", Mappings: []CUETrackMapping{{Number: 1, TrackID: first.ID}}}}
	if _, err := s.ConfirmUngroupedArchive(ctx, input); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("已有活动音源未保护", err)
	}
	groups, err := s.Groups(ctx, 0, 10)
	check(t, err)
	if len(groups) != 1 {
		t.Fatal("失败残留档案", groups)
	}
	// 未经明确人工确认的跨曲位、已占用及跨碟目标仍拒绝；失败事务不残留档案。
	for _, mapping := range []CUETrackMapping{
		{Number: 2, TrackID: third.ID},
		{Number: 2, TrackID: first.ID, ManualCorrespondence: true},
		{Number: 2, TrackID: otherTrack.ID, ManualCorrespondence: true},
	} {
		input.CUE.Mappings = []CUETrackMapping{mapping}
		if _, err := s.ConfirmUngroupedArchive(ctx, input); !errors.Is(err, ErrReleaseConflict) {
			t.Fatal("非法人工对应未拒绝", mapping, err)
		}
	}
	input.CUE.Mappings = []CUETrackMapping{{Number: 1, TrackID: second.ID, ManualCorrespondence: true}}
	receipt, err := s.ConfirmUngroupedArchive(ctx, input)
	check(t, err)
	if receipt.CUE == nil || len(receipt.CUE.Mappings) != 1 || receipt.CUE.Mappings[0].TrackID != second.ID || receipt.CUE.Mappings[0].Number != 1 || !receipt.CUE.Mappings[0].ManualCorrespondence || receipt.CUE.Preview.Target.Release.ID != release.ID || len(receipt.CUE.Preview.Target.Tracks) != 3 || receipt.CUE.ReleaseTrackCount == nil || *receipt.CUE.ReleaseTrackCount != 4 {
		t.Fatal(receipt)
	}
	req = observe()
	plan, err = s.PreviewUngroupedCUEPlan(ctx, req)
	check(t, err)
	input = ReviewedArchive{RequestKey: "existing-cue-third-01", Name: "Additional copy", Sources: []UngroupedSource{req.CUE, req.Audio}, CUE: &ReviewedUngroupedCUE{Ack: true, Plan: req, Token: plan.Token, Coverage: "unknown"}}
	receipt, err = s.ConfirmUngroupedArchive(ctx, input)
	check(t, err)
	if receipt.CUE == nil || len(receipt.CUE.Mappings) != 0 || receipt.CUE.Preview.Target.Release.ID != release.ID {
		t.Fatal("仅归属建立音源或错误目标", receipt)
	}
	links, err := s.ArchiveReleaseLinks(ctx, release.ID, 0, 10)
	check(t, err)
	if len(links) != 3 {
		t.Fatal(links)
	}
	var count int
	check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM track_asset_link WHERE ended_at IS NULL").Scan(&count))
	if count != 2 {
		t.Fatal("活动音源数量变化", count)
	}
	var active bool
	check(t, s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM track_asset_link WHERE id=? AND ended_at IS NULL)", original.Mappings[0].LinkID).Scan(&active))
	if !active {
		t.Fatal("既有音源被替换")
	}
	t.Log("V070_CUE_EXISTING_COVERAGE_PASS mapped=1 target_disc=3 target_release=4")
	t.Log("V070_ATOMIC_CUE_EXISTING_PASS occupied_rejected=true independent_track=true affiliation_only=true original_relation_preserved=true")
}

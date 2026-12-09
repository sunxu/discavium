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
	input := ReviewedArchive{RequestKey: "atomic-cue-import-0001", Name: "Reviewed CUE", Holding: "held", Sources: []UngroupedSource{req.CUE, req.Audio}, CUE: &ReviewedUngroupedCUE{Plan: req, Token: p.Token, Coverage: "whole", Registration: &draft}}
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
	if receipt.CUE == nil || receipt.CUE.Registration == nil || len(receipt.CUE.Mappings) != 2 || receipt.Archive.CollectionState != "held" || receipt.CUE.Coverage != "whole" {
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

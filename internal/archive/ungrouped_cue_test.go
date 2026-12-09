package archive

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/sunxu/discavium/internal/cue"
)

func TestInspectUngroupedCUE(t *testing.T) {
	ctx := t.Context()
	s, req, root, _, audio, raw := cueAuthorizedFixtureText(t, cue.EncodingUTF8, "FILE \"A.flac\" WAVE\nTRACK 01 AUDIO\nINDEX 01 00:00:00\nFILE \"../outside.flac\" WAVE\nTRACK 02 AUDIO\nINDEX 01 00:00:00\n")
	check(t, s.EndMember(ctx, req.ArchiveID, req.CUE.MemberID))
	check(t, s.EndMember(ctx, req.ArchiveID, req.Audio.MemberID))
	files, err := s.ListUngrouped(ctx, 0, "", 0, 100)
	check(t, err)
	var input UngroupedCUERequest
	var audioSource UngroupedSource
	for _, f := range files {
		source := UngroupedSource{LocationID: f.ID, OriginalFileID: f.OriginalFileID, VersionID: f.VersionID}
		if f.Path == "A.cue" {
			input.CUE = source
		} else if f.Path == "A.flac" {
			audioSource = source
		}
	}
	p, err := s.InspectUngroupedCUE(ctx, input)
	check(t, err)
	if len(p.Document.Tracks) != 2 || len(p.CUESHA256) != 64 || len(p.Files) != 2 || p.Files[0].State != "exact" || len(p.Files[0].Candidates) != 1 || p.Files[0].Candidates[0].Source != audioSource || p.Files[1].State != "unsafe_or_outside_directory" || len(p.Files[1].Candidates) != 0 {
		t.Fatal("建档前 CUE 证据不符", p)
	}
	bad := input
	bad.CUE.VersionID++
	if _, err := s.InspectUngroupedCUE(ctx, bad); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("陈旧 CUE 版本未拒绝", err)
	}
	groups, err := s.Groups(ctx, 0, 100)
	check(t, err)
	if len(groups) != 1 {
		t.Fatal("检查创建档案", groups)
	}
	_, err = s.ConfirmUngroupedArchive(ctx, ReviewedArchive{RequestKey: "ungrouped-cue-test-0001", Name: "已登记", Sources: []UngroupedSource{audioSource}})
	check(t, err)
	p, err = s.InspectUngroupedCUE(ctx, input)
	check(t, err)
	if p.Files[0].State != "missing" || len(p.Files[0].Candidates) != 0 {
		t.Fatal("已登记来源仍被建议", p)
	}
	_, err = s.ConfirmUngroupedArchive(ctx, ReviewedArchive{RequestKey: "ungrouped-cue-test-0002", Name: "CUE", Sources: []UngroupedSource{input.CUE}})
	check(t, err)
	if _, err := s.InspectUngroupedCUE(ctx, input); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("已登记 CUE 仍可检查", err)
	}
	for name, want := range map[string][]byte{"A.flac": audio, "A.cue": raw} {
		got, err := os.ReadFile(filepath.Join(root, name))
		check(t, err)
		if !bytes.Equal(got, want) {
			t.Fatal("原件变化", name)
		}
	}
	t.Log("V070_UNGROUPED_CUE_PASS read_only=true exact=true unsafe_rejected=true stale_rejected=true registered_excluded=true source_unchanged=true")
}

func TestUngroupedCUEPlanReadOnly(t *testing.T) {
	ctx := t.Context()
	s, registered, root, _, audio, raw := cueAuthorizedFixtureText(t, cue.EncodingUTF8, "TITLE \"Album\"\nFILE \"A.flac\" WAVE\nTRACK 01 AUDIO\nTITLE \"First\"\nINDEX 01 00:00:00\nTRACK 02 AUDIO\nTITLE \"Second\"\nINDEX 01 00:00:01\n")
	prior, err := s.PreviewCUERegistration(ctx, registered)
	check(t, err)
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
	p, err := s.PreviewUngroupedCUEPlan(ctx, req)
	check(t, err)
	if p.Token == prior.Preview.Token || len(p.Token) != 64 || p.CUESHA256 != prior.Preview.CUESHA256 || len(p.AudioEvidence) != 1 ||
		p.AudioEvidence[0].FrameEvidenceSHA256 != prior.Preview.FrameEvidenceSHA256 || !reflect.DeepEqual(p.Samples, prior.Preview.Tracks) || !reflect.DeepEqual(p.Tracks, prior.Tracks) || p.DraftRelease.Title != "Album" {
		t.Fatal("未登记采样与正式预览证据不一致", p)
	}
	encoded, err := json.Marshal(p)
	check(t, err)
	if bytes.Contains(encoded, []byte("\"member_id\"")) || bytes.Contains(encoded, []byte("\"archive_id\"")) {
		t.Fatal("未登记计划暴露正式成员请求", string(encoded))
	}
	again, err := s.PreviewUngroupedCUEPlan(ctx, req)
	check(t, err)
	if !reflect.DeepEqual(p, again) {
		t.Fatal("相同固定来源预览不确定")
	}
	bad := req
	bad.Audio.VersionID++
	if _, err := s.PreviewUngroupedCUEPlan(ctx, bad); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("陈旧来源未拒绝", err)
	}
	bad = req
	bad.AdditionalAudio = []UngroupedSource{req.Audio}
	if _, err := s.PreviewUngroupedCUEPlan(ctx, bad); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("重复来源未拒绝", err)
	}
	for _, table := range []string{"release", "audio_asset", "track_asset_link", "archive_creation", "cue_confirmation"} {
		var n int
		check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&n))
		if n != 0 {
			t.Fatal("只读预览产生业务写入", table, n)
		}
	}
	groups, err := s.Groups(ctx, 0, 100)
	check(t, err)
	if len(groups) != 1 {
		t.Fatal("预览创建临时档案", groups)
	}
	for name, want := range map[string][]byte{"A.flac": audio, "A.cue": raw} {
		got, err := os.ReadFile(filepath.Join(root, name))
		check(t, err)
		if !bytes.Equal(got, want) {
			t.Fatal("原件变化", name)
		}
	}
	t.Log("V070_UNGROUPED_CUE_PLAN_PASS real_samples=true shared_frame_evidence=true no_member_id=true distinct_token=true stale_rejected=true no_write=true originals_unchanged=true")
}

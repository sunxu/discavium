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

func TestUngroupedCUEExactLocationWithSharedOriginal(t *testing.T) {
	ctx := t.Context()
	s, req, root, _, audio, raw := cueAuthorizedFixtureText(t, cue.EncodingUTF8, "FILE \"A.flac\" WAVE\nTRACK 01 AUDIO\nINDEX 01 00:00:00\n")
	check(t, s.EndMember(ctx, req.ArchiveID, req.CUE.MemberID))
	check(t, s.EndMember(ctx, req.ArchiveID, req.Audio.MemberID))
	files, err := s.ListUngrouped(ctx, 0, "", 0, 100)
	check(t, err)
	var input UngroupedCUERequest
	var exact UngroupedSource
	for _, f := range files {
		source := UngroupedSource{LocationID: f.ID, OriginalFileID: f.OriginalFileID, VersionID: f.VersionID}
		switch f.Path {
		case "A.cue":
			input.CUE = source
		case "A.flac":
			exact = source
		}
	}
	// 测试专用历史登记形态：两个真实硬链接位置共享同一已观察身份及版本。
	// 扫描器本身不会自动合并相同文件，故显式构造该登记关系，不改变正式扫描策略。
	check(t, os.Link(filepath.Join(root, "A.flac"), filepath.Join(root, "A-backup.flac")))
	res, err := s.db.ExecContext(ctx, "INSERT INTO file_location(storage_id,relative_path,path_key) SELECT storage_id,'A-backup.flac','A-backup.flac' FROM file_location WHERE id=?", exact.LocationID)
	check(t, err)
	id, err := res.LastInsertId()
	check(t, err)
	_, err = s.db.ExecContext(ctx, "INSERT INTO location_binding(location_id,original_file_id,version_id,last_seen_scan,observation_state) SELECT ?,original_file_id,version_id,last_seen_scan,observation_state FROM location_binding WHERE location_id=? AND ended_at IS NULL", id, exact.LocationID)
	check(t, err)
	backup := exact
	backup.LocationID = id
	p, err := s.InspectUngroupedCUE(ctx, input)
	check(t, err)
	if len(p.Files) != 1 || p.Files[0].State != "exact" || len(p.Files[0].Candidates) != 1 || p.Files[0].Candidates[0].Source != exact {
		t.Fatal("FILE 必须返回确切登记位置", p)
	}
	plan, err := s.PreviewUngroupedCUEPlan(ctx, UngroupedCUEPlanRequest{CUE: input.CUE, Audio: exact, Mode: cue.AppendGap})
	check(t, err)
	if len(plan.AudioEvidence) != 1 || len(plan.Samples) != 1 {
		t.Fatal(plan)
	}
	before, err := s.Groups(ctx, 0, 100)
	check(t, err)
	draft := ReviewedArchive{RequestKey: "cue-shared-location-duplicate", Name: "重复位置", Sources: []UngroupedSource{input.CUE, backup, exact}}
	if _, err = s.ConfirmUngroupedArchive(ctx, draft); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("重复原始身份未被拒绝", err)
	}
	after, err := s.Groups(ctx, 0, 100)
	check(t, err)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("拒绝重复身份产生写入", after)
	}
	draft.RequestKey = "cue-shared-location-exact"
	draft.Name = "正确位置"
	draft.Sources = []UngroupedSource{input.CUE, exact}
	receipt, err := s.ConfirmUngroupedArchive(ctx, draft)
	check(t, err)
	if len(receipt.Sources) != 2 || receipt.Sources[1].LocationID != exact.LocationID {
		t.Fatal(receipt)
	}
	for name, want := range map[string][]byte{"A.flac": audio, "A-backup.flac": audio, "A.cue": raw} {
		got, err := os.ReadFile(filepath.Join(root, name))
		check(t, err)
		if !bytes.Equal(got, want) {
			t.Fatal("原件变化", name)
		}
	}
	t.Log("V070_CUE_EXACT_LOCATION_PASS shared_original=true exact_location=true duplicate_rejected=true originals_unchanged=true")
}

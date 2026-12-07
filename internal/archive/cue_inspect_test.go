package archive

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/sunxu/discavium/internal/cue"
)

func TestCUEInspectWithoutTarget(t *testing.T) {
	for _, enc := range []cue.Encoding{cue.EncodingUTF8, cue.EncodingUTF16LE, cue.EncodingGB18030} {
		t.Run(string(enc), func(t *testing.T) {
			ctx := t.Context()
			s, req, root, _, audio, raw := cueAuthorizedFixtureWithOpen(t, enc, true)
			in := CUEInspectionRequest{ArchiveID: req.ArchiveID, CUE: req.CUE, Encoding: req.Encoding}
			epoch := readProjectionTestEpoch(t, s.db, 0)
			p, err := s.InspectCUE(ctx, in)
			check(t, err)
			if p.DecodedEncoding != enc || len(p.Document.Tracks) != 2 || len(p.Files) != 1 || p.Files[0].State != "exact" || len(p.Files[0].Candidates) != 1 || p.Files[0].Candidates[0].Binding != req.Audio || len(p.CUESHA256) != 64 {
				t.Fatal("无目标检查错误", p)
			}
			preview, err := s.PreviewCUE(ctx, req)
			check(t, err)
			if preview.CUESHA256 != p.CUESHA256 || preview.Target != nil {
				t.Fatal("独立资料与采样预览证据不一致", preview)
			}
			for _, table := range []string{"release", "disc", "release_track", "audio_asset", "archive_release_link", "track_asset_link", "cue_confirmation"} {
				var count int
				check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&count))
				if count != 0 {
					t.Fatal("检查产生业务写入", table, count)
				}
			}
			if epoch != readProjectionTestEpoch(t, s.db, 0) {
				t.Fatal("检查改变代际")
			}
			bad := in
			bad.CUE.VersionID++
			if _, err := s.InspectCUE(ctx, bad); !errors.Is(err, ErrReleaseConflict) {
				t.Fatal("陈旧版本未拒绝", err)
			}
			other, err := s.CreateGroup(ctx, "未授权档案")
			check(t, err)
			bad = in
			bad.ArchiveID = other.ID
			if _, err := s.InspectCUE(ctx, bad); !errors.Is(err, ErrReleaseConflict) {
				t.Fatal("越权档案未拒绝", err)
			}
			cancelled, cancel := context.WithCancel(ctx)
			cancel()
			if _, err := s.InspectCUE(cancelled, in); !errors.Is(err, context.Canceled) {
				t.Fatal("取消未拒绝", err)
			}
			check(t, s.EndMember(ctx, req.ArchiveID, req.CUE.MemberID))
			if _, err := s.InspectCUE(ctx, in); !errors.Is(err, ErrReleaseConflict) {
				t.Fatal("已结束成员仍可检查", err)
			}
			for name, want := range map[string][]byte{"A.flac": audio, "A.cue": raw} {
				got, e := os.ReadFile(filepath.Join(root, name))
				check(t, e)
				if !bytes.Equal(got, want) {
					t.Fatal("原件变化", name)
				}
			}
			t.Log("V040_CUE_INSPECT_PASS no_target=true actual_encoding=true exact_candidate=true digest_equal=true revoked=true stale=true cross_archive=true read_only=true source_unchanged=true")
		})
	}
}

func TestCUEInspectCandidateBoundaries(t *testing.T) {
	ctx := t.Context()
	sheet := "FILE \"A.flac\" WAVE\nTRACK 01 AUDIO\nINDEX 01 00:00:00\nFILE \"a.FLAC\" WAVE\nTRACK 02 AUDIO\nINDEX 01 00:00:00\nFILE \"absent.flac\" WAVE\nTRACK 03 AUDIO\nINDEX 01 00:00:00\nFILE \"unsupported.wav\" WAVE\nTRACK 04 AUDIO\nINDEX 01 00:00:00\nFILE \"../escape.flac\" WAVE\nTRACK 05 AUDIO\nINDEX 01 00:00:00\nFILE \"sub/remote.flac\" WAVE\nTRACK 06 AUDIO\nINDEX 01 00:00:00\nFILE \"unapproved.flac\" WAVE\nTRACK 07 AUDIO\nINDEX 01 00:00:00\n"
	s, req, root, _, audio, raw := cueAuthorizedFixtureTextWithOpen(t, cue.EncodingUTF8, sheet, true)
	check(t, os.Mkdir(filepath.Join(root, "sub"), 0700))
	original := map[string][]byte{"A.flac": audio, "A.cue": raw, "unsupported.wav": []byte("not a supported FLAC"), "sub/remote.flac": audio, "unapproved.flac": audio}
	for _, name := range []string{"unsupported.wav", "sub/remote.flac", "unapproved.flac"} {
		check(t, os.WriteFile(filepath.Join(root, name), original[name], 0600))
	}
	_, err := s.Scan(ctx, root, false)
	check(t, err)
	files, err := s.List(ctx, 0, 100)
	check(t, err)
	for _, f := range files {
		if f.Path == "unsupported.wav" || f.Path == "sub/remote.flac" {
			check(t, s.AddMember(ctx, req.ArchiveID, f.OriginalFileID))
		}
	}
	p, err := s.InspectCUE(ctx, CUEInspectionRequest{ArchiveID: req.ArchiveID, CUE: req.CUE})
	check(t, err)
	want := []string{"exact", "name_mismatch", "missing", "unsupported", "unsafe_or_outside_directory", "unsafe_or_outside_directory", "missing"}
	if len(p.Files) != len(want) {
		t.Fatal(p.Files)
	}
	for i, state := range want {
		if p.Files[i].State != state {
			t.Fatal("候选状态错误", i, p.Files[i], state)
		}
	}
	if len(p.Files[1].Candidates) != 1 || p.Files[1].Candidates[0].Match != "weak" || p.Files[1].Candidates[0].Binding != req.Audio || len(p.Files[3].Candidates) != 1 {
		t.Fatal("弱名称或格式证据不符", p.Files)
	}
	for _, i := range []int{2, 4, 5, 6} {
		if len(p.Files[i].Candidates) != 0 {
			t.Fatal("不安全引用或未授权来源泄露", p.Files[i])
		}
	}
	for name, expected := range original {
		got, e := os.ReadFile(filepath.Join(root, name))
		check(t, e)
		if !bytes.Equal(got, expected) {
			t.Fatal("原件变化", name)
		}
	}
	t.Log("V040_CUE_SOURCE_CANDIDATES_PASS exact=true weak_not_confirmed=true missing=true unsupported=true directory_boundary=true unapproved_hidden=true source_unchanged=true")
}

func TestCUEInspectAmbiguousCandidates(t *testing.T) {
	ctx := t.Context()
	s, req, root, _, audio, raw := cueAuthorizedFixtureWithOpen(t, cue.EncodingUTF8, true)
	// 不依赖文件系统大小写敏感性：全角 A 和半角 A 是独立文件。
	name := "Ａ.flac"
	check(t, os.WriteFile(filepath.Join(root, name), audio, 0600))
	_, err := s.Scan(ctx, root, false)
	check(t, err)
	files, err := s.List(ctx, 0, 100)
	check(t, err)
	var added bool
	for _, f := range files {
		if f.Path == name {
			check(t, s.AddMember(ctx, req.ArchiveID, f.OriginalFileID))
			added = true
		}
	}
	if !added {
		t.Fatal("未登记独立候选")
	}
	p, err := s.InspectCUE(ctx, CUEInspectionRequest{ArchiveID: req.ArchiveID, CUE: req.CUE})
	check(t, err)
	if len(p.Files) != 1 || p.Files[0].State != "ambiguous" || len(p.Files[0].Candidates) != 2 {
		t.Fatal("多候选未明确表达歧义", p.Files)
	}
	seen := map[string]bool{}
	for _, candidate := range p.Files[0].Candidates {
		seen[candidate.Match] = true
		if candidate.Match == "weak" && candidate.State != "name_mismatch" {
			t.Fatal("弱候选被误认为可确认", candidate)
		}
	}
	if !seen["exact"] || !seen["weak"] {
		t.Fatal(p.Files)
	}
	for filename, want := range map[string][]byte{"A.cue": raw, "A.flac": audio, name: audio} {
		got, e := os.ReadFile(filepath.Join(root, filename))
		check(t, e)
		if !bytes.Equal(got, want) {
			t.Fatal("原件变化", filename)
		}
	}
	t.Log("V040_CUE_SOURCE_AMBIGUITY_PASS distinct_sources=true exact_and_weak=true no_auto_binding=true source_unchanged=true")
}

package archive

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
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

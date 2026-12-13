package archive

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/sunxu/discavium/internal/cue"
)

func TestCUERebindAfterResourceRegistration(t *testing.T) {
	ctx := t.Context()
	root, data := t.TempDir(), t.TempDir()
	flac, err := hex.DecodeString("664c614380000022024c024c0000000000000ac442f0000006e400000000000000000000000000000000fff8701000024b1100000100ffffd197fff8701001024b7a00000200fffe6036fff8701002024bc700000300fffde2d3")
	check(t, err)
	raw := []byte("FILE \"whole.flac\" WAVE\nTRACK 01 AUDIO\nINDEX 01 00:00:00\n")
	originals := map[string][]byte{"whole.flac": flac, "album.cue": raw}
	for name, body := range originals {
		check(t, os.WriteFile(filepath.Join(root, name), body, 0600))
	}
	s, err := Open(ctx, data)
	check(t, err)
	defer func() { s.Close() }()
	_, err = s.Scan(ctx, root, false)
	check(t, err)
	files, err := s.ListUngrouped(ctx, 0, "", 0, 100)
	check(t, err)
	byPath := map[string]UngroupedSource{}
	for _, f := range files {
		byPath[f.Path] = UngroupedSource{LocationID: f.ID, OriginalFileID: f.OriginalFileID, VersionID: f.VersionID}
	}
	c, a := byPath["album.cue"], byPath["whole.flac"]
	sum := sha256.Sum256(raw)
	required := CUERebindRequirement{CUE: c, CUESHA256: hex.EncodeToString(sum[:]), Files: []int{0}}
	input := ReviewedArchive{RequestKey: "tf-resource-rebind-0001", Name: "Resource only", Sources: []UngroupedSource{c, a}, CUERebindRequirements: []CUERebindRequirement{required}}
	for _, bad := range []CUERebindRequirement{{CUE: a, CUESHA256: required.CUESHA256, Files: []int{0}}, {CUE: c, CUESHA256: "bad", Files: []int{0}}, {CUE: c, CUESHA256: required.CUESHA256, Files: []int{0, 0}}, {CUE: c, CUESHA256: required.CUESHA256, Files: []int{99}}} {
		v := input
		v.CUERebindRequirements = []CUERebindRequirement{bad}
		if _, err = s.ConfirmUngroupedArchive(ctx, v); err == nil {
			t.Fatal("invalid requirement accepted", bad)
		}
	}
	receipt, err := s.ConfirmUngroupedArchive(ctx, input)
	check(t, err)
	if !reflect.DeepEqual(receipt.CUERebindRequirements, input.CUERebindRequirements) || receipt.CUE != nil || receipt.LocalMatch != nil || receipt.NewRelease != nil || receipt.MusicBrainz != nil {
		t.Fatal(receipt)
	}
	for _, table := range []string{"release", "archive_release_link", "track_asset_link", "cue_confirmation"} {
		var n int
		check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&n))
		if n != 0 {
			t.Fatal("resource registration wrote relation", table, n)
		}
	}
	check(t, s.Close())
	s, err = Open(ctx, data)
	check(t, err)
	replay, err := s.ConfirmUngroupedArchive(ctx, input)
	check(t, err)
	if !reflect.DeepEqual(receipt, replay) {
		t.Fatal("restart changed receipt")
	}
	changed := input
	changed.CUERebindRequirements = nil
	if _, err = s.ConfirmUngroupedArchive(ctx, changed); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("same-key changed requirement accepted", err)
	}
	bind := func(v ArchiveCreationSource) CUEBinding {
		return CUEBinding{MemberID: v.MemberID, LocationID: v.LocationID, VersionID: v.VersionID}
	}
	req := CUEPreviewRequest{ArchiveID: receipt.Archive.ID, CUE: bind(receipt.Sources[0]), Audio: bind(receipt.Sources[1]), Mode: cue.AppendGap}
	inspect := func() CUEInspection {
		t.Helper()
		v, err := s.InspectCUE(ctx, CUEInspectionRequest{ArchiveID: req.ArchiveID, CUE: req.CUE})
		check(t, err)
		return v
	}
	if !reflect.DeepEqual(inspect().RebindRequired, []int{0}) {
		t.Fatal("requirement lost after restart")
	}
	if _, err = s.PreviewCUE(ctx, req); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("implicit binding bypass", err)
	}
	if _, err = s.PreviewCUERegistration(ctx, req); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("new edition bypass", err)
	}
	for _, bad := range [][]int{{1}, {0, 0}, {-1}} {
		v := req
		v.ReboundFiles = bad
		if _, err = s.PreviewCUE(ctx, v); !errors.Is(err, ErrReleaseConflict) {
			t.Fatal("wrong rebind accepted", bad, err)
		}
	}
	r, err := s.CreateRelease(ctx, Release{Title: "Reviewed"})
	check(t, err)
	d, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID})
	check(t, err)
	n := int64(1)
	tr, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID, Number: &n})
	check(t, err)
	req.TargetDiscID = d.ID
	if _, err = s.PreviewCUE(ctx, req); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("target selection bypass", err)
	}
	req.ReboundFiles = []int{0}
	p, err := s.PreviewCUE(ctx, req)
	check(t, err)
	if !reflect.DeepEqual(inspect().RebindRequired, []int{0}) {
		t.Fatal("preview cleared requirement")
	}
	if _, err = s.ConfirmCUE(ctx, ReviewedCUE{RequestKey: "tf-cue-rebind-invalid-0001", Preview: req, Token: strings.Repeat("0", 64), Coverage: "unknown", Mappings: []CUETrackMapping{{Number: 1, TrackID: tr.ID}}}); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("stale token accepted", err)
	}
	result, err := s.ConfirmCUE(ctx, ReviewedCUE{RequestKey: "tf-cue-rebind-valid-0001", Preview: req, Token: p.Token, Coverage: "unknown", Mappings: []CUETrackMapping{{Number: 1, TrackID: tr.ID}}})
	check(t, err)
	if len(result.Mappings) != 1 || result.Mappings[0].TrackID != tr.ID || len(inspect().RebindRequired) != 0 {
		t.Fatal("confirmed rebind not discharged", result)
	}
	req.ReboundFiles = nil
	_, err = s.PreviewCUE(ctx, req)
	check(t, err)
	for name, want := range originals {
		got, err := os.ReadFile(filepath.Join(root, name))
		check(t, err)
		if !bytes.Equal(want, got) {
			t.Fatal("source changed", name)
		}
	}
	t.Log("TF_CUE_REBIND_STORE_PASS resource_only=true restart=true target_independent=true stale_rejected=true explicit_rebind=true actual_confirmation=true original_unchanged=true")
}

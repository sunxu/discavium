package archive

import (
	"bytes"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/sunxu/discavium/internal/cue"
	"github.com/sunxu/discavium/internal/flac"
)

func TestUngroupedCUEAvailabilityPhysicalDependencies(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	a, err := hex.DecodeString("664c614380000022024c024c0000000000000ac442f0000006e400000000000000000000000000000000fff8701000024b1100000100ffffd197fff8701001024b7a00000200fffe6036fff8701002024bc700000300fffde2d3")
	check(t, err)
	b := append(bytes.Clone(a[:42]), []byte{0x81, 0, 0, 1, 0}...)
	b[4] = 0
	b = append(b, a[42:]...)
	raw := []byte("FILE \"A.flac\" WAVE\nTRACK 01 AUDIO\nINDEX 01 00:00:00\nFILE \"B.flac\" WAVE\nTRACK 02 AUDIO\nINDEX 00 00:00:00\nINDEX 01 00:00:01\n")
	for name, content := range map[string][]byte{"A.flac": a, "B.flac": b, "album.cue": raw} {
		check(t, os.WriteFile(filepath.Join(root, name), content, 0600))
	}
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	_, err = s.Scan(ctx, root, false)
	check(t, err)
	files, err := s.ListUngrouped(ctx, 0, "", 0, 100)
	check(t, err)
	byPath := map[string]UngroupedSource{}
	for _, f := range files {
		byPath[f.Path] = UngroupedSource{LocationID: f.ID, OriginalFileID: f.OriginalFileID, VersionID: f.VersionID}
	}
	planReq := UngroupedCUEPlanRequest{CUE: byPath["album.cue"], Audio: byPath["A.flac"], AdditionalAudio: []UngroupedSource{byPath["B.flac"]}, Mode: cue.AppendGap}
	p, err := s.PreviewUngroupedCUEPlan(ctx, planReq)
	check(t, err)
	req := UngroupedCUEAvailabilityRequest{Plan: planReq, CUESHA256: p.CUESHA256, AudioEvidence: p.AudioEvidence}
	assertReport := func(wantFiles []string, wantBlocked []bool, global bool) {
		t.Helper()
		r, err := s.InspectUngroupedCUEAvailability(ctx, req)
		check(t, err)
		if r.GlobalBlocked != global || len(r.Files) != 2 || len(r.Tracks) != 2 {
			t.Fatal(r)
		}
		for i, f := range r.Files {
			if f.Index != i || f.State != wantFiles[i] {
				t.Fatal(r)
			}
		}
		for i, tr := range r.Tracks {
			if tr.Number != i+1 || tr.Blocked != wantBlocked[i] || !reflect.DeepEqual(tr.Dependencies, [][]int{{0, 1}, {1}}[i]) {
				t.Fatal(r)
			}
		}
	}
	assertReport([]string{"verified", "verified"}, []bool{false, false}, false)
	// Simulate an unavailable source without changing the authoritative database binding.
	// An unrelated file still has independently verified frame evidence.
	aPath := filepath.Join(root, "A.flac")
	aAway := filepath.Join(root, "A.offline")
	check(t, os.Rename(aPath, aAway))
	assertReport([]string{"requires_recheck", "verified"}, []bool{true, false}, false)
	if _, err := s.PreviewUngroupedCUEPlan(ctx, planReq); err == nil {
		t.Fatal("diagnostic path issued a confirmation plan")
	}
	bPath := filepath.Join(root, "B.flac")
	bAway := filepath.Join(root, "B.offline")
	check(t, os.Rename(bPath, bAway))
	assertReport([]string{"requires_recheck", "requires_recheck"}, []bool{true, true}, true)
	check(t, os.Rename(aAway, aPath))
	check(t, os.Rename(bAway, bPath))
	assertReport([]string{"verified", "verified"}, []bool{false, false}, false)
	// A wrong prior frame digest cannot be treated as verified. No caller-provided spans.
	bad := req
	bad.AudioEvidence = append([]CUEAudioEvidence(nil), req.AudioEvidence...)
	bad.AudioEvidence[0].FrameEvidenceSHA256 = strings.Repeat("0", 64)
	report, err := s.InspectUngroupedCUEAvailability(ctx, bad)
	check(t, err)
	if report.Files[0].State != "requires_recheck" || !report.Tracks[0].Blocked || report.Tracks[1].Blocked {
		t.Fatal(report)
	}
	bad = req
	bad.CUESHA256 = strings.Repeat("0", 64)
	if _, err = s.InspectUngroupedCUEAvailability(ctx, bad); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("global CUE mismatch not rejected", err)
	}
	bad = req
	bad.Plan.Audio.VersionID += 100000
	if _, err = s.InspectUngroupedCUEAvailability(ctx, bad); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("stale identity not rejected", err)
	}
	for _, table := range []string{"archive_member", "release", "track_asset_link", "archive_creation", "cue_confirmation"} {
		var n int
		check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&n))
		if n != 0 {
			t.Fatal("diagnostic wrote", table, n)
		}
	}
	for name, want := range map[string][]byte{"A.flac": a, "B.flac": b, "album.cue": raw} {
		got, err := os.ReadFile(filepath.Join(root, name))
		check(t, err)
		if !bytes.Equal(got, want) {
			t.Fatal("source changed", name)
		}
	}
}

// Exercise the actual Store transaction, not a mock API: one FILE disappears
// while its registration is still current. The retained track must remain
// usable and the omitted track must not receive a physical asset.
func TestUngroupedCUEPartialConfirmAndVirtualRead(t *testing.T) {
	ctx := t.Context()
	root, data := t.TempDir(), t.TempDir()
	a, err := hex.DecodeString("664c614380000022024c024c0000000000000ac442f0000006e400000000000000000000000000000000fff8701000024b1100000100ffffd197fff8701001024b7a00000200fffe6036fff8701002024bc700000300fffde2d3")
	check(t, err)
	b := append(bytes.Clone(a[:42]), []byte{0x81, 0, 0, 1, 0}...)
	b[4] = 0
	b = append(b, a[42:]...)
	raw := []byte("FILE \"A.flac\" WAVE\nTRACK 01 AUDIO\nINDEX 01 00:00:00\nFILE \"B.flac\" WAVE\nTRACK 02 AUDIO\nINDEX 00 00:00:00\nINDEX 01 00:00:01\n")
	originals := map[string][]byte{"A.flac": a, "B.flac": b, "album.cue": raw}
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
	r, err := s.CreateRelease(ctx, Release{Title: "Partial CUE"})
	check(t, err)
	d, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID})
	check(t, err)
	var targets []CUETrackMapping
	for _, n := range []int64{1, 2} {
		tr, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID, Number: &n})
		check(t, err)
		targets = append(targets, CUETrackMapping{Number: int(n), TrackID: tr.ID})
	}
	req := UngroupedCUEPlanRequest{CUE: byPath["album.cue"], Audio: byPath["A.flac"], AdditionalAudio: []UngroupedSource{byPath["B.flac"]}, Mode: cue.AppendGap, TargetDiscID: d.ID}
	prior, err := s.PreviewUngroupedCUEPlan(ctx, req)
	check(t, err)
	aPath, away := filepath.Join(root, "A.flac"), filepath.Join(t.TempDir(), "A.offline")
	check(t, os.Rename(aPath, away))
	report, err := s.InspectUngroupedCUEAvailability(ctx, UngroupedCUEAvailabilityRequest{Plan: req, CUESHA256: prior.CUESHA256, AudioEvidence: prior.AudioEvidence})
	check(t, err)
	if report.GlobalBlocked || !report.Tracks[0].Blocked || report.Tracks[1].Blocked {
		t.Fatal(report)
	}
	if _, err = s.PreviewUngroupedCUEPlan(ctx, req); err == nil {
		t.Fatal("old full preview accepted")
	}
	partial := req
	partial.ExcludedAudio = []int{0}
	partial.ExpectedCUESHA256 = prior.CUESHA256
	p, err := s.PreviewUngroupedCUEPlan(ctx, partial)
	check(t, err)
	if p.Token == prior.Token || p.AudioEvidence[0].FrameEvidenceSHA256 != "" || p.AudioEvidence[1] != prior.AudioEvidence[1] || p.Samples[0].Confirmable || !p.Samples[1].Confirmable || !reflect.DeepEqual(p.Samples[1], prior.Samples[1]) {
		t.Fatal(p)
	}
	for _, excluded := range [][]int{{0, 1}, {0, 0}, {-1}, {2}} {
		bad := partial
		bad.ExcludedAudio = excluded
		if _, err = s.PreviewUngroupedCUEPlan(ctx, bad); !errors.Is(err, ErrInvalidReleaseData) {
			t.Fatal("bad exclusion accepted", excluded, err)
		}
	}
	bad := partial
	bad.ExpectedCUESHA256 = strings.Repeat("0", 64)
	if _, err = s.PreviewUngroupedCUEPlan(ctx, bad); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("changed global cue accepted", err)
	}
	input := ReviewedArchive{RequestKey: "partial-cue-confirm-0001", Name: "Partial", Sources: []UngroupedSource{req.CUE, req.Audio, req.AdditionalAudio[0]}, CUE: &ReviewedUngroupedCUE{Ack: true, Plan: partial, Token: p.Token, Coverage: "partial", Mappings: targets[1:], Unassociated: []int{1}}}
	assertEmpty := func() {
		t.Helper()
		for _, table := range []string{"archive_member", "archive_creation", "track_asset_link", "cue_confirmation"} {
			var n int
			check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&n))
			if n != 0 {
				t.Fatal("partial failure wrote", table, n)
			}
		}
	}
	reject := func(choice ReviewedUngroupedCUE) {
		t.Helper()
		bad := input
		bad.CUE = &choice
		if _, err := s.ConfirmUngroupedArchive(ctx, bad); err == nil {
			t.Fatal("invalid partial choice accepted", choice)
		}
		assertEmpty()
	}
	for _, mutate := range []func(*ReviewedUngroupedCUE){func(c *ReviewedUngroupedCUE) { c.Ack = false }, func(c *ReviewedUngroupedCUE) { c.Token = prior.Token }, func(c *ReviewedUngroupedCUE) { c.Unassociated = nil }, func(c *ReviewedUngroupedCUE) { c.Unassociated = []int{1, 1} }, func(c *ReviewedUngroupedCUE) { c.Unassociated = []int{1, 2} }, func(c *ReviewedUngroupedCUE) { c.Mappings = targets[:1]; c.Unassociated = []int{2} }, func(c *ReviewedUngroupedCUE) { c.Mappings = nil; c.Unassociated = []int{1, 2} }} {
		c := *input.CUE
		mutate(&c)
		reject(c)
	}
	receipt, err := s.ConfirmUngroupedArchive(ctx, input)
	check(t, err)
	if receipt.CUE == nil || len(receipt.CUE.Mappings) != 1 || receipt.CUE.Mappings[0].Number != 2 || !reflect.DeepEqual(receipt.CUE.Unassociated, []int{1}) || len(receipt.Sources) != 3 || !validPartialCUEReceipt(receipt.CUE.Preview) {
		t.Fatal(receipt)
	}
	if !reflect.DeepEqual(receipt.CUERebindRequirements, []CUERebindRequirement{{CUE: req.CUE, CUESHA256: prior.CUESHA256, Files: []int{0}}}) {
		t.Fatal("partial confirmation must persist the actual exclusion", receipt.CUERebindRequirements)
	}
	omitted, err := s.TrackAssetLinks(ctx, targets[0].TrackID, 0, 100)
	check(t, err)
	if len(omitted) != 0 {
		t.Fatal(omitted)
	}
	selected, err := s.TrackAssetLinks(ctx, targets[1].TrackID, 0, 100)
	check(t, err)
	if len(selected) != 1 || selected[0].ID != receipt.CUE.Mappings[0].LinkID {
		t.Fatal(selected)
	}
	assertVirtual := func() []byte {
		t.Helper()
		snap, err := s.PrepareVirtualSnapshot(ctx, []int64{r.ID})
		check(t, err)
		if snap.Stats().Ready != 1 || len(snap.Files()) != 1 {
			t.Fatal(snap.Stats(), snap.Issues())
		}
		v, err := snap.Open(ctx, snap.Files()[0].Path)
		check(t, err)
		got, err := io.ReadAll(io.NewSectionReader(v, 0, v.Size()))
		check(t, v.Close())
		check(t, err)
		idx, err := flac.BuildFrameIndex(ctx, bytes.NewReader(got), int64(len(got)), 1<<20)
		check(t, err)
		if idx.TotalSamples() != prior.Samples[1].Samples {
			t.Fatal("wrong output samples", idx.TotalSamples())
		}
		return got
	}
	retainedBytes := assertVirtual()
	check(t, s.Close())
	s, err = Open(ctx, data)
	check(t, err)
	replay, err := s.ConfirmUngroupedArchive(ctx, input)
	check(t, err)
	if !reflect.DeepEqual(replay, receipt) {
		t.Fatal("replay differs", replay)
	}
	assertVirtual()
	// A later scan must not turn an explicitly excluded file into a dependency of B.
	_, err = s.Scan(ctx, root, false)
	check(t, err)
	assertVirtual()
	changed := input
	choice := *input.CUE
	choice.Unassociated = []int{2}
	changed.CUE = &choice
	if _, err = s.ConfirmUngroupedArchive(ctx, changed); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("same-key changed disposition accepted", err)
	}
	check(t, os.Rename(away, aPath))
	// A reappearing FILE needs a fresh registered observation, not the old
	// excluded binding. Rebind exactly that FILE and only add the missing track.
	_, err = s.Scan(ctx, root, false)
	check(t, err)
	registered := receipt.CUE.Preview.Request
	inspectionReq := CUEInspectionRequest{ArchiveID: registered.ArchiveID, CUE: registered.CUE, Encoding: registered.Encoding}
	inspection, err := s.InspectCUE(ctx, inspectionReq)
	check(t, err)
	if !reflect.DeepEqual(inspection.RebindRequired, []int{0}) || len(inspection.Files) != 2 {
		t.Fatal("partial receipt lost its pending FILE", inspection)
	}
	// A completed missing-file scan followed by reappearance creates a new
	// original/version. The registered archive must not silently claim it by path.
	if inspection.Files[0].State != "missing" || len(inspection.Files[0].Candidates) != 0 {
		t.Fatal("unregistered reappearance was implicitly authorized", inspection.Files[0])
	}
	current, err := s.ListUngrouped(ctx, 0, "", 0, 100)
	check(t, err)
	var replacement Entry
	for _, f := range current {
		if f.Path == "A.flac" {
			if replacement.ID != 0 {
				t.Fatal("ambiguous replacement fixture", current)
			}
			replacement = f
		}
	}
	if replacement.ID != req.Audio.LocationID || replacement.OriginalFileID == req.Audio.OriginalFileID || replacement.VersionID == req.Audio.VersionID || replacement.ObservationState != "observed_unverified" {
		t.Fatal("expected a new observed identity at the original location", replacement)
	}
	// Use the existing explicit archive-member operation before selecting FILE.
	// No old member or active track relation is deleted or transferred.
	check(t, s.AddMember(ctx, registered.ArchiveID, replacement.OriginalFileID))
	inspection, err = s.InspectCUE(ctx, inspectionReq)
	check(t, err)
	if !reflect.DeepEqual(inspection.RebindRequired, []int{0}) {
		t.Fatal("adding a member bypassed explicit FILE rebind", inspection)
	}
	var bindings []CUEBinding
	for _, f := range inspection.Files {
		if f.State != "exact" || len(f.Candidates) != 1 || f.Candidates[0].State != "candidate" || f.Candidates[0].Match != "exact" {
			t.Fatal("expected a current explicitly selectable source", f)
		}
		bindings = append(bindings, f.Candidates[0].Binding)
	}
	if bindings[1] != registered.AdditionalAudio[0] {
		t.Fatal("independent retained binding changed", bindings[1])
	}
	registered.Audio, registered.AdditionalAudio = bindings[0], bindings[1:]
	registered.ExcludedAudio, registered.ExpectedCUESHA256 = nil, ""
	if _, err := s.PreviewCUE(ctx, registered); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("reappearance must not clear explicit rebind requirement", err)
	}
	registered.ReboundFiles = []int{0}
	full, err := s.PreviewCUE(ctx, registered)
	check(t, err)
	if full.Token == receipt.CUE.Preview.Token || len(full.Tracks) != 2 || !full.Tracks[0].Confirmable || !reflect.DeepEqual(full.Tracks[1], prior.Samples[1]) {
		t.Fatal("fresh plan must preserve independent samples", full)
	}
	archiveLink := receipt.CUE.ArchiveReleaseLinkID
	completion := ReviewedCUE{RequestKey: "partial-cue-completion-0001", Preview: registered, Token: full.Token, Coverage: "partial", ExpectedArchiveLinkID: &archiveLink, ExpectedReleaseID: r.ID, Mappings: targets[:1]}
	// Even an explicit manual target must not replace an already occupied track.
	wrong := completion
	wrong.Mappings = []CUETrackMapping{{Number: 1, TrackID: targets[1].TrackID, ManualCorrespondence: true}}
	if _, err := s.ConfirmCUE(ctx, wrong); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("completion overwrote existing relation", err)
	}
	stillEmpty, err := s.TrackAssetLinks(ctx, targets[0].TrackID, 0, 100)
	check(t, err)
	if len(stillEmpty) != 0 {
		t.Fatal("failed completion wrote missing track", stillEmpty)
	}
	if got := assertVirtual(); !bytes.Equal(got, retainedBytes) {
		t.Fatal("failed completion changed the independent virtual track")
	}
	completed, err := s.ConfirmCUE(ctx, completion)
	check(t, err)
	if completed.ArchiveReleaseLinkID != archiveLink || len(completed.Mappings) != 1 || completed.Mappings[0].TrackID != targets[0].TrackID || len(completed.Mappings[0].AdditionalLinkIDs) != 1 || completed.Coverage != "partial" {
		t.Fatal("only the missing composite track may be added", completed)
	}
	retained, err := s.TrackAssetLinks(ctx, targets[1].TrackID, 0, 100)
	check(t, err)
	if !reflect.DeepEqual(retained, selected) {
		t.Fatal("independent historical relation changed", retained, selected)
	}
	links, err := s.ArchiveReleaseLinks(ctx, r.ID, 0, 100)
	check(t, err)
	if len(links) != 1 || links[0].ID != archiveLink || links[0].Coverage != "partial" || links[0].EndedAt != nil {
		t.Fatal("completion changed archive affiliation", links)
	}
	inspection, err = s.InspectCUE(ctx, inspectionReq)
	check(t, err)
	if len(inspection.RebindRequired) != 0 {
		t.Fatal("actual rebind confirmation did not discharge requirement", inspection)
	}
	check(t, s.Close())
	s, err = Open(ctx, data)
	check(t, err)
	for _, item := range []struct {
		key   string
		count int
	}{{"cue_confirmation", 2}, {"archive_release_link", 1}, {"track_asset_link", 3}} {
		var n int
		check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM "+item.key).Scan(&n))
		if n != item.count {
			t.Fatal("unexpected persisted relation count", item.key, n)
		}
	}
	completedAgain, err := s.ConfirmCUE(ctx, completion)
	check(t, err)
	if !reflect.DeepEqual(completedAgain, completed) {
		t.Fatal("completion replay changed receipt")
	}
	initialAgain, err := s.ConfirmUngroupedArchive(ctx, input)
	check(t, err)
	if !reflect.DeepEqual(initialAgain, receipt) {
		t.Fatal("completion rewrote partial receipt")
	}
	snap, err := s.PrepareVirtualSnapshot(ctx, []int64{r.ID})
	check(t, err)
	if snap.Stats().Ready != 2 || len(snap.Files()) != 2 {
		t.Fatal(snap.Stats(), snap.Issues())
	}
	for _, file := range snap.Files() {
		view, err := snap.Open(ctx, file.Path)
		check(t, err)
		body, err := io.ReadAll(io.NewSectionReader(view, 0, view.Size()))
		check(t, view.Close())
		check(t, err)
		switch file.TrackID {
		case targets[0].TrackID:
			idx, err := flac.BuildFrameIndex(ctx, bytes.NewReader(body), int64(len(body)), 1<<20)
			check(t, err)
			if idx.TotalSamples() != prior.Samples[0].Samples {
				t.Fatal("wrong completed track samples", idx.TotalSamples())
			}
		case targets[1].TrackID:
			if !bytes.Equal(body, retainedBytes) {
				t.Fatal("completion changed independent virtual bytes")
			}
		default:
			t.Fatal("unexpected virtual track", file)
		}
	}
	for name, want := range originals {
		got, err := os.ReadFile(filepath.Join(root, name))
		check(t, err)
		if !bytes.Equal(got, want) {
			t.Fatal("source changed", name)
		}
	}
	t.Log("TF_CUE_PARTIAL_STORE_PASS exact_partition=true offline_primary=true independent_virtual_pcm=true rescan=true replay=true original_unchanged=true")
	t.Log("TF_CUE_PARTIAL_COMPLETION_STORE_PASS explicit_rebind=true missing_only=true retained_relation=true retained_bytes=true restart=true both_receipts=true original_unchanged=true")
}

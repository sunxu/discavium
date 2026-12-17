package archive

import (
	"bytes"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/sunxu/discavium/internal/cue"
)

func TestCompositeCollectionCoverage(t *testing.T) {
	t.Run("member_revoked", func(t *testing.T) { testCompositeCollectionCoverage(t, true) })
	t.Run("verified_content_conflict", func(t *testing.T) { testCompositeCollectionCoverage(t, false) })
}

func testCompositeCollectionCoverage(t *testing.T, revoke bool) {
	t.Helper()
	ctx := t.Context()
	root := t.TempDir()
	a, err := hex.DecodeString("664c614380000022024c024c0000000000000ac442f0000006e400000000000000000000000000000000fff8701000024b1100000100ffffd197fff8701001024b7a00000200fffe6036fff8701002024bc700000300fffde2d3")
	check(t, err)
	b := append(bytes.Clone(a[:42]), []byte{0x81, 0, 0, 1, 0}...)
	b[4] = 0
	b = append(b, a[42:]...)
	raw := []byte("FILE \"A.flac\" WAVE\nTRACK 01 AUDIO\nINDEX 01 00:00:00\nFILE \"B.flac\" WAVE\nTRACK 02 AUDIO\nINDEX 00 00:00:00\nINDEX 01 00:00:01\n")
	original := map[string][]byte{"A.flac": a, "B.flac": b, "album.cue": raw}
	for name, content := range original {
		check(t, os.WriteFile(filepath.Join(root, name), content, 0600))
	}
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	_, err = s.Scan(ctx, root, false)
	check(t, err)
	files, err := s.List(ctx, 0, 100)
	check(t, err)
	g, err := s.CreateGroup(ctx, "复合档案")
	check(t, err)
	for _, f := range files {
		check(t, s.AddMember(ctx, g.ID, f.OriginalFileID))
	}
	members, err := s.Members(ctx, g.ID, 0, 100)
	check(t, err)
	bind := map[string]CUEBinding{}
	for _, f := range files {
		for _, m := range members {
			if m.OriginalFileID == f.OriginalFileID {
				bind[f.Path] = CUEBinding{m.ID, f.ID, f.VersionID}
			}
		}
	}
	r, err := s.CreateRelease(ctx, Release{Title: "复合收藏"})
	check(t, err)
	d, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID})
	check(t, err)
	n := int64(1)
	track, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID, Number: &n})
	check(t, err)
	req := CUEPreviewRequest{ArchiveID: g.ID, TargetDiscID: d.ID, CUE: bind["album.cue"], Audio: bind["A.flac"], AdditionalAudio: []CUEBinding{bind["B.flac"]}, Mode: cue.AppendGap}
	p, err := s.PreviewCUE(ctx, req)
	check(t, err)
	receipt, err := s.ConfirmCUE(ctx, ReviewedCUE{RequestKey: "collection-composite-0001", Preview: req, Token: p.Token, Coverage: "partial", Mappings: []CUETrackMapping{{Number: 1, TrackID: track.ID}}})
	check(t, err)
	if len(receipt.Mappings) != 1 || len(receipt.Mappings[0].AdditionalLinkIDs) != 1 {
		t.Fatal(receipt)
	}
	assertTrackEvidence := func(want string, samples, rate int64) {
		t.Helper()
		epoch := readProjectionTestEpoch(t, s.db, r.ID)
		got, e := s.DiscTrackEvidencePage(ctx, d.ID, 0, 1)
		check(t, e)
		if len(got) != 1 || got[0].ID != track.ID || got[0].SourceState != want || len(got[0].Credits) != 0 {
			t.Fatal("曲目来源登记证据错误", got, want)
		}
		if samples == 0 {
			if got[0].DurationState != "unknown" || got[0].Samples != nil || got[0].Rate != nil {
				t.Fatal("失效来源不得推断时长", got)
			}
		} else if got[0].DurationState != "fixed" || got[0].Samples == nil || *got[0].Samples != samples || got[0].Rate == nil || *got[0].Rate != rate {
			t.Fatal("固定采样时长错误", got, samples, rate)
		}
		next, e := s.DiscTrackEvidencePage(ctx, d.ID, track.ID, 1)
		check(t, e)
		if len(next) != 0 || epoch != readProjectionTestEpoch(t, s.db, r.ID) {
			t.Fatal("分页或只读代际错误", next)
		}
	}
	// 音频来源登记与持有事实分离。
	assertTrackEvidence("registered_covered", p.Tracks[0].Samples, int64(p.Rate))
	independent, err := s.ReleaseIndependentCollectionEvidence(ctx, r.ID, 0, 10)
	check(t, err)
	if len(independent) != 1 || independent[0].EvidenceID != receipt.Mappings[0].LinkID || independent[0].PhysicalLinks != 2 || independent[0].State != "confirmed" || independent[0].CUEConfirmationID == nil {
		t.Fatal("CUE 物理成员未合并为同一明确证据", independent)
	}
	zero := int64(0)
	_, err = s.SetArchiveCollection(ctx, g.ID, CollectionUpdate{SourceKind: "rip", CollectionState: "held", ExpectedRevision: &zero})
	check(t, err)
	assertCoverage := func(covered, held int64) {
		t.Helper()
		epoch := readProjectionTestEpoch(t, s.db, r.ID)
		got, e := s.ReleaseCollection(ctx, r.ID)
		check(t, e)
		if got.CoveredKnownTracks != covered || got.HeldArchives != held || got.KnownTracks != 1 || got.VerifiedCompleteRips != nil {
			t.Fatal("覆盖或收藏口径错误", got)
		}
		individual, e := s.HeldArchiveCoveragePage(ctx, r.ID, 0, 10)
		check(t, e)
		var sum int64
		for _, v := range individual {
			sum += v.CoveredKnownTracks
		}
		if int64(len(individual)) != held || sum != covered || len(individual) == 0 || individual[0].ArchiveID != g.ID || (held == 2 && individual[0].CoveredKnownTracks != 0) {
			t.Fatal("独立档案复合覆盖错误", individual)
		}
		if epoch != readProjectionTestEpoch(t, s.db, r.ID) {
			t.Fatal("只读统计改变代际")
		}
	}
	assertConflict := func(want bool) {
		t.Helper()
		epoch := readProjectionTestEpoch(t, s.db, r.ID)
		got, e := s.QueryReleases(ctx, ReleaseQuery{ID: r.ID, Holding: "held", SourceConflict: true}, 0, 10)
		check(t, e)
		if want && (len(got) != 1 || got[0].ID != r.ID) || !want && len(got) != 0 {
			t.Fatal("冲突筛选错误", got, want)
		}
		if epoch != readProjectionTestEpoch(t, s.db, r.ID) {
			t.Fatal("冲突筛选改变代际")
		}
	}
	assertCoverage(1, 1)
	assertConflict(false)
	epoch := readProjectionTestEpoch(t, s.db, r.ID)
	singleErr := s.EndTrackAsset(ctx, receipt.Mappings[0].AdditionalLinkIDs[0])
	if !errors.Is(singleErr, ErrReleaseConflict) || epoch != readProjectionTestEpoch(t, s.db, r.ID) {
		t.Fatal("单个复合成员解除保护", singleErr)
	}
	if revoke {
		check(t, s.EndMember(ctx, g.ID, bind["B.flac"].MemberID))
	} else {
		binding := bind["B.flac"]
		baseline, e := s.VerifyFile(ctx, binding.LocationID)
		check(t, e)
		if baseline.Outcome != "baseline" {
			t.Fatal(baseline)
		}
		epoch = readProjectionTestEpoch(t, s.db, r.ID)
		path := filepath.Join(root, "B.flac")
		st, e := os.Stat(path)
		check(t, e)
		changed := bytes.Clone(b)
		changed[len(changed)-1] ^= 1
		// 仅在合成测试夹具模拟外部同 stat 改写。
		check(t, os.WriteFile(path, changed, 0600))
		check(t, os.Chtimes(path, st.ModTime(), st.ModTime()))
		conflict, e := s.VerifyFile(ctx, binding.LocationID)
		if !errors.Is(e, ErrContentConflict) || conflict.Outcome != "conflict" {
			t.Fatal("未得到真实冲突", conflict, e)
		}
		check(t, os.WriteFile(path, b, 0600))
		check(t, os.Chtimes(path, st.ModTime(), st.ModTime()))
	}
	assertCoverage(0, 1)
	assertTrackEvidence("needs_review", 0, 0)
	independent, err = s.ReleaseIndependentCollectionEvidence(ctx, r.ID, 0, 10)
	check(t, err)
	if len(independent) != 1 || independent[0].EvidenceID != receipt.Mappings[0].LinkID || independent[0].PhysicalLinks != 2 || independent[0].State != "needs_review" || independent[0].CoveredLinks != 0 {
		t.Fatal("CUE 单物理成员失效未保留同一逻辑证据", independent)
	}
	assertConflict(!revoke)
	if epoch == readProjectionTestEpoch(t, s.db, r.ID) {
		t.Fatal("来源失效未改变代际")
	}

	// 明确结束旧复合关系后，另一独立档案的完整有效关系仍可覆盖同一曲目。
	otherRoot := t.TempDir()
	otherRaw := tagFixture(t, []string{"TITLE=独立来源"})
	otherPath := filepath.Join(otherRoot, "alternate.flac")
	check(t, os.WriteFile(otherPath, otherRaw, 0600))
	_, err = s.Scan(ctx, otherRoot, false)
	check(t, err)
	files, err = s.List(ctx, 0, 100)
	check(t, err)
	var originalID, versionID int64
	for _, f := range files {
		if f.Path == "alternate.flac" {
			originalID, versionID = f.OriginalFileID, f.VersionID
		}
	}
	if originalID == 0 || versionID == 0 {
		t.Fatal("独立来源未扫描")
	}
	other, err := s.CreateGroup(ctx, "独立档案")
	check(t, err)
	check(t, s.AddMember(ctx, other.ID, originalID))
	otherMembers, err := s.Members(ctx, other.ID, 0, 10)
	check(t, err)
	link, err := s.ConfirmArchiveRelease(ctx, other.ID, r.ID, "partial")
	check(t, err)
	// 活动 CUE 关系仍受旧全轨入口保护，不为测试覆盖统计而放宽约束。
	epoch = readProjectionTestEpoch(t, s.db, r.ID)
	if _, err = s.ConfirmTrackAsset(ctx, track.ID, link, otherMembers[0].ID, versionID); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("活动 CUE 关系允许全轨替换", err)
	}
	if epoch != readProjectionTestEpoch(t, s.db, r.ID) {
		t.Fatal("拒绝后的代际变化")
	}
	assertCoverage(0, 1)
	if revoke {
		reopened, err := s.ReopenIndependentCollectionEvidence(ctx, r.ID, independent[0], "composite-evidence-reopen")
		check(t, err)
		if reopened.State != "needs_review" || reopened.ActiveLinks != 0 || reopened.PhysicalLinks != 2 {
			t.Fatal(reopened)
		}
		ended, err := s.ExcludeIndependentCollectionEvidence(ctx, r.ID, reopened, "composite-evidence-exclude-again")
		check(t, err)
		if ended.State != "ended" || ended.PhysicalLinks != 2 {
			t.Fatal(ended)
		}
	} else {
		check(t, s.EndCUECompositeTrack(ctx, receipt.Mappings[0].LinkID))
	}
	assertTrackEvidence("unassociated", 0, 0)
	_, err = s.ConfirmTrackAsset(ctx, track.ID, link, otherMembers[0].ID, versionID)
	check(t, err)
	_, err = s.SetArchiveCollection(ctx, other.ID, CollectionUpdate{SourceKind: "digital", CollectionState: "held", ExpectedRevision: &zero})
	check(t, err)
	assertCoverage(1, 2)
	independent, err = s.ReleaseIndependentCollectionEvidence(ctx, r.ID, 0, 10)
	check(t, err)
	if len(independent) != 2 || independent[0].State != "ended" || independent[0].PhysicalLinks != 2 || independent[1].State != "confirmed" || independent[1].PhysicalLinks != 1 {
		t.Fatal("新独立来源隐藏或复制 CUE 历史", independent)
	}
	detail, err := s.VersionDetail(ctx, versionID)
	check(t, err)
	assertTrackEvidence("registered_covered", int64(detail.Metadata.TotalSamples), int64(detail.Metadata.SampleRate))
	assertConflict(false)
	// The first confirmation of the alternate source is independently undoable;
	// the old CUE evidence remains ended without loss of its physical history.
	firstUndo, err := s.UndoIndependentEvidenceConfirmation(ctx, r.ID, independent[1], "composite-other-undo")
	check(t, err)
	if firstUndo.State != "needs_review" || firstUndo.EvidenceID != independent[1].EvidenceID || firstUndo.ActiveLinks != 0 {
		t.Fatal(firstUndo)
	}
	assertCoverage(0, 2)
	old, err := s.ReleaseIndependentCollectionEvidence(ctx, r.ID, 0, 10)
	check(t, err)
	if len(old) != 2 || old[0].State != "ended" || old[0].EvidenceID != independent[0].EvidenceID {
		t.Fatal(old)
	}
	for name, want := range original {
		got, e := os.ReadFile(filepath.Join(root, name))
		check(t, e)
		if !bytes.Equal(want, got) {
			t.Fatal("原件改变", name)
		}
	}
	got, err := os.ReadFile(otherPath)
	check(t, err)
	if !bytes.Equal(otherRaw, got) {
		t.Fatal("独立原件改变")
	}
	t.Log("V040_COLLECTION_CONFLICT_QUERY_PASS real_conflict=true revoked_distinct=true ended_excluded=true held_independent=true generation_neutral=true")
	t.Log("V050_TRACK_DURATION_PASS composite_receipt=true ordinary_range=true partial_unknown=true ended_unknown=true")
	t.Log("V050_TRACK_EVIDENCE_PASS composite=true partial_rejected=true ended_excluded=true alternate=true holding_independent=true paged=true read_only=true")
	t.Log("V040_COMPOSITE_COLLECTION_PASS complete=true partial_invalid=true alternate_after_explicit_end=true range_guard=true held_preserved=true query_neutral=true source_unchanged=true")
}

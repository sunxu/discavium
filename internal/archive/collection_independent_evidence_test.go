package archive

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestIndependentCollectionEvidenceConcurrentReview(t *testing.T) {
	ctx := t.Context()
	parent := t.TempDir()
	root := filepath.Join(parent, "music")
	check(t, os.Mkdir(root, 0700))
	for _, name := range []string{"one.flac", "two.flac", "three.flac"} {
		check(t, os.WriteFile(filepath.Join(root, name), tagFixture(t, []string{"TITLE=" + name}), 0600))
	}
	before, size, err := sampleSnapshot(root)
	check(t, err)
	dir := t.TempDir()
	s, err := Open(ctx, dir)
	check(t, err)
	defer func() { s.Close() }()
	scan, err := s.Scan(ctx, root, true)
	check(t, err)
	files, err := s.List(ctx, 0, 100)
	check(t, err)
	release, err := s.CreateRelease(ctx, Release{Title: "一首参考轨"})
	check(t, err)
	number := int64(1)
	disc, err := s.CreateDisc(ctx, Disc{ReleaseID: release.ID, Number: &number})
	check(t, err)
	track, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: disc.ID, Number: &number})
	check(t, err)
	var links []int64
	var archives []int64
	var members []int64
	for _, f := range files {
		a, err := s.CreateGroup(ctx, "独立档案")
		check(t, err)
		check(t, s.AddMember(ctx, a.ID, f.OriginalFileID))
		ms, err := s.Members(ctx, a.ID, 0, 100)
		check(t, err)
		al, err := s.ConfirmArchiveRelease(ctx, a.ID, release.ID, "partial")
		check(t, err)
		l, err := s.ConfirmTrackAsset(ctx, track.ID, al, ms[0].ID, f.VersionID)
		check(t, err)
		zero := int64(0)
		_, err = s.SetArchiveCollection(ctx, a.ID, CollectionUpdate{SourceKind: "rip", CollectionState: "held", ExpectedRevision: &zero})
		check(t, err)
		links = append(links, l)
		archives = append(archives, a.ID)
		members = append(members, ms[0].ID)
	}
	check(t, s.EndMember(ctx, archives[0], members[0]))
	check(t, s.EndMember(ctx, archives[1], members[1]))
	collection, err := s.ReleaseCollection(ctx, release.ID)
	check(t, err)
	if collection.KnownTracks != 1 || collection.CoveredKnownTracks != 1 {
		t.Fatal("独立覆盖应保持", collection)
	}
	state, err := s.ReleaseCollectionState(ctx, release.ID)
	check(t, err)
	if state.State != "held_unknown" || state.ReviewEvidence != 2 || state.ReferenceTracks != nil {
		t.Fatal("无完整参考不得宣称完整收藏，且保留独立待核查", state)
	}
	preview, err := s.PreviewCollectionReference(ctx, release.ID)
	check(t, err)
	_, err = s.ConfirmCollectionReference(ctx, release.ID, CollectionReferenceRequest{RequestKey: "v090-independent-reference", Token: preview.Token, Confirmed: true})
	check(t, err)
	state, err = s.ReleaseCollectionState(ctx, release.ID)
	check(t, err)
	if state.State != "complete" || state.ReviewEvidence != 2 || state.CoveredTracks == nil || *state.CoveredTracks != 1 {
		t.Fatal("有效参考及独立覆盖未同时保持", state)
	}
	rows, err := s.ReleaseIndependentCollectionEvidence(ctx, release.ID, 0, 10)
	check(t, err)
	if len(rows) != 3 || rows[0].EvidenceID != links[0] || rows[1].EvidenceID != links[1] || rows[2].EvidenceID != links[2] ||
		rows[0].State != "needs_review" || rows[1].State != "needs_review" || rows[2].State != "confirmed" {
		t.Fatal("完整覆盖隐藏其他独立未决证据", rows)
	}
	first, err := s.ReleaseIndependentCollectionEvidence(ctx, release.ID, 0, 1)
	check(t, err)
	rest, err := s.ReleaseIndependentCollectionEvidence(ctx, release.ID, first[0].EvidenceID, 2)
	check(t, err)
	if !reflect.DeepEqual(append(first, rest...), rows) {
		t.Fatal("独立证据分页不稳定")
	}
	offline := filepath.Join(parent, "offline")
	check(t, os.Rename(root, offline))
	if _, err = s.ScanRegistered(ctx, scan.StorageID, false); err == nil {
		t.Fatal("离线扫描意外成功")
	}
	off, err := s.ReleaseIndependentCollectionEvidence(ctx, release.ID, 0, 10)
	check(t, err)
	if !reflect.DeepEqual(rows, off) {
		t.Fatal("离线改变独立证据", rows, off)
	}
	stale := rows[0]
	stale.CoveredLinks++
	if _, err = s.ExcludeIndependentCollectionEvidence(ctx, release.ID, stale, "stale-evidence-request"); err != ErrReleaseConflict {
		t.Fatal("陈旧证据未拒绝", err)
	}
	if _, err = s.ExcludeIndependentCollectionEvidence(ctx, release.ID, rows[2], "valid-evidence-request"); err != ErrInvalidReleaseData {
		t.Fatal("有效证据不应被排除", err)
	}
	firstReceipt, err := s.ExcludeIndependentCollectionEvidence(ctx, release.ID, rows[0], "pending-evidence-request")
	check(t, err)
	check(t, s.Close())
	s, err = Open(ctx, dir)
	check(t, err)
	replay, err := s.ExcludeIndependentCollectionEvidence(ctx, release.ID, rows[0], "pending-evidence-request")
	check(t, err)
	if !reflect.DeepEqual(firstReceipt, replay) {
		t.Fatal("重启后回执不同", firstReceipt, replay)
	}
	if _, err = s.ExcludeIndependentCollectionEvidence(ctx, release.ID, rows[1], "pending-evidence-request"); err != ErrReleaseConflict {
		t.Fatal("相同请求键改变证据", err)
	}
	if _, err = s.ExcludeIndependentCollectionEvidence(ctx, release.ID, rows[0], "other-evidence-request"); err != ErrReleaseConflict {
		t.Fatal("另一请求冒充已完成", err)
	}
	out, err := s.ReleaseIndependentCollectionEvidence(ctx, release.ID, 0, 10)
	check(t, err)
	if len(out) != 3 || out[0].State != "ended" || out[1].State != "needs_review" || out[2].State != "confirmed" {
		t.Fatal("解除一项影响独立证据", out)
	}
	state, err = s.ReleaseCollectionState(ctx, release.ID)
	check(t, err)
	if state.State != "complete" || state.ReviewEvidence != 1 {
		t.Fatal("解除单个证据不改变其他待核查或完整收藏", state)
	}
	if !out[0].CanReopen {
		t.Fatal("明确排除后应可重核", out[0])
	}
	reopened, err := s.ReopenIndependentCollectionEvidence(ctx, release.ID, out[0], "reopen-evidence-request")
	check(t, err)
	if reopened.EvidenceID != out[0].EvidenceID || reopened.State != "needs_review" || reopened.ActiveLinks != 0 || reopened.CoveredLinks != 0 {
		t.Fatal("重核不得恢复音频关联", reopened)
	}
	replayReopen, err := s.ReopenIndependentCollectionEvidence(ctx, release.ID, out[0], "reopen-evidence-request")
	check(t, err)
	if !reflect.DeepEqual(reopened, replayReopen) {
		t.Fatal(reopened, replayReopen)
	}
	state, err = s.ReleaseCollectionState(ctx, release.ID)
	check(t, err)
	if state.State != "complete" || state.ReviewEvidence != 2 {
		t.Fatal("完整收藏与两个待核查应并存", state)
	}
	excludedAgain, err := s.ExcludeIndependentCollectionEvidence(ctx, release.ID, reopened, "exclude-again-evidence-request")
	check(t, err)
	if excludedAgain.State != "ended" || excludedAgain.EvidenceID != out[0].EvidenceID {
		t.Fatal(excludedAgain)
	}
	// Even when the visible ended state repeats, an old preview cannot be used
	// as a new operation. Replaying its original request key remains safe.
	if _, err = s.ReopenIndependentCollectionEvidence(ctx, release.ID, out[0], "old-ended-new-request"); err != ErrReleaseConflict {
		t.Fatal("同状态的历史预览被错误接受", err)
	}
	reopenedAgain, err := s.ReopenIndependentCollectionEvidence(ctx, release.ID, excludedAgain, "reopen-again-evidence-request")
	check(t, err)
	if _, err = s.ExcludeIndependentCollectionEvidence(ctx, release.ID, reopened, "old-reopened-new-request"); err != ErrReleaseConflict {
		t.Fatal("同状态的历史预览被错误接受", err)
	}
	if oldReplay, err := s.ReopenIndependentCollectionEvidence(ctx, release.ID, out[0], "reopen-evidence-request"); err != nil || !reflect.DeepEqual(oldReplay, reopened) {
		t.Fatal("历史请求重放必须保持原始回执", oldReplay, err)
	}
	_, err = s.ExcludeIndependentCollectionEvidence(ctx, release.ID, reopenedAgain, "exclude-third-evidence-request")
	check(t, err)
	history, err := s.EvidenceReviewHistory(ctx, release.ID, out[0].EvidenceID)
	check(t, err)
	if len(history) != 5 || history[0].Action != "exclude" || history[1].Action != "reopen" || history[2].Action != "exclude" ||
		history[0].Before.State != "needs_review" || history[0].After.State != "ended" || history[0].Before.ReviewRevision != history[1].ID || history[0].After.ReviewRevision != history[0].ID || history[4].Before.ActiveLinks != 1 || history[4].After.ActiveLinks != 0 {
		t.Fatal(history)
	}
	check(t, s.Close())
	s, err = Open(ctx, dir)
	check(t, err)
	afterRestart, err := s.ReleaseIndependentCollectionEvidence(ctx, release.ID, 0, 10)
	check(t, err)
	if afterRestart[0].State != "ended" || afterRestart[1].State != "needs_review" {
		t.Fatal(afterRestart)
	}
	after, afterSize, err := sampleSnapshot(offline)
	check(t, err)
	if size != afterSize || !reflect.DeepEqual(before, after) {
		t.Fatal("原件字节变化")
	}
	t.Log("V090_INDEPENDENT_EVIDENCE_PASS separate_pending=true simultaneous_coverage=true targeted_end=true offline_neutral=true no_original_write=true")
}

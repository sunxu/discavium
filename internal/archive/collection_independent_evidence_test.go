package archive

import (
	"fmt"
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
	// Pending-filter pages must not return the ended or confirmed records.
	pending, err := s.ReleaseIndependentCollectionEvidencePage(ctx, release.ID, 0, 1, true)
	check(t, err)
	if len(pending) != 1 || pending[0].EvidenceID != links[1] {
		t.Fatal("待核查分页漏项或返回无关证据", pending)
	}
	targetKey := fmt.Sprintf("r:%d", release.ID)
	yes := true
	intent, err := s.PreviewManualTargets(ctx, ManualTargetChange{Keys: []string{targetKey}, Enable: &yes})
	check(t, err)
	_, err = s.ConfirmManualTargets(ctx, intent.Change, intent.EvidenceKey, "v090-evidence-undo-target")
	check(t, err)
	goal, err := s.CollectionTarget(ctx, targetKey)
	check(t, err)
	if goal.Status != "achieved" || goal.ReviewEvidence != 1 || !goal.Manual {
		t.Fatal("完整覆盖与其他待核查不能互相覆盖", goal)
	}
	confirmed := afterRestart[2]
	if !confirmed.CanUndoConfirmation || confirmed.CanUndoRecheck {
		t.Fatal("首次确认也须能定向撤销", confirmed)
	}
	epoch := readProjectionTestEpoch(t, s.db, release.ID)
	undone, err := s.UndoIndependentEvidenceConfirmation(ctx, release.ID, confirmed, "undo-first-confirmation-request")
	check(t, err)
	if undone.EvidenceID != confirmed.EvidenceID || undone.State != "needs_review" || undone.ActiveLinks != 0 || !undone.CanReopen || undone.CanUndoConfirmation {
		t.Fatal(undone)
	}
	if readProjectionTestEpoch(t, s.db, release.ID).global <= epoch.global {
		t.Fatal("撤销真实关系必须使旧投影失效")
	}
	state, err = s.ReleaseCollectionState(ctx, release.ID)
	check(t, err)
	if state.CoveredTracks == nil || *state.CoveredTracks != 0 || state.ReviewEvidence != 2 || state.HeldArchives != 3 {
		t.Fatal("撤销确认不能抹去其他待核查或持有事实", state)
	}
	goal, err = s.CollectionTarget(ctx, targetKey)
	check(t, err)
	if goal.Status != "review" || goal.ReviewEvidence != 2 || !goal.Manual {
		t.Fatal("撤销独立覆盖后应恢复该愿望的待核查状态，不能移除意愿", goal)
	}
	afterUndo, err := s.ReleaseIndependentCollectionEvidence(ctx, release.ID, 0, 10)
	check(t, err)
	if !reflect.DeepEqual(afterUndo[:2], afterRestart[:2]) {
		t.Fatal("定向撤销修改非选中证据", afterUndo)
	}
	pending2, err := s.ReleaseIndependentCollectionEvidencePage(ctx, release.ID, pending[0].EvidenceID, 1, true)
	check(t, err)
	if len(pending2) != 1 || !reflect.DeepEqual(pending2[0], undone) {
		t.Fatal("待核查分页与当前状态不一致", pending2)
	}
	check(t, s.Close())
	s, err = Open(ctx, dir)
	check(t, err)
	replayedUndo, err := s.UndoIndependentEvidenceConfirmation(ctx, release.ID, confirmed, "undo-first-confirmation-request")
	check(t, err)
	if !reflect.DeepEqual(replayedUndo, undone) {
		t.Fatal("重启后首次确认撤销回执变化", replayedUndo)
	}
	if _, err = s.UndoIndependentEvidenceConfirmation(ctx, release.ID, confirmed, "undo-first-new-request"); err != ErrReleaseConflict {
		t.Fatal("陈旧首次确认撤销被接受", err)
	}
	undoHistory, err := s.EvidenceReviewHistory(ctx, release.ID, confirmed.EvidenceID)
	check(t, err)
	if len(undoHistory) != 1 || undoHistory[0].Action != "undo" || !reflect.DeepEqual(undoHistory[0].Before, confirmed) || !reflect.DeepEqual(undoHistory[0].After, undone) {
		t.Fatal(undoHistory)
	}
	t.Log("V090_FIRST_CONFIRMATION_UNDO_PASS exact_evidence=true pending_page=true restart_replay=true other_evidence_preserved=true holding_preserved=true")
	after, afterSize, err := sampleSnapshot(offline)
	check(t, err)
	if size != afterSize || !reflect.DeepEqual(before, after) {
		t.Fatal("原件字节变化")
	}
	t.Log("V090_INDEPENDENT_EVIDENCE_PASS separate_pending=true simultaneous_coverage=true targeted_end=true offline_neutral=true no_original_write=true")
}

func TestRecheckIndependentLocalEvidenceSameIdentity(t *testing.T) {
	ctx := t.Context()
	root, dir := t.TempDir(), t.TempDir()
	raw := tagFixture(t, []string{"ALBUM=Album", "TITLE=First", "DISCNUMBER=1", "TRACKNUMBER=1"})
	check(t, os.WriteFile(filepath.Join(root, "a.flac"), raw, 0600))
	s, err := Open(ctx, dir)
	check(t, err)
	defer func() { s.Close() }()
	_, err = s.Scan(ctx, root, true)
	check(t, err)
	files, err := s.List(ctx, 0, 10)
	check(t, err)
	a, err := s.CreateGroup(ctx, "source")
	check(t, err)
	check(t, s.AddMember(ctx, a.ID, files[0].OriginalFileID))
	members, err := s.Members(ctx, a.ID, 0, 10)
	check(t, err)
	r, err := s.CreateRelease(ctx, Release{Title: "Album"})
	check(t, err)
	one := int64(1)
	d, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID, Number: &one})
	check(t, err)
	title := "First"
	track, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID, Number: &one, Title: &title})
	check(t, err)
	link, err := s.ConfirmArchiveRelease(ctx, a.ID, r.ID, "partial")
	check(t, err)
	oldAnchor, err := s.ConfirmTrackAsset(ctx, track.ID, link, members[0].ID, files[0].VersionID)
	check(t, err)
	check(t, s.EndMember(ctx, a.ID, members[0].ID))
	rows, err := s.ReleaseIndependentCollectionEvidence(ctx, r.ID, 0, 10)
	check(t, err)
	if rows[0].State != "needs_review" || rows[0].ActiveLinks != 1 {
		t.Fatal(rows)
	}
	// Start a targeted review of the already invalid relation; do not mark it
	// rejected just to make it eligible for actual source review.
	reopened, err := s.ReopenIndependentCollectionEvidence(ctx, r.ID, rows[0], "recheck-local-reopen")
	check(t, err)
	if reopened.EvidenceID != oldAnchor || reopened.State != "needs_review" || reopened.ActiveLinks != 0 || !reopened.CanReopen {
		t.Fatal(reopened)
	}
	if _, err = s.ReopenIndependentCollectionEvidence(ctx, r.ID, rows[0], "recheck-stale-start"); err != ErrReleaseConflict {
		t.Fatal("陈旧已失效关系重新核查被接受", err)
	}
	check(t, s.AddMember(ctx, a.ID, files[0].OriginalFileID))
	members, err = s.Members(ctx, a.ID, 0, 10)
	check(t, err)
	var source TagSource
	for _, m := range members {
		if m.EndedAt == nil {
			source = TagSource{MemberID: m.ID, VersionID: files[0].VersionID}
		}
	}
	p, err := s.LocalReleaseCandidatesQuery(ctx, a.ID, []TagSource{source}, ReleaseQuery{ID: r.ID})
	check(t, err)
	if len(p.Candidates) != 1 {
		t.Fatal(p)
	}
	q := ReviewedLocalMatch{RequestKey: "recheck-local-real-confirm", ReleaseID: r.ID, EvidenceKey: p.Candidates[0].EvidenceKey, Coverage: "partial", Sources: []TagSource{source}, Mappings: []ReviewedLocalTrack{{TagSource: source, TrackID: track.ID}}, ExpectedArchiveLinkID: &link, Recheck: &reopened}
	forged := q
	bad := reopened
	bad.ReviewRevision--
	forged.Recheck = &bad
	forged.RequestKey = "recheck-local-stale-confirm"
	if _, err = s.ConfirmLocalMatch(ctx, a.ID, forged); err != ErrReleaseConflict {
		t.Fatal("陈旧重新核查被接受", err)
	}
	beforeRecheck := readProjectionTestEpoch(t, s.db, r.ID)
	receipt, err := s.ConfirmLocalMatch(ctx, a.ID, q)
	check(t, err)
	if receipt.RecheckedEvidence == nil || receipt.RecheckedEvidence.EvidenceID != oldAnchor || receipt.RecheckedEvidence.CurrentAnchorID == oldAnchor || receipt.RecheckedEvidence.State != "confirmed" {
		t.Fatal(receipt)
	}
	if readProjectionTestEpoch(t, s.db, r.ID).global <= beforeRecheck.global {
		t.Fatal("实际新音源关联必须使旧投影失效")
	}
	rows, err = s.ReleaseIndependentCollectionEvidence(ctx, r.ID, 0, 10)
	check(t, err)
	if len(rows) != 1 || !reflect.DeepEqual(rows[0], *receipt.RecheckedEvidence) {
		t.Fatal("同一证据不应重复计入", rows)
	}
	state, err := s.ReleaseCollectionState(ctx, r.ID)
	check(t, err)
	if state.ReviewEvidence != 0 {
		t.Fatal(state)
	}
	history, err := s.EvidenceReviewHistory(ctx, r.ID, oldAnchor)
	check(t, err)
	if len(history) != 2 || history[0].Action != "recheck" || history[0].Before.CurrentAnchorID != oldAnchor || history[0].After.CurrentAnchorID != receipt.Mappings[0].LinkID {
		t.Fatal(history)
	}
	check(t, s.Close())
	s, err = Open(ctx, dir)
	check(t, err)
	again, err := s.ConfirmLocalMatch(ctx, a.ID, q)
	check(t, err)
	if !reflect.DeepEqual(receipt, again) {
		t.Fatal("重启回执变化", again)
	}
	if _, err = s.ConfirmLocalMatch(ctx, a.ID, forged); err != ErrReleaseConflict {
		t.Fatal(err)
	}
	if !receipt.RecheckedEvidence.CanUndoRecheck {
		t.Fatal("确认结果不得失去撤销入口")
	}
	beforeUndo := readProjectionTestEpoch(t, s.db, r.ID)
	undone, err := s.UndoIndependentEvidenceRecheck(ctx, r.ID, *receipt.RecheckedEvidence, "recheck-local-undo")
	check(t, err)
	if undone.EvidenceID != oldAnchor || undone.State != "needs_review" || undone.ActiveLinks != 0 || undone.CanUndoRecheck {
		t.Fatal(undone)
	}
	if readProjectionTestEpoch(t, s.db, r.ID).global <= beforeUndo.global {
		t.Fatal("撤销实际音源关联必须使旧投影失效")
	}
	undoReplay, err := s.UndoIndependentEvidenceRecheck(ctx, r.ID, *receipt.RecheckedEvidence, "recheck-local-undo")
	check(t, err)
	if !reflect.DeepEqual(undone, undoReplay) {
		t.Fatal(undoReplay)
	}
	if _, err = s.UndoIndependentEvidenceRecheck(ctx, r.ID, *receipt.RecheckedEvidence, "recheck-local-undo-again"); err != ErrReleaseConflict {
		t.Fatal(err)
	}
	// An old confirmation replay is receipt-only; it cannot restore its ended link.
	again, err = s.ConfirmLocalMatch(ctx, a.ID, q)
	check(t, err)
	if !reflect.DeepEqual(again, receipt) {
		t.Fatal(again)
	}
	rows, err = s.ReleaseIndependentCollectionEvidence(ctx, r.ID, 0, 10)
	check(t, err)
	if len(rows) != 1 || !reflect.DeepEqual(rows[0], undone) {
		t.Fatal(rows)
	}
	state, err = s.ReleaseCollectionState(ctx, r.ID)
	check(t, err)
	if state.ReviewEvidence != 1 {
		t.Fatal(state)
	}
	// Pending independent evidence outside a known scope is still not merely metadata.
	artist, err := s.CreateLocalManagedArtist(ctx, LocalManagedArtistRequest{Name: "待核查艺术家", ProfileID: 1})
	check(t, err)
	empty, err := s.CreateLocalManagedArtist(ctx, LocalManagedArtistRequest{Name: "仅资料艺术家", ProfileID: 1})
	check(t, err)
	check(t, s.SetReleaseCredits(ctx, r.ID, []ArtistCredit{{ArtistID: artist.ID, CreditedName: "待核查艺术家"}}))
	workspace, err := s.ArtistWorkspace(ctx, artist.ID, "all", "", 0, 10)
	check(t, err)
	if workspace.Counts["needs_review"] != 0 || workspace.Counts["local_held"] != 0 || workspace.Counts["outside"] != 1 || len(workspace.Items) != 1 || workspace.Items[0].State != "needs_review" {
		t.Fatal("未知范围的待核查证据不得计为已收藏或范围内缺失", workspace)
	}
	metadata, err := s.ManagedArtistList(ctx, "", "metadata", "name", 0, 10)
	check(t, err)
	if len(metadata) != 1 || metadata[0].ID != empty.ID {
		t.Fatal("仅资料筛选不得包含待核查艺术家", metadata)
	}
	held, err := s.ManagedArtistList(ctx, "", "held", "name", 0, 10)
	check(t, err)
	if len(held) != 0 {
		t.Fatal("待核查证据不等于实际收藏", held)
	}
	p, err = s.LocalReleaseCandidatesQuery(ctx, a.ID, []TagSource{source}, ReleaseQuery{ID: r.ID})
	check(t, err)
	q2 := q
	q2.RequestKey = "recheck-local-second-confirm"
	q2.EvidenceKey = p.Candidates[0].EvidenceKey
	q2.Recheck = &undone
	second, err := s.ConfirmLocalMatch(ctx, a.ID, q2)
	check(t, err)
	if second.RecheckedEvidence.EvidenceID != oldAnchor || second.RecheckedEvidence.CurrentAnchorID == receipt.RecheckedEvidence.CurrentAnchorID {
		t.Fatal(second)
	}
	rows, err = s.ReleaseIndependentCollectionEvidence(ctx, r.ID, 0, 10)
	check(t, err)
	if len(rows) != 1 || rows[0].State != "confirmed" {
		t.Fatal(rows)
	}
	history, err = s.EvidenceReviewHistory(ctx, r.ID, oldAnchor)
	check(t, err)
	if len(history) != 4 || history[0].Action != "recheck" || history[1].Action != "undo" || history[1].After.State != "needs_review" {
		t.Fatal(history)
	}
	after, err := os.ReadFile(filepath.Join(root, "a.flac"))
	check(t, err)
	if !reflect.DeepEqual(after, raw) {
		t.Fatal("原件变化")
	}
	backupDir, backupManifest, err := s.CreateBackup(ctx)
	check(t, err)
	restoredDir, err := RestoreBackup(ctx, backupDir, t.TempDir())
	check(t, err)
	restored, err := Open(ctx, restoredDir)
	check(t, err)
	defer restored.Close()
	restoredRows, err := restored.ReleaseIndependentCollectionEvidence(ctx, r.ID, 0, 10)
	check(t, err)
	restoredHistory, err := restored.EvidenceReviewHistory(ctx, r.ID, oldAnchor)
	check(t, err)
	restoredReceipt, err := restored.ConfirmLocalMatch(ctx, a.ID, q2)
	check(t, err)
	verified, err := VerifyBackup(ctx, backupDir)
	check(t, err)
	afterRestore, err := os.ReadFile(filepath.Join(root, "a.flac"))
	check(t, err)
	if !reflect.DeepEqual(rows, restoredRows) || !reflect.DeepEqual(history, restoredHistory) || !reflect.DeepEqual(second, restoredReceipt) || verified != backupManifest || !reflect.DeepEqual(raw, afterRestore) {
		t.Fatal("同代恢复改变证据、确认回执、备份或原件")
	}
	t.Log("V090_EVIDENCE_BACKUP_RESTORE_PASS stable_identity=true history=true frozen_receipt=true backup_unchanged=true original_unchanged=true")
	t.Log("V090_LOCAL_RECHECK_IDENTITY_PASS direct_invalid_review=true same_id=true new_link=true no_duplicate=true replay_restart=true stale_rejected=true undo=true second_recheck=true original_unchanged=true")
}

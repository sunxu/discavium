package archive

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestCollectionFacts(t *testing.T) {
	ctx := context.Background()
	parent := t.TempDir()
	root := filepath.Join(parent, "music")
	check(t, os.Mkdir(root, 0700))
	for _, name := range []string{"one.flac", "two.flac"} {
		check(t, os.WriteFile(filepath.Join(root, name), tagFixture(t, []string{"TITLE=" + name}), 0600))
	}
	before, size, err := sampleSnapshot(root)
	check(t, err)
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	scan, err := s.Scan(ctx, root, true)
	check(t, err)
	files, err := s.List(ctx, 0, 100)
	check(t, err)
	r, err := s.CreateRelease(ctx, Release{Title: "album"})
	check(t, err)
	discNumber := int64(1)
	d, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID, Number: &discNumber})
	check(t, err)
	ids := make([]int64, 0, 2)
	trackIDs := make([]int64, 0, 2)
	for i, f := range files {
		g, err := s.CreateGroup(ctx, "independent archive")
		check(t, err)
		ids = append(ids, g.ID)
		check(t, s.AddMember(ctx, g.ID, f.OriginalFileID))
		members, err := s.Members(ctx, g.ID, 0, 100)
		check(t, err)
		a, err := s.ConfirmArchiveRelease(ctx, g.ID, r.ID, "partial")
		check(t, err)
		number := int64(i + 1)
		track, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID, Number: &number})
		check(t, err)
		trackIDs = append(trackIDs, track.ID)
		_, err = s.ConfirmTrackAsset(ctx, track.ID, a, members[0].ID, f.VersionID)
		check(t, err)
	}
	assertUnassociatedTrack := func(want bool) {
		t.Helper()
		epoch := readProjectionTestEpoch(t, s.db, r.ID)
		got, err := s.QueryReleases(ctx, ReleaseQuery{ID: r.ID, UnassociatedTrack: true}, 0, 1)
		check(t, err)
		if want && (len(got) != 1 || got[0].ID != r.ID) || !want && len(got) != 0 || epoch != readProjectionTestEpoch(t, s.db, r.ID) {
			t.Fatal("缺活动音频关联查询错误", got, want)
		}
	}
	assertUnassociatedTrack(false)
	v, err := s.ReleaseCollection(ctx, r.ID)
	check(t, err)
	if v.HeldArchives != 0 || v.KnownTracks != 2 || v.CoveredKnownTracks != 0 {
		t.Fatal("归属或音频关联自动增加收藏", v)
	}
	zero := int64(0)
	var last ArchiveCollection
	for _, id := range ids {
		input := CollectionUpdate{SourceKind: "rip", CollectionState: "held", ExpectedRevision: &zero}
		last, err = s.SetArchiveCollection(ctx, id, input)
		check(t, err)
		again, err := s.SetArchiveCollection(ctx, id, input)
		check(t, err)
		if again != last {
			t.Fatal("重复确认产生历史")
		}
		history, err := s.CollectionChanges(ctx, id, 0, 100)
		check(t, err)
		if len(history) != 1 || history[0].PreviousState != "unknown" || history[0].PreviousSourceKind != "unknown" {
			t.Fatal("首次人工来源历史错误")
		}
	}
	v, err = s.ReleaseCollection(ctx, r.ID)
	check(t, err)
	if v.HeldRipArchives != 2 || v.CoveredKnownTracks != 2 || v.DeclaredWholeRips != 0 || v.VerifiedCompleteRips != nil {
		t.Fatal("两份部分档案被误认完整原抓", v)
	}
	individual, err := s.HeldArchiveCoveragePage(ctx, r.ID, 0, 1)
	check(t, err)
	if len(individual) != 1 || individual[0].ArchiveID != ids[0] || individual[0].CoveredKnownTracks != 1 || individual[0].DeclaredCoverage != "partial" {
		t.Fatal("首个独立档案覆盖错误", individual)
	}
	next, err := s.HeldArchiveCoveragePage(ctx, r.ID, individual[0].ArchiveID, 1)
	check(t, err)
	if len(next) != 1 || next[0].ArchiveID != ids[1] || next[0].CoveredKnownTracks != 1 {
		t.Fatal("档案分页或跨档案误计", next)
	}
	individual = append(individual, next...)
	refStatus, err := s.CollectionReferenceStatus(ctx, r.ID)
	check(t, err)
	if refStatus.State != "unknown" || refStatus.CoveredTracks != nil || refStatus.CompleteArchives != nil {
		t.Fatal("未确认参考却产生分母", refStatus)
	}
	preview, err := s.PreviewCollectionReference(ctx, r.ID)
	check(t, err)
	if len(preview.Tracks) != 2 || preview.PriorRevision != 0 {
		t.Fatal(preview)
	}
	input := CollectionReferenceRequest{RequestKey: "collection-reference-fixture", Token: preview.Token}
	if _, err = s.ConfirmCollectionReference(ctx, r.ID, input); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("没有明确确认", err)
	}
	input.Confirmed = true
	track, err := s.ReleaseTrack(ctx, trackIDs[0])
	check(t, err)
	title := "reviewed title"
	track.Title = &title
	check(t, s.UpdateReleaseTrack(ctx, track))
	if _, err = s.ConfirmCollectionReference(ctx, r.ID, input); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("陈旧审核被接受", err)
	}
	preview, err = s.PreviewCollectionReference(ctx, r.ID)
	check(t, err)
	input.Token = preview.Token
	receipt, err := s.ConfirmCollectionReference(ctx, r.ID, input)
	check(t, err)
	replay, err := s.ConfirmCollectionReference(ctx, r.ID, input)
	check(t, err)
	if !reflect.DeepEqual(receipt, replay) || receipt.Source != "manual_release_review" {
		t.Fatal("重放产生新修订", receipt, replay)
	}
	refStatus, err = s.CollectionReferenceStatus(ctx, r.ID)
	check(t, err)
	if refStatus.State != "confirmed" || refStatus.CoveredTracks == nil || *refStatus.CoveredTracks != 2 || refStatus.CompleteArchives == nil || *refStatus.CompleteArchives != 0 {
		t.Fatal("并集覆盖被误认为独立档案完整", refStatus)
	}
	summary, err := s.CollectionSummary(ctx)
	check(t, err)
	if summary.HeldAssociatedReleases != 1 || len(summary.ArchiveCounts) != 1 || summary.ArchiveCounts[0].Archives != 2 {
		t.Fatal("发行或档案去重口径错误", summary)
	}
	// 离线不取消收藏及已确认固定来源；不把已确认覆盖解释为可播放。
	offline := filepath.Join(parent, "offline")
	check(t, os.Rename(root, offline))
	if _, err = s.ScanRegistered(ctx, scan.StorageID, false); err == nil {
		t.Fatal("离线扫描成功")
	}
	assertUnassociatedTrack(false)
	off, err := s.ReleaseCollection(ctx, r.ID)
	check(t, err)
	if off != v {
		t.Fatal("离线改变收藏事实", off)
	}
	offIndividual, err := s.HeldArchiveCoveragePage(ctx, r.ID, 0, 10)
	check(t, err)
	if !reflect.DeepEqual(offIndividual, individual) {
		t.Fatal("离线改变独立档案覆盖事实", offIndividual)
	}
	check(t, os.Rename(offline, root))
	_, err = s.ScanRegistered(ctx, scan.StorageID, false)
	check(t, err)
	if _, err = s.SetArchiveCollection(ctx, last.ArchiveID, CollectionUpdate{SourceKind: "digital", CollectionState: "held", ExpectedRevision: &zero}); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("陈旧修正被接受", err)
	}
	changed, err := s.SetArchiveCollection(ctx, last.ArchiveID, CollectionUpdate{SourceKind: "digital", CollectionState: "former", ExpectedRevision: &last.Revision})
	check(t, err)
	if changed.Revision <= last.Revision {
		t.Fatal("修正未留历史")
	}
	v, err = s.ReleaseCollection(ctx, r.ID)
	check(t, err)
	if v.HeldArchives != 1 || v.CoveredKnownTracks != 1 {
		t.Fatal("历史持有被计入当前收藏", v)
	}
	remaining, err := s.HeldArchiveCoveragePage(ctx, r.ID, 0, 10)
	check(t, err)
	if len(remaining) != 1 || remaining[0] != individual[0] {
		t.Fatal("曾持有档案被计入", remaining)
	}
	after, afterSize, err := sampleSnapshot(root)
	check(t, err)
	if afterSize != size || len(after) != len(before) {
		t.Fatal("原件变化")
	}
	for path, h := range before {
		if after[path] != h {
			t.Fatal("原件变化")
		}
	}
	refStatus, err = s.CollectionReferenceStatus(ctx, r.ID)
	check(t, err)
	if refStatus.State != "confirmed" || refStatus.CoveredTracks == nil || refStatus.CompleteArchives == nil || *refStatus.CoveredTracks != 1 || *refStatus.CompleteArchives != 0 {
		t.Fatal("曾持有档案被计入参考覆盖", refStatus)
	}
	// 单档案同时覆盖两条既有目标；仍不宣称独立物理副本、故障域或完整原抓。
	full, err := s.CreateGroup(ctx, "complete reference coverage")
	check(t, err)
	link, err := s.ConfirmArchiveRelease(ctx, full.ID, r.ID, "whole")
	check(t, err)
	for i, f := range files {
		check(t, s.AddMember(ctx, full.ID, f.OriginalFileID))
		members, err := s.Members(ctx, full.ID, 0, 100)
		check(t, err)
		var memberID int64
		for _, m := range members {
			if m.OriginalFileID == f.OriginalFileID {
				memberID = m.ID
			}
		}
		_, err = s.ConfirmTrackAsset(ctx, trackIDs[i], link, memberID, f.VersionID)
		check(t, err)
	}
	_, err = s.SetArchiveCollection(ctx, full.ID, CollectionUpdate{SourceKind: "rip", CollectionState: "held", ExpectedRevision: &zero})
	check(t, err)
	refStatus, err = s.CollectionReferenceStatus(ctx, r.ID)
	check(t, err)
	if refStatus.State != "confirmed" || refStatus.CoveredTracks == nil || refStatus.CompleteArchives == nil || *refStatus.CoveredTracks != 2 || *refStatus.CompleteArchives != 1 {
		t.Fatal("独立档案参考覆盖错误", refStatus)
	}
	rawPosition := "A1"
	_, err = s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID, RawNumber: &rawPosition})
	check(t, err)
	assertUnassociatedTrack(true)
	t.Log("V050_UNASSOCIATED_TRACK_QUERY_PASS offline_not_missing=true unassociated=true read_only=true")
	refStatus, err = s.CollectionReferenceStatus(ctx, r.ID)
	check(t, err)
	if refStatus.State != "stale" || refStatus.CoveredTracks != nil || refStatus.CompleteArchives != nil || refStatus.Reference.ID != receipt.ID {
		t.Fatal("轨集合变化未使参考失效", refStatus)
	}
	preview, err = s.PreviewCollectionReference(ctx, r.ID)
	check(t, err)
	if len(preview.Tracks) != 3 || preview.Tracks[2].TrackRawNumber == nil || *preview.Tracks[2].TrackRawNumber != "A1" {
		t.Fatal("非数值位置丢失", preview)
	}
	history, err := s.CollectionReferenceHistory(ctx, r.ID, 0, 20)
	check(t, err)
	if len(history) != 1 || !reflect.DeepEqual(history[0], receipt) {
		t.Fatal("参考历史错误", history)
	}
	input2 := CollectionReferenceRequest{RequestKey: "collection-reference-revision-two", Token: preview.Token, Confirmed: true}
	second, err := s.ConfirmCollectionReference(ctx, r.ID, input2)
	check(t, err)
	if second.ID <= receipt.ID || second.Preview.PriorRevision != receipt.ID {
		t.Fatal("参考修订未保留前序", second)
	}
	oldReplay, err := s.ConfirmCollectionReference(ctx, r.ID, input)
	check(t, err)
	if !reflect.DeepEqual(oldReplay, receipt) {
		t.Fatal("历史请求重放错误", oldReplay)
	}
	refStatus, err = s.CollectionReferenceStatus(ctx, r.ID)
	check(t, err)
	if refStatus.State != "confirmed" || refStatus.Reference.ID != second.ID || *refStatus.CoveredTracks != 2 || *refStatus.CompleteArchives != 0 {
		t.Fatal("旧重放改变当前参考", refStatus)
	}
	backup, _, err := s.CreateBackup(ctx)
	check(t, err)
	restoredDir, err := RestoreBackup(ctx, backup, t.TempDir())
	check(t, err)
	restored, err := Open(ctx, restoredDir)
	check(t, err)
	defer restored.Close()
	restoredStatus, err := restored.CollectionReferenceStatus(ctx, r.ID)
	check(t, err)
	if !reflect.DeepEqual(restoredStatus, refStatus) {
		t.Fatal("独立恢复丢失参考", restoredStatus)
	}
	restoredHistory, err := restored.CollectionReferenceHistory(ctx, r.ID, 0, 20)
	check(t, err)
	if len(restoredHistory) != 2 || !reflect.DeepEqual(restoredHistory[0], receipt) || !reflect.DeepEqual(restoredHistory[1], second) {
		t.Fatal("独立恢复丢失参考历史", restoredHistory)
	}
	after, afterSize, err = sampleSnapshot(root)
	check(t, err)
	if afterSize != size || !reflect.DeepEqual(after, before) {
		t.Fatal("参考确认或恢复改变原件")
	}
	t.Log("V050_COLLECTION_REFERENCE_PASS explicit=true stale=true replay=true union_not_independent=true raw_position=true backup_restore=true")
	t.Log("V050_INDIVIDUAL_COLLECTION_PASS union_distinct=true paged=true offline_preserved=true former_excluded=true source_unchanged=true")
}

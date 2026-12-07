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
	d, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID})
	check(t, err)
	ids := make([]int64, 0, 2)
	for _, f := range files {
		g, err := s.CreateGroup(ctx, "independent archive")
		check(t, err)
		ids = append(ids, g.ID)
		check(t, s.AddMember(ctx, g.ID, f.OriginalFileID))
		members, err := s.Members(ctx, g.ID, 0, 100)
		check(t, err)
		a, err := s.ConfirmArchiveRelease(ctx, g.ID, r.ID, "partial")
		check(t, err)
		track, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID})
		check(t, err)
		_, err = s.ConfirmTrackAsset(ctx, track.ID, a, members[0].ID, f.VersionID)
		check(t, err)
	}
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
	t.Log("V050_INDIVIDUAL_COLLECTION_PASS union_distinct=true paged=true offline_preserved=true former_excluded=true source_unchanged=true")
}

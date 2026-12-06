package archive

import (
	"database/sql"
	"errors"
	"testing"
)

// 真正的 Store 和事务代际；临时不可用不得作为可复用的现场结论。
func TestReleaseProjectionBatchEdges(t *testing.T) {
	ctx := t.Context()
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	r1, err := s.CreateRelease(ctx, Release{Title: "无源"})
	check(t, err)
	r2, err := s.CreateRelease(ctx, Release{Title: "空发行"})
	check(t, err)
	r3, err := s.CreateRelease(ctx, Release{Title: "未准备"})
	check(t, err)
	d, err := s.CreateDisc(ctx, Disc{ReleaseID: r1.ID})
	check(t, err)
	_, err = s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID})
	check(t, err)
	for _, id := range []int64{r1.ID, r2.ID} {
		g, err := readProjectionGeneration(ctx, s.db, id)
		check(t, err)
		v, err := s.PrepareVirtualSnapshot(ctx, []int64{id})
		check(t, err)
		records, err := snapshotProjectionRecords(v)
		check(t, err)
		check(t, s.replaceReleaseProjection(ctx, id, g, records))
	}
	ids := []int64{r3.ID, r1.ID, r2.ID}
	got, err := s.loadReleaseProjections(ctx, ids)
	check(t, err)
	if !got[r1.ID].hit || got[r1.ID].reusable || len(got[r1.ID].records) != 1 ||
		!got[r2.ID].hit || !got[r2.ID].reusable || len(got[r2.ID].records) != 0 ||
		got[r3.ID].hit || got[r3.ID].reusable {
		t.Fatal("缺失、临时不可用或空发行分类错误")
	}
	if _, err := s.loadReleaseProjections(ctx, []int64{r1.ID, r1.ID}); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("重复发行未拒绝", err)
	}
	if _, err := s.loadReleaseProjections(ctx, []int64{r1.ID, 1000000000}); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("不存在发行未拒绝", err)
	}
	check(t, s.SetMetadataFields(ctx, "release", r1.ID, MetadataFields{Genres: []string{"Folk"}}))
	got, err = s.loadReleaseProjections(ctx, ids)
	check(t, err)
	if got[r1.ID].hit || !got[r2.ID].hit {
		t.Fatal("局部代际失效错误")
	}
	_, err = s.db.ExecContext(ctx, "UPDATE virtual_projection_manifest SET track_count=1 WHERE release_id=?", r2.ID)
	check(t, err)
	if _, err := s.loadReleaseProjections(ctx, ids); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("完整性损坏未拒绝", err)
	}
	t.Log("PROJECTION_BATCH_EDGES_PASS issue_not_reusable=true empty=true missing=true local_invalidation=true duplicate_rejected=true corrupt_rejected=true")
}

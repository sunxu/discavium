package archive

import (
	"fmt"
	"testing"
)

func TestProjectionBatchCommitRollbackProbe(t *testing.T) {
	ctx := t.Context()
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	var ids []int64
	for i := 0; i < 3; i++ {
		r, err := s.CreateRelease(ctx, Release{Title: fmt.Sprintf("批次发行 %d", i)})
		check(t, err)
		ids = append(ids, r.ID)
	}
	batch, err := s.loadReleaseProjections(ctx, ids)
	check(t, err)
	records := map[int64][]projectionRecord{ids[0]:nil,ids[1]:nil,ids[2]:nil}
	check(t, s.replaceProjectionBatchProbe(ctx, ids[:1], batch, records))
	_, err = s.db.ExecContext(ctx, fmt.Sprintf(`CREATE TRIGGER projection_test_abort
 BEFORE INSERT ON virtual_projection_manifest WHEN NEW.release_id=%d
 BEGIN SELECT RAISE(ABORT,'injected projection failure'); END`, ids[2]))
	check(t, err)
	if err := s.replaceProjectionBatchProbe(ctx, ids[1:], batch, records); err == nil {
		t.Fatal("故障未拒绝")
	}
	got, err := s.loadReleaseProjections(ctx, ids)
	check(t, err)
	if !got[ids[0]].hit || got[ids[1]].hit || got[ids[2]].hit {
		t.Fatal("批次回滚失败")
	}
	_, err = s.db.ExecContext(ctx, "DROP TRIGGER projection_test_abort")
	check(t, err)
	_, err = s.db.ExecContext(ctx, "UPDATE release SET title='changed' WHERE id=?", ids[2])
	check(t, err)
	if err := s.replaceProjectionBatchProbe(ctx, ids[1:], batch, records); err == nil {
		t.Fatal("陈旧代际未拒绝")
	}
	got, err = s.loadReleaseProjections(ctx, ids)
	check(t, err)
	if !got[ids[0]].hit || got[ids[1]].hit || got[ids[2]].hit {
		t.Fatal("陈旧批次回滚失败")
	}
	check(t, s.replaceProjectionBatchProbe(ctx, ids[1:], got, records))
	got, err = s.loadReleaseProjections(ctx, ids)
	check(t, err)
	for _, id := range ids {
		if !got[id].hit || !got[id].reusable {
			t.Fatal("恢复缺失", id)
		}
	}
	t.Log("PROJECTION_BATCH_COMMIT_GUARD_PASS previous_retained=true rollback=true stale_rejected=true retry=true")
}

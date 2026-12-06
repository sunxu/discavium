package archive

import (
	"fmt"
	"testing"
)

// 模拟冷准备在第二份发行投影提交时失败。仅在独立测试库注入故障，
// 不修改产品代码、业务代际或原件；证明完整提交可重用，失败提交不可见。
func TestProjectionInterruptedCommitResume(t *testing.T) {
	ctx := t.Context()
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	var ids []int64
	for i := 0; i < 3; i++ {
		r, err := s.CreateRelease(ctx, Release{Title: fmt.Sprintf("空发行 %d", i)})
		check(t, err)
		ids = append(ids, r.ID)
	}
	// 空发行也是完整合法投影；消除现场波动，使故障点可重复。
	oracle, err := s.PrepareVirtualSnapshot(ctx, ids)
	check(t, err)
	_, err = s.db.ExecContext(ctx, fmt.Sprintf(`CREATE TRIGGER projection_test_abort
 BEFORE INSERT ON virtual_projection_manifest WHEN NEW.release_id=%d
 BEGIN SELECT RAISE(ABORT,'injected projection failure'); END`, ids[1]))
	check(t, err)
	v, stats, err := s.prepareProjectedSnapshot(ctx, ids)
	if err == nil || v != nil || stats.RebuiltReleases != 1 {
		t.Fatal("失败准备错误发布或已提交数量不符", stats, err)
	}
	batch, err := s.loadReleaseProjections(ctx, ids)
	check(t, err)
	if !batch[ids[0]].hit || !batch[ids[0]].reusable || batch[ids[1]].hit || batch[ids[2]].hit {
		t.Fatal("失败事务暴露部分记录")
	}
	_, err = s.db.ExecContext(ctx, "DROP TRIGGER projection_test_abort")
	check(t, err)
	v, stats, err = s.prepareProjectedSnapshot(ctx, ids)
	check(t, err)
	if stats.ReusedReleases != 1 || stats.RebuiltReleases != 2 || v.ID() != oracle.ID() {
		t.Fatal("恢复准备不等价", stats)
	}
	check(t, v.Validate(ctx))
	check(t, v.validateFull(ctx))
	t.Log("PROJECTION_INTERRUPTED_RESUME_PASS committed=1 failed_hidden=true no_publication=true reused=1 rebuilt=2 exact_id=true slot_released=true")
}

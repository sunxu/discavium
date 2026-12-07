package archive

import (
	"context"
	"fmt"
	"testing"
	"time"
)

func TestProjectionPreparationStep(t *testing.T) {
	ctx := t.Context()
	data := t.TempDir()
	s, err := Open(ctx, data)
	check(t, err)
	defer func() { s.Close() }()
	var ids []int64
	for i := 0; i < 3; i++ {
		r, err := s.CreateRelease(ctx, Release{Title: fmt.Sprintf("准备发行 %d", i)})
		check(t, err)
		ids = append(ids, r.ID)
	}
	initial, err := s.ProjectionPreparationStatus(ctx, ids)
	check(t, err)
	if initial.Releases != 3 || initial.CurrentReleases != 0 {
		t.Fatal("初始进度错误", initial)
	}
	p, err := s.prepareProjectionStep(ctx, ids, 1, time.Minute)
	check(t, err)
	if p.CurrentReleases != 1 || p.PreparedThisStep != 1 {
		t.Fatal("首步进度错误", p)
	}
	check(t, s.Close())
	s, err = Open(ctx, data)
	check(t, err)
	p, err = s.ProjectionPreparationStatus(ctx, ids)
	check(t, err)
	if p.CurrentReleases != 1 {
		t.Fatal("重启后进度丢失", p)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.PrepareProjectionStep(cancelled, ids); err != context.Canceled {
		t.Fatal("取消未传播", err)
	}
	p, err = s.PrepareProjectionStep(ctx, ids)
	check(t, err)
	if p.CurrentReleases != 3 || p.PreparedThisStep != 2 {
		t.Fatal("继续准备不符", p)
	}
	_, err = s.db.ExecContext(ctx, "UPDATE release SET title='changed' WHERE id=?", ids[0])
	check(t, err)
	p, err = s.ProjectionPreparationStatus(ctx, ids)
	check(t, err)
	if p.CurrentReleases != 2 {
		t.Fatal("失效进度错误", p)
	}
	p, err = s.PrepareProjectionStep(ctx, ids)
	check(t, err)
	if p.CurrentReleases != 3 || p.PreparedThisStep != 1 {
		t.Fatal("局部继续准备错误", p)
	}
	v, stats, err := s.prepareProjectedSnapshot(ctx, ids)
	check(t, err)
	if stats.ReusedReleases != 3 || stats.RebuiltReleases != 0 {
		t.Fatal("挂载仍重新生产", stats)
	}
	check(t, v.validateFull(ctx))
	check(t, v.Validate(ctx))
	t.Log("PROJECTION_PREPARATION_STEP_PASS restart=true cancelled=true local_invalidation=true resumed=true warm_rebuilt=0")
}

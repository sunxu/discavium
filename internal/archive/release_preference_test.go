package archive

import (
	"errors"
	"testing"
)

func TestReleasePreference(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	s, err := Open(ctx, dir)
	check(t, err)
	defer func() { s.Close() }()
	g, err := s.CreateReleaseGroup(ctx, ReleaseGroup{Title: "同名专辑"})
	check(t, err)
	other, err := s.CreateReleaseGroup(ctx, ReleaseGroup{Title: "同名专辑"})
	check(t, err)
	a, err := s.CreateRelease(ctx, Release{Title: "A", GroupID: &g.ID})
	check(t, err)
	b, err := s.CreateRelease(ctx, Release{Title: "B", GroupID: &g.ID})
	check(t, err)
	c, err := s.CreateRelease(ctx, Release{Title: "C", GroupID: &other.ID})
	check(t, err)
	d, err := s.CreateRelease(ctx, Release{Title: "独立发行"})
	check(t, err)
	p, err := s.ReleasePreference(ctx, g.ID)
	check(t, err)
	if p.ReleaseID != nil || p.Revision != 0 {
		t.Fatal("新发行组不能默认产生偏好", p)
	}
	for _, id := range []int64{c.ID, d.ID, 999999} {
		if _, err = s.ChangeReleasePreference(ctx, g.ID, 0, &id); !errors.Is(err, ErrReleaseConflict) {
			t.Fatal("接受跨组或无效偏好", id, err)
		}
	}
	p, err = s.ChangeReleasePreference(ctx, g.ID, 0, &a.ID)
	check(t, err)
	first := p.Revision
	p, err = s.ChangeReleasePreference(ctx, g.ID, first, &a.ID)
	check(t, err)
	if p.Revision != first {
		t.Fatal("重复设置制造历史")
	}
	p, err = s.ChangeReleasePreference(ctx, g.ID, first, &b.ID)
	check(t, err)
	if _, err = s.ChangeReleasePreference(ctx, g.ID, first, nil); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("陈旧修订未拒绝", err)
	}
	p, err = s.ChangeReleasePreference(ctx, g.ID, p.Revision, nil)
	check(t, err)
	if p.ReleaseID != nil || p.Revision <= first {
		t.Fatal("清除失败", p)
	}
	p, err = s.ChangeReleasePreference(ctx, g.ID, p.Revision, &a.ID)
	check(t, err)
	check(t, s.ChangeReleaseGroup(ctx, a.ID, &g.ID, &other.ID))
	got, err := s.ReleasePreference(ctx, g.ID)
	check(t, err)
	if got.ReleaseID != nil || got.Revision <= p.Revision {
		t.Fatal("纠正归组仍保留无效偏好", got)
	}
	got, err = s.ReleasePreference(ctx, other.ID)
	check(t, err)
	if got.ReleaseID != nil || got.Revision != 0 {
		t.Fatal("偏好自动转移", got)
	}
	history, err := s.ReleasePreferenceChanges(ctx, g.ID, 0, 100)
	check(t, err)
	if len(history) != 5 || history[4].Reason != "regroup" || history[4].ReleaseID != nil ||
		!sameOptionalID(history[4].PreviousReleaseID, &a.ID) {
		t.Fatal("历史错误", history)
	}
	p, err = s.ReleasePreference(ctx, g.ID)
	check(t, err)
	p, err = s.ChangeReleasePreference(ctx, g.ID, p.Revision, &b.ID)
	check(t, err)
	check(t, s.Close())
	s, err = Open(ctx, dir)
	check(t, err)
	got, err = s.ReleasePreference(ctx, g.ID)
	check(t, err)
	if got.Revision != p.Revision || !sameOptionalID(got.ReleaseID, &b.ID) {
		t.Fatal("重启丢失偏好", got)
	}
	backup, _, err := s.CreateBackup(ctx)
	check(t, err)
	target, err := RestoreBackup(ctx, backup, t.TempDir())
	check(t, err)
	restored, err := Open(ctx, target)
	check(t, err)
	defer restored.Close()
	got, err = restored.ReleasePreference(ctx, g.ID)
	check(t, err)
	if got.Revision != p.Revision || !sameOptionalID(got.ReleaseID, &b.ID) {
		t.Fatal("恢复丢失偏好", got)
	}
	history, err = restored.ReleasePreferenceChanges(ctx, g.ID, 0, 100)
	check(t, err)
	if len(history) != 6 {
		t.Fatal("恢复丢失历史", history)
	}
}

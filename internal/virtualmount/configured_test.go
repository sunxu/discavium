package virtualmount

import (
	"context"
	"errors"
	"testing"

	"github.com/sunxu/discavium/internal/archive"
)

type configuredFixture struct {
	fixtureSnapshot
	ready int
}

func (s configuredFixture) Stats() archive.VirtualSnapshotStats {
	return archive.VirtualSnapshotStats{Ready: s.ready, Tracks: s.ready}
}

func (s configuredFixture) ReleaseIDs() []int64 { return []int64{1} }

func TestConfiguredApplyPreservesOldMount(t *testing.T) {
	ctx := t.Context()
	b := new(fixtureBackend)
	reserved := map[string]bool{}
	reserve := func(path string) (string, func() error, error) {
		if reserved[path] {
			return "", nil, archive.ErrVirtualMountPath
		}
		reserved[path] = true
		return path, func() error { delete(reserved, path); return nil }, nil
	}
	m := New(nil, func(_ context.Context, path string) (string, func() error, error) { return reserve(path) }, b)
	m.reserveTransition = func(_ context.Context, oldPath, path string) (string, func() error, error) {
		if !reserved[oldPath] {
			t.Fatal("未保留旧根")
		}
		return reserve(path)
	}
	desired := configuredFixture{fixtureSnapshot: fixtureSnapshot{id: "first"}, ready: 1}
	var prepareErr error
	prepare := func(_ context.Context, previous Snapshot) (Snapshot, error) {
		return desired, prepareErr
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(m.ApplyConfigured(ctx, "old", 1, prepare))
	old := b.session
	assertOld := func() {
		t.Helper()
		s := m.Status()
		if s.State != "mounted" || s.ConfigID != 1 || s.Published != "first" || s.Path != "old" ||
			!reserved["old"] || reserved["new"] || b.starts != 1 {
			t.Fatal("旧挂载被错误改变", s, reserved, b.starts)
		}
	}
	prepareErr = errors.New("prepare failed")
	if err := m.ApplyConfigured(ctx, "new", 2, prepare); err == nil {
		t.Fatal("准备失败未报告")
	}
	assertOld()
	prepareErr = nil
	desired.ready = 0
	if err := m.ApplyConfigured(ctx, "new", 2, prepare); !errors.Is(err, archive.ErrInvalidReleaseData) {
		t.Fatal("允许空输出替换", err)
	}
	assertOld()
	desired.ready, desired.id = 1, "second"
	reserved["new"] = true
	if err := m.ApplyConfigured(ctx, "new", 2, prepare); !errors.Is(err, archive.ErrVirtualMountPath) {
		t.Fatal("目标路径占用未拒绝", err)
	}
	delete(reserved, "new")
	assertOld()
	release, ok := b.gate.Acquire()
	if !ok {
		t.Fatal("旧句柄不可用")
	}
	if err := m.ApplyConfigured(ctx, "new", 2, prepare); !errors.Is(err, ErrBusy) {
		t.Fatal("活动文件未阻止卸载", err)
	}
	assertOld()
	if old.stops != 0 {
		t.Fatal("忙碌时调用了平台卸载")
	}
	release()
	old.stopErr = errors.New("unmount refused")
	if err := m.ApplyConfigured(ctx, "new", 2, prepare); err == nil {
		t.Fatal("卸载失败未报告")
	}
	assertOld()
	old.stopErr = nil
	b.err = errors.New("new mount refused")
	if err := m.ApplyConfigured(ctx, "new", 2, prepare); err == nil {
		t.Fatal("新挂载失败未报告")
	}
	if s := m.Status(); s.State != "unmounted" || s.Published != "" || s.Path != "new" || !s.Pending ||
		reserved["old"] || !reserved["new"] {
		t.Fatal("卸载后失败状态不实", s, reserved)
	}
	b.err = nil
	must(m.ApplyConfigured(ctx, "new", 2, prepare))
	if s := m.Status(); s.State != "mounted" || s.ConfigID != 2 || s.Published != "second" {
		t.Fatal("失败后重试未发布", s)
	}
	must(m.ApplyConfigured(ctx, "new", 2, prepare))
	must(m.ApplyConfigured(ctx, "new/", 2, prepare))
	if b.starts != 3 {
		t.Fatal("无变化重复挂载", b.starts)
	}
	if err := m.Refresh(ctx); !errors.Is(err, ErrState) {
		t.Fatal("旧入口可绕过配置合同", err)
	}
	must(m.Unmount(ctx))
	if len(reserved) != 0 || m.Status().State != "idle" {
		t.Fatal("正常卸载未清理保留")
	}
}

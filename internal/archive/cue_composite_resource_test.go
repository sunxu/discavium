package archive

import (
	"context"
	"errors"
	"testing"
)

// 复合源配额复用原有打开对象与头部预算；拒绝时无部分记账。
func TestCUECompositeResourceLeases(t *testing.T) {
	ctx := t.Context()
	config := DefaultVirtualConfig()
	config.MaxHandles = 3
	v := newVirtualResources(config)
	entry := frozenVirtualTrack{file: VirtualFile{HeaderSize: 64}}
	_, a, err := v.reserveSources(ctx, nil, entry, 2)
	check(t, err)
	defer a()
	_, b, err := v.reserve(ctx, nil, entry)
	check(t, err)
	defer b()
	if v.activeSources != 3 || v.stats().ActiveHandles != 2 {
		t.Fatal("物理来源配额不符")
	}
	for _, n := range []int{0, -1, 1, 4} {
		if _, _, err := v.reserveSources(ctx, nil, entry, n); !errors.Is(err, ErrVirtualResourceLimit) {
			t.Fatal("超限配额未拒绝", n, err)
		}
	}
	if v.activeSources != 3 || v.stats().HeaderBytes != 128 {
		t.Fatal("拒绝产生预留泄漏")
	}
	a()
	a()
	if v.activeSources != 1 || v.stats().ActiveHandles != 1 {
		t.Fatal("复合关闭释放不符")
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, _, err := v.reserveSources(cancelled, nil, entry, 2); !errors.Is(err, context.Canceled) {
		t.Fatal("取消未拒绝", err)
	}
	_, c, err := v.reserveSources(ctx, nil, entry, 2)
	check(t, err)
	c()
	b()
	if v.activeSources != 0 || v.stats().ActiveHandles != 0 || v.stats().HeaderBytes != 0 {
		t.Fatal("最终预留未释放")
	}
	t.Log("CUE_COMPOSITE_RESOURCE_LEASE_PASS physical_limit=true single_unchanged=true cancel=true rejection_no_leak=true release_once=true")
}

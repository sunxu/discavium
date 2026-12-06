package archive

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/sunxu/discavium/internal/cue"
	"github.com/sunxu/discavium/internal/flac"
)

func TestVirtualFrameIndexResources(t *testing.T) {
	ctx := t.Context()
	root, data := t.TempDir(), t.TempDir()
	original, err := hex.DecodeString("664c614380000022024c024c0000000000000ac442f0000006e400000000000000000000000000000000fff8701000024b1100000100ffffd197fff8701001024b7a00000200fffe6036fff8701002024bc700000300fffde2d3")
	check(t, err)
	for _, name := range []string{"A.flac", "B.flac"} {
		check(t, os.WriteFile(filepath.Join(root, name), original, 0600))
	}
	s, err := Open(ctx, data)
	check(t, err)
	defer s.Close()
	_, err = s.Scan(ctx, root, false)
	check(t, err)
	files, err := s.List(ctx, 0, 100)
	check(t, err)
	if len(files) != 2 {
		t.Fatal("源登记不符")
	}
	a, err := s.openVerifiedObservation(ctx, files[0].ID)
	check(t, err)
	defer a.close()
	a2, err := s.openVerifiedObservation(ctx, files[0].ID)
	check(t, err)
	defer a2.close()
	b, err := s.openVerifiedObservation(ctx, files[1].ID)
	check(t, err)
	defer b.close()
	v := newVirtualResources(DefaultVirtualConfig())
	var idx [2]*flac.FrameIndex
	var releases [2]func()
	var errs [2]error
	var wg sync.WaitGroup
	for j, obs := range []*verifiedObservation{a, a2} {
		wg.Add(1)
		go func(j int, obs *verifiedObservation) {
			defer wg.Done()
			v.builders <- struct{}{}
			defer func() { <-v.builders }()
			idx[j], releases[j], errs[j] = v.acquireFrameIndex(ctx, obs)
		}(j, obs)
	}
	wg.Wait()
	for j, e := range errs {
		check(t, e)
		defer releases[j]()
	}
	if idx[0] != idx[1] || idx[0].FrameCount() != 3 || idx[0].TotalSamples() != 1764 {
		t.Fatal("相同固定源未共享索引")
	}
	stats := v.stats()
	if stats.IndexCount != 1 || stats.IndexBytes != idx[0].RetainedBytes() || stats.IndexReservedBytes != 0 {
		t.Fatal("共享记账不符", stats)
	}
	// 原有区间规划直接驱动同一个索引的两个独立虚拟文件。
	plan, err := cue.BuildPlan("FILE \"A.flac\" WAVE\nTRACK 01 AUDIO\nINDEX 01 00:00:00\nTRACK 02 AUDIO\nINDEX 01 00:00:01\n", []cue.Source{{Name: "A.flac", Samples: 1764, Rate: 44100, Bits: 16, Channels: 2}}, cue.AppendGap, false)
	check(t, err)
	if len(plan.Tracks) != 2 {
		t.Fatal("曲目数不符")
	}
	for j, track := range plan.Tracks {
		view, e := flac.NewSampleView(ctx, []flac.IndexedSource{{Index: idx[0], Reader: a.file}}, track.Spans, []string{"TITLE=验收"}, nil, 1<<20)
		check(t, e)
		body, e := io.ReadAll(io.NewSectionReader(view, 0, view.Size()))
		check(t, e)
		m, e := flac.Parse(bytes.NewReader(body), int64(len(body)))
		check(t, e)
		if m.TotalSamples != uint64((j+1)*588) || view.ReusedSamples() != track.Samples || len(m.Comments) != 1 {
			t.Fatal("CUE 到读取核心的输出不符", m)
		}
	}
	// 不因扫描号变化失效；内容版本变化必须是新键。
	x := a.source
	x.scan++
	if frameIndexKey(x) != frameIndexKey(a.source) {
		t.Fatal("扫描号错误失效")
	}
	x.version++
	if frameIndexKey(x) == frameIndexKey(a.source) {
		t.Fatal("版本变化未失效")
	}
	// 压缩测试预算，模拟索引已占满现有头部预算；活跃索引不能被逐出。
	v.maxHeaders = stats.IndexBytes
	acquire := func(ctx context.Context, obs *verifiedObservation) (*flac.FrameIndex, func(), error) {
		v.builders <- struct{}{}
		defer func() { <-v.builders }()
		return v.acquireFrameIndex(ctx, obs)
	}
	if _, _, e := acquire(ctx, b); !errors.Is(e, ErrVirtualResourceLimit) {
		t.Fatal("活跃索引被逐出", e)
	}
	entry := frozenVirtualTrack{file: VirtualFile{HeaderSize: 1}}
	if _, _, e := v.reserve(ctx, s, entry); !errors.Is(e, ErrVirtualResourceLimit) {
		t.Fatal("布局与索引未共享预算", e)
	}
	releases[0]()
	if _, _, e := acquire(ctx, b); !errors.Is(e, ErrVirtualResourceLimit) {
		t.Fatal("另一活跃引用未保护", e)
	}
	releases[1]()
	other, release, e := acquire(ctx, b)
	check(t, e)
	defer release()
	if other == idx[0] || v.stats().IndexCount != 1 || v.stats().IndexReservedBytes != 0 {
		t.Fatal("不同内容版本错误复用或失败泄露", v.stats())
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, _, e := acquire(canceled, b); !errors.Is(e, context.Canceled) {
		t.Fatal("取消未拒绝", e)
	}
	release()
	_, drop, e := v.reserve(ctx, s, entry)
	check(t, e)
	if v.stats().IndexCount != 0 || v.stats().HeaderBytes != 1 {
		t.Fatal("空闲索引未释放预算", v.stats())
	}
	drop()
	if v.stats().ActiveHandles != 0 || v.stats().HeaderBytes != 0 || v.stats().IndexBytes != 0 || v.stats().IndexReservedBytes != 0 {
		t.Fatal("最终预算未归零", v.stats())
	}
	v.maxHeaders = stats.IndexBytes - 1
	if _, _, e := acquire(ctx, a); !errors.Is(e, ErrVirtualResourceLimit) {
		t.Fatal("构建中预算不足未拒绝", e)
	}
	if v.stats().IndexCount != 0 || v.stats().IndexReservedBytes != 0 || v.stats().IndexBytes != 0 {
		t.Fatal("失败构建预留未释放", v.stats())
	}
	for _, name := range []string{"A.flac", "B.flac"} {
		after, e := os.ReadFile(filepath.Join(root, name))
		check(t, e)
		if !bytes.Equal(after, original) {
			t.Fatal("原件变化")
		}
	}
	t.Logf("VIRTUAL_FRAME_INDEX_RESOURCE_PASS shared=true index_bytes=%d cue_tracks=2 active_pin=true combined_budget=true version_key=true canceled=true idle_eviction=true release=true failed_build_release=true source_unchanged=true", stats.IndexBytes)
}

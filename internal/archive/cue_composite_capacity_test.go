package archive

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/sunxu/discavium/internal/cue"
)

// 正式确认、派生属性与快照路径。短合成源只用于规模和配额，不代替独立 PCM 或实际挂载。
func TestCUECompositeCapacity(t *testing.T) {
	count := 32
	switch os.Getenv("DISCAVIUM_TEST_CUE_CAPACITY") {
	case "1000":
		count = 1000
	case "10000":
		count = 10000
	case "100000":
		count = 100000
	case "":
	default:
		t.Fatal("未知规模")
	}
	for _, independent := range []bool{false, true} {
		name := "shared"
		if independent {
			name = "independent"
		}
		t.Run(name, func(t *testing.T) {
			testCUECompositeCapacity(t, count, independent)
		})
	}
}

func testCUECompositeCapacity(t *testing.T, count int, independent bool) {
	t.Helper()
	ctx := t.Context()
	var root, data string
	workspace := os.Getenv("DISCAVIUM_HTTP_CAPACITY_WORKSPACE")
	if workspace == "" {
		root, data = t.TempDir(), t.TempDir()
	} else {
		// 独立实验目录必须为空；从不接收现有库或覆盖文件。
		entries, err := os.ReadDir(workspace)
		check(t, err)
		if len(entries) != 0 {
			t.Fatal("实验目录非空")
		}
		root, data = filepath.Join(workspace, "source"), filepath.Join(workspace, "data")
		check(t, os.Mkdir(root, 0700))
		check(t, os.Mkdir(data, 0700))
	}
	config := DefaultVirtualConfig()
	if count == 32 {
		config.MaxHandles = 8
	}
	raw, err := hex.DecodeString("664c614380000022024c024c0000000000000ac442f0000006e400000000000000000000000000000000fff8701000024b1100000100ffffd197fff8701001024b7a00000200fffe6036fff8701002024bc700000300fffde2d3")
	check(t, err)
	b := append(bytes.Clone(raw[:42]), []byte{0x81, 0, 0, 1, 0}...)
	b[4] = 0
	b = append(b, raw[42:]...)
	albums := 1
	if independent {
		albums = count / 2
	}
	original := make(map[string][]byte)
	setup := time.Now()
	for i := range albums {
		aName, bName, cName := fmt.Sprintf("A-%04d.flac", i), fmt.Sprintf("B-%04d.flac", i), fmt.Sprintf("album-%04d.cue", i)
		for name, contents := range map[string][]byte{
			aName: raw,
			bName: b,
			cName: []byte(fmt.Sprintf("FILE %q WAVE\nTRACK 01 AUDIO\nINDEX 01 00:00:00\nFILE %q WAVE\nTRACK 02 AUDIO\nINDEX 00 00:00:00\nINDEX 01 00:00:01\n", aName, bName)),
		} {
			original[name] = contents
			check(t, os.WriteFile(filepath.Join(root, name), contents, 0600))
		}
	}
	s, err := OpenConfigured(ctx, data, config)
	check(t, err)
	defer s.Close()
	_, err = s.Scan(ctx, root, false)
	check(t, err)
	files := map[string]Entry{}
	for after := int64(0); ; {
		page, err := s.List(ctx, after, 500)
		check(t, err)
		for _, f := range page {
			files[f.Path] = f
		}
		if len(page) < 500 {
			break
		}
		after = page[len(page)-1].ID
	}
	if len(files) != 3*albums {
		t.Fatal("源数量不符", len(files))
	}
	// 每组仅包含其真实 CUE 与两个物理来源；多个发行版可以明确关联同一档案。
	requests := make([]CUEPreviewRequest, albums)
	for i := range albums {
		g, err := s.CreateGroup(ctx, fmt.Sprintf("CUE capacity %04d", i))
		check(t, err)
		names := []string{fmt.Sprintf("A-%04d.flac", i), fmt.Sprintf("B-%04d.flac", i), fmt.Sprintf("album-%04d.cue", i)}
		for _, name := range names {
			check(t, s.AddMember(ctx, g.ID, files[name].OriginalFileID))
		}
		members, err := s.Members(ctx, g.ID, 0, 100)
		check(t, err)
		bindings := make([]CUEBinding, 3)
		for j, name := range names {
			f := files[name]
			for _, m := range members {
				if f.OriginalFileID == m.OriginalFileID {
					bindings[j] = CUEBinding{m.ID, f.ID, f.VersionID}
				}
			}
			if bindings[j].MemberID == 0 {
				t.Fatal("成员缺失", name)
			}
		}
		requests[i] = CUEPreviewRequest{ArchiveID: g.ID, CUE: bindings[2], Audio: bindings[0], AdditionalAudio: []CUEBinding{bindings[1]}, Mode: cue.AppendGap}
	}
	var releaseIDs []int64
	compositeTracks := make(map[int64]bool)
	for i := range count / 2 {
		r, err := s.CreateRelease(ctx, Release{Title: fmt.Sprintf("CUE capacity %04d", i)})
		check(t, err)
		d, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID})
		check(t, err)
		req := requests[i%albums]
		req.TargetDiscID = d.ID
		var mappings []CUETrackMapping
		for _, n := range []int64{1, 2} {
			tr, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID, Number: &n})
			check(t, err)
			mappings = append(mappings, CUETrackMapping{int(n), tr.ID})
			if n == 1 {
				compositeTracks[tr.ID] = true
			}
		}
		p, err := s.PreviewCUE(ctx, req)
		check(t, err)
		_, err = s.ConfirmCUE(ctx, ReviewedCUE{RequestKey: fmt.Sprintf("cue-capacity-%06d", i), Preview: req, Token: p.Token, Coverage: "partial", Mappings: mappings})
		check(t, err)
		releaseIDs = append(releaseIDs, r.ID)
	}
	setupMS := time.Since(setup).Milliseconds()
	if workspace != "" {
		body, err := json.Marshal(releaseIDs)
		check(t, err)
		check(t, os.WriteFile(filepath.Join(workspace, "release_ids.json"), body, 0600))
		t.Logf("CUE_HTTP_FIXTURE_PASS tracks=%d releases=%d physical_sources=%d setup_ms=%d", count, len(releaseIDs), albums*2, setupMS)
		return
	}
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	start := time.Now()
	cold, err := s.PrepareVirtualSnapshot(ctx, releaseIDs)
	check(t, err)
	coldMS := time.Since(start).Milliseconds()
	start = time.Now()
	warm, err := s.PrepareVirtualSnapshot(ctx, releaseIDs)
	check(t, err)
	warmMS := time.Since(start).Milliseconds()
	if cold.Stats().Ready != count || cold.Stats().Recomputed != count || warm.Stats().Reused != count || warm.ID() != cold.ID() {
		t.Fatal("容量快照不符", cold.Stats(), warm.Stats(), warm.Issues())
	}
	check(t, warm.Validate(ctx))
	if count == 32 || os.Getenv("DISCAVIUM_TEST_PROJECTION_STORAGE") == "1" {
		measureProjectionStorage(t, s, releaseIDs, warm)
	}
	if count == 32 {
		checkFrozenProjectionRoundtrip(t, s, warm)
	}
	runtime.GC()
	runtime.ReadMemStats(&after)
	runtime.KeepAlive(cold)
	var paths []string
	for _, f := range warm.Files() {
		if compositeTracks[f.TrackID] {
			paths = append(paths, f.Path)
		}
	}
	if len(paths) != count/2 {
		t.Fatal("复合轨数量不符")
	}
	// 两个实际构建槽并发打开；保持活跃句柄至物理源额度饱和。
	// 共享源与独立源分别核对索引 pin、空闲逐出和精确配额。
	var opened []*VirtualTrack
	defer func() {
		for _, v := range opened {
			v.Close()
		}
	}()
	type result struct {
		track *VirtualTrack
		err   error
	}
	start = time.Now()
	for i := 0; i < config.MaxHandles/2; i += 2 {
		results := make(chan result, 2)
		var wg sync.WaitGroup
		for j := 0; j < min(2, config.MaxHandles/2-i); j++ {
			wg.Go(func() {
				v, err := warm.Open(ctx, paths[(i+j)%len(paths)])
				if err == nil {
					_, err = io.Copy(io.Discard, io.NewSectionReader(v, 0, v.Size()))
				}
				results <- result{v, err}
			})
		}
		wg.Wait()
		close(results)
		var failure error
		for r := range results {
			if r.track != nil {
				opened = append(opened, r.track)
			}
			if r.err != nil {
				failure = r.err
			}
		}
		check(t, failure)
		stats := warm.ResourceStats()
		if stats.HeaderBytes+stats.IndexBytes+stats.IndexReservedBytes > warm.resources.maxHeaders || stats.IndexReservedBytes != 0 || stats.IndexCount > config.MaxHandles {
			t.Fatal("容量资源超限", stats)
		}
	}
	openMS := time.Since(start).Milliseconds()
	stats := warm.ResourceStats()
	if stats.ActiveHandles != config.MaxHandles/2 || warm.resources.activeSources != config.MaxHandles {
		t.Fatal("物理配额未饱和", stats)
	}
	if v, err := warm.Open(ctx, paths[0]); !errors.Is(err, ErrVirtualResourceLimit) {
		if v != nil {
			v.Close()
		}
		t.Fatal("物理配额耗尽未拒绝", err)
	}
	check(t, opened[0].Close())
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if v, err := warm.Open(cancelled, paths[0]); !errors.Is(err, context.Canceled) {
		if v != nil {
			v.Close()
		}
		t.Fatal("取消未拒绝", err)
	}
	v, err := warm.Open(ctx, paths[len(paths)-1])
	check(t, err)
	check(t, v.Close())
	for _, v := range opened {
		check(t, v.Close())
	}
	if stats := warm.ResourceStats(); stats.ActiveHandles != 0 || stats.HeaderBytes != 0 || stats.IndexReservedBytes != 0 || warm.resources.activeSources != 0 {
		t.Fatal("容量资源泄漏", stats)
	}
	for name, want := range original {
		got, err := os.ReadFile(filepath.Join(root, name))
		check(t, err)
		if !bytes.Equal(got, want) {
			t.Fatal("源文件变化", name)
		}
	}
	if count == 32 {
		checkProjectedSnapshot(t, s, releaseIDs, warm)
	}
	if count == 1000 && independent {
		checkProjectedChunkRecovery(t, s, releaseIDs, warm)
	}
	t.Logf("CUE_COMPOSITE_CAPACITY_PASS tracks=%d composite=%d releases=%d physical_sources=%d setup_ms=%d cold_ms=%d warm_ms=%d heap_before=%d heap_two_snapshots=%d peak_virtual_handles=%d peak_physical_sources=%d retained_index_bytes=%d retained_header_bytes=%d open_read_ms=%d bounded=true exhaustion=true cancellation=true released=true originals=true", count, count/2, len(releaseIDs), albums*2, setupMS, coldMS, warmMS, before.HeapAlloc, after.HeapAlloc, stats.ActiveHandles, config.MaxHandles, stats.IndexBytes, stats.HeaderBytes, openMS)
}

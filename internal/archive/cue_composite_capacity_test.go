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
	if os.Getenv("DISCAVIUM_TEST_CUE_CAPACITY") == "1000" {
		count = 1000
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
	root, data := t.TempDir(), t.TempDir()
	retained := os.Getenv("DISCAVIUM_V080_RETAINED_SEED") == "mixed"
	if retained {
		if count != 100000 || !independent {
			t.Fatal("仅允许明确的历史混合十万首新库登记")
		}
		root, data = "/mnt/discavium-capacity-fixture/source", "/mnt/discavium-v080-capacity-data"
		entries, err := os.ReadDir(data)
		check(t, err)
		if len(entries) != 0 {
			t.Fatal("不得覆盖现有库")
		}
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
			if retained {
				got, err := os.ReadFile(filepath.Join(root, name))
				check(t, err)
				if !bytes.Equal(got, contents) {
					t.Fatal("历史原件不符", name)
				}
			} else {
				check(t, os.WriteFile(filepath.Join(root, name), contents, 0600))
			}
		}
	}
	fixtureFilesMS := time.Since(setup).Milliseconds()
	phase := time.Now()
	s, err := OpenConfigured(ctx, data, config)
	check(t, err)
	defer s.Close()
	sqliteOpenMS := time.Since(phase).Milliseconds()
	phase = time.Now()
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
	scanMS := time.Since(phase).Milliseconds()
	// 每组仅包含其真实 CUE 与两个物理来源；多个发行版可以明确关联同一档案。
	requests := make([]CUEPreviewRequest, albums)
	for i := range albums {
		g, err := s.CreateGroup(ctx, fmt.Sprintf("CUE capacity %04d", i))
		check(t, err)
		names := []string{fmt.Sprintf("A-%04d.flac", i), fmt.Sprintf("B-%04d.flac", i), fmt.Sprintf("album-%04d.cue", i)}
		// AddMember 本身委托 AddMembers；此处只准备真实成员集合，不测试单条提交。
		memberIDs := make([]int64, 0, len(names))
		for _, name := range names {
			memberIDs = append(memberIDs, files[name].OriginalFileID)
		}
		check(t, s.AddMembers(ctx, g.ID, memberIDs))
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
	scanMembersMS := time.Since(phase).Milliseconds()
	phase = time.Now()
	var releaseIDs []int64
	var seedTime, confirmTime time.Duration
	compositeTracks := make(map[int64]bool)
	for i := range count / 2 {
		seedStart := time.Now()
		// 每版的纯结构夹具合并提交，保留真实创建函数、外键与触发器。
		// 随后的真实预览、原子确认与所有资源断言完全不变。
		tx, err := s.db.BeginTx(ctx, nil)
		check(t, err)
		var r Release
		req := requests[i%albums]
		var mappings []CUETrackMapping
		func() {
			defer tx.Rollback()
			r, err = createRelease(ctx, tx, Release{Title: fmt.Sprintf("CUE capacity %04d", i)})
			check(t, err)
			d, err := createDisc(ctx, tx, Disc{ReleaseID: r.ID})
			check(t, err)
			req.TargetDiscID = d.ID
			for _, n := range []int64{1, 2} {
				tr, err := createReleaseTrack(ctx, tx, ReleaseTrack{DiscID: d.ID, Number: &n})
				check(t, err)
				mappings = append(mappings, CUETrackMapping{Number: int(n), TrackID: tr.ID})
				if n == 1 {
					compositeTracks[tr.ID] = true
				}
			}
			check(t, tx.Commit())
		}()
		seedTime += time.Since(seedStart)
		confirmStart := time.Now()
		p, err := s.PreviewCUE(ctx, req)
		check(t, err)
		_, err = s.ConfirmCUE(ctx, ReviewedCUE{RequestKey: fmt.Sprintf("cue-capacity-%06d", i), Preview: req, Token: p.Token, Coverage: "partial", Mappings: mappings})
		check(t, err)
		confirmTime += time.Since(confirmStart)
		releaseIDs = append(releaseIDs, r.ID)
	}
	registrationMS := time.Since(phase).Milliseconds()
	setupMS := time.Since(setup).Milliseconds()
	if retained {
		if len(releaseIDs) != 50000 || len(compositeTracks) != 50000 {
			t.Fatal("混合登记不完整")
		}
		for i, id := range releaseIDs {
			if id != int64(i+1) {
				t.Fatal("独立编号不符")
			}
		}
		body, err := json.Marshal(releaseIDs)
		check(t, err)
		check(t, s.Close())
		check(t, os.WriteFile(filepath.Join(data, "release_ids.json"), body, 0600))
		t.Logf("V080_RETAINED_SEED_PASS kind=mixed releases=50000 tracks=100000 source_files=150000 elapsed_ms=%d no_originals_generated=true", setupMS)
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
	phase = time.Now()
	check(t, warm.Validate(ctx))
	if count == 32 || os.Getenv("DISCAVIUM_TEST_PROJECTION_STORAGE") == "1" {
		measureProjectionStorage(t, s, releaseIDs, warm)
	}
	if count == 32 {
		checkFrozenProjectionRoundtrip(t, s, warm)
	}
	projectionEvidenceMS := time.Since(phase).Milliseconds()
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
	phase = time.Now()
	for name, want := range original {
		got, err := os.ReadFile(filepath.Join(root, name))
		check(t, err)
		if !bytes.Equal(got, want) {
			t.Fatal("源文件变化", name)
		}
	}
	originalReadMS := time.Since(phase).Milliseconds()
	phase = time.Now()
	if count == 32 {
		checkProjectedSnapshot(t, s, releaseIDs, warm)
	}
	if count == 1000 && independent {
		checkProjectedChunkRecovery(t, s, releaseIDs, warm)
	}
	t.Logf("CI_TEST_COST test=TestCUECompositeCapacity phase=fixture_batch tracks=%d independent=%t scan_list_ms=%d archive_members_ms=%d registration_seed_ms=%d cue_preview_confirm_ms=%d member_commits=%d registration_seed_commits=%d", count, independent, scanMS, scanMembersMS-scanMS, seedTime.Milliseconds(), confirmTime.Milliseconds(), albums, count/2)
	t.Logf("CI_TEST_COST test=TestCUECompositeCapacity tracks=%d independent=%t fixture_files_ms=%d sqlite_open_ms=%d scan_members_ms=%d registration_ms=%d cold_ms=%d warm_ms=%d projection_evidence_ms=%d open_read_ms=%d original_read_ms=%d projected_check_ms=%d", count, independent, fixtureFilesMS, sqliteOpenMS, scanMembersMS, registrationMS, coldMS, warmMS, projectionEvidenceMS, openMS, originalReadMS, time.Since(phase).Milliseconds())
	t.Logf("CUE_COMPOSITE_CAPACITY_PASS tracks=%d composite=%d releases=%d physical_sources=%d setup_ms=%d cold_ms=%d warm_ms=%d heap_before=%d heap_two_snapshots=%d peak_virtual_handles=%d peak_physical_sources=%d retained_index_bytes=%d retained_header_bytes=%d open_read_ms=%d bounded=true exhaustion=true cancellation=true released=true originals=true", count, count/2, len(releaseIDs), albums*2, setupMS, coldMS, warmMS, before.HeapAlloc, after.HeapAlloc, stats.ActiveHandles, config.MaxHandles, stats.IndexBytes, stats.HeaderBytes, openMS)
}

func TestV080RetainedMixedSeed(t *testing.T) {
	if os.Getenv("DISCAVIUM_V080_RETAINED_SEED") != "mixed" {
		t.Skip("仅在隔离只读保留夹具运行")
	}
	testCUECompositeCapacity(t, 100000, true)
}

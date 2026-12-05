package archive

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/sunxu/discavium/internal/flac"
)

// 默认测生产上限内的 Store；显式规模模式使用同一内部有界实现和独立短合成源。
// 不代表真实挂载、独立 PCM 解码或真实生产曲库容量验收。
func TestVirtualCapacityBaseline(t *testing.T) {
	if os.Getenv("DISCAVIUM_TEST_CAPACITY") != "1" {
		t.Skip("显式启用容量基线")
	}
	type scenario struct {
		name             string
		count            int
		sources          int
		releases         int
		tracksPerRelease int
	}
	cases := []scenario{
		{name: "100", count: 100, sources: 1, releases: 10, tracksPerRelease: 10},
		{name: "1000", count: 1000, sources: 1, releases: 100, tracksPerRelease: 10},
	}
	detail := os.Getenv("DISCAVIUM_TEST_CAPACITY_DETAIL") == "1"
	if detail {
		cases = []scenario{
			{name: "shared", count: 1000, sources: 1, releases: 100, tracksPerRelease: 10},
			{name: "independent", count: 1000, sources: 1000, releases: 100, tracksPerRelease: 10},
		}
	}
	scale := os.Getenv("DISCAVIUM_TEST_CAPACITY_SCALE")
	if scale != "" {
		if detail {
			t.Fatal("规模模式不能与详细探针同时启用")
		}
		switch scale {
		case "10000":
			cases = []scenario{{name: "scale10000", count: 10000, sources: 10000, releases: 1000, tracksPerRelease: 10}}
		case "100000":
			cases = []scenario{{name: "scale100000", count: 100000, sources: 100000, releases: 10000, tracksPerRelease: 10}}
		default:
			t.Fatal("规模模式仅允许10000或100000")
		}
	}
	if layout := os.Getenv("DISCAVIUM_TEST_CAPACITY_LAYOUT"); layout != "" {
		if scale != "100000" {
			t.Fatal("发行版分布模式仅允许与100000规模模式同时启用")
		}
		switch layout {
		case "one-track-per-release":
			cases[0].releases = cases[0].count
			cases[0].tracksPerRelease = 1
		default:
			t.Fatal("发行版分布模式仅允许one-track-per-release")
		}
	}
	for _, scenario := range cases {
		t.Run(scenario.name, func(t *testing.T) {
			count := scenario.count
			if scenario.releases*scenario.tracksPerRelease != count {
				t.Fatal("容量夹具发行版/曲目分布不一致")
			}
			setupStart := time.Now()
			ctx := context.Background()
			root, data := t.TempDir(), t.TempDir()
			raw := tagFixture(t, []string{"TITLE=baseline", "ALBUM=source"})
			for i := 0; i < scenario.sources; i++ {
				check(t, os.WriteFile(filepath.Join(root, fmt.Sprintf("track-%05d.flac", i)), raw, 0600))
			}
			s, err := Open(ctx, data)
			check(t, err)
			defer s.Close()
			_, err = s.Scan(ctx, root, false)
			check(t, err)
			var files []Entry
			for after := int64(0); ; {
				page, err := s.List(ctx, after, 500)
				check(t, err)
				files = append(files, page...)
				if len(page) < 500 {
					break
				}
				after = page[len(page)-1].ID
			}
			if len(files) != scenario.sources {
				t.Fatal("合成来源数量异常")
			}
			g, err := s.CreateGroup(ctx, "capacity fixture")
			check(t, err)
			for start := 0; start < len(files); start += 500 {
				ids := make([]int64, 0, 500)
				for _, f := range files[start:min(start+500, len(files))] {
					ids = append(ids, f.OriginalFileID)
				}
				check(t, s.AddMembers(ctx, g.ID, ids))
			}
			memberIDs := make(map[int64]int64)
			for after := int64(0); ; {
				page, err := s.Members(ctx, g.ID, after, 500)
				check(t, err)
				for _, m := range page {
					memberIDs[m.OriginalFileID] = m.ID
				}
				if len(page) < 500 {
					break
				}
				after = page[len(page)-1].ID
			}
			if len(memberIDs) != scenario.sources {
				t.Fatal("合成成员数量异常")
			}
			ids := make([]int64, 0, scenario.releases)
			for i := 0; i < scenario.releases; i++ {
				r, err := s.CreateRelease(ctx, Release{Title: fmt.Sprintf("Album %05d", i)})
				check(t, err)
				ids = append(ids, r.ID)
				d, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID})
				check(t, err)
				ar, err := s.ConfirmArchiveRelease(ctx, g.ID, r.ID, "partial")
				check(t, err)
				for j := 0; j < scenario.tracksPerRelease; j++ {
					title := fmt.Sprintf("Track %02d", j)
					track, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID, Title: &title})
					check(t, err)
					f := files[(i*scenario.tracksPerRelease+j)%len(files)]
					_, err = s.ConfirmTrackAsset(ctx, track.ID, ar, memberIDs[f.OriginalFileID], f.VersionID)
					check(t, err)
				}
			}
			prepare := s.PrepareVirtualSnapshot
			if scale != "" {
				if _, err := s.PrepareVirtualSnapshot(ctx, ids); !errors.Is(err, ErrInvalidReleaseData) {
					t.Fatal("公开入口生产限制意外变化", err)
				}
				prepare = func(ctx context.Context, ids []int64) (*VirtualSnapshot, error) {
					return s.prepareVirtualSnapshot(ctx, ids, scenario.releases, count)
				}
				t.Logf("CAPACITY_SCALE_FIXTURE tracks=%d releases=%d sources=%d tracks_per_release=%d setup_ms=%d", count, len(ids), scenario.sources, scenario.tracksPerRelease, time.Since(setupStart).Milliseconds())
			}
			runtime.GC()
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			start := time.Now()
			cold, err := prepare(ctx, ids)
			check(t, err)
			coldTime := time.Since(start)
			start = time.Now()
			warm, err := prepare(ctx, ids)
			check(t, err)
			warmTime := time.Since(start)
			if cold.Stats().Ready != count || cold.Stats().Recomputed != count || warm.Stats().Ready != count || warm.Stats().Reused != count || cold.ID() != warm.ID() {
				t.Fatal("基线快照不一致", cold.Stats(), warm.Stats())
			}
			start = time.Now()
			check(t, warm.Validate(ctx))
			validateTime := time.Since(start)
			list := warm.Files()
			start = time.Now()
			body, err := json.Marshal(list)
			check(t, err)
			jsonTime := time.Since(start)
			runtime.GC()
			runtime.ReadMemStats(&after)
			t.Logf("CAPACITY_STORE_BASELINE tracks=%d releases=%d sources=%d cold_ms=%d warm_ms=%d validate_ms=%d json_ms=%d json_bytes=%d heap_before_bytes=%d heap_two_snapshots_bytes=%d", count, len(ids), scenario.sources, coldTime.Milliseconds(), warmTime.Milliseconds(), validateTime.Milliseconds(), jsonTime.Milliseconds(), len(body), before.HeapAlloc, after.HeapAlloc)
			runtime.KeepAlive(cold)
			runtime.KeepAlive(warm)
			for _, i := range []int{0, count / 2, count - 1} {
				v, err := warm.Open(ctx, list[i].Path)
				check(t, err)
				if v.Size() != list[i].Size {
					v.Close()
					t.Fatal("虚拟尺寸不一致")
				}
				check(t, v.Close())
			}
			if warm.ResourceStats().ActiveHandles != 0 {
				t.Fatal("句柄未释放")
			}
			if scale != "" {
				measureCapacityScale(t, ctx, s, prepare, warm, ids, files, root, raw, scenario.tracksPerRelease)
			}
			if detail {
				measureCapacityPhases(t, ctx, s, warm, scenario.sources)
			}
		})
	}
}

// 独立诊断调用复用正式路径，不修改生产实现。前三个时间为同一轮
// 暖属性计划、投影及属性准备的分段时间；后续为另外的对照探针，
// 与前三段重叠，不相加为快照总耗时。
func measureCapacityPhases(t *testing.T, ctx context.Context, s *Store, snap *VirtualSnapshot, sources int) {
	t.Helper()
	var planTime, projectionTime, attrTime, siteTime, metadataTime, coverTime time.Duration
	files := snap.Files()
	for _, f := range files {
		start := time.Now()
		p, err := s.virtualPlan(ctx, f.TrackID)
		planTime += time.Since(start)
		check(t, err)
		start = time.Now()
		state, _, err := snapshotStateFor(f.TrackID, p, nil, s.virtualConfig.Naming)
		projectionTime += time.Since(start)
		check(t, err)
		start = time.Now()
		attr, err := s.prepareVirtualAttribute(ctx, p)
		attrTime += time.Since(start)
		check(t, err)
		if state.Path != f.Path || state.Dependency != f.Dependency || attr.Dependency != f.Dependency || !attr.Reused || attr.Layout.Size != f.Size {
			t.Fatal("分段诊断与已发布候选不一致")
		}

		start = time.Now()
		observed, err := s.openVerifiedObservation(ctx, p.ref.LocationID)
		check(t, err)
		stable := observed.source == p.observed && virtualObservationStable(observed)
		observed.close()
		siteTime += time.Since(start)
		if !stable {
			t.Fatal("来源观察不一致")
		}
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	check(t, err)
	defer tx.Rollback()
	for _, f := range files {
		start := time.Now()
		_, err = readEffectiveMetadata(ctx, tx, "track", f.TrackID)
		metadataTime += time.Since(start)
		check(t, err)
		start = time.Now()
		_, err = readCoverView(ctx, tx, "track", f.TrackID)
		coverTime += time.Since(start)
		check(t, err)
	}
	check(t, tx.Commit())
	t.Logf("CAPACITY_PHASE_PROFILE tracks=%d sources=%d plan_ms=%d projection_ms=%d warm_attr_ms=%d site_probe_ms=%d metadata_probe_ms=%d cover_probe_ms=%d", len(files), sources, planTime.Milliseconds(), projectionTime.Milliseconds(), attrTime.Milliseconds(), siteTime.Milliseconds(), metadataTime.Milliseconds(), coverTime.Milliseconds())
}

// 规模断言沿用同一快照与属性路径；原件为短合成 FLAC 结构，
// 比较压缩帧原字节而非声称独立解码通过。
func measureCapacityScale(t *testing.T, ctx context.Context, s *Store, prepare func(context.Context, []int64) (*VirtualSnapshot, error), warm *VirtualSnapshot, ids []int64, sources []Entry, root string, raw []byte, tracksPerRelease int) {
	t.Helper()
	list := warm.Files()
	if len(list) != len(sources) || len(warm.Issues()) != 0 {
		t.Fatal("规模快照数量异常")
	}
	seen := make(map[int64]bool, len(list))
	locations := make(map[int64]bool, len(list))
	for i, f := range list {
		if seen[f.TrackID] || locations[f.Source.LocationID] || i > 0 && list[i-1].Path >= f.Path {
			t.Fatal("规模快照重复曲目、来源或路径")
		}
		seen[f.TrackID], locations[f.Source.LocationID] = true, true
		got, ok := warm.Lookup(f.Path)
		if !ok || got != f {
			t.Fatal("规模快照索引不符")
		}
	}
	for _, f := range sources {
		if !locations[f.ID] {
			t.Fatal("规模快照遗漏独立源")
		}
	}
	sourceMeta, err := flac.Parse(bytes.NewReader(raw), int64(len(raw)))
	check(t, err)
	read := func(snapshot *VirtualSnapshot, f VirtualFile) []byte {
		t.Helper()
		v, err := snapshot.Open(ctx, f.Path)
		check(t, err)
		defer v.Close()
		body, err := io.ReadAll(io.NewSectionReader(v, 0, v.Size()))
		check(t, err)
		m, err := flac.Parse(bytes.NewReader(body), int64(len(body)))
		check(t, err)
		if int64(len(body)) != f.Size || !bytes.Equal(body[m.FrameOffset:], raw[sourceMeta.FrameOffset:]) {
			t.Fatal("规模抽样虚拟文件大小或压缩帧不符")
		}
		return body
	}
	start := time.Now()
	for i := 0; i < 32; i++ {
		read(warm, list[i*(len(list)-1)/31])
	}
	readTime := time.Since(start)
	first := list[0]
	before := read(warm, first)
	release, err := s.Release(ctx, ids[0])
	check(t, err)
	release.Title += " changed"
	check(t, s.UpdateRelease(ctx, release))
	if err := warm.Validate(ctx); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("父级修改后旧快照仍可发布", err)
	}
	start = time.Now()
	next, err := prepare(ctx, ids)
	check(t, err)
	refreshTime := time.Since(start)
	if next.ID() == warm.ID() || next.Stats().Ready != len(list) || next.Stats().Recomputed != tracksPerRelease || next.Stats().Reused != len(list)-tracksPerRelease {
		t.Fatal("规模局部失效异常", next.Stats())
	}
	if !bytes.Equal(before, read(warm, first)) {
		t.Fatal("旧快照内容受管理修改污染")
	}
	for _, f := range next.Files() {
		if f.TrackID == first.TrackID {
			if f.Path == first.Path || bytes.Equal(before, read(next, f)) {
				t.Fatal("新快照未投影父级修改")
			}
			break
		}
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := prepare(canceled, ids); !errors.Is(err, context.Canceled) {
		t.Fatal("规模取消未生效", err)
	}
	tooManyReleases := make([]int64, 0, len(ids)+1)
	tooManyReleases = append(tooManyReleases, ids...)
	tooManyReleases = append(tooManyReleases, ids[0])
	if _, err := s.prepareVirtualSnapshot(ctx, tooManyReleases, len(ids), len(list)); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("发行版数量超限未拒绝", err)
	}
	if _, err := s.prepareVirtualSnapshot(ctx, ids, len(ids), len(list)-1); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("曲目数量超限未拒绝", err)
	}
	for _, f := range sources {
		body, err := os.ReadFile(filepath.Join(root, f.Path))
		check(t, err)
		if !bytes.Equal(body, raw) {
			t.Fatal("原件内容变化")
		}
	}
	for _, snapshot := range []*VirtualSnapshot{warm, next} {
		stats := snapshot.ResourceStats()
		if stats.ActiveHandles != 0 || stats.HeaderBytes != 0 {
			t.Fatal("规模抽样句柄未归还", stats)
		}
	}
	t.Logf("CAPACITY_SCALE_PASS tracks=%d releases=%d tracks_per_release=%d independent_sources=%d sampled_reads=32 sampled_ms=%d refresh_ms=%d recomputed=%d reused=%d old_snapshot=true source_bytes_unchanged=true release_limit_rejected=true track_limit_rejected=true canceled=true active=0", len(list), len(ids), tracksPerRelease, len(sources), readTime.Milliseconds(), refreshTime.Milliseconds(), next.Stats().Recomputed, next.Stats().Reused)
}

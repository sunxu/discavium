package archive

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// 仅测当前生产上限内的真实 Store 路径；复用一个合成音频源，
// 不代表独立源文件、真实挂载或 100000 首容量验收。
func TestVirtualCapacityBaseline(t *testing.T) {
	if os.Getenv("DISCAVIUM_TEST_CAPACITY") != "1" {
		t.Skip("显式启用容量基线")
	}
	type scenario struct {
		name    string
		count   int
		sources int
	}
	cases := []scenario{{"100", 100, 1}, {"1000", 1000, 1}}
	detail := os.Getenv("DISCAVIUM_TEST_CAPACITY_DETAIL") == "1"
	if detail {
		cases = []scenario{{"shared", 1000, 1}, {"independent", 1000, 1000}}
	}
	for _, scenario := range cases {
		t.Run(scenario.name, func(t *testing.T) {
			count := scenario.count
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
			ids := make([]int64, 0, count/10)
			for i := 0; i < count/10; i++ {
				r, err := s.CreateRelease(ctx, Release{Title: fmt.Sprintf("Album %05d", i)})
				check(t, err)
				ids = append(ids, r.ID)
				d, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID})
				check(t, err)
				ar, err := s.ConfirmArchiveRelease(ctx, g.ID, r.ID, "partial")
				check(t, err)
				for j := 0; j < 10; j++ {
					title := fmt.Sprintf("Track %02d", j)
					track, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID, Title: &title})
					check(t, err)
					f := files[(i*10+j)%len(files)]
					_, err = s.ConfirmTrackAsset(ctx, track.ID, ar, memberIDs[f.OriginalFileID], f.VersionID)
					check(t, err)
				}
			}
			runtime.GC()
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			start := time.Now()
			cold, err := s.PrepareVirtualSnapshot(ctx, ids)
			check(t, err)
			coldTime := time.Since(start)
			start = time.Now()
			warm, err := s.PrepareVirtualSnapshot(ctx, ids)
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

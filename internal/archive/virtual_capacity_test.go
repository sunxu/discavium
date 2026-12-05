package archive

import (
	"context"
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
	for _, count := range []int{100, 1000} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			ctx := context.Background()
			root, data := t.TempDir(), t.TempDir()
			raw := tagFixture(t, []string{"TITLE=baseline", "ALBUM=source"})
			check(t, os.WriteFile(filepath.Join(root, "track.flac"), raw, 0600))
			s, err := Open(ctx, data)
			check(t, err)
			defer s.Close()
			_, err = s.Scan(ctx, root, false)
			check(t, err)
			files, err := s.List(ctx, 0, 100)
			check(t, err)
			if len(files) != 1 {
				t.Fatal("合成来源数量异常")
			}
			g, err := s.CreateGroup(ctx, "capacity fixture")
			check(t, err)
			check(t, s.AddMember(ctx, g.ID, files[0].OriginalFileID))
			members, err := s.Members(ctx, g.ID, 0, 100)
			check(t, err)
			if len(members) != 1 {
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
					_, err = s.ConfirmTrackAsset(ctx, track.ID, ar, members[0].ID, files[0].VersionID)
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
			t.Logf("CAPACITY_STORE_BASELINE tracks=%d releases=%d sources=1 cold_ms=%d warm_ms=%d validate_ms=%d json_ms=%d json_bytes=%d heap_before_bytes=%d heap_two_snapshots_bytes=%d", count, len(ids), coldTime.Milliseconds(), warmTime.Milliseconds(), validateTime.Milliseconds(), jsonTime.Milliseconds(), len(body), before.HeapAlloc, after.HeapAlloc)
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
		})
	}
}

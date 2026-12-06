package archive

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sync/atomic"
	"testing"
	"time"
)

func stage5ReadDigest(ctx context.Context, snap *VirtualSnapshot, path string) ([32]byte, error) {
	var out [32]byte
	v, err := snap.Open(ctx, path)
	if err != nil {
		return out, err
	}
	h := sha256.New()
	n, readErr := io.Copy(h, io.NewSectionReader(v, 0, v.Size()))
	closeErr := v.Close()
	if readErr != nil {
		return out, readErr
	}
	if closeErr != nil {
		return out, closeErr
	}
	if n != v.Size() {
		return out, fmt.Errorf("虚拟读取长度不符: %d", n)
	}
	copy(out[:], h.Sum(nil))
	return out, nil
}

// 复用既有样本、管理事务和虚拟快照。实际持续读取及管理并行，
// 不把小合成样本的进程内读取当作生产容量、实挂或真实播放器验收。
func TestStage5ActiveConcurrent(t *testing.T) {
	mode := os.Getenv("DISCAVIUM_STAGE5_CONCURRENT_MODE")
	if mode == "" {
		t.Skip("仅隔离持续并发验收")
	}
	duration, readPeriod, managePeriod, samplePeriod := 30*time.Minute, 250*time.Millisecond, 10*time.Second, 5*time.Minute
	if mode == "smoke" {
		duration, readPeriod, managePeriod, samplePeriod = 4*time.Second, 50*time.Millisecond, 300*time.Millisecond, time.Second
	} else if mode != "full" {
		t.Fatal("未知验收模式")
	}
	ctx := context.Background()
	root := t.TempDir()
	check(t, os.WriteFile(filepath.Join(root, "track.flac"), tagFixture(t, []string{"TITLE=fixture", "ALBUM=fixture album", "DISCNUMBER=1", "TRACKNUMBER=1"}), 0600))
	check(t, os.WriteFile(filepath.Join(root, "cover.png"), coverFixture(t, "png"), 0600))
	original, originalSize, err := sampleSnapshot(root)
	check(t, err)
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	scan, err := s.Scan(ctx, root, true)
	check(t, err)
	files, err := s.List(ctx, 0, 500)
	check(t, err)
	g, err := s.CreateGroup(ctx, "fixture archive")
	check(t, err)
	for _, f := range files {
		check(t, s.AddMember(ctx, g.ID, f.OriginalFileID))
	}
	members, err := s.Members(ctx, g.ID, 0, 500)
	check(t, err)
	fixture := acceptSampleRelease(t, ctx, s, g.ID, files, members)
	metadata := acceptSampleMetadata(t, ctx, s, root, fixture.receipt, files, members)
	metadata.verify(t, ctx, s)
	ar, err := s.ConfirmArchiveRelease(ctx, g.ID, fixture.receipt.ReleaseID, "partial")
	check(t, err)
	var sources []TagSource
	for _, source := range fixture.receipt.Sources {
		_, err = s.ConfirmTrackAsset(ctx, source.TrackID, ar, source.MemberID, source.VersionID)
		check(t, err)
		sources = append(sources, source.TagSource)
	}
	base, err := s.Release(ctx, fixture.receipt.ReleaseID)
	check(t, err)
	other, err := s.CreateRelease(ctx, Release{Title: base.Title, CatalogNumber: mbTestPtr("other"), Label: mbTestPtr("other label")})
	check(t, err)
	disc, err := s.CreateDisc(ctx, Disc{ReleaseID: other.ID, Number: mbTestPtr(int64(1))})
	check(t, err)
	_, err = s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: disc.ID, Number: mbTestPtr(int64(1)), Title: mbTestPtr("other track")})
	check(t, err)
	snap, err := s.PrepareVirtualSnapshot(ctx, []int64{base.ID})
	check(t, err)
	if len(snap.Files()) != 1 || len(snap.Issues()) != 0 {
		t.Fatal("并发夹具虚拟快照不完整")
	}
	path := snap.Files()[0].Path
	digest, err := stage5ReadDigest(ctx, snap, path)
	check(t, err)
	var reads, cycles atomic.Int64
	stop := make(chan struct{})
	done := make(chan error, 2)
	worker := func(period time.Duration, count *atomic.Int64, action func(context.Context, int64) error) {
		go func() {
			ticker := time.NewTicker(period)
			defer ticker.Stop()
			for {
				select {
				case <-stop:
					done <- nil
					return
				default:
				}
				work, cancel := context.WithTimeout(ctx, 15*time.Second)
				err := action(work, count.Load()+1)
				cancel()
				if err != nil {
					done <- err
					return
				}
				count.Add(1)
				select {
				case <-stop:
					done <- nil
					return
				case <-ticker.C:
				}
			}
		}()
	}
	read := func(ctx context.Context, _ int64) error {
		got, err := stage5ReadDigest(ctx, snap, path)
		if err != nil {
			return err
		}
		if got != digest {
			return fmt.Errorf("旧快照字节变化")
		}
		return nil
	}
	manage := func(ctx context.Context, i int64) error {
		repeat, err := s.ScanRegistered(ctx, scan.StorageID, false)
		if err != nil {
			return err
		}
		if repeat.NewObservations != 0 || repeat.Unchanged != len(files) {
			return fmt.Errorf("重扫结果异常: %+v", repeat)
		}
		releases, err := s.SearchReleases(ctx, base.Title, 0, 100)
		if err != nil {
			return err
		}
		if len(releases) != 2 {
			return fmt.Errorf("发行查询数量变化")
		}
		candidates, err := s.LocalReleaseCandidates(ctx, g.ID, sources, base.Title)
		if err != nil {
			return err
		}
		if len(candidates.Candidates) != 2 {
			return fmt.Errorf("本地候选数量变化")
		}
		value := fmt.Sprintf("concurrent-label-%d", i)
		raw, err := json.Marshal(value)
		if err != nil {
			return err
		}
		req := ReleaseBatchRequest{ReleaseIDs: []int64{base.ID, other.ID}, Field: "label", Operation: "set", Value: raw}
		preview, err := s.PreviewReleaseBatch(ctx, req)
		if err != nil {
			return err
		}
		input := ReleaseBatchConfirm{RequestKey: fmt.Sprintf("stage5-concurrent-batch-%06d", i), Token: preview.Token, Request: req}
		receipt, err := s.ConfirmReleaseBatch(ctx, input)
		if err != nil {
			return err
		}
		for _, id := range req.ReleaseIDs {
			r, err := s.Release(ctx, id)
			if err != nil {
				return err
			}
			if r.Label == nil || *r.Label != value {
				return fmt.Errorf("批量确认值不符")
			}
		}
		restored, err := s.RestoreReleaseBatch(ctx, receipt.ID)
		if err != nil {
			return err
		}
		again, err := s.ConfirmReleaseBatch(ctx, input)
		if err != nil {
			return err
		}
		if restored.RestoredAt == nil || !reflect.DeepEqual(restored, again) {
			return fmt.Errorf("已恢复批次重放变化")
		}
		for _, before := range []Release{base, other} {
			r, err := s.Release(ctx, before.ID)
			if err != nil {
				return err
			}
			if !reflect.DeepEqual(r.Label, before.Label) {
				return fmt.Errorf("批量恢复值不符")
			}
		}
		return nil
	}
	start := time.Now()
	sample := func() (int, int) {
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		fds := -1
		if entries, err := os.ReadDir("/proc/self/fd"); err == nil {
			fds = len(entries)
		}
		goroutines := runtime.NumGoroutine()
		t.Logf("N09_ACTIVE_SAMPLE mode=%s seconds=%d reads=%d management_cycles=%d heap_live=%d heap_system=%d goroutines=%d fds=%d active_handles=%d", mode, int(time.Since(start).Seconds()), reads.Load(), cycles.Load(), m.HeapAlloc, m.HeapSys, goroutines, fds, snap.ResourceStats().ActiveHandles)
		return goroutines, fds
	}
	baseG, baseFD := sample()
	worker(readPeriod, &reads, read)
	worker(managePeriod, &cycles, manage)
	timer := time.NewTimer(duration)
	defer timer.Stop()
	ticker := time.NewTicker(samplePeriod)
	defer ticker.Stop()
	var workerErr error
	remaining := 2
observe:
	for {
		select {
		case <-timer.C:
			break observe
		case err := <-done:
			workerErr = err
			remaining--
			break observe
		case <-ticker.C:
			sample()
		}
	}
	close(stop)
	for i := 0; i < remaining; i++ {
		if err := <-done; err != nil && workerErr == nil {
			workerErr = err
		}
	}
	check(t, workerErr)
	finalG, finalFD := sample()
	if snap.ResourceStats().ActiveHandles != 0 || finalG > baseG+4 || (baseFD >= 0 && finalFD > baseFD+2) {
		t.Fatal("结束时资源未回归")
	}
	if mode == "full" && (time.Since(start) < duration || reads.Load() < 3000 || cycles.Load() < 60) {
		t.Fatal("持续实际工作量不足")
	}
	if reads.Load() == 0 || cycles.Load() == 0 {
		t.Fatal("缺少实际并发工作")
	}
	rebuilt, err := s.PrepareVirtualSnapshot(ctx, []int64{base.ID})
	check(t, err)
	if len(rebuilt.Files()) != 1 || rebuilt.Files()[0].Path != path {
		t.Fatal("恢复后虚拟路径变化")
	}
	got, err := stage5ReadDigest(ctx, rebuilt, path)
	check(t, err)
	if got != digest || rebuilt.ResourceStats().ActiveHandles != 0 {
		t.Fatal("恢复后虚拟字节或句柄异常")
	}
	links, err := s.ArchiveReleaseLinks(ctx, other.ID, 0, 100)
	check(t, err)
	if len(links) != 0 {
		t.Fatal("候选或批处理建立了未确认关系")
	}
	after, size, err := sampleSnapshot(root)
	check(t, err)
	if size != originalSize || !reflect.DeepEqual(original, after) {
		t.Fatal("原件变化")
	}
	t.Logf("N09_ACTIVE_CONCURRENT_PASS mode=%s seconds=%d reads=%d management_cycles=%d scan=true candidate=true batch_restore=true replay=true old_snapshot=true rebuilt=true no_unauthorized_links=true source_unchanged=true active_handles=0", mode, int(time.Since(start).Seconds()), reads.Load(), cycles.Load())
}

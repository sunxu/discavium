package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/sunxu/discavium/internal/archive"
	"github.com/sunxu/discavium/internal/virtualmount"
	"github.com/sunxu/discavium/internal/virtualname"
)

// 独立实验仅消费已经核验的新管理冷库与旧只读物理镜像；不生成或修补原件。
func TestV080RetainedNamingCapacity(t *testing.T) {
	kind := os.Getenv("DISCAVIUM_V080_RETAINED_MEASURE")
	if kind == "" {
		t.Skip("显式启用保留十万首配置命名专项")
	}
	if kind != "ordinary" && kind != "mixed" {
		t.Fatal("不支持的容量夹具")
	}
	const count = 100000
	const data = "/mnt/discavium-v080-capacity-data"
	const point = "/mnt/discavium-v080-mount-point"
	ctx, cancel := context.WithTimeout(t.Context(), 55*time.Minute)
	defer cancel()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	var s *archive.Store
	var m *virtualmount.Manager
	defer func() {
		if m != nil {
			stopCtx, done := context.WithTimeout(context.Background(), 20*time.Second)
			err := m.Unmount(stopCtx)
			done()
			if err != nil || m.Status().State != "idle" {
				t.Errorf("HOLD: 未确认正常卸载，保留隔离根和管理库: %v", err)
				return
			}
		}
		if s != nil {
			must(s.Close())
		}
	}()
	raw, err := os.ReadFile(filepath.Join(data, "release_ids.json"))
	must(err)
	var releaseIDs []int64
	must(json.Unmarshal(raw, &releaseIDs))
	wantReleases := count
	if kind == "mixed" {
		wantReleases = count / 2
	}
	if len(releaseIDs) != wantReleases {
		t.Fatal("历史管理登记范围不符", len(releaseIDs))
	}
	for i, id := range releaseIDs {
		if id != int64(i+1) {
			t.Fatal("发行身份真值不符", i, id)
		}
	}
	s, err = archive.Open(ctx, data)
	must(err)
	configs, err := s.VirtualLibraryConfigs(ctx, 0, 10)
	must(err)
	if len(configs) != 1 {
		t.Fatal("必须从独立单配置冷库开始")
	}
	cfg := configs[0]
	cfg.Settings = archive.DefaultVirtualLibrarySettings()
	// 历史合成登记确实没有碟号或正式总碟数。明确平铺，不伪造资料。
	cfg.Settings.Naming.Layout = "flat"
	cfg, err = s.SaveVirtualLibraryConfig(ctx, cfg)
	must(err)
	sampler := startCapacityMemorySampler()
	defer sampler.stop()
	prepare := func(phase string, previous *archive.VirtualSnapshot) archive.VirtualLibraryPreparation {
		t.Helper()
		start := time.Now()
		p, err := s.PrepareVirtualLibrarySnapshot(ctx, cfg.ID, cfg.Revision, previous)
		must(err)
		must(p.Snapshot.Validate(ctx))
		stats := p.Snapshot.Stats()
		files := p.Snapshot.Files()
		if len(files) != count || stats.Ready != count || len(p.Issues) != 0 || len(p.Snapshot.ReleaseIDs()) != wantReleases {
			t.Fatal("真实可输出范围不完整", phase, stats, len(files), len(p.Issues))
		}
		seen := make(map[string]bool, count)
		ids := make(map[int64]bool, count)
		for _, f := range files {
			k := virtualname.CompareKey(f.Path)
			if seen[k] || ids[f.TrackID] || f.HTOAConfirmationID != 0 || f.Size <= f.HeaderSize || f.MtimeNS <= 0 {
				t.Fatal("路径、身份或属性不符", phase, f)
			}
			seen[k], ids[f.TrackID] = true, true
		}
		db, err := os.Stat(filepath.Join(data, "discavium.db"))
		must(err)
		var heap runtime.MemStats
		runtime.ReadMemStats(&heap)
		t.Logf("V805_CAPACITY_PHASE kind=%s phase=%s outputs=%d releases=%d elapsed_ms=%d frame_scans=%d index_builds=%d sample_view_builds=%d ordinary_layout_builds=%d site_checks=%d reused_releases=%d rebuilt_releases=%d recomputed=%d heap_bytes=%d db_bytes=%d", kind, phase, len(files), wantReleases, time.Since(start).Milliseconds(), p.AudioWork.FrameScanAttempts, p.AudioWork.FrameIndexBuilds, p.AudioWork.SampleViewBuilds, p.AudioWork.OrdinaryLayoutBuilds, p.AudioWork.FrozenSiteChecks, p.ReusedReleases, p.RebuiltReleases, p.AudioStats.Recomputed, heap.HeapAlloc, db.Size())
		return p
	}
	cold := prepare("cold", nil)
	warm := prepare("warm", cold.Snapshot)
	if warm.Snapshot.ID() != cold.Snapshot.ID() {
		t.Fatal("无变化暖基线不一致")
	}
	cold = archive.VirtualLibraryPreparation{}
	old := warm.Snapshot.Files()
	byID := make(map[int64]archive.VirtualFile, count)
	for _, f := range old {
		byID[f.TrackID] = f
	}
	// 只改变目录表达式；不修改任何管理元数据或源记录。
	cfg.Settings.Naming.ReleaseTemplate = "Catalog/" + cfg.Settings.Naming.ReleaseTemplate
	cfg, err = s.SaveVirtualLibraryConfig(ctx, cfg)
	must(err)
	next := prepare("renamed", warm.Snapshot)
	newFiles := next.Snapshot.Files()
	expected := make(map[string]archive.VirtualFile, count)
	for _, f := range newFiles {
		before, ok := byID[f.TrackID]
		if !ok || before.Path == f.Path || before.Dependency != f.Dependency || before.Size != f.Size || before.HeaderSize != f.HeaderSize || before.Source != f.Source || before.MtimeNS != f.MtimeNS {
			t.Fatal("纯命名改变音频或文件内容时间", before, f)
		}
		expected[f.Path] = f
	}
	samples := map[int64][]byte{}
	read := func(v *archive.VirtualSnapshot, path string) []byte {
		t.Helper()
		h, err := v.Open(ctx, path)
		must(err)
		defer h.Close()
		body, err := io.ReadAll(io.NewSectionReader(h, 0, h.Size()))
		must(err)
		if int64(len(body)) != h.Size() {
			t.Fatal("输出长度不符", path)
		}
		return body
	}
	start := time.Now()
	for i := 0; i < 32; i++ {
		f := newFiles[i*(count-1)/31]
		want := read(warm.Snapshot, byID[f.TrackID].Path)
		got := read(next.Snapshot, f.Path)
		if !bytes.Equal(want, got) {
			t.Fatal("新旧路径真实字节不同", f.TrackID)
		}
		samples[f.TrackID] = got
	}
	t.Logf("V805_CAPACITY_READ_SAMPLE kind=%s tracks=%d elapsed_ms=%d bytes_equal=true", kind, len(samples), time.Since(start).Milliseconds())
	work := next.AudioWork
	if work.FrameScanAttempts != 0 || work.FrameIndexBuilds != 0 || work.SampleViewBuilds != 0 || work.OrdinaryLayoutBuilds != 0 || next.RebuiltReleases != 0 || next.AudioStats.Recomputed != 0 {
		t.Fatalf("V805_CAPACITY_ZERO_FAIL kind=%s work=%+v rebuilt=%d recomputed=%d; 不降低安全门槛，不将实际扫描算成零", kind, work, next.RebuiltReleases, next.AudioStats.Recomputed)
	}
	t.Logf("V805_CAPACITY_ZERO_PASS kind=%s tracks=%d frame_scans=0 index_builds=0 sample_view_builds=0 ordinary_layout_builds=0 recomputed=0 dependencies_equal=true", kind, count)

	// 重新打开真实管理库，检查文件及目录时间稳定。冷进程安全核验单列计数。
	wantID := next.Snapshot.ID()
	warm = archive.VirtualLibraryPreparation{}
	next = archive.VirtualLibraryPreparation{}
	must(s.Close())
	s = nil
	runtime.GC()
	s, err = archive.Open(ctx, data)
	must(err)
	recovered := prepare("recovery", nil)
	if recovered.Snapshot.ID() != wantID {
		t.Fatal("重启后路径/内容/时间不一致")
	}
	if recovered.RebuiltReleases != 0 || recovered.AudioStats.Recomputed != 0 {
		t.Fatal("重启重建已持久冻结的音频布局")
	}
	// 生产 Manager + 原生 FUSE 后端。真正枚举实际挂载点，检查所有文件。
	m = virtualmount.NewManager(s)
	start = time.Now()
	must(m.ApplyConfigured(ctx, point, cfg.ID, func(ctx context.Context, previous virtualmount.Snapshot) (virtualmount.Snapshot, error) {
		return recovered.Snapshot, recovered.Snapshot.Validate(ctx)
	}))
	if status := m.Status(); status.State != "mounted" || status.FileCount != count || status.ConfigID != cfg.ID || status.Published != wantID {
		t.Fatal("实际挂载状态不符", status)
	}
	t.Logf("V080_CAPACITY_MOUNT kind=%s tracks=%d elapsed_ms=%d", kind, count, time.Since(start).Milliseconds())
	start = time.Now()
	must(filepath.WalkDir(point, func(p string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		rel, err := filepath.Rel(point, p)
		if err != nil {
			return err
		}
		key := filepath.ToSlash(rel)
		f, ok := expected[key]
		if !ok {
			return fmt.Errorf("重复或未知路径 %s", key)
		}
		info, err := e.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.Size() != f.Size || info.ModTime().UnixNano() != f.MtimeNS {
			return fmt.Errorf("文件属性不符 %s", key)
		}
		delete(expected, key)
		if want, ok := samples[f.TrackID]; ok {
			body, err := os.ReadFile(p)
			if err != nil || !bytes.Equal(body, want) {
				return fmt.Errorf("挂载读取与快照不符 %s: %v", key, err)
			}
			if out, err := exec.CommandContext(ctx, "flac", "--silent", "--test", p).CombinedOutput(); err != nil {
				return fmt.Errorf("独立 FLAC 校验失败 %s: %v %s", key, err, out)
			}
		}
		return nil
	}))
	if len(expected) != 0 {
		t.Fatal("实际枚举遗漏", len(expected))
	}
	if err := m.Unmount(ctx); err != nil || m.Status().State != "idle" {
		t.Fatal("实际卸载失败", err)
	}
	m = nil
	peak := sampler.stop()
	t.Logf("V080_CAPACITY_MOUNT_PASS kind=%s tracks=%d sampled_reads=%d enumerate_read_ms=%d peak_heap_bytes=%d peak_rss_bytes=%d rss_samples=%d actual_mtime=true clean_unmount=true", kind, count, len(samples), time.Since(start).Milliseconds(), peak.heap, peak.rss, peak.rssSamples)
}

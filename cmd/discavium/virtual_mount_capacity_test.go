package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/sunxu/discavium/internal/archive"
	"github.com/sunxu/discavium/internal/flac"
	"github.com/sunxu/discavium/internal/virtualmount"
)

// C3 使用正式 Store、HTTP 路由、Manager 和 OS 驱动；不接触用户档案。
// smoke 验证同一测试的有限端到端路径；100000 才是容量专项。
func TestRealMountCapacity(t *testing.T) {
	mode := os.Getenv("DISCAVIUM_TEST_REAL_CAPACITY")
	count := 32
	switch mode {
	case "":
		t.Skip("显式启用真实挂载容量验收")
	case "smoke":
	case "10000":
		count = 10000
	case "100000":
		count = 100000
	default:
		t.Fatal("容量验收只允许 smoke、10000 或 100000")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Minute)
	defer cancel()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}

	// 不使用 t.TempDir 自动递归清理仍可能挂载的路径。只有确认正常卸载后才删除。
	workspace := os.Getenv("DISCAVIUM_HTTP_CAPACITY_WORKSPACE")
	fixtureMode := os.Getenv("DISCAVIUM_FIXTURE_MODE")
	retain := workspace != ""
	if retain && fixtureMode != "seed" && fixtureMode != "warm" && fixtureMode != "cold" {
		t.Fatal("必须明确指定隔离镜像模式")
	}
	var temp string
	var err error
	if retain {
		temp = workspace
		if fixtureMode == "seed" {
			entries, err := os.ReadDir(temp)
			must(err)
			if len(entries) != 0 {
				t.Fatal("新建镜像目录必须为空")
			}
		}
	} else {
		temp, err = os.MkdirTemp("", "discavium-c3-")
		must(err)
	}
	temp, err = filepath.EvalSymlinks(temp)
	must(err)
	t.Logf("C3_ISOLATED_ROOT %s", temp)
	root, data, point := filepath.Join(temp, "source"), filepath.Join(temp, "data"), filepath.Join(temp, "mount")
	var manager *virtualmount.Manager
	var store *archive.Store
	defer func() {
		if manager != nil {
			until := time.Now().Add(10 * time.Second)
			for {
				c, stop := context.WithTimeout(context.Background(), 5*time.Second)
				err := manager.Unmount(c)
				stop()
				if err == nil && manager.Status().State == "idle" {
					break
				}
				if !errors.Is(err, virtualmount.ErrBusy) || time.Now().After(until) {
					t.Errorf("C3_HOLD 正常卸载未确认，保留隔离目录 %s: %v", temp, err)
					return
				}
				time.Sleep(100 * time.Millisecond)
			}
		}
		if store != nil {
			if err := store.Close(); err != nil {
				t.Error(err)
				return
			}
		}
		if retain {
			return
		}
		if err := os.RemoveAll(temp); err != nil {
			t.Error(err)
		}
	}()
	if !retain || fixtureMode == "seed" {
		must(os.Mkdir(root, 0700))
		must(os.Mkdir(data, 0700))
	}
	if runtime.GOOS != "windows" {
		must(os.MkdirAll(point, 0700))
	}

	// 与 D03 同一独立 FLAC 工具和 PCM 验证方式；普通独立文件，不使用硬链接。
	decoder, err := exec.LookPath("flac")
	must(err)
	pcm := make([]byte, 4410*4)
	for i := 0; i < len(pcm)/4; i++ {
		binary.LittleEndian.PutUint16(pcm[i*4:], uint16(i*17))
		binary.LittleEndian.PutUint16(pcm[i*4+2:], uint16(i*31))
	}
	rawPath, encoded := filepath.Join(temp, "fixture.raw"), filepath.Join(temp, "fixture.flac")
	if !retain || fixtureMode == "seed" {
		must(os.WriteFile(rawPath, pcm, 0600))
		cmd := exec.CommandContext(ctx, decoder, "--silent", "--force-raw-format", "--endian=little", "--sign=signed", "--channels=2", "--bps=16", "--sample-rate=44100", "--no-padding", "--no-seektable", "-T", "TITLE=original", "-o", encoded, rawPath)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("独立编码失败: %v %s", err, out)
		}
	} else {
		raw, err := os.ReadFile(rawPath)
		must(err)
		if !bytes.Equal(raw, pcm) {
			t.Fatal("复用夹具PCM不符")
		}
	}
	original, err := os.ReadFile(encoded)
	must(err)
	sourceMeta, err := flac.Parse(bytes.NewReader(original), int64(len(original)))
	must(err)

	setup := time.Now()
	store, err = archive.Open(ctx, data)
	must(err)
	var ids []int64
	var sources map[int64]bool
	if retain && fixtureMode != "seed" {
		raw, err := os.ReadFile(filepath.Join(temp, "release_ids.json"))
		must(err)
		must(json.Unmarshal(raw, &ids))
		sources = make(map[int64]bool, count)
		for after := int64(0); ; {
			page, err := store.List(ctx, after, 500)
			must(err)
			for _, f := range page {
				sources[f.ID] = true
			}
			if len(page) < 500 {
				break
			}
			after = page[len(page)-1].ID
		}
		if len(ids) != count || len(sources) != count {
			t.Fatal("复用范围不符")
		}
		t.Logf("CAPACITY_FIXTURE_ORDINARY_RESTORED tracks=%d no_registration=true", count)
	} else {
		ids, sources = capacityMountFixture(t, ctx, store, root, original, count)
		if retain {
			raw, err := json.Marshal(ids)
			must(err)
			must(os.WriteFile(filepath.Join(temp, "release_ids.json"), raw, 0600))
			t.Logf("CAPACITY_FIXTURE_ORDINARY_SEED_PASS tracks=%d releases=%d", count, len(ids))
			return
		}
	}
	manager = virtualmount.NewManager(store)
	t.Logf("C3_FIXTURE tracks=%d releases=%d independent_files=%d source_bytes=%d setup_ms=%d", count, len(ids), len(sources), int64(count)*int64(len(original)), time.Since(setup).Milliseconds())

	mux := http.NewServeMux()
	previews := new(virtualPreviewCache)
	defer previews.clear()
	registerReleaseRoutes(mux, store)
	registerVirtualMountRoutes(mux, store, manager, previews)
	server := httptest.NewUnstartedServer(mux)
	addr := server.Listener.Addr().String()
	server.Config.Handler = localAPIHandler(markMountChanges(mux, manager, previews), addr, addr)
	server.Config.ReadHeaderTimeout = 5 * time.Second
	server.Config.ReadTimeout = 10 * time.Second
	server.Config.WriteTimeout = 15 * time.Second
	server.Config.IdleTimeout = 30 * time.Second
	server.Start()
	defer server.Close()
	client := server.Client()
	client.Timeout = mountWorkTimeout + 15*time.Second

	request := func(method, path string, body any, code int, out any) {
		t.Helper()
		var raw []byte
		if body != nil {
			raw, err = json.Marshal(body)
			must(err)
		}
		r, err := http.NewRequestWithContext(ctx, method, server.URL+path, bytes.NewReader(raw))
		must(err)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Discavium-Write", "1")
		resp, err := client.Do(r)
		must(err)
		defer resp.Body.Close()
		// 单页最大500，选择最多十万 int64；不接受无界响应。
		b, err := io.ReadAll(io.LimitReader(resp.Body, (4<<20)+1))
		must(err)
		if resp.StatusCode != code || len(b) > 4<<20 {
			t.Fatalf("%s %s: status=%d want=%d bytes=%d body=%q", method, path, resp.StatusCode, code, len(b), b[:min(len(b), 300)])
		}
		if out != nil {
			must(json.Unmarshal(b, out))
		}
	}
	getStatus := func() virtualmount.Status {
		var v virtualmount.Status
		request("GET", mountAPI, nil, 200, &v)
		return v
	}
	var selected []int64
	request("GET", mountAPI+"/selection?q=C3", nil, 200, &selected)
	if !slices.Equal(ids, selected) {
		t.Fatal("HTTP 选择与明确发行版集合不一致")
	}
	// 同一进程的资源采样含测试夹具与 HTTP 客户端，不冒充服务独立峰值 RSS。
	sampler := startCapacityMemorySampler()
	defer sampler.stop()
	// 真实选择范围从零开始显式准备，逐步报告全部冷准备成本。
	prepareStarted := time.Now()
	type progress struct {
		Releases         int `json:"releases"`
		Tracks           int `json:"tracks"`
		CurrentReleases  int `json:"current_releases"`
		CurrentTracks    int `json:"current_tracks"`
		PreparedThisStep int `json:"prepared_this_step"`
	}
	var p progress
	selection := map[string]any{"release_ids": selected}
	request("POST", mountAPI+"/preparation", selection, 200, &p)
	expectedCurrent := 0
	if retain && fixtureMode == "warm" {
		expectedCurrent = count
	}
	if p.CurrentReleases != expectedCurrent || p.Tracks != count || p.Releases != count {
		t.Fatal("冷准备初始状态错误", p)
	}
	steps := 0
	for p.CurrentReleases < p.Releases {
		previous := p.CurrentReleases
		step := time.Now()
		request("POST", mountAPI+"/prepare", selection, 200, &p)
		elapsed := time.Since(step)
		if elapsed >= mountWorkTimeout || p.CurrentReleases <= previous || p.CurrentReleases-previous != p.PreparedThisStep {
			t.Fatal("准备步骤进度或预算错误", p, elapsed)
		}
		steps++
		if v := getStatus(); v.State != "idle" || v.FileCount != 0 || v.Published != "" {
			t.Fatal("准备阶段错误发布", v)
		}
		t.Logf("PROJECTION_HTTP_PREPARE_STEP tracks=%d step=%d current=%d step_ms=%d", count, steps, p.CurrentReleases, elapsed.Milliseconds())
	}
	if p.CurrentTracks != count {
		t.Fatal("准备曲目进度错误", p)
	}
	t.Logf("PROJECTION_HTTP_PREPARATION_TOTAL_PASS tracks=%d steps=%d prepare_ms=%d no_publication=true", count, steps, time.Since(prepareStarted).Milliseconds())
	var guardDB *sql.DB
	if retain && fixtureMode == "warm" {
		if steps != 0 {
			t.Fatal("暖夹具重复准备", steps)
		}
		guardDB, err = sql.Open("sqlite", filepath.Join(data, "discavium.db"))
		must(err)
		defer guardDB.Close()
		for _, table := range []string{"virtual_projection_manifest", "virtual_projection_record"} {
			for _, op := range []string{"INSERT", "UPDATE", "DELETE"} {
				_, err := guardDB.ExecContext(ctx, fmt.Sprintf("CREATE TRIGGER fixture_guard_%s_%s BEFORE %s ON %s BEGIN SELECT RAISE(ABORT,'warm fixture must not rebuild'); END", table, op, op, table))
				must(err)
			}
		}
	}
	t.Log("C3_PHASE mount")
	start := time.Now()
	var published virtualmount.Status
	request("POST", mountAPI+"/mount", map[string]any{"release_ids": selected, "path": point}, 200, &published)
	mountMS := time.Since(start).Milliseconds()
	if published.State != "mounted" || published.ReleaseCount != count || published.FileCount != count || published.IssueCount != 0 || published.Published == "" {
		t.Fatal("挂载摘要不完整", published)
	}
	t.Logf("C3_MOUNT tracks=%d mount_ms=%d", count, mountMS)

	// 分开记录首次准备和持久投影暖挂载。正常卸载后不删除数据库，
	// 新一次 HTTP 挂载须产生完全相同的快照 ID。
	var databaseBytes, walBytes int64
	for _, item := range []struct {
		name string
		size *int64
	}{{"discavium.db", &databaseBytes}, {"discavium.db-wal", &walBytes}} {
		info, err := os.Stat(filepath.Join(data, item.name))
		if err == nil {
			*item.size = info.Size()
		} else if !os.IsNotExist(err) || item.name == "discavium.db" {
			must(err)
		}
	}
	t.Logf("PROJECTION_HTTP_PREPARED_MOUNT_PASS tracks=%d mount_ms=%d database_bytes=%d wal_bytes=%d", count, mountMS, databaseBytes, walBytes)
	request("POST", mountAPI+"/unmount", struct{}{}, 200, nil)
	if v := getStatus(); v.State != "idle" || v.Active != 0 || v.Published != "" {
		t.Fatal("暖挂载前未正常卸载", v)
	}
	start = time.Now()
	var warm virtualmount.Status
	request("POST", mountAPI+"/mount", map[string]any{"release_ids": selected, "path": point}, 200, &warm)
	warmMS := time.Since(start).Milliseconds()
	if warm.State != "mounted" || warm.Published != published.Published || warm.FileCount != count || warm.IssueCount != 0 || warm.Pending {
		t.Fatal("暖挂载与首次不一致", warm)
	}
	t.Logf("PROJECTION_HTTP_WARM_PASS tracks=%d mount_ms=%d same_id=true normal_unmount=true", count, warmMS)
	published = warm
	start = time.Now()
	var unchanged virtualmount.Status
	request("POST", mountAPI+"/refresh", struct{}{}, 200, &unchanged)
	unchangedMS := time.Since(start).Milliseconds()
	if unchanged.State != "mounted" || unchanged.Published != published.Published || unchanged.Pending || unchanged.FileCount != count {
		t.Fatal("无变化刷新错误", unchanged)
	}
	t.Logf("PROJECTION_HTTP_UNCHANGED_PASS tracks=%d refresh_ms=%d same_id=true generation_guard=true", count, unchangedMS)

	manifest := func(v virtualmount.Status) []archive.VirtualFile {
		t.Helper()
		var all []archive.VirtualFile
		locations := make(map[int64]bool, count)
		for after := int64(0); ; {
			var page []archive.VirtualFile
			path := fmt.Sprintf("%s/published/%s/files?after=%d&limit=500", mountAPI, v.Published, after)
			request("GET", path, nil, 200, &page)
			if len(page) > 500 {
				t.Fatal("分页超过上限")
			}
			for _, row := range page {
				if row.TrackID <= after || locations[row.Source.LocationID] || !sources[row.Source.LocationID] {
					t.Fatal("分页重复、乱序或来源不符", row.TrackID)
				}
				locations[row.Source.LocationID] = true
				after = row.TrackID
			}
			all = append(all, page...)
			if len(page) < 500 {
				break
			}
		}
		var issues []archive.VirtualIssue
		request("GET", mountAPI+"/published/"+v.Published+"/issues?limit=1", nil, 200, &issues)
		if len(all) != count || len(issues) != 0 {
			t.Fatal("实际发布清单不完整", len(all), len(issues))
		}
		return all
	}
	walk := func(list []archive.VirtualFile) {
		t.Helper()
		expected := make(map[string]int64, len(list))
		for _, f := range list {
			if _, ok := expected[f.Path]; ok || f.Size <= 0 {
				t.Fatal("重复虚拟路径或无效大小", f.TrackID)
			}
			expected[f.Path] = f.Size
		}
		// Windows 挂载根是 reparse point；沿用 D03 从根目录的子项枚举。
		children, err := os.ReadDir(point)
		must(err)
		if len(children) != count {
			t.Fatal("单曲发行版根目录数量异常", len(children))
		}
		for _, child := range children {
			must(ctx.Err())
			if !child.IsDir() {
				t.Fatal("发行版根目录包含非目录项")
			}
			must(filepath.WalkDir(filepath.Join(point, child.Name()), func(path string, entry fs.DirEntry, err error) error {
				if err != nil || entry.IsDir() {
					return err
				}
				rel, err := filepath.Rel(point, path)
				if err != nil {
					return err
				}
				key := filepath.ToSlash(rel)
				size, ok := expected[key]
				if !ok {
					return fmt.Errorf("非预期或重复挂载路径 %q", key)
				}
				info, err := entry.Info()
				if err != nil {
					return err
				}
				if !info.Mode().IsRegular() || info.Size() != size {
					return fmt.Errorf("挂载文件属性不符 %q", key)
				}
				delete(expected, key)
				return nil
			}))
		}
		if len(expected) != 0 {
			t.Fatal("OS 枚举遗漏", len(expected))
		}
	}
	start = time.Now()
	list := manifest(published)
	if mode == "smoke" {
		parts := strings.Split(list[0].Path, "/")
		if len(parts) != 3 || parts[0] != fmt.Sprintf("_NUL.demo [r%d]", ids[0]) || parts[2] != fmt.Sprintf("_COM¹.song [t%d].flac", list[0].TrackID) {
			t.Fatal("Windows 保留设备名未在最终虚拟路径转义", list[0].Path)
		}
	}
	walk(list)
	walkMS := time.Since(start).Milliseconds()
	t.Logf("C3_ENUMERATION files=%d unique=true exact_size=true page_and_walk_ms=%d", len(list), walkMS)
	read := func(f archive.VirtualFile, decode bool) []byte {
		t.Helper()
		path := filepath.Join(point, filepath.FromSlash(f.Path))
		b, err := os.ReadFile(path)
		must(err)
		meta, err := flac.Parse(bytes.NewReader(b), int64(len(b)))
		must(err)
		if int64(len(b)) != f.Size || meta.FrameOffset != f.HeaderSize || !bytes.Equal(b[meta.FrameOffset:], original[sourceMeta.FrameOffset:]) {
			t.Fatal("实际挂载大小或压缩帧不一致", f.TrackID)
		}
		if decode {
			got, err := exec.CommandContext(ctx, decoder, "--silent", "--decode", "--stdout", "--force-raw-format", "--endian=little", "--sign=signed", path).Output()
			must(err)
			if !bytes.Equal(pcm, got) {
				t.Fatal("独立 PCM 不一致", f.TrackID)
			}
		}
		handle, err := os.Open(path)
		must(err)
		defer handle.Close()
		for _, offset := range []int64{0, f.HeaderSize - 5, f.HeaderSize + 7, f.Size - 3} {
			buf := make([]byte, 32)
			n, err := handle.ReadAt(buf, offset)
			want := min(int64(len(buf)), f.Size-offset)
			if int64(n) != want || !bytes.Equal(buf[:n], b[offset:offset+want]) || (want < int64(len(buf)) && err != io.EOF) || (want == int64(len(buf)) && err != nil) {
				t.Fatal("实际挂载随机区间或 EOF 不符", f.TrackID, offset, n, err)
			}
		}
		return b
	}
	start = time.Now()
	// 固定种子可复现的不同曲目，包含首末边界。
	sample := map[int]bool{0: true, len(list) - 1: true}
	random := rand.New(rand.NewSource(20261205))
	for len(sample) < min(32, len(list)) {
		sample[random.Intn(len(list))] = true
	}
	for i := range list {
		if sample[i] {
			read(list[i], true)
		}
	}
	sampleMS := time.Since(start).Milliseconds()

	if guardDB != nil {
		for _, table := range []string{"virtual_projection_manifest", "virtual_projection_record"} {
			for _, op := range []string{"INSERT", "UPDATE", "DELETE"} {
				_, err := guardDB.ExecContext(ctx, fmt.Sprintf("DROP TRIGGER fixture_guard_%s_%s", table, op))
				must(err)
			}
		}
		t.Logf("CAPACITY_FIXTURE_WARM_REUSE_PASS tracks=%d steps=0 no_projection_writes=true exact_id=true actual_fuse=true", count)
	}
	first := list[0]
	oldPath := filepath.Join(point, filepath.FromSlash(first.Path))
	oldBytes := read(first, false)
	held, err := os.Open(oldPath)
	must(err)
	defer held.Close()
	release, err := store.Release(ctx, ids[0])
	must(err)
	release.Title += " changed"
	request("PUT", fmt.Sprintf("/api/releases/%d", release.ID), release, 204, nil)
	start = time.Now()
	t.Log("C3_PHASE busy_refresh")
	request("POST", mountAPI+"/refresh", struct{}{}, 409, nil)
	busyMS := time.Since(start).Milliseconds()
	if v := getStatus(); v.State != "mounted" || v.Published != published.Published || !v.Pending {
		t.Fatal("忙碌刷新破坏旧会话", v)
	}
	buf, err := io.ReadAll(held)
	must(err)
	if !bytes.Equal(buf, oldBytes) || !bytes.Equal(read(first, false), oldBytes) {
		t.Fatal("旧会话原有及新打开句柄字节变化")
	}
	request("POST", mountAPI+"/unmount", struct{}{}, 409, nil)
	must(held.Close())

	t.Log("C3_PHASE refresh")
	start = time.Now()
	var refreshed virtualmount.Status
	request("POST", mountAPI+"/refresh", struct{}{}, 200, &refreshed)
	refreshMS := time.Since(start).Milliseconds()
	if refreshed.State != "mounted" || refreshed.Published == published.Published || refreshed.FileCount != count || refreshed.IssueCount != 0 || refreshed.Pending {
		t.Fatal("刷新摘要不符", refreshed)
	}
	request("GET", mountAPI+"/published/"+published.Published+"/files", nil, 409, nil)
	next := manifest(refreshed)
	if next[0].TrackID != first.TrackID || next[0].Path == first.Path || bytes.Equal(read(next[0], true), oldBytes) {
		t.Fatal("局部修改未发布")
	}
	if !slices.Equal(list[1:], next[1:]) {
		t.Fatal("局部修改污染其他曲目")
	}
	if _, err := os.Stat(oldPath); !os.IsNotExist(err) {
		t.Fatal("旧路径仍存在", err)
	}
	start = time.Now()
	walk(next)
	refreshWalkMS := time.Since(start).Milliseconds()
	path := filepath.Join(point, filepath.FromSlash(next[0].Path))
	if f, err := os.OpenFile(path, os.O_RDWR, 0600); err == nil {
		f.Close()
		t.Fatal("接受读写打开")
	}
	if _, err := store.Scan(ctx, point, false); err == nil {
		t.Fatal("虚拟挂载点被接纳为原件")
	}

	start = time.Now()
	request("POST", mountAPI+"/unmount", struct{}{}, 200, nil)
	unmountMS := time.Since(start).Milliseconds()
	if v := getStatus(); v.State != "idle" || v.Active != 0 || v.Published != "" || v.ReleaseCount != 0 {
		t.Fatal("卸载后状态未归还", v)
	}
	if d := manager.Diagnostics(); !d.Available || d.Active != 0 || d.RetainedResources != nil {
		t.Fatal("卸载后保留挂载资源", d)
	}
	for i := 0; i < count; i++ {
		must(ctx.Err())
		b, err := os.ReadFile(filepath.Join(root, fmt.Sprintf("track-%05d.flac", i)))
		must(err)
		if !bytes.Equal(b, original) {
			t.Fatal("原件发生变化", i)
		}
	}
	mem := sampler.stop()
	if mem.rssSamples == 0 {
		t.Fatal("C3_HOLD 无有效 OS RSS 采样")
	}
	t.Logf("C3_RESOURCES rss_samples=%d peak_sampled_rss_bytes=%d peak_sampled_heap_bytes=%d peak_sampled_go_sys_bytes=%d", mem.rssSamples, mem.rss, mem.heap, mem.sys)
	t.Logf("C3_REAL_MOUNT_PASS os=%s mode=%s tracks=%d releases=%d independent_sources=%d sampled_pcm=%d mount_ms=%d walk_ms=%d sample_ms=%d busy_refresh_ms=%d refresh_ms=%d refresh_walk_ms=%d unmount_ms=%d exact_size=true unique=true old_session=true local_edit=true read_only=true scan_guard=true source_unchanged=true normal_unmount=true active=0", runtime.GOOS, mode, count, len(ids), len(sources), len(sample), mountMS, walkMS, sampleMS, busyMS, refreshMS, refreshWalkMS, unmountMS)
}

// 复用既有容量验收的登记、分页、批量成员及人工确认正式路径。
// 只使用独立临时库和短真实编码源，不伪造数据库中的验证或来源证据。
func capacityMountFixture(t *testing.T, ctx context.Context, s *archive.Store, root string, raw []byte, count int) ([]int64, map[int64]bool) {
	t.Helper()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < count; i++ {
		must(ctx.Err())
		must(os.WriteFile(filepath.Join(root, fmt.Sprintf("track-%05d.flac", i)), raw, 0600))
	}
	_, err := s.Scan(ctx, root, false)
	must(err)
	var files []archive.Entry
	for after := int64(0); ; {
		page, err := s.List(ctx, after, 500)
		must(err)
		files = append(files, page...)
		if len(page) < 500 {
			break
		}
		after = page[len(page)-1].ID
	}
	if len(files) != count {
		t.Fatal("独立源登记数量不符", len(files))
	}
	g, err := s.CreateGroup(ctx, "C3 fixture")
	must(err)
	for start := 0; start < len(files); start += 500 {
		ids := make([]int64, 0, 500)
		for _, f := range files[start:min(start+500, len(files))] {
			ids = append(ids, f.OriginalFileID)
		}
		must(s.AddMembers(ctx, g.ID, ids))
	}
	memberIDs := make(map[int64]int64, count)
	for after := int64(0); ; {
		page, err := s.Members(ctx, g.ID, after, 500)
		must(err)
		for _, m := range page {
			memberIDs[m.OriginalFileID] = m.ID
		}
		if len(page) < 500 {
			break
		}
		after = page[len(page)-1].ID
	}
	if len(memberIDs) != count {
		t.Fatal("独立原件身份数量不符")
	}
	ids := make([]int64, 0, count)
	sources := make(map[int64]bool, count)
	for i, f := range files {
		album := fmt.Sprintf("C3 Album %05d", i)
		// 仅在既有32首 smoke 覆盖 Windows 设备名扩展名；不改变十万首容量夹具。
		if count == 32 && i == 0 {
			album = "NUL.demo"
		}
		// 保留 C3 搜索范围，同时让实际标题以设备名开头。
		release := archive.Release{Title: album}
		if count == 32 && i == 0 {
			edition := "C3 smoke"
			release.Edition = &edition
		}
		r, err := s.CreateRelease(ctx, release)
		must(err)
		ids = append(ids, r.ID)
		d, err := s.CreateDisc(ctx, archive.Disc{ReleaseID: r.ID})
		must(err)
		ar, err := s.ConfirmArchiveRelease(ctx, g.ID, r.ID, "partial")
		must(err)
		title := "managed track"
		if count == 32 && i == 0 {
			title = "COM¹.song"
		}
		track, err := s.CreateReleaseTrack(ctx, archive.ReleaseTrack{DiscID: d.ID, Title: &title})
		must(err)
		_, err = s.ConfirmTrackAsset(ctx, track.ID, ar, memberIDs[f.OriginalFileID], f.VersionID)
		must(err)
		sources[f.ID] = true
	}
	return ids, sources
}

type capacityMemory struct {
	rss, heap, sys uint64
	rssSamples     int
}

type capacitySampler struct {
	done   chan struct{}
	result chan capacityMemory
	value  *capacityMemory
}

func startCapacityMemorySampler() *capacitySampler {
	s := &capacitySampler{done: make(chan struct{}), result: make(chan capacityMemory, 1)}
	go func() {
		var peak capacityMemory
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		sample := func() {
			var m runtime.MemStats
			runtime.ReadMemStats(&m)
			peak.heap, peak.sys = max(peak.heap, m.HeapAlloc), max(peak.sys, m.Sys)
			if rss := capacityRSS(); rss > 0 {
				peak.rss = max(peak.rss, rss)
				peak.rssSamples++
			}
		}
		sample()
		for {
			select {
			case <-s.done:
				sample()
				s.result <- peak
				return
			case <-ticker.C:
				sample()
			}
		}
	}()
	return s
}

func (s *capacitySampler) stop() capacityMemory {
	if s.value == nil {
		close(s.done)
		v := <-s.result
		s.value = &v
	}
	return *s.value
}

func capacityRSS() uint64 {
	if runtime.GOOS == "linux" {
		b, err := os.ReadFile("/proc/self/status")
		if err != nil {
			return 0
		}
		for _, line := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(line, "VmRSS:") {
				fields := strings.Fields(line)
				if len(fields) == 3 && fields[2] == "kB" {
					n, _ := strconv.ParseUint(fields[1], 10, 64)
					return n * 1024
				}
			}
		}
		return 0
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	pid := strconv.Itoa(os.Getpid())
	cmd := exec.CommandContext(ctx, "ps", "-o", "rss=", "-p", pid)
	multiplier := uint64(1024)
	if runtime.GOOS == "windows" {
		cmd = exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", "(Get-Process -Id "+pid+").WorkingSet64")
		multiplier = 1
	}
	out, err := cmd.Output()
	if err != nil {
		return 0
	}
	n, _ := strconv.ParseUint(strings.TrimSpace(string(out)), 10, 64)
	return n * multiplier
}

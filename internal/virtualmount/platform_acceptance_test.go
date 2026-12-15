package virtualmount

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/sunxu/discavium/internal/archive"
	"github.com/sunxu/discavium/internal/flac"
)

// This opt-in test exercises the actual OS mount, not a simulated backend.
// Linux and Windows CI explicitly enable it; FSKit permission is a local test.
func TestRealMountAcceptance(t *testing.T) {
	t.Run("legacy", func(t *testing.T) { testRealMountAcceptance(t, false) })
	t.Run("configured", func(t *testing.T) { testRealMountAcceptance(t, true) })
}

func TestRealConfiguredMountAcceptance(t *testing.T) {
	testRealMountAcceptance(t, true)
}

func testRealMountAcceptance(t *testing.T, configured bool) {
	t.Helper()
	if os.Getenv("DISCAVIUM_TEST_MOUNT") != "1" {
		t.Skip("真实挂载需显式 DISCAVIUM_TEST_MOUNT=1 与平台驱动")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	temp, err := filepath.EvalSymlinks(t.TempDir())
	must(err)
	root, data, point := filepath.Join(temp, "source"), filepath.Join(temp, "data"), filepath.Join(temp, "mount")
	must(os.Mkdir(root, 0700))
	must(os.Mkdir(data, 0700))
	if runtime.GOOS != "windows" {
		must(os.Mkdir(point, 0700))
	}
	raw := make([]byte, 4410*4)
	for i := 0; i < len(raw)/4; i++ {
		binary.LittleEndian.PutUint16(raw[i*4:], uint16(i*17))
		binary.LittleEndian.PutUint16(raw[i*4+2:], uint16(i*31))
	}
	rawPath, source := filepath.Join(temp, "fixture.raw"), filepath.Join(root, "fixture.flac")
	must(os.WriteFile(rawPath, raw, 0600))
	decoder, err := exec.LookPath("flac")
	must(err)
	cmd := exec.CommandContext(ctx, decoder, "--silent", "--force-raw-format", "--endian=little", "--sign=signed", "--channels=2", "--bps=16", "--sample-rate=44100", "-T", "TITLE=original", "-o", source, rawPath)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("独立编码失败: %v %s", err, out)
	}
	original, err := os.ReadFile(source)
	must(err)
	s, err := archive.Open(ctx, data)
	must(err)
	defer s.Close()
	initialScan, err := s.Scan(ctx, root, false)
	must(err)
	files, err := s.List(ctx, 0, 100)
	must(err)
	if len(files) != 1 {
		t.Fatal(files)
	}
	g, err := s.CreateGroup(ctx, "mount fixture")
	must(err)
	must(s.AddMember(ctx, g.ID, files[0].OriginalFileID))
	members, err := s.Members(ctx, g.ID, 0, 100)
	must(err)
	r, err := s.CreateRelease(ctx, archive.Release{Title: "虚拟曲库验收"})
	must(err)
	d, err := s.CreateDisc(ctx, archive.Disc{ReleaseID: r.ID})
	must(err)
	title := "managed title"
	track, err := s.CreateReleaseTrack(ctx, archive.ReleaseTrack{DiscID: d.ID, Title: &title})
	must(err)
	ar, err := s.ConfirmArchiveRelease(ctx, g.ID, r.ID, "partial")
	must(err)
	_, err = s.ConfirmTrackAsset(ctx, track.ID, ar, members[0].ID, files[0].VersionID)
	must(err)
	oldComment := "old comment"
	must(s.SetMetadataFields(ctx, "track", track.ID, archive.MetadataFields{Comment: &oldComment}))
	ids := []int64{r.ID}
	var cfg archive.VirtualLibraryConfig
	var snapshot *archive.VirtualSnapshot
	if configured {
		configs, err := s.VirtualLibraryConfigs(ctx, 0, 10)
		must(err)
		cfg = configs[0]
		cfg.Settings.Naming.Layout = "flat"
		cfg, err = s.SaveVirtualLibraryConfig(ctx, cfg)
		must(err)
		prepared, err := s.PrepareVirtualLibrarySnapshot(ctx, cfg.ID, cfg.Revision, nil)
		must(err)
		snapshot = prepared.Snapshot
	} else {
		snapshot, err = s.PrepareVirtualSnapshot(ctx, ids)
		must(err)
	}
	if len(snapshot.Files()) != 1 || len(snapshot.Issues()) != 0 {
		t.Fatal(snapshot.Stats(), snapshot.Issues())
	}
	entry := snapshot.Files()[0]
	path := filepath.Join(point, filepath.FromSlash(entry.Path))
	m := NewManager(s)
	waitDrain := func(action func(context.Context) error) error {
		until := time.Now().Add(5 * time.Second)
		for {
			c, stop := context.WithTimeout(context.Background(), 5*time.Second)
			err := action(c)
			stop()
			if !errors.Is(err, ErrBusy) || time.Now().After(until) {
				return err
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	defer func() {
		if err := waitDrain(m.Unmount); err != nil {
			t.Errorf("正常卸载清理失败（未强制卸载）: %v", err)
		}
	}()
	apply := func(c context.Context, target string) error {
		return m.ApplyConfigured(c, target, cfg.ID, func(c context.Context, old Snapshot) (Snapshot, error) {
			previous, _ := old.(*archive.VirtualSnapshot)
			p, err := s.PrepareVirtualLibrarySnapshot(c, cfg.ID, cfg.Revision, previous)
			return p.Snapshot, err
		})
	}
	refresh := m.Refresh
	if configured {
		must(apply(ctx, point))
		refresh = func(c context.Context) error { return apply(c, point) }
	} else {
		must(m.Mount(ctx, point, ids))
	}
	if status := m.Status(); status.State != "mounted" || status.Published != snapshot.ID() {
		t.Fatal(status)
	}
	// A WinFsp directory mount is a reparse point. WalkDir starts with
	// Lstat and does not traverse such a root. Open the explicitly
	// authorized mount root as a directory, then walk its children.
	rootInfo, err := os.Stat(point)
	must(err)
	if !rootInfo.IsDir() {
		t.Fatal("挂载根不是可访问目录", rootInfo.Mode())
	}
	children, err := os.ReadDir(point)
	must(err)
	var seen []string
	for _, child := range children {
		must(filepath.WalkDir(filepath.Join(point, child.Name()), func(path string, entry os.DirEntry, err error) error {
			if err == nil && !entry.IsDir() {
				seen = append(seen, path)
			}
			return err
		}))
	}
	if len(seen) != 1 || seen[0] != path {
		t.Fatal("目录输出不一致", seen)
	}
	// 模拟媒体库反复枚举根目录及子目录；关闭后应释放所有活动引用。
	// 保留正常卸载保护，不用清零计数或强制卸载掩盖平台问题。
	for i := 0; i < 20; i++ {
		for _, directory := range []string{point, filepath.Dir(filepath.Dir(path)), filepath.Dir(path)} {
			_, err = os.ReadDir(directory)
			must(err)
		}
	}
	until := time.Now().Add(5 * time.Second)
	for {
		diag := m.Diagnostics()
		if diag.Available && diag.Active == 0 && diag.Activity == (GateActivity{}) {
			t.Log("E04_DIRECTORY_LIFECYCLE_PASS repeated_walks=20 active=0")
			break
		}
		if time.Now().After(until) {
			t.Fatalf("E04_DIRECTORY_LIFECYCLE_HOLD active=%d activity=%+v", diag.Active, diag.Activity)
		}
		time.Sleep(50 * time.Millisecond)
	}
	info, err := os.Stat(path)
	must(err)
	if configured && (entry.MtimeNS <= 0 || info.ModTime().UnixNano() != entry.MtimeNS) {
		t.Fatal("初次实际挂载 mtime 不符", info.ModTime(), entry.MtimeNS)
	}
	if info.Size() != entry.Size {
		t.Fatal("文件属性不一致", info.Size(), entry.Size)
	}
	expectedReader, err := snapshot.Open(ctx, entry.Path)
	must(err)
	expected, err := io.ReadAll(io.NewSectionReader(expectedReader, 0, entry.Size))
	expectedReader.Close()
	must(err)
	read := func() []byte {
		t.Helper()
		b, err := os.ReadFile(path)
		must(err)
		return b
	}
	if !bytes.Equal(read(), expected) {
		t.Fatal("真实挂载字节不一致")
	}
	pcm, err := exec.CommandContext(ctx, decoder, "--silent", "--decode", "--stdout", "--force-raw-format", "--endian=little", "--sign=signed", path).Output()
	must(err)
	if !bytes.Equal(pcm, raw) {
		t.Fatal("真实挂载独立解码不一致")
	}
	f, err := os.Open(path)
	must(err)
	defer f.Close()
	for _, offset := range []int64{0, entry.HeaderSize - 5, entry.HeaderSize + 7, entry.Size - 3} {
		buf := make([]byte, 32)
		n, err := f.ReadAt(buf, offset)
		want := min(int64(len(buf)), entry.Size-offset)
		if int64(n) != want || !bytes.Equal(buf[:n], expected[offset:offset+want]) || (want < int64(len(buf)) && !errors.Is(err, io.EOF)) || (want == int64(len(buf)) && err != nil) {
			t.Fatal("跨区间或 EOF", offset, n, err)
		}
	}
	// 保持已发布句柄，使用另一 Store 模拟本机 CLI 扫描。
	// 每次读取必须保持原快照字节，重复扫描不得产生新版本。
	scanStore, err := archive.Open(ctx, data)
	must(err)
	defer scanStore.Close()
	scanDone := make(chan error, 1)
	go func() {
		result, err := scanStore.ScanRegistered(ctx, initialScan.StorageID, true)
		if err == nil && (result.Unchanged != 1 || result.NewObservations != 0) {
			err = errors.New("并行重新扫描未保持登记身份")
		}
		scanDone <- err
	}()
	var scanErr error
	// 在扫描请求期间连续读取，不把调度时序视为吞吐基准。
	for i := 0; i < 32; i++ {
		buf := make([]byte, 32)
		offset := int64(i) % (entry.Size - int64(len(buf)))
		n, err := f.ReadAt(buf, offset)
		if n != len(buf) || err != nil || !bytes.Equal(buf, expected[offset:offset+int64(len(buf))]) {
			scanErr = errors.New("扫描期间挂载读取发生变化")
			break
		}
	}
	must(<-scanDone)
	must(scanErr)
	afterScan, err := s.List(ctx, 0, 100)
	must(err)
	if len(afterScan) != 1 || afterScan[0].OriginalFileID != files[0].OriginalFileID || afterScan[0].VersionID != files[0].VersionID {
		t.Fatal("并行扫描改变原件登记身份")
	}
	t.Log("E03_SCAN_READ_REGRESSION_PASS scan_retry_identity=true published_read_bytes=true")
	changed := "new comment after explicit publication"
	if configured {
		// 特意等长：不允许以 size 改变掩盖播放器增量扫描缺陷。
		changed = "new comment"
		checkNavidromeScan(t, ctx, temp, point, entry.Path, oldComment, true)
	}
	must(s.SetMetadataFields(ctx, "track", track.ID, archive.MetadataFields{Comment: &changed}))
	if configured {
		m.MarkDirty()
		if !m.Status().CheckNeeded {
			t.Fatal("配置化会话未标记待检查")
		}
	} else {
		must(m.CheckPending(ctx))
		if !m.Status().Pending {
			t.Fatal("依赖变化未发现")
		}
	}
	if err = refresh(ctx); !errors.Is(err, ErrBusy) || m.Status().Published != snapshot.ID() {
		t.Fatal("忙碌刷新未保留旧会话", err, m.Status())
	}
	if !bytes.Equal(read(), expected) {
		t.Fatal("旧会话新打开错误切换")
	}
	must(f.Close())
	dir, err := os.Open(filepath.Dir(path))
	must(err)
	defer dir.Close()
	if _, err = dir.Readdirnames(1); err != nil {
		t.Fatal(err)
	}
	if got := m.Diagnostics(); got.Activity.DirectoryHandles < 1 {
		t.Fatalf("目录句柄分类缺失: %+v", got.Activity)
	}
	if err = refresh(ctx); !errors.Is(err, ErrBusy) || m.Status().Published != snapshot.ID() {
		t.Fatal("真实目录句柄没有阻止刷新或旧会话未保留", err)
	}
	if !bytes.Equal(read(), expected) {
		t.Fatal("目录忙碌后旧会话不可读")
	}
	must(dir.Close())
	if runtime.GOOS == "darwin" {
		// 模拟已关闭真实 FD 但未到达 Releasedir 的目录引用。
		// 保留计数，真实调用正常系统卸载；不注入假卸载成功。
		oldGate := m.gate
		release, ok := oldGate.acquire(gateDirectory)
		if !ok {
			t.Fatal("无法模拟残留目录引用")
		}
		defer release()
		must(waitDrain(refresh))
		if oldGate.Activity().DirectoryHandles < 1 {
			t.Fatal("旧目录引用被提前清零")
		}
		release()
		t.Log("E04_FSKIT_DIRECTORY_DRAIN_PASS real_fd_busy=true old_snapshot_preserved=true residual_directory_refresh=true")
	} else {
		must(waitDrain(refresh))
	}
	newStatus := m.Status()
	if newStatus.State != "mounted" || newStatus.Published == snapshot.ID() || newStatus.Pending {
		t.Fatal(newStatus)
	}
	output := read()
	meta, err := flac.Parse(bytes.NewReader(output), int64(len(output)))
	must(err)
	found := false
	for _, comment := range meta.Comments {
		if comment == "COMMENT="+changed {
			found = true
		}
	}
	if !found {
		t.Fatal("重挂载未发布新标签", meta.Comments)
	}
	if configured {
		next, err := os.Stat(path)
		must(err)
		if next.Size() != info.Size() || !next.ModTime().After(info.ModTime()) {
			t.Fatal("同尺寸标签变化未反映真实文件时间", next.Size(), next.ModTime(), info.Size(), info.ModTime())
		}
		checkNavidromeScan(t, ctx, temp, point, entry.Path, changed, false)
		oldPath := path
		cfg.Settings.Naming.ReleaseTemplate = "Catalog/" + cfg.Settings.Naming.ReleaseTemplate
		cfg, err = s.SaveVirtualLibraryConfig(ctx, cfg)
		must(err)
		must(waitDrain(refresh))
		path = filepath.Join(point, "Catalog", filepath.FromSlash(entry.Path))
		renamed, err := os.Stat(path)
		must(err)
		if renamed.Size() != next.Size() || !renamed.ModTime().Equal(next.ModTime()) || !bytes.Equal(read(), output) {
			t.Fatal("纯命名修改改变实际音频/mtime")
		}
		if _, err := os.Stat(oldPath); !os.IsNotExist(err) {
			t.Fatal("旧路径仍存在", err)
		}
		checkNavidromeScan(t, ctx, temp, point, "Catalog/"+entry.Path, changed, false)
		target := filepath.Join(temp, "next-mount")
		if runtime.GOOS != "windows" {
			must(os.Mkdir(target, 0700))
		}
		must(waitDrain(func(c context.Context) error { return apply(c, target) }))
		if st := m.Status(); st.State != "mounted" || st.Path != target || st.ConfigID != cfg.ID {
			t.Fatal("实际挂载位置切换失败", st)
		}
		path = filepath.Join(target, "Catalog", filepath.FromSlash(entry.Path))
		point = target
		if !bytes.Equal(read(), output) {
			t.Fatal("实际切换后内容变化")
		}
		t.Logf("V080_CONFIGURED_REAL_MOUNT_PASS os=%s same_size_mtime=true pure_rename=true actual_path_switch=true", runtime.GOOS)
	}
	for _, flags := range []int{os.O_RDWR, os.O_WRONLY | os.O_TRUNC} {
		if h, err := os.OpenFile(path, flags, 0600); err == nil {
			h.Close()
			t.Fatal("写入打开被接受", flags)
		}
	}
	if err := os.WriteFile(filepath.Join(point, "new.flac"), []byte("forbidden"), 0600); err == nil {
		t.Fatal("接受新文件")
	}
	if err := os.Mkdir(filepath.Join(point, "new-dir"), 0700); err == nil {
		t.Fatal("接受新目录")
	}
	if err := os.Rename(path, path+".renamed"); err == nil {
		t.Fatal("接受重命名")
	}
	if err := os.Remove(path); err == nil {
		t.Fatal("接受删除")
	}
	if _, err := s.Scan(ctx, point, false); err == nil {
		t.Fatal("虚拟挂载点被接纳为原件扫描根")
	}
	if !bytes.Equal(read(), output) {
		t.Fatal("拒绝的操作改变挂载内容")
	}
	after, err := os.ReadFile(source)
	must(err)
	if !bytes.Equal(original, after) {
		t.Fatal("原件被修改")
	}
	must(waitDrain(m.Unmount))
	if m.Status().State != "idle" {
		t.Fatal(m.Status())
	}
	// A new reservation succeeds only after the original root is restored.
	_, release, err := s.ReserveVirtualMount(ctx, point)
	must(err)
	must(release())
	marker := "D03_REAL_MOUNT_ACCEPTANCE_PASS"
	if configured {
		marker = "V080_CONFIGURED_NATIVE_SAFETY_PASS"
	}
	t.Logf("%s os=%s independent_decode=true exact_size=true random_read=true file_busy=true directory_busy=true old_session=true refresh=true read_only=true scan_guard=true source_unchanged=true normal_unmount=true", marker, runtime.GOOS)
}

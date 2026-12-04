package archive

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func check(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}
func TestRegistration(t *testing.T) {
	ctx := context.Background()
	data, root := t.TempDir(), t.TempDir()
	file := filepath.Join(root, "test.log")
	check(t, os.WriteFile(file, []byte("original"), 0600))
	s, e := Open(ctx, data)
	check(t, e)
	defer s.Close()
	a, e := s.Scan(ctx, root, false)
	check(t, e)
	if a.NewObservations != 1 {
		t.Fatal(a)
	}
	x, e := s.List(ctx, 0, 100)
	check(t, e)
	if len(x) != 1 {
		t.Fatal(x)
	}
	b, e := s.Scan(ctx, root, false)
	check(t, e)
	if b.Unchanged != 1 || b.NewObservations != 0 {
		t.Fatal(b)
	}
	c, e := s.Scan(ctx, root, true)
	check(t, e)
	if c.Unchanged != 1 {
		t.Fatal(c)
	}
	got, e := os.ReadFile(file)
	check(t, e)
	if string(got) != "original" {
		t.Fatal("原件变化")
	}
	if _, e = s.Scan(ctx, data, false); e == nil {
		t.Fatal("允许扫描管理目录")
	}
	sub := filepath.Join(root, "sub")
	check(t, os.Mkdir(sub, 0700))
	if _, e = s.Scan(ctx, sub, false); e == nil {
		t.Fatal("允许重叠扫描")
	}
	check(t, os.WriteFile(file, []byte("changed externally"), 0600))
	_, e = s.Scan(ctx, root, false)
	check(t, e)
	y, e := s.List(ctx, 0, 100)
	check(t, e)
	if len(y) != 1 || x[0].ID != y[0].ID || x[0].VersionID == y[0].VersionID || x[0].OriginalFileID == y[0].OriginalFileID {
		t.Fatal(x, y)
	}
	var n int
	check(t, s.db.QueryRow("SELECT count(*) FROM location_binding").Scan(&n))
	if n != 2 {
		t.Fatal("历史丢失", n)
	}
	check(t, os.Remove(file))
	_, e = s.Scan(ctx, root, false)
	check(t, e)
	z, e := s.List(ctx, 0, 100)
	check(t, e)
	if len(z) != 1 || z[0].ObservationState != "unseen_unverified" {
		t.Fatal(z)
	}
	check(t, s.Close())
	s, e = Open(ctx, data)
	check(t, e)
	defer s.Close()
	z, e = s.List(ctx, 0, 100)
	check(t, e)
	if len(z) != 1 {
		t.Fatal(z)
	}
}
func TestRealFLAC(t *testing.T) {
	tool, e := exec.LookPath("flac")
	if e != nil {
		t.Skip("未安装独立 FLAC 编码器")
	}
	root, data := t.TempDir(), t.TempDir()
	wav := filepath.Join(t.TempDir(), "fixture.wav")
	target := filepath.Join(root, "track.flac")
	var b bytes.Buffer
	put := func(v any) { check(t, binary.Write(&b, binary.LittleEndian, v)) }
	b.WriteString("RIFF")
	put(uint32(36 + 8820))
	b.WriteString("WAVEfmt ")
	put(uint32(16))
	put(uint16(1))
	put(uint16(1))
	put(uint32(44100))
	put(uint32(88200))
	put(uint16(2))
	put(uint16(16))
	b.WriteString("data")
	put(uint32(8820))
	b.Write(make([]byte, 8820))
	check(t, os.WriteFile(wav, b.Bytes(), 0600))
	cover := filepath.Join(t.TempDir(), "cover.png")
	var imageBytes bytes.Buffer
	check(t, png.Encode(&imageBytes, image.NewRGBA(image.Rect(0, 0, 1, 1))))
	check(t, os.WriteFile(cover, imageBytes.Bytes(), 0600))
	if out, e := exec.Command(tool, "-s", "-T", "TITLE=fixture", "--picture="+cover, "-o", target, wav).CombinedOutput(); e != nil {
		t.Fatalf("%s: %v", out, e)
	}
	before, e := os.ReadFile(target)
	check(t, e)
	ctx := context.Background()
	s, e := Open(ctx, data)
	check(t, e)
	defer s.Close()
	a, e := s.Scan(ctx, root, true)
	check(t, e)
	if a.Observed != 1 || a.ParseErrors != 0 {
		t.Fatal(a)
	}
	var state, meta string
	check(t, s.db.QueryRow("SELECT parse_state,metadata_json FROM content_version").Scan(&state, &meta))
	if state != "metadata_parsed" || !bytes.Contains([]byte(meta), []byte("TITLE=fixture")) {
		t.Fatal(state, meta)
	}
	files, e := s.List(ctx, 0, 100)
	check(t, e)
	if len(files) != 1 {
		t.Fatal(files)
	}
	p, e := s.Pictures(ctx, files[0].ID)
	check(t, e)
	if len(p.Pictures) != 1 || p.Pictures[0].MIME != "image/png" || p.Pictures[0].Width != 1 || p.Pictures[0].Height != 1 {
		t.Fatal(p)
	}
	after, e := os.ReadFile(target)
	check(t, e)
	if !bytes.Equal(before, after) {
		t.Fatal("原件变化")
	}
}

func TestUnavailableAndReappeared(t *testing.T) {
	ctx := context.Background()
	data, parent := t.TempDir(), t.TempDir()
	root := filepath.Join(parent, "music")
	check(t, os.Mkdir(root, 0700))
	file := filepath.Join(root, "track.log")
	check(t, os.WriteFile(file, []byte("one"), 0600))
	info, e := os.Stat(file)
	check(t, e)
	s, e := Open(ctx, data)
	check(t, e)
	defer s.Close()
	a, e := s.Scan(ctx, root, false)
	check(t, e)
	first, e := s.List(ctx, 0, 100)
	check(t, e)
	check(t, os.Remove(file))
	_, e = s.ScanRegistered(ctx, a.StorageID, false)
	check(t, e)
	check(t, os.WriteFile(file, []byte("two"), 0600))
	check(t, os.Chtimes(file, info.ModTime(), info.ModTime()))
	b, e := s.ScanRegistered(ctx, a.StorageID, false)
	check(t, e)
	if b.NewObservations != 1 {
		t.Fatal("重新出现未新建观察", b)
	}
	second, e := s.List(ctx, 0, 100)
	check(t, e)
	if second[0].VersionID == first[0].VersionID {
		t.Fatal("错误沿用旧版本")
	}
	moved := filepath.Join(parent, "moved")
	check(t, os.Rename(root, moved))
	offline, e := s.ScanRegistered(ctx, a.StorageID, false)
	if e == nil || offline.State != "unavailable" {
		t.Fatal(offline, e)
	}
	storages, e := s.Storages(ctx)
	check(t, e)
	if len(storages) != 1 || storages[0].ScanState != "unavailable" {
		t.Fatal(storages)
	}
	after, e := s.List(ctx, 0, 100)
	check(t, e)
	if len(after) != 1 || after[0] != second[0] {
		t.Fatal("不可访问误改变档案", after)
	}
	check(t, os.Mkdir(root, 0700))
	conflict, e := s.ScanRegistered(ctx, a.StorageID, false)
	if e == nil || conflict.State != "identity_conflict" {
		t.Fatal(conflict, e)
	}
	after, e = s.List(ctx, 0, 100)
	check(t, e)
	if len(after) != 1 || after[0] != second[0] {
		t.Fatal("冲突误改变档案")
	}
	check(t, os.Remove(root))
	check(t, os.Rename(moved, root))
	_, e = s.ScanRegistered(ctx, a.StorageID, false)
	check(t, e)
}
func TestCancelledScanDoesNotMarkMissing(t *testing.T) {
	ctx := context.Background()
	root, data := t.TempDir(), t.TempDir()
	check(t, os.WriteFile(filepath.Join(root, "a"), []byte("a"), 0600))
	s, e := Open(ctx, data)
	check(t, e)
	defer s.Close()
	a, e := s.Scan(ctx, root, false)
	check(t, e)
	check(t, os.Remove(filepath.Join(root, "a")))
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, e = s.ScanRegistered(cancelled, a.StorageID, false); e == nil {
		t.Fatal("已取消扫描成功")
	}
	x, e := s.List(ctx, 0, 100)
	check(t, e)
	if len(x) != 1 || x[0].ObservationState != "observed_unverified" {
		t.Fatal(x)
	}
}

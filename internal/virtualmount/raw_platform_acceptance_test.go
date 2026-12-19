package virtualmount

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/sunxu/discavium/internal/archive"
)

// F03/F05：正式 Store、配置准备、Manager 与实际 OS 挂载；不采用 S0 技术树。
func TestRealRawMountAcceptance(t *testing.T) {
	if os.Getenv("DISCAVIUM_TEST_RAW_MOUNT") != "1" {
		t.Skip("需显式启用实际驱动与 SDK 编码器")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	encoder := os.Getenv("APE_TEST_ENCODER")
	if encoder == "" {
		t.Fatal("缺少真实 SDK encoder")
	}
	temp, err := os.MkdirTemp("", "discavium-raw-mount-")
	must(err)
	temp, err = filepath.EvalSymlinks(temp)
	must(err)
	root, point := filepath.Join(temp, "source"), filepath.Join(temp, "mount")
	must(os.Mkdir(root, 0700))
	must(os.Mkdir(filepath.Join(temp, "data"), 0700))
	if runtime.GOOS != "windows" {
		must(os.Mkdir(point, 0700))
	}
	s, err := archive.Open(ctx, filepath.Join(temp, "data"))
	must(err)
	m := NewManager(s)
	defer func() {
		c, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		for {
			err := m.Unmount(c)
			if err == nil && m.Status().State == "idle" {
				s.Close()
				must(os.RemoveAll(temp))
				return
			}
			if !errors.Is(err, ErrBusy) || c.Err() != nil {
				t.Errorf("保留隔离目录，正常卸载未确认: %v", err)
				s.Close()
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
	}()
	pcm := make([]byte, 4410*4)
	for i := range pcm {
		pcm[i] = byte(i*17 + i/13)
	}
	header := make([]byte, 44)
	le := binary.LittleEndian
	copy(header, "RIFF")
	le.PutUint32(header[4:], uint32(len(pcm)+36))
	copy(header[8:], "WAVEfmt ")
	le.PutUint32(header[16:], 16)
	le.PutUint16(header[20:], 1)
	le.PutUint16(header[22:], 2)
	le.PutUint32(header[24:], 44100)
	le.PutUint32(header[28:], 176400)
	le.PutUint16(header[32:], 4)
	le.PutUint16(header[34:], 16)
	copy(header[36:], "data")
	le.PutUint32(header[40:], uint32(len(pcm)))
	wav := append(header, pcm...)
	src := filepath.Join(temp, "fixture.wav")
	encoded := filepath.Join(temp, "fixture.ape")
	must(os.WriteFile(src, wav, 0600))
	if out, err := exec.CommandContext(ctx, encoder, src, encoded, "2000").CombinedOutput(); err != nil {
		t.Fatalf("SDK %v %s", err, out)
	}
	ape, err := os.ReadFile(encoded)
	must(err)
	originals := map[string][]byte{}
	for _, format := range []string{"wav", "ape"} {
		body := wav
		if format == "ape" {
			body = ape
		}
		for i := 1; i <= 10; i++ {
			name := fmt.Sprintf("%s-%02d.%s", format, i, format)
			originals[name] = body
			must(os.WriteFile(filepath.Join(root, name), body, 0600))
		}
	}
	_, err = s.Scan(ctx, root, false)
	must(err)
	files, err := s.ListUngrouped(ctx, 0, "", 0, 50)
	must(err)
	if len(files) != 20 {
		t.Fatal(files)
	}
	byVersion := map[int64]string{}
	for _, format := range []string{"wav", "ape"} {
		one := int64(1)
		var sources []archive.UngroupedSource
		var tracks []archive.ReviewedUngroupedNewTrack
		for _, f := range files {
			if f.Format != format {
				continue
			}
			a := archive.UngroupedSource{LocationID: f.ID, OriginalFileID: f.OriginalFileID, VersionID: f.VersionID}
			sources = append(sources, a)
			byVersion[f.VersionID] = f.Path
			n := int64(len(sources))
			title := fmt.Sprintf("曲目 %02d", n)
			tracks = append(tracks, archive.ReviewedUngroupedNewTrack{Track: archive.ReleaseTrack{Title: &title, Number: &n}, Source: a})
		}
		r, err := s.ConfirmUngroupedArchive(ctx, archive.ReviewedArchive{RequestKey: "raw-mount-" + format + "-001", Name: "原始档案 " + format, Sources: sources, Holding: "held", NewRelease: &archive.ReviewedUngroupedRelease{
			Release: archive.Release{Title: "挂载验收 " + format}, Discs: []archive.ReviewedUngroupedNewDisc{{Disc: archive.Disc{Number: &one}, Tracks: tracks}}, Coverage: "whole", FixedSources: sources,
		}})
		must(err)
		if r.Archive.CollectionState != "held" || r.LocalMatch == nil || len(r.LocalMatch.Mappings) != 10 {
			t.Fatal(r)
		}
	}
	configs, err := s.VirtualLibraryConfigs(ctx, 0, 10)
	must(err)
	cfg := configs[0]
	var snapshot *archive.VirtualSnapshot
	apply := func(c context.Context, old Snapshot) (Snapshot, error) {
		previous, _ := old.(*archive.VirtualSnapshot)
		p, e := s.PrepareVirtualLibrarySnapshot(c, cfg.ID, cfg.Revision, previous)
		snapshot = p.Snapshot
		return snapshot, e
	}
	must(m.ApplyConfigured(ctx, point, cfg.ID, apply))
	if snapshot == nil || len(snapshot.Files()) != 20 || len(snapshot.Issues()) != 0 || m.Status().State != "mounted" {
		t.Fatal(snapshot, m.Status())
	}
	for _, f := range snapshot.Files() {
		p := filepath.Join(point, filepath.FromSlash(f.Path))
		original := originals[byVersion[f.Source.VersionID]]
		if f.Format == "" || filepath.Ext(p) != "."+f.Format {
			t.Fatal(f)
		}
		actual, err := os.ReadFile(p)
		must(err)
		if sha256.Sum256(actual) != sha256.Sum256(original) {
			t.Fatal("实际挂载文件摘要不一致", f)
		}
		file, err := os.Open(p)
		must(err)
		read := make([]byte, 127)
		off := int64(len(actual) - 254)
		n, err := file.ReadAt(read, off)
		file.Close()
		must(err)
		if n != len(read) || !bytes.Equal(read, original[off:off+int64(n)]) {
			t.Fatal("实际随机读取不一致", f)
		}
		if h, err := os.OpenFile(p, os.O_WRONLY, 0); err == nil {
			h.Close()
			t.Fatal("实际挂载允许写入", f)
		}
	}
	// 非强制卸载/关闭重开。正式持久投影重新提供同一输出计划。
	deadline := time.Now().Add(10 * time.Second)
	for {
		err = m.Unmount(ctx)
		if err == nil {
			break
		}
		if !errors.Is(err, ErrBusy) || time.Now().After(deadline) {
			t.Fatal(err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	must(m.ApplyConfigured(ctx, point, cfg.ID, apply))
	if len(snapshot.Files()) != 20 {
		t.Fatal(snapshot.Stats())
	}
	for _, f := range snapshot.Files() {
		actual, err := os.ReadFile(filepath.Join(point, filepath.FromSlash(f.Path)))
		must(err)
		if !bytes.Equal(actual, originals[byVersion[f.Source.VersionID]]) {
			t.Fatal("重新挂载不一致", f)
		}
	}
	for name, want := range originals {
		got, err := os.ReadFile(filepath.Join(root, name))
		must(err)
		if !bytes.Equal(got, want) {
			t.Fatal("音频原件变化", name)
		}
	}
	t.Log("RAW_REAL_MOUNT_PASS wav=10 ape=10 original_bytes=true actual_driver=true random=true read_only=true remount=true held=true")
}

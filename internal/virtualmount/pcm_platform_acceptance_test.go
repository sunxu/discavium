package virtualmount

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/sunxu/discavium/internal/ape"
	"github.com/sunxu/discavium/internal/archive"
	"github.com/sunxu/discavium/internal/cue"
	"github.com/sunxu/discavium/internal/wave"
)

func TestRealPCMCUEMountAcceptance(t *testing.T) {
	if os.Getenv("DISCAVIUM_TEST_PCM_MOUNT") != "1" {
		t.Skip("需真实驱动及固定 SDK 发行组件")
	}
	encoder := os.Getenv("APE_TEST_ENCODER")
	if encoder == "" || ape.InstalledHelperDigest() == "" {
		t.Fatal("未固定实际 SDK 组件")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	temp, err := os.MkdirTemp("", "discavium-pcm-mount-")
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
		c, stop := context.WithTimeout(context.Background(), 15*time.Second)
		defer stop()
		for {
			err := m.Unmount(c)
			if err == nil && m.Status().State == "idle" {
				s.Close()
				must(os.RemoveAll(temp))
				return
			}
			if !errors.Is(err, ErrBusy) || c.Err() != nil {
				t.Errorf("正常卸载未完成，保留隔离目录: %v", err)
				s.Close()
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
	}()
	// 35 秒 c5000，8 个逻辑曲位，最后一首跨压缩帧后的尾端。
	const total = 35 * 44100
	const step = 4 * 44100
	pcm := make([]byte, total*4)
	for i := 0; i < total; i++ {
		binary.LittleEndian.PutUint16(pcm[4*i:], uint16(i*97+i/17))
		binary.LittleEndian.PutUint16(pcm[4*i+2:], uint16(i*31+i/19))
	}
	view, err := wave.NewView(wave.Format{Rate: 44100, Channels: 2, Bits: 16, ValidBits: 16}, []wave.Segment{{Reader: bytes.NewReader(pcm), Samples: total}})
	must(err)
	original, err := io.ReadAll(io.NewSectionReader(view, 0, view.Size()))
	must(err)
	want := map[int64][]byte{}
	encodedPaths := map[string][32]byte{}
	formats := map[int64]string{}
	for _, format := range []string{"wav", "ape"} {
		folder := filepath.Join(root, format)
		must(os.Mkdir(folder, 0700))
		name := "Disc." + format
		audio := filepath.Join(folder, name)
		if format == "wav" {
			must(os.WriteFile(audio, original, 0600))
		} else {
			wav := filepath.Join(temp, "encode.wav")
			must(os.WriteFile(wav, original, 0600))
			if out, err := exec.CommandContext(ctx, encoder, wav, audio, "5000").CombinedOutput(); err != nil {
				t.Fatalf("SDK encoder %v %s", err, out)
			}
		}
		sheet := fmt.Sprintf("TITLE \"整轨 %s\"\nFILE \"%s\" WAVE\n", format, name)
		for i := 0; i < 8; i++ {
			sheet += fmt.Sprintf("TRACK %02d AUDIO\nTITLE \"曲目 %02d\"\nINDEX 01 00:%02d:00\n", i+1, i+1, i*4)
		}
		cuePath := filepath.Join(folder, "Disc.cue")
		must(os.WriteFile(cuePath, []byte(sheet), 0600))
		for _, p := range []string{audio, cuePath} {
			b, err := os.ReadFile(p)
			must(err)
			encodedPaths[p] = sha256.Sum256(b)
		}
	}
	_, err = s.Scan(ctx, root, false)
	must(err)
	rows, err := s.ListUngrouped(ctx, 0, "", 0, 20)
	must(err)
	if len(rows) != 4 {
		t.Fatal(rows)
	}
	for _, format := range []string{"wav", "ape"} {
		req := archive.UngroupedCUEPlanRequest{Mode: cue.AppendGap}
		for _, f := range rows {
			if filepath.ToSlash(filepath.Dir(f.Path)) != format {
				continue
			}
			source := archive.UngroupedSource{LocationID: f.ID, OriginalFileID: f.OriginalFileID, VersionID: f.VersionID}
			if f.Format == format {
				req.Audio = source
			} else {
				req.CUE = source
			}
		}
		plan, err := s.PreviewUngroupedCUEPlan(ctx, req)
		must(err)
		draft := archive.CUERegistrationInput{NewRelease: plan.DraftRelease, NewDisc: plan.DraftDisc}
		if len(plan.Tracks) != 8 {
			t.Fatal(plan)
		}
		for _, tr := range plan.Tracks {
			if tr.Draft == nil {
				t.Fatal(tr)
			}
			draft.Additions = append(draft.Additions, *tr.Draft)
		}
		receipt, err := s.ConfirmUngroupedArchive(ctx, archive.ReviewedArchive{RequestKey: "pcm-mount-" + format + "-01", Name: "整轨 " + format, Holding: "held", Sources: []archive.UngroupedSource{req.CUE, req.Audio}, CUE: &archive.ReviewedUngroupedCUE{Ack: true, Plan: req, Token: plan.Token, Coverage: "whole", Registration: &draft}})
		must(err)
		if receipt.CUE == nil || len(receipt.CUE.Mappings) != 8 || receipt.Archive.CollectionState != "held" {
			t.Fatal(receipt)
		}
		for _, p := range receipt.CUE.Mappings {
			start, end := (p.Number-1)*step, p.Number*step
			if p.Number == 8 {
				end = total
			}
			v, err := wave.NewView(wave.Format{Rate: 44100, Channels: 2, Bits: 16, ValidBits: 16}, []wave.Segment{{Reader: bytes.NewReader(pcm[start*4 : end*4]), Samples: int64(end - start)}})
			must(err)
			want[p.TrackID], err = io.ReadAll(io.NewSectionReader(v, 0, v.Size()))
			must(err)
			formats[p.TrackID] = format
		}
	}
	configs, err := s.VirtualLibraryConfigs(ctx, 0, 10)
	must(err)
	cfg := configs[0]
	var snap *archive.VirtualSnapshot
	apply := func(c context.Context, old Snapshot) (Snapshot, error) {
		prior, _ := old.(*archive.VirtualSnapshot)
		p, e := s.PrepareVirtualLibrarySnapshot(c, cfg.ID, cfg.Revision, prior)
		snap = p.Snapshot
		return snap, e
	}
	must(m.ApplyConfigured(ctx, point, cfg.ID, apply))
	if snap == nil || len(snap.Files()) != 16 || len(snap.Issues()) != 0 || m.Status().State != "mounted" {
		t.Fatal(snap, m.Status())
	}
	var apeFiles []archive.VirtualFile
	for _, f := range snap.Files() {
		if formats[f.TrackID] == "ape" {
			apeFiles = append(apeFiles, f)
		}
		if f.Format != "wav" || filepath.Ext(f.Path) != ".wav" || f.Size != int64(len(want[f.TrackID])) {
			t.Fatal(f)
		}
	}
	// 先访问 APE 最后一首、末端未顺播的偏移；同时持有第二轨句柄，验证读取与回收。
	if len(apeFiles) != 8 {
		t.Fatal(apeFiles)
	}
	last := apeFiles[len(apeFiles)-1]
	a, err := os.Open(filepath.Join(point, filepath.FromSlash(last.Path)))
	must(err)
	b, err := os.Open(filepath.Join(point, filepath.FromSlash(apeFiles[0].Path)))
	if err != nil {
		a.Close()
		must(err)
	}
	for i, h := range []*os.File{a, b} {
		f := []archive.VirtualFile{last, apeFiles[0]}[i]
		buf := make([]byte, 4096)
		off := f.Size - int64(len(buf)) - 7
		started := time.Now()
		n, err := h.ReadAt(buf, off)
		must(err)
		if n != len(buf) || !bytes.Equal(buf, want[f.TrackID][off:off+int64(n)]) {
			t.Fatal("实际双句柄随机读不一致", f)
		}
		t.Logf("PCM_MOUNT_SEEK track=%d offset=%d elapsed_ms=%.3f", f.TrackID, off, float64(time.Since(started).Microseconds())/1000)
	}
	must(a.Close())
	must(b.Close())
	// 保留既有完整 PCM/重挂验收，另外连续跨越内核异步 RELEASE 与新 OPEN。
	// 不增加物理音源、不等待人为静默窗口、不重试失败的系统调用。
	for round := 0; round < 6; round++ {
		first, err := os.Open(filepath.Join(point, filepath.FromSlash(apeFiles[0].Path)))
		must(err)
		tail, err := os.Open(filepath.Join(point, filepath.FromSlash(last.Path)))
		if err != nil {
			first.Close()
			must(err)
		}
		must(first.Close())
		must(tail.Close())
		next, err := os.Open(filepath.Join(point, filepath.FromSlash(apeFiles[(round+1)%len(apeFiles)].Path)))
		must(err)
		buf := make([]byte, 512)
		item := apeFiles[(round+1)%len(apeFiles)]
		offset := item.Size - int64(len(buf)) - int64(round+1)
		n, err := next.ReadAt(buf, offset)
		cerr := next.Close()
		must(err)
		must(cerr)
		if n != len(buf) || !bytes.Equal(buf, want[item.TrackID][offset:offset+int64(n)]) {
			t.Fatal("异步释放后立即打开 PCM 不一致", round)
		}
	}
	t.Log("PCM_MOUNT_RELEASE_CHURN_PASS actual_driver=true rounds=6 opens=18 immediate_reopen=true independent_pcm=true")
	for pass := 0; pass < 2; pass++ {
		for _, f := range snap.Files() {
			p := filepath.Join(point, filepath.FromSlash(f.Path))
			got, err := os.ReadFile(p)
			must(err)
			if !bytes.Equal(got, want[f.TrackID]) {
				t.Fatal("实挂 PCM/WAV 字节错误", f)
			}
			if h, err := os.OpenFile(p, os.O_WRONLY, 0); err == nil {
				h.Close()
				t.Fatal("实挂允许写入", f)
			}
		}
		if pass == 0 {
			deadline := time.Now().Add(15 * time.Second)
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
			if len(snap.Files()) != 16 {
				t.Fatal(snap.Stats())
			}
		}
	}
	for p, want := range encodedPaths {
		data, err := os.ReadFile(p)
		must(err)
		if sha256.Sum256(data) != want {
			t.Fatal("原件变化", p)
		}
	}
	t.Log("PCM_CUE_REAL_MOUNT_PASS wav=8 ape=8 c5000=true actual_driver=true cold_tail=true dual_handles=true full_pcm=true read_only=true remount=true originals_unchanged=true")
}

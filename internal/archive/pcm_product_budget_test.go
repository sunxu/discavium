package archive

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"testing"
	"time"

	"github.com/sunxu/discavium/internal/ape"
	"github.com/sunxu/discavium/internal/cue"
	"github.com/sunxu/discavium/internal/wave"
)

// 复用 S0 已生成的长音源，不在常规 CI 重造性能夹具。
// 需要真实 SDK 与明确指定的 PCM 参考；走固定生产解码入口、确认、投影和读句柄。
func TestRealPCMProductBudget(t *testing.T) {
	reference, encoder := os.Getenv("APE_PRODUCT_BUDGET_WAV"), os.Getenv("APE_TEST_ENCODER")
	if reference == "" || encoder == "" {
		t.Skip("需显式提供既有 S0 PCM 参考与真实 SDK")
	}
	if ape.InstalledHelperDigest() == "" {
		t.Fatal("缺少正式组件身份")
	}
	ctx := t.Context()
	original, err := os.Open(reference)
	check(t, err)
	defer original.Close()
	stat, err := original.Stat()
	check(t, err)
	info, err := wave.Inspect(original, stat.Size())
	check(t, err)
	if info.Format.Rate != 44100 || info.Format.Bits != 16 || info.Format.Channels != 2 || info.Samples < 360*44100 {
		t.Fatal("参考不符", info)
	}
	root, data := t.TempDir(), t.TempDir()
	encoded := filepath.Join(root, "Disc.ape")
	if out, err := exec.CommandContext(ctx, encoder, reference, encoded, "5000").CombinedOutput(); err != nil {
		t.Fatalf("SDK 编码：%v %s", err, out)
	}
	// 尽早在长真实生产路径验证计划到预览不重复读取，确认仍完整重验。
	sheet := "TITLE \"c5000 long PCM\"\nFILE \"Disc.ape\" WAVE\n"
	for i := 0; i < 8; i++ {
		seconds := i * 45
		sheet += fmt.Sprintf("TRACK %02d AUDIO\nTITLE \"Track %02d\"\nINDEX 01 %02d:%02d:00\n", i+1, i+1, seconds/60, seconds%60)
	}
	check(t, os.WriteFile(filepath.Join(root, "Disc.cue"), []byte(sheet), 0600))
	s, err := Open(ctx, data)
	check(t, err)
	defer s.Close()
	_, err = s.Scan(ctx, root, false)
	check(t, err)
	rows, err := s.ListUngrouped(ctx, 0, "", 0, 10)
	check(t, err)
	req := UngroupedCUEPlanRequest{Mode: cue.AppendGap}
	for _, f := range rows {
		source := UngroupedSource{LocationID: f.ID, OriginalFileID: f.OriginalFileID, VersionID: f.VersionID}
		if f.Format == "ape" {
			req.Audio = source
		} else if f.Path == "Disc.cue" {
			req.CUE = source
		}
	}
	p, err := s.PreviewUngroupedCUEPlan(ctx, req)
	check(t, err)
	ext, err := s.PreviewUngroupedCUEForExternal(ctx, req, p.Token)
	check(t, err)
	if ext.Token != p.Token {
		t.Fatal("预览证据变化")
	}
	draft := CUERegistrationInput{NewRelease: p.DraftRelease, NewDisc: p.DraftDisc}
	for _, tr := range p.Tracks {
		draft.Additions = append(draft.Additions, *tr.Draft)
	}
	receipt, err := s.ConfirmUngroupedArchive(ctx, ReviewedArchive{RequestKey: "pcm-long-budget-01", Name: "c5000 long", Holding: "held", Sources: []UngroupedSource{req.CUE, req.Audio}, CUE: &ReviewedUngroupedCUE{Ack: true, Plan: req, Token: p.Token, Coverage: "whole", Registration: &draft}})
	check(t, err)
	started := time.Now()
	snap, err := s.PrepareMountSnapshot(ctx, []int64{receipt.CUE.Registration.Target.Release.ID})
	check(t, err)
	if len(snap.Files()) != 8 || len(snap.Issues()) != 0 {
		t.Fatal(snap.Stats(), snap.Issues())
	}
	t.Logf("PRODUCT_BUDGET prepare_ms=%.3f tracks=8 samples=%d", float64(time.Since(started).Microseconds())/1000, info.Samples)
	index := map[int64]int{}
	for _, m := range receipt.CUE.Mappings {
		index[m.TrackID] = m.Number
	}
	var eighth, seventh VirtualFile
	for _, f := range snap.Files() {
		if index[f.TrackID] == 8 {
			eighth = f
		}
		if index[f.TrackID] == 7 {
			seventh = f
		}
	}
	open := func(f VirtualFile) *VirtualTrack { h, err := snap.Open(ctx, f.Path); check(t, err); return h }
	read := func(h *VirtualTrack, f VirtualFile, off int64, n int) float64 {
		buf, expected := make([]byte, n), make([]byte, n)
		t0 := time.Now()
		got, err := h.ReadAt(buf, off+44)
		ms := float64(time.Since(t0).Microseconds()) / 1000
		if err != nil || got != n {
			t.Fatal(got, err)
		}
		_, err = original.ReadAt(expected, info.DataOffset+int64(index[f.TrackID]-1)*45*44100*4+off)
		check(t, err)
		if !bytes.Equal(buf, expected) {
			t.Fatal("实际随机读取 PCM 不符", f, off)
		}
		return ms
	}
	stats := func(label string, x []float64) {
		first := x[0]
		sort.Float64s(x)
		at := func(p int) float64 { return x[(len(x)*p+99)/100-1] }
		t.Logf("PRODUCT_BUDGET %s n=%d first_ms=%.3f p50_ms=%.3f p95_ms=%.3f max_ms=%.3f", label, len(x), first, at(50), at(95), x[len(x)-1])
	}
	n := 4096
	var cold []float64
	for i := 0; i < 9; i++ {
		f := eighth
		if i%2 == 1 {
			f = seventh
		}
		t0 := time.Now()
		h := open(f)
		off := f.Size - 44 - int64(n) - int64(i*133)
		read(h, f, off, n)
		cold = append(cold, float64(time.Since(t0).Microseconds())/1000)
		check(t, h.Close())
	}
	stats("cold_open_to_tail", cold)
	h := open(eighth)
	defer h.Close()
	var warm []float64
	for i := 0; i < 32; i++ {
		warm = append(warm, read(h, eighth, int64(4096*i+123), n))
	}
	stats("same_frame_sequential", warm)
	var jump []float64
	for i := 0; i < 18; i++ {
		off := int64((i*1937197 + 1327) % int(eighth.Size-44-int64(n)))
		jump = append(jump, read(h, eighth, off, n))
	}
	stats("random_jump", jump)
	h2 := open(seventh)
	defer h2.Close()
	var dual []float64
	for i := 0; i < 8; i++ {
		dual = append(dual, read(h, eighth, int64(i*723937), n), read(h2, seventh, int64(i*925957), n))
	}
	stats("two_open_handles", dual)
	check(t, h2.Close())
	check(t, h.Close())
	if snap.ResourceStats().ActiveHandles != 0 || len(pcmAPEWorkers) != 0 {
		t.Fatal("资源未回收", snap.ResourceStats(), len(pcmAPEWorkers))
	}
	t.Log("PRODUCT_BUDGET_PASS same_pcm=true cold_tail=true two_handles=true no_pcm_materialization=true resources_released=true")
	// 实验源由临时目录清理；不触碰参考原件。
	_, err = original.Seek(0, io.SeekStart)
	check(t, err)
}

package archive

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"

	"github.com/sunxu/discavium/internal/ape"
	"github.com/sunxu/discavium/internal/cue"
	"github.com/sunxu/discavium/internal/wave"
)

func TestWAVCUEProductionPath(t *testing.T) { runPCMCUEProductionPath(t, "wav", "wav") }
func TestRealPCMCUEProductionPath(t *testing.T) {
	if os.Getenv("APE_TEST_ENCODER") == "" {
		t.Skip("需 SDK 编码器及固定安装组件")
	}
	if ape.InstalledHelperDigest() == "" {
		t.Fatal("测试须通过固定身份的实际生产解码入口")
	}
	t.Run("ape", func(t *testing.T) { runPCMCUEProductionPath(t, "ape", "ape") })
	t.Run("mixed", func(t *testing.T) { runPCMCUEProductionPath(t, "wav", "ape") })
}

func runPCMCUEProductionPath(t *testing.T, firstFormat, secondFormat string) {
	ctx := t.Context()
	root, data, work := t.TempDir(), t.TempDir(), t.TempDir()
	const samples = 35 * 44100
	formats := []string{firstFormat, secondFormat}
	names := []string{"A." + firstFormat, "B." + secondFormat}
	original := map[string][]byte{}
	var pcm [][]byte
	for j, name := range names {
		body := make([]byte, samples*4)
		for i := 0; i < samples; i++ {
			binary.LittleEndian.PutUint16(body[4*i:], uint16(i*97+i/17+j*261))
			binary.LittleEndian.PutUint16(body[4*i+2:], uint16(i*31+i/19+j*547))
		}
		pcm = append(pcm, body)
		view, err := wave.NewView(wave.Format{Rate: 44100, Channels: 2, Bits: 16, ValidBits: 16}, []wave.Segment{{Reader: bytes.NewReader(body), Samples: samples}})
		check(t, err)
		raw, err := io.ReadAll(io.NewSectionReader(view, 0, view.Size()))
		check(t, err)
		target := filepath.Join(root, name)
		if formats[j] == "ape" {
			wav := filepath.Join(work, name+".wav")
			check(t, os.WriteFile(wav, raw, 0600))
			if out, err := exec.CommandContext(ctx, os.Getenv("APE_TEST_ENCODER"), wav, target, "-c5000").CombinedOutput(); err != nil {
				t.Fatalf("SDK 夹具编码：%v %s", err, out)
			}
			raw, err = os.ReadFile(target)
			check(t, err)
		} else {
			check(t, os.WriteFile(target, raw, 0600))
		}
		original[name] = raw
	}
	// 00 隐藏音轨 6s；01 于 A 文件开始后 6s，02 跨越 A 尾及 B 的 2s 实际间隙。
	sheet := fmt.Sprintf("TITLE \"PCM album\"\nFILE \"%s\" WAVE\nTRACK 01 AUDIO\nTITLE \"One\"\nINDEX 00 00:00:00\nINDEX 01 00:06:00\nTRACK 02 AUDIO\nTITLE \"Two\"\nINDEX 01 00:25:00\nFILE \"%s\" WAVE\nTRACK 03 AUDIO\nTITLE \"Three\"\nINDEX 00 00:00:00\nINDEX 01 00:02:00\n", names[0], names[1])
	original["Album.cue"] = []byte(sheet)
	check(t, os.WriteFile(filepath.Join(root, "Album.cue"), []byte(sheet), 0600))
	s, err := Open(ctx, data)
	check(t, err)
	defer func() {
		if s != nil {
			s.Close()
		}
	}()
	_, err = s.Scan(ctx, root, false)
	check(t, err)
	rows, err := s.ListUngrouped(ctx, 0, "", 0, 10)
	check(t, err)
	req := UngroupedCUEPlanRequest{Mode: cue.AppendGap}
	for _, f := range rows {
		source := UngroupedSource{LocationID: f.ID, OriginalFileID: f.OriginalFileID, VersionID: f.VersionID}
		switch f.Path {
		case "Album.cue":
			req.CUE = source
		case names[0]:
			req.Audio = source
		case names[1]:
			req.AdditionalAudio = []UngroupedSource{source}
		}
	}
	p, err := s.PreviewUngroupedCUEPlan(ctx, req)
	check(t, err)
	external, err := s.PreviewUngroupedCUEForExternal(ctx, req, p.Token)
	check(t, err)
	if external.Token != p.Token {
		t.Fatal("外部预览重验令牌变化")
	}

	if len(p.SourceFormats) != 2 || p.SourceFormats[0] != firstFormat || p.SourceFormats[1] != secondFormat || len(p.Tracks) != 3 {
		t.Fatal(p)
	}
	for i, ev := range p.AudioEvidence {
		if ev.FrameEvidenceSHA256 != fmt.Sprintf("%x", sha256.Sum256(original[names[i]])) {
			t.Fatal("错误音频证据", ev)
		}
	}
	draft := CUERegistrationInput{NewRelease: p.DraftRelease, NewDisc: p.DraftDisc}
	for _, tr := range p.Tracks {
		if tr.Draft == nil {
			t.Fatal(tr)
		}
		draft.Additions = append(draft.Additions, *tr.Draft)
	}
	input := ReviewedArchive{RequestKey: "pcm-cue-production-01", Name: "PCM album", Holding: "held", Sources: append([]UngroupedSource{req.CUE, req.Audio}, req.AdditionalAudio...), CUE: &ReviewedUngroupedCUE{Ack: true, Plan: req, Token: p.Token, Coverage: "whole", Registration: &draft}}
	receipt, err := s.ConfirmUngroupedArchive(ctx, input)
	check(t, err)
	if receipt.CUE == nil || len(receipt.CUE.Mappings) != 3 || len(receipt.CUE.Mappings[1].AdditionalLinkIDs) != 1 || receipt.Archive.CollectionState != "held" {
		t.Fatal(receipt)
	}
	again, err := s.PreviewCUE(ctx, receipt.CUE.Preview.Request)
	check(t, err)
	if again.Token != receipt.CUE.Preview.Token {
		t.Fatal("正式收据重验不一致")
	}
	releaseID := receipt.CUE.Registration.Target.Release.ID
	expected := map[int][]byte{
		0: pcm[0][:6*44100*4],
		1: pcm[0][6*44100*4 : 25*44100*4],
		2: append(bytes.Clone(pcm[0][25*44100*4:]), pcm[1][:2*44100*4]...),
		3: pcm[1][2*44100*4:],
	}
	byTrack := map[int64]int{}
	for _, m := range receipt.CUE.Mappings {
		byTrack[m.TrackID] = m.Number
	}
	verify := func(snap *VirtualSnapshot) {
		t.Helper()
		if snap == nil || len(snap.Files()) != 4 || len(snap.Issues()) != 0 {
			t.Fatal("冷/暖正式投影", snap.Stats(), snap.Issues(), snap.Files())
		}
		for _, f := range snap.Files() {
			number := byTrack[f.TrackID]
			if f.HTOAConfirmationID != 0 {
				number = 0
			}
			want := expected[number]
			if f.Format != "wav" || filepath.Ext(f.Path) != ".wav" || f.HeaderSize != 44 || f.Size != 44+int64(len(want)) {
				t.Fatal("实际容器输出属性不一致", number, f)
			}
			h, err := snap.Open(ctx, f.Path)
			check(t, err)
			got, err := io.ReadAll(io.NewSectionReader(h, 0, h.Size()))
			check(t, err)
			if !bytes.Equal(got[44:], want) {
				t.Fatal("实际 PCM 字节不一致", number)
			}
			info, err := wave.Inspect(bytes.NewReader(got), int64(len(got)))
			check(t, err)
			if info.Samples != int64(len(want)/4) {
				t.Fatal(info)
			}
			rng := rand.New(rand.NewSource(int64(number + 71)))
			for i := 0; i < 64; i++ {
				off := rng.Intn(len(got) - 4096)
				b := make([]byte, 4096)
				n, err := h.ReadAt(b, int64(off))
				if err != nil || n != len(b) || !bytes.Equal(b, got[off:off+len(b)]) {
					t.Fatal("随机定位", off, n, err)
				}
			}
			check(t, h.Close())
			t.Logf("PCM_PRODUCTION_OUTPUT formats=%s/%s number=%d size=%d pcm_sha256=%x", firstFormat, secondFormat, number, f.Size, sha256.Sum256(want))
		}
		if len(pcmAPEWorkers) != 0 || snap.ResourceStats().ActiveHandles != 0 || snap.ResourceStats().HeaderBytes != 0 {
			t.Fatal("资源未回收", len(pcmAPEWorkers), snap.ResourceStats())
		}
	}
	snap, err := s.PrepareMountSnapshot(ctx, []int64{releaseID})
	check(t, err)
	verify(snap)
	// FUSE RELEASE 可能迟于 close，多个逻辑视图必须复用同一固定物理音源。
	// 保持三份有效读取租约，验证关闭最早句柄后仍能真正解码，而不扩大两工作器预算。
	if firstFormat == "ape" {
		var hidden, first, composite VirtualFile
		for _, f := range snap.Files() {
			if f.HTOAConfirmationID != 0 {
				hidden = f
			} else if byTrack[f.TrackID] == 1 {
				first = f
			} else if byTrack[f.TrackID] == 2 {
				composite = f
			}
		}
		obs, err := s.openFixedObservation(snap.entries[hidden.Path].composite.Parts[0].observed)
		check(t, err)
		change := frameChangeToken(obs.file)
		obs.close()
		if change != "" {
			a, err := snap.Open(ctx, hidden.Path)
			check(t, err)
			defer a.Close()
			b, err := snap.Open(ctx, first.Path)
			check(t, err)
			defer b.Close()
			c, err := snap.Open(ctx, composite.Path)
			check(t, err)
			defer c.Close()
			if len(pcmAPEWorkers) != 2 {
				t.Fatal("逻辑句柄扩大物理工作器", len(pcmAPEWorkers))
			}
			check(t, a.Close())
			for i, h := range []*VirtualTrack{b, c} {
				buf := make([]byte, 4096)
				n, err := h.ReadAt(buf, 44)
				check(t, err)
				if n != len(buf) || !bytes.Equal(buf, expected[i+1][:len(buf)]) {
					t.Fatal("共享源提前关闭", i)
				}
			}
			check(t, b.Close())
			check(t, c.Close())
			if len(pcmAPEWorkers) != 0 {
				t.Fatal("共享源租约泄漏")
			}
			t.Log("PCM_SHARED_DECODER_PASS logical_handles=3 physical_workers=2 independent_close=true")
			// FUSE RELEASE/OPEN 可交错；不让一个句柄的关闭破坏另一条同源随机读，
			// 并反复跨越最后一个租约释放与下一次打开的边界。
			var wg sync.WaitGroup
			failures := make(chan error, 4)
			for worker := 0; worker < 4; worker++ {
				wg.Add(1)
				go func(worker int) {
					defer wg.Done()
					for n := 0; n < 12; n++ {
						target, pcm := hidden, expected[0]
						if (worker+n)%2 != 0 {
							target, pcm = first, expected[1]
						}
						h, err := snap.Open(ctx, target.Path)
						if err != nil {
							failures <- fmt.Errorf("同源并发打开 worker=%d round=%d: %w", worker, n, err)
							return
						}
						buf := make([]byte, 512)
						offset := int64((worker*31 + n*73) % 1024)
						got, err := h.ReadAt(buf, 44+offset)
						cerr := h.Close()
						if err != nil || cerr != nil || got != len(buf) || !bytes.Equal(buf, pcm[offset:offset+int64(len(buf))]) {
							failures <- fmt.Errorf("同源并发读或关闭 worker=%d round=%d n=%d err=%v close=%v", worker, n, got, err, cerr)
							return
						}
					}
				}(worker)
			}
			wg.Wait()
			close(failures)
			for err := range failures {
				t.Error(err)
			}
			if t.Failed() {
				t.FailNow()
			}
			if len(pcmAPEWorkers) != 0 || snap.ResourceStats().ActiveHandles != 0 {
				t.Fatal("并发租约未回收")
			}
			t.Log("PCM_SHARED_DECODER_CHURN_PASS workers=4 opens=48 closes=48 independent_pcm=true zero_active=true")

		} else {
			t.Log("可靠变化值不可用，保持独立工作器安全路径")
		}
	}
	check(t, s.Close())
	s = nil
	s, err = Open(ctx, data)
	check(t, err)
	replay, err := s.ConfirmUngroupedArchive(ctx, input)
	check(t, err)
	a, _ := json.Marshal(receipt)
	b, _ := json.Marshal(replay)
	if !bytes.Equal(a, b) {
		t.Fatal("冻结请求重启重放变化")
	}
	snap, stats, err := s.prepareProjectedSnapshot(ctx, []int64{releaseID})
	check(t, err)
	if stats.ReusedReleases != 1 {
		t.Fatal("暖投影未复用", stats)
	}
	verify(snap)
	for name, want := range original {
		got, err := os.ReadFile(filepath.Join(root, name))
		check(t, err)
		if !bytes.Equal(got, want) {
			t.Fatal("原件改变", name)
		}
	}
	var composite VirtualFile
	for _, f := range snap.Files() {
		if byTrack[f.TrackID] == 2 {
			composite = f
		}
	}
	h, err := snap.Open(ctx, composite.Path)
	check(t, err)
	defer h.Close()
	path := filepath.Join(root, names[1])
	check(t, os.Rename(path, path+".old"))
	check(t, os.WriteFile(path, original[names[1]], 0600))
	if n, err := h.ReadAt(make([]byte, 64), 44); n != 0 || !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("旧复合句柄接受替换", n, err)
	}
	if h2, err := snap.Open(ctx, composite.Path); err == nil {
		h2.Close()
		t.Fatal("旧复合快照接受替换")
	}
	t.Logf("PCM_CUE_PRODUCTION_PASS %s/%s tracks=3 hidden=1 composite=1 random=512 cold_warm=true receipt_replay=true source_unchanged=true replacement_rejected=true", firstFormat, secondFormat)
}

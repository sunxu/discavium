package archive

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/sunxu/discavium/internal/ape"
	"github.com/sunxu/discavium/internal/cue"
	"github.com/sunxu/discavium/internal/wave"
)

func TestRealPCMCUECompositeView(t *testing.T) {
	encoder, helper := os.Getenv("APE_TEST_ENCODER"), os.Getenv("APE_TEST_HELPER")
	if encoder == "" || helper == "" {
		t.Skip("需真实 SDK 解码组件及夹具编码器")
	}
	ctx := t.Context()
	root, work := t.TempDir(), t.TempDir()
	// 35 秒 c5000，实际压缩帧边界 1,179,648；跨帧与跨 FILE 均非音频容器边界。
	const total = 35 * 44100
	pcm := make([]byte, total*4)
	for i := 0; i < total; i++ {
		binary.LittleEndian.PutUint16(pcm[4*i:], uint16(i*97+i/17))
		binary.LittleEndian.PutUint16(pcm[4*i+2:], uint16(i*31+i/19))
	}
	view, err := wave.NewView(wave.Format{Rate: 44100, Channels: 2, Bits: 16, ValidBits: 16}, []wave.Segment{{Reader: bytes.NewReader(pcm), Samples: total}})
	check(t, err)
	raw, err := io.ReadAll(io.NewSectionReader(view, 0, view.Size()))
	check(t, err)
	wav := filepath.Join(root, "A.wav")
	ap := filepath.Join(root, "B.ape")
	check(t, os.WriteFile(wav, raw, 0600))
	if out, e := exec.CommandContext(ctx, encoder, wav, ap, "-c5000").CombinedOutput(); e != nil {
		t.Fatalf("真实 SDK 编码：%v %s", e, out)
	}
	encoded, err := os.ReadFile(ap)
	check(t, err)
	check(t, os.WriteFile(filepath.Join(root, "C.ape"), encoded, 0600))
	s, err := Open(ctx, work)
	check(t, err)
	defer s.Close()
	_, err = s.Scan(ctx, root, false)
	check(t, err)
	rows, err := s.List(ctx, 0, 10)
	check(t, err)
	var sources []pcmCueSource
	for _, row := range rows {
		obs, err := s.openVerifiedObservation(ctx, row.ID)
		check(t, err)
		defer obs.close()
		detail, err := s.VersionDetail(ctx, row.VersionID)
		check(t, err)
		digest, err := pcmCUEContainerDigest(ctx, obs)
		check(t, err)
		original, err := os.ReadFile(filepath.Join(root, row.Path))
		check(t, err)
		if digest != sha256.Sum256(original) {
			t.Fatal("容器证据不一致", row)
		}
		sources = append(sources, pcmCueSource{obs, detail})
	}
	if len(sources) != 3 || sources[0].detail.Format != "wav" || sources[1].detail.Format != "ape" || sources[1].detail.Audio.APE.FrameSamples != 1179648 {
		t.Fatal(sources)
	}
	open := func(ctx context.Context, f *os.File) (*ape.Decoder, error) { return ape.Open(ctx, helper, f) }
	const boundary = 1179648
	spans := []cue.Span{{Source: 0, Start: 400, End: 1000}, {Source: -1, Start: 0, End: 200}, {Source: 1, Start: boundary - 700, End: boundary + 900}, {Source: 2, Start: total - 999, End: total}}
	expected := append(bytes.Clone(pcm[400*4:1000*4]), pcm[(boundary-700)*4:(boundary+900)*4]...)
	expected = append(expected, pcm[(total-999)*4:]...)
	lease, err := buildPCMCUEViewWithOpener(ctx, sources, spans, open)
	check(t, err)
	defer lease.Close()
	if lease.HeaderSize() != 44 || lease.Size() != int64(44+len(expected)) || len(pcmAPEWorkers) != 2 {
		t.Fatal("物理输出或工作器边界", lease.Size(), len(pcmAPEWorkers))
	}
	// 先逆序定位末段，再跨物理 FILE 和实际 SDK 压缩帧。
	for _, off := range []int64{lease.Size() - 300, 44 + 599*4, 44 + (600+699)*4, 44, 47} {
		start := time.Now()
		b := make([]byte, 243)
		n, err := lease.ReadAt(b, off)
		check(t, err)
		if n != len(b) || !bytes.Equal(b, expected[off-44:off-44+int64(n)]) {
			t.Fatal("随机/复合 PCM 不一致", off)
		}
		t.Logf("PCM_CUE_READ offset=%d ms=%.3f", off, float64(time.Since(start).Microseconds())/1000)
	}
	all, err := io.ReadAll(io.NewSectionReader(lease, 0, lease.Size()))
	check(t, err)
	if !bytes.Equal(all[44:], expected) {
		t.Fatal("复合音频 SHA 不一致")
	}
	if v, err := buildPCMCUEViewWithOpener(ctx, sources, []cue.Span{{Source: 1, Start: 0, End: 100}}, open); !errors.Is(err, ErrVirtualResourceLimit) || v != nil {
		if v != nil {
			v.Close()
		}
		t.Fatal("跨视图工作器边界", err)
	}
	lease.Close()
	if len(pcmAPEWorkers) != 0 {
		t.Fatal("关闭未恢复工作器预算")
	}
	if v, err := buildPCMCUEViewWithOpener(ctx, sources, []cue.Span{{Source: 1, Start: 0, End: 100}}, func(context.Context, *os.File) (*ape.Decoder, error) { return nil, ape.ErrDecoder }); !errors.Is(err, ape.ErrDecoder) || v != nil || len(pcmAPEWorkers) != 0 {
		t.Fatal("失败后未回收预算", err)
	}
	v, err := buildPCMCUEViewWithOpener(ctx, sources, []cue.Span{{Source: 1, Start: 0, End: 100}}, open)
	check(t, err)
	v.Close()
	if len(pcmAPEWorkers) != 0 {
		t.Fatal("回收后重建失败")
	}
	t.Logf("PCM_CUE_COMPOSITE_PASS real_sdk=true c5000=true frame_boundary=%d physical_files=3 generated_silence=false sha256=%x workers_peak=2 cleanup=true", boundary, sha256.Sum256(all[44:]))
}

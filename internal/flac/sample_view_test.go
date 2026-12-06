package flac

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/sunxu/discavium/internal/cue"
)

const sampleTestBudget = 8 << 20

type measuredFrameSource struct {
	io.ReaderAt
	bytes atomic.Int64
}

func (s *measuredFrameSource) ReadAt(p []byte, off int64) (int, error) {
	n, e := s.ReaderAt.ReadAt(p, off)
	s.bytes.Add(int64(n))
	return n, e
}

func sampleSources(t *testing.T, rate, bps int) ([]IndexedSource, [][]byte) {
	t.Helper()
	var sources []IndexedSource
	var originals [][]byte
	for _, n := range []int{4, 5} {
		b := indexFixture(rate, bps, n)
		s := &measuredFrameSource{ReaderAt: bytes.NewReader(b)}
		idx, e := BuildFrameIndex(t.Context(), s, int64(len(b)), testIndexBudget)
		if e != nil {
			t.Fatal(e)
		}
		sources = append(sources, IndexedSource{idx, s})
		originals = append(originals, b)
	}
	return sources, originals
}
func readSampleView(t *testing.T, v *SampleView) []byte {
	t.Helper()
	b, e := io.ReadAll(io.NewSectionReader(v, 0, v.Size()))
	if e != nil || int64(len(b)) != v.Size() {
		t.Fatal("精确读取失败", len(b), e)
	}
	return b
}
func TestSampleViewSynthetic(t *testing.T) {
	cases := [][]cue.Span{
		{{Source: 0, Start: 0, End: 64}, {Source: 1, Start: 0, End: 80}},
		{{Source: 0, Start: 7, End: 61}, {Source: 1, Start: 3, End: 75}},
		{{Source: 0, Start: 63, End: 64}, {Source: -1, Start: 0, End: 2}, {Source: 1, Start: 0, End: 2}, {Source: 0, Start: 0, End: 7}, {Source: 1, Start: 15, End: 49}},
		{{Source: 0, Start: 17, End: 64}, {Source: -1, Start: 0, End: 33}, {Source: 1, Start: 0, End: 19}},
		{{Source: -1, Start: 0, End: 4097}},
		{{Source: 0, Start: 63, End: 64}},
	}
	for _, spec := range []struct{ rate, bps int }{{44100, 16}, {96000, 24}} {
		sources, originals := sampleSources(t, spec.rate, spec.bps)
		hashes := [][32]byte{sha256.Sum256(originals[0]), sha256.Sum256(originals[1])}
		img := makeViewCover(t, "image/png")
		cover, e := PrepareCover(img)
		if e != nil {
			t.Fatal(e)
		}
		for c, spans := range cases {
			tags := []string{"TITLE=虚拟分轨", "ALBUM=独立验收"}
			v, e := NewSampleView(t.Context(), sources, spans, tags, cover, sampleTestBudget)
			if e != nil {
				t.Fatal(c, e)
			}
			var want [2][]int64
			for _, sp := range spans {
				for j := sp.Start; j < sp.End; j++ {
					var x int64
					if sp.Source >= 0 {
						x = j/16 + 1
					}
					want[0] = append(want[0], x)
					want[1] = append(want[1], -x)
				}
			}
			b := readSampleView(t, v)
			m, e := Parse(bytes.NewReader(b), int64(len(b)))
			if e != nil || m.TotalSamples != uint64(len(want[0])) || m.FrameOffset != v.HeaderSize() || !reflect.DeepEqual(m.Comments, tags) || !bytes.Equal(b[26:42], make([]byte, 16)) {
				t.Fatal("元数据或目标采样不符", m, e)
			}
			pic, e := ParsePicture(bytes.NewReader(b), m.Blocks[len(m.Blocks)-1], int64(len(b)))
			if e != nil || !bytes.Equal(b[pic.DataOffset:pic.DataOffset+pic.DataLength], img.Body) {
				t.Fatal("封面不符", pic, e)
			}
			idx, e := BuildFrameIndex(t.Context(), bytes.NewReader(b), int64(len(b)), testIndexBudget)
			if e != nil {
				t.Fatal(c, e)
			}
			var got [2][]int64
			for k := range idx.frames {
				p, e := idx.decodeFrame(bytes.NewReader(b), k)
				if e != nil {
					t.Fatal(e)
				}
				for j := range got {
					got[j] = append(got[j], p[j]...)
				}
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatal("PCM 不符", c)
			}
			if c == 0 && v.ReusedSamples() != 144 {
				t.Fatal("完整帧未复用")
			}
			var wg sync.WaitGroup
			for worker := 0; worker < 4; worker++ {
				wg.Add(1)
				go func(worker int) {
					defer wg.Done()
					r := rand.New(rand.NewSource(int64(worker + 1)))
					for j := 0; j < 250; j++ {
						off := r.Int63n(v.Size() + 1)
						p := make([]byte, 1+r.Intn(1024))
						n, e := v.ReadAt(p, off)
						w := b[off:min(v.Size(), off+int64(len(p)))]
						if n != len(w) || !bytes.Equal(p[:n], w) || n < len(p) && e != io.EOF || n == len(p) && e != nil {
							t.Errorf("随机读取不符：%d %d %v", off, n, e)
							return
						}
					}
				}(worker)
			}
			wg.Wait()
			if v.RetainedBytes() > sampleTestBudget {
				t.Fatal("布局预算")
			}
			for i, b := range originals {
				if sha256.Sum256(b) != hashes[i] {
					t.Fatal("原件变化")
				}
			}
		}
	}
	t.Log("FLAC_SAMPLE_VIEW_SYNTHETIC_PASS cases=12 random_reads=12000 metadata=true picture=true pcm=true source_unchanged=true")
}

func TestSampleViewGuardAndBudget(t *testing.T) {
	sources, originals := sampleSources(t, 44100, 16)
	idx := sources[0].Index
	reader := sources[0].Reader.(*measuredFrameSource)
	reader.bytes.Store(0)
	for j := 0; j < 1000; j++ {
		v, e := NewSampleView(t.Context(), sources[:1], []cue.Span{{Source: 0, Start: 0, End: idx.total}}, nil, nil, sampleTestBudget)
		if e != nil || len(v.runs) != 1 || v.reused != idx.total {
			t.Fatal("紧凑暖计划", e)
		}
	}
	if reader.bytes.Load() != 0 {
		t.Fatal("对齐暖计划读取了原音频")
	}
	if _, e := NewSampleView(t.Context(), sources[:1], []cue.Span{{Source: 0, Start: 0, End: idx.total}}, nil, nil, 1); !errors.Is(e, ErrSampleViewBudget) {
		t.Fatal("预算未拒绝", e)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, e := NewSampleView(ctx, sources[:1], []cue.Span{{Source: 0, Start: 0, End: idx.total}}, nil, nil, sampleTestBudget); !errors.Is(e, context.Canceled) {
		t.Fatal("取消未拒绝", e)
	}
	v, e := NewSampleView(t.Context(), sources[:1], []cue.Span{{Source: 0, Start: 1, End: idx.total - 1}}, nil, nil, sampleTestBudget)
	if e != nil {
		t.Fatal(e)
	}
	f := idx.frames[0]
	originals[0][f.offset+int64(f.header)+1] ^= 1
	b := originals[0][f.offset : f.offset+int64(f.length)]
	binary.BigEndian.PutUint16(b[len(b)-2:], frameCRC16(0, b[:len(b)-2]))
	if n, e := v.ReadAt(make([]byte, 8), v.HeaderSize()); n != 0 || e == nil {
		t.Fatal("边界来源变化未拒绝", n, e)
	}
	p := make([]byte, v.HeaderSize()+8)
	if n, e := v.ReadAt(p, 0); n != 0 || e == nil || !bytes.Equal(p, make([]byte, len(p))) {
		t.Fatal("冲突返回部分内容", n, e)
	}
	t.Log("FLAC_SAMPLE_VIEW_GUARD_PASS warm_plans=1000 source_bytes=0 budget=true cancel=true boundary_conflict=true whole_read_rejected=true")
}

func TestSampleViewLargeOffset(t *testing.T) {
	const count = 150000
	frames := make([]frameInfo, count)
	prefix := make([]int64, count+1)
	for i := range frames {
		frames[i].sample = int64(i) * 16384
		prefix[i+1] = prefix[i] + int64(30000+i%13)
	}
	first, end := 13, count
	origin := frames[first].sample - 17
	c := compactFrameRange(frames, first, end, origin)
	expected := make([]int64, end-first+1)
	for k := first; k < end; k++ {
		expected[k-first+1] = expected[k-first] + prefix[k+1] - prefix[k] + int64(9+sampleNumberLength(frames[k].sample-origin))
		if c.bytesBefore(prefix, k+1) != expected[k-first+1] {
			t.Fatal("偏移不符", k)
		}
	}
	size := c.bytesBefore(prefix, end)
	if size <= 1<<32 {
		t.Fatal("未覆盖大文件")
	}
	r := rand.New(rand.NewSource(5))
	for j := 0; j < 10000; j++ {
		off := r.Int63n(size)
		k := first + sort.Search(end-first, func(i int) bool { return c.bytesBefore(prefix, first+i+1) > off })
		if expected[k-first] > off || expected[k-first+1] <= off {
			t.Fatal("大偏移定位失败")
		}
	}
	t.Logf("FLAC_SAMPLE_VIEW_LARGE_PASS logical_bytes=%d frames=%d seeks=10000", size, end-first)
}

func TestSampleViewIndependentFLAC(t *testing.T) {
	tool, e := exec.LookPath("flac")
	if e != nil {
		if runtime.GOOS == "linux" && os.Getenv("CI") != "" {
			t.Fatal("Linux CI 必须运行独立 FLAC 验证", e)
		}
		t.Skip("未安装独立 flac 工具")
	}
	ffmpeg, ffmpegErr := exec.LookPath("ffmpeg")
	if ffmpegErr != nil && os.Getenv("DISCAVIUM_REQUIRE_FFMPEG") == "1" {
		t.Fatal("缺少要求的 FFmpeg", ffmpegErr)
	}
	for _, spec := range []struct{ rate, bps int }{{44100, 16}, {96000, 24}} {
		t.Run(fmt.Sprintf("%d_%d", spec.rate, spec.bps), func(t *testing.T) {
			dir := t.TempDir()
			stride := 2 * (spec.bps / 8)
			var sources []IndexedSource
			var raw [][]byte
			var paths []string
			var hashes [][32]byte
			for i, n := range []int{4096*3 + 17, 4096*3 + 9} {
				p := make([]byte, n*stride)
				for j := 0; j < n; j++ {
					for c := 0; c < 2; c++ {
						x := int32((j*31+j/17+c*119+i*711)%65536 - 32768)
						if spec.bps == 24 {
							x *= 229
						}
						for q := 0; q < stride/2; q++ {
							p[j*stride+c*stride/2+q] = byte(x >> uint(q*8))
						}
					}
				}
				in, out := filepath.Join(dir, fmt.Sprintf("%d.raw", i)), filepath.Join(dir, fmt.Sprintf("%d.flac", i))
				if e := os.WriteFile(in, p, 0600); e != nil {
					t.Fatal(e)
				}
				cmd := exec.CommandContext(t.Context(), tool, "--silent", "--lax", "-5", "-b4096", "--force-raw-format", "--endian=little", "--sign=signed", "--channels=2", fmt.Sprintf("--bps=%d", spec.bps), fmt.Sprintf("--sample-rate=%d", spec.rate), "-o", out, in)
				if b, e := cmd.CombinedOutput(); e != nil {
					t.Fatal(e, string(b))
				}
				b, e := os.ReadFile(out)
				if e != nil {
					t.Fatal(e)
				}
				r := bytes.NewReader(b)
				idx, e := BuildFrameIndex(t.Context(), r, int64(len(b)), testIndexBudget)
				if e != nil {
					t.Fatal(e)
				}
				sources = append(sources, IndexedSource{idx, r})
				raw = append(raw, p)
				paths = append(paths, out)
				hashes = append(hashes, sha256.Sum256(b))
			}
			cases := [][]cue.Span{
				{{Source: 0, Start: 7, End: 8192}, {Source: 1, Start: 5, End: 10001}},
				{{Source: 0, Start: 4095, End: 12297}, {Source: -1, Start: 0, End: 4410}, {Source: 1, Start: 0, End: 8201}},
				{{Source: 0, Start: 12304, End: 12305}, {Source: -1, Start: 0, End: 2}, {Source: 1, Start: 0, End: 2}, {Source: 0, Start: 0, End: 7}, {Source: 1, Start: 4095, End: 8201}},
				{{Source: -1, Start: 0, End: 4097}},
				{{Source: 0, Start: 0, End: 12305}},
			}
			for j, spans := range cases {
				v, e := NewSampleView(t.Context(), sources, spans, []string{"TITLE=Composite"}, nil, sampleTestBudget)
				if e != nil {
					t.Fatal(j, e)
				}
				var want []byte
				for _, sp := range spans {
					if sp.Source < 0 {
						want = append(want, make([]byte, int(sp.End-sp.Start)*stride)...)
					} else {
						want = append(want, raw[sp.Source][sp.Start*int64(stride):sp.End*int64(stride)]...)
					}
				}
				path := filepath.Join(dir, fmt.Sprintf("view-%d.flac", j))
				if e = os.WriteFile(path, readSampleView(t, v), 0600); e != nil {
					t.Fatal(e)
				}
				cmd := exec.CommandContext(t.Context(), tool, "--silent", "--decode", "--stdout", "--force-raw-format", "--endian=little", "--sign=signed", path)
				got, e := cmd.Output()
				if e != nil || !bytes.Equal(got, want) {
					t.Fatal("独立 PCM 对照失败", j, len(got), len(want), e)
				}
				decoders := 1
				if ffmpegErr == nil {
					cmd := exec.CommandContext(t.Context(), ffmpeg, "-v", "error", "-i", path, "-f", fmt.Sprintf("s%dle", spec.bps), "-")
					got, e := cmd.Output()
					if e != nil || !bytes.Equal(got, want) {
						t.Fatal("FFmpeg PCM 对照失败", j, len(got), len(want), e)
					}
					decoders++
				}
				t.Logf("FLAC_SAMPLE_VIEW_PCM_PASS rate=%d bps=%d case=%d samples=%d reused=%d size=%d decoders=%d", spec.rate, spec.bps, j, v.TotalSamples(), v.ReusedSamples(), v.Size(), decoders)
			}
			for i, path := range paths {
				b, e := os.ReadFile(path)
				if e != nil || sha256.Sum256(b) != hashes[i] {
					t.Fatal("原件变化", e)
				}
			}
		})
	}
}

package flac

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
	"unsafe"
)

const testIndexBudget = 4 << 20

// 构建最小合法的固定块 constant 帧，真值不依赖解析器。
func indexFixture(rate, bps, blocks int) []byte {
	var stream [34]byte
	binary.BigEndian.PutUint16(stream[:], 16)
	binary.BigEndian.PutUint16(stream[2:], 16)
	binary.BigEndian.PutUint64(stream[10:18], uint64(rate)<<44|1<<41|uint64(bps-1)<<36|uint64(blocks*16))
	b := append([]byte("fLaC"), 0x80, 0, 0, 34)
	b = append(b, stream[:]...)
	for k := 0; k < blocks; k++ {
		f := []byte{0xff, 0xf8, 0x60, 0x10, byte(k), 15}
		f = append(f, frameCRC8(f))
		for channel := 0; channel < 2; channel++ {
			f = append(f, 0)
			n := int64(k+1) * int64(1-2*channel)
			for j := bps/8 - 1; j >= 0; j-- {
				f = append(f, byte(n>>uint(j*8)))
			}
		}
		f = binary.BigEndian.AppendUint16(f, frameCRC16(0, f))
		b = append(b, f...)
	}
	return b
}

func TestFrameIndexSynthetic(t *testing.T) {
	for _, rate := range []int{44100, 48000, 88200, 96000, 176400, 192000} {
		for _, bps := range []int{16, 24} {
			b := indexFixture(rate, bps, 3)
			before := sha256.Sum256(b)
			i, err := BuildFrameIndex(t.Context(), bytes.NewReader(b), int64(len(b)), testIndexBudget)
			if err != nil || i.TotalSamples() != 48 || i.FrameCount() != 3 || i.RetainedBytes() > testIndexBudget {
				t.Fatal(rate, bps, i, err)
			}
			var n int64
			for k, f := range i.frames {
				if f.sample != int64(k*16) || i.prefix[k] != n || f.digest != sha256.Sum256(b[f.offset:f.offset+int64(f.length)]) {
					t.Fatal("索引属性不符", k)
				}
				n += int64(f.length - f.header - 2)
				p, err := i.decodeFrame(bytes.NewReader(b), k)
				if err != nil || len(p[0]) != 16 || len(p[1]) != 16 {
					t.Fatal(k, err)
				}
				for j := range p[0] {
					if p[0][j] != int64(k+1) || p[1][j] != -int64(k+1) {
						t.Fatal("PCM 真值不符", rate, bps, k, j)
					}
				}
			}
			if i.prefix[3] != n || sha256.Sum256(b) != before {
				t.Fatal("前缀或原件不符")
			}
		}
	}
	t.Log("FLAC_FRAME_INDEX_SYNTHETIC_PASS cases=12 frames=36")
}

func TestFrameIndexReject(t *testing.T) {
	b := indexFixture(44100, 16, 3)
	build := func(p []byte, budget int64) (*FrameIndex, error) {
		return BuildFrameIndex(t.Context(), bytes.NewReader(p), int64(len(p)), budget)
	}
	for n := 0; n < len(b); n++ {
		if i, e := build(b[:n], testIndexBudget); e == nil || i != nil {
			t.Fatal("接受截断", n, e)
		}
	}
	i, e := build(b, testIndexBudget)
	if e != nil {
		t.Fatal(e)
	}
	if got, e := build(b, int64(unsafe.Sizeof(FrameIndex{}))+8+2*(int64(unsafe.Sizeof(frameInfo{}))+8)); !errors.Is(e, ErrFrameIndexBudget) || got != nil {
		t.Fatal("索引预算拒绝失败", got, e)
	}
	c := bytes.Clone(b)
	f := i.frames[1]
	c[f.offset+int64(f.header)+1] ^= 1
	if got, e := build(c, testIndexBudget); e == nil || got != nil {
		t.Fatal("接受损坏帧")
	}
	// 保持长度并重算合法 CRC，冻结的完整源帧摘要仍必须拒绝。
	changed := c[f.offset : f.offset+int64(f.length)]
	binary.BigEndian.PutUint16(changed[len(changed)-2:], frameCRC16(0, changed[:len(changed)-2]))
	if _, e := build(c, testIndexBudget); e != nil {
		t.Fatal("反证必须仍合法", e)
	}
	if _, e := i.verifiedFrame(bytes.NewReader(c), 1); e == nil {
		t.Fatal("接受变化源帧")
	}
	if _, e := i.decodeFrame(bytes.NewReader(c), 1); e == nil {
		t.Fatal("接受变化边界")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, e := BuildFrameIndex(ctx, bytes.NewReader(b), int64(len(b)), testIndexBudget); got != nil || !errors.Is(e, context.Canceled) {
		t.Fatal("取消失败", got, e)
	}
	t.Logf("FLAC_FRAME_INDEX_REJECT_PASS truncations=%d budget=true crc=true changed_source=true cancel=true", len(b))
}

func TestFrameIndexIndependentFLAC(t *testing.T) {
	tool, err := exec.LookPath("flac")
	if err != nil {
		if runtime.GOOS == "linux" && os.Getenv("CI") != "" {
			t.Fatal("Linux CI 必须运行独立 FLAC 验证", err)
		}
		t.Skip("未安装独立 flac 工具")
	}
	for _, spec := range []struct{ rate, bps, block int }{{44100, 16, 4096}, {44100, 24, 4096}, {48000, 16, 4096}, {88200, 24, 4096}, {96000, 24, 4096}, {176400, 24, 4096}, {192000, 24, 4096}, {44100, 16, 8192}} {
		t.Run(fmt.Sprintf("%d_%d_%d", spec.rate, spec.bps, spec.block), func(t *testing.T) {
			dir := t.TempDir()
			raw, encoded := filepath.Join(dir, "source.raw"), filepath.Join(dir, "source.flac")
			samples := spec.block*3 + 17
			stride := spec.bps / 8
			pcm := make([]byte, samples*2*stride)
			for j := 0; j < samples; j++ {
				for c := 0; c < 2; c++ {
					v := int32((j*29+j/19+c*87)%65536 - 32768)
					if spec.bps == 24 {
						v *= 231
					}
					for k := 0; k < stride; k++ {
						pcm[(j*2+c)*stride+k] = byte(v >> uint(8*k))
					}
				}
			}
			if e := os.WriteFile(raw, pcm, 0600); e != nil {
				t.Fatal(e)
			}
			cmd := exec.CommandContext(t.Context(), tool, "--silent", "--lax", "-5", "--force-raw-format", "--endian=little", "--sign=signed", "--channels=2", fmt.Sprintf("--bps=%d", spec.bps), fmt.Sprintf("--sample-rate=%d", spec.rate), fmt.Sprintf("-b%d", spec.block), "-o", encoded, raw)
			if out, e := cmd.CombinedOutput(); e != nil {
				t.Fatal(e, string(out))
			}
			b, e := os.ReadFile(encoded)
			if e != nil {
				t.Fatal(e)
			}
			before := sha256.Sum256(b)
			i, e := BuildFrameIndex(t.Context(), bytes.NewReader(b), int64(len(b)), testIndexBudget)
			if e != nil || i.TotalSamples() != int64(samples) {
				t.Fatal(i, e)
			}
			var got []byte
			for k := range i.frames {
				p, e := i.decodeFrame(bytes.NewReader(b), k)
				if e != nil {
					t.Fatal(e)
				}
				for j := range p[0] {
					for c := 0; c < 2; c++ {
						for q := 0; q < stride; q++ {
							got = append(got, byte(p[c][j]>>uint(q*8)))
						}
					}
				}
			}
			if !bytes.Equal(got, pcm) {
				t.Fatal("独立编码 PCM 真值不符")
			}
			after, e := os.ReadFile(encoded)
			if e != nil || sha256.Sum256(after) != before {
				t.Fatal("原件变化", e)
			}
			t.Logf("FLAC_FRAME_INDEX_PCM_PASS rate=%d bps=%d block=%d samples=%d", spec.rate, spec.bps, spec.block, samples)
		})
	}
}

func FuzzFrameIndex(f *testing.F) {
	f.Add(indexFixture(44100, 16, 3))
	f.Add([]byte("fLaC"))
	f.Fuzz(func(t *testing.T, b []byte) {
		if len(b) > 1<<16 {
			return
		}
		i, e := BuildFrameIndex(t.Context(), bytes.NewReader(b), int64(len(b)), testIndexBudget)
		if e != nil {
			if i != nil {
				t.Fatal("失败返回部分索引")
			}
			return
		}
		if i.TotalSamples() <= 0 || i.FrameCount() == 0 || i.RetainedBytes() > testIndexBudget {
			t.Fatal("无效索引")
		}
		if _, e := i.decodeFrame(bytes.NewReader(b), 0); e != nil {
			t.Fatal(e)
		}
	})
}

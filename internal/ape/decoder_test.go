package ape

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"io"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

// 真实 SDK 编码/解码测试；参考是编码之前独立构造的 PCM，而非 SDK 自身输出。
func fixture(t *testing.T, seconds, level int) (string, []byte) {
	t.Helper()
	enc := os.Getenv("APE_TEST_ENCODER")
	if enc == "" {
		t.Skip("需要实际 SDK 夹具编码组件")
	}
	pcm := make([]byte, 44100*seconds*4)
	rng := rand.New(rand.NewSource(1361))
	for i := 0; i < len(pcm); i += 4 {
		v := int16((i/4*127)%30001 - 15000)
		binary.LittleEndian.PutUint16(pcm[i:], uint16(v))
		binary.LittleEndian.PutUint16(pcm[i+2:], uint16(v+int16(rng.Intn(47))))
	}
	var h [44]byte
	le := binary.LittleEndian
	copy(h[:], "RIFF")
	le.PutUint32(h[4:], uint32(len(pcm)+36))
	copy(h[8:], "WAVEfmt ")
	le.PutUint32(h[16:], 16)
	le.PutUint16(h[20:], 1)
	le.PutUint16(h[22:], 2)
	le.PutUint32(h[24:], 44100)
	le.PutUint32(h[28:], 176400)
	le.PutUint16(h[32:], 4)
	le.PutUint16(h[34:], 16)
	copy(h[36:], "data")
	le.PutUint32(h[40:], uint32(len(pcm)))
	dir := t.TempDir()
	wave, path := filepath.Join(dir, "source.wav"), filepath.Join(dir, "source.ape")
	if err := os.WriteFile(wave, append(h[:], pcm...), 0600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(enc, wave, path, "-c"+fmt.Sprint(level)).CombinedOutput(); err != nil {
		t.Fatalf("编码失败：%v %s", err, out)
	}
	return path, pcm
}
func openFixture(t *testing.T, path string) (*os.File, *Decoder) {
	t.Helper()
	helper := os.Getenv("APE_TEST_HELPER")
	if helper == "" {
		t.Skip("需要实际 SDK 解码组件")
	}
	f, e := os.Open(path)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { f.Close() })
	d, e := Open(context.Background(), helper, f)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { d.Close() })
	return f, d
}
func TestRealSDKWave(t *testing.T) {
	for _, level := range []int{2000, 5000} {
		t.Run(fmt.Sprint(level), func(t *testing.T) {
			seconds := 6
			if level == 5000 {
				seconds = 35
			}
			path, pcm := fixture(t, seconds, level)
			original, e := os.ReadFile(path)
			if e != nil {
				t.Fatal(e)
			}
			before := sha256.Sum256(original)
			_, d := openFixture(t, path)
			f := d.Format()
			if f.Samples != int64(len(pcm)/4) || f.Bits != 16 || f.Rate != 44100 || f.Channels != 2 {
				t.Fatalf("实际格式错误：%+v", f)
			}
			start, end := int64(135), f.Samples-123
			v, e := NewWave(d, start, end)
			if e != nil {
				t.Fatal(e)
			}
			want := pcm[start*4 : end*4]
			var durations []float64
			// 从最后一个目标曲目直接读，头部、跨帧、非采样对齐随机字节及 EOF。
			positions := []int64{44 + int64(len(want)) - 65000, 44, 43, 44 + f.FrameSamples*4 - start*4 - 7, 44 + int64(len(want)) - 7}
			rng := rand.New(rand.NewSource(250))
			for i := 0; i < 10; i++ {
				positions = append(positions, 44+rng.Int63n(int64(len(want))-65536))
			}
			for _, off := range positions {
				if off < 0 || off >= v.Size() {
					continue
				}
				b := make([]byte, min(int64(65536), v.Size()-off))
				beg := time.Now()
				n, err := v.ReadAt(b, off)
				durations = append(durations, float64(time.Since(beg).Microseconds())/1000)
				if err != nil || n != len(b) {
					t.Fatalf("off=%d n=%d err=%v", off, n, err)
				}
				if off >= 44 && !bytes.Equal(b, want[off-44:off-44+int64(n)]) {
					t.Fatalf("PCM 错误 off=%d", off)
				}
			}
			whole := make([]byte, v.Size())
			if n, e := v.ReadAt(whole, 0); e != nil || n != len(whole) || !bytes.Equal(whole[44:], want) {
				t.Fatalf("全轨 PCM 不一致 n=%d err=%v", n, e)
			}
			if n, e := v.ReadAt(make([]byte, 8), v.Size()-3); n != 3 || e != io.EOF {
				t.Fatalf("EOF %d %v", n, e)
			}
			if n, e := v.ReadAt(make([]byte, 1), v.Size()); n != 0 || e != io.EOF {
				t.Fatalf("EOF %d %v", n, e)
			}
			first := durations[0]
			sort.Float64s(durations)
			p95 := durations[(len(durations)*95+99)/100-1]
			t.Logf("level=%d first_ms=%.3f p95_ms=%.3f max_ms=%.3f random_reads=%d source_read_bytes=%d", level, first, p95, durations[len(durations)-1], len(durations), d.ReadBytes())
			// 独立 FFmpeg 读取实际生成的 APE（安装时用于进一步证实样本）。
			if ff := os.Getenv("APE_TEST_FFMPEG"); ff != "" {
				out, e := exec.Command(ff, "-nostdin", "-v", "error", "-xerror", "-i", path, "-f", "s16le", "-").Output()
				if e != nil || !bytes.Equal(out, pcm) {
					t.Fatalf("独立 FFmpeg PCM 不一致：%v", e)
				}
			}
			// 破坏压缩帧副本；不得释放任何损坏帧 PCM，不能把错误结果缓存为成功。
			le := binary.LittleEndian
			desc, head := int64(le.Uint32(original[8:])), int64(le.Uint32(original[12:]))
			at := int64(le.Uint32(original[desc+head:]))
			if at+8 >= int64(len(original)) {
				t.Fatal("seek table")
			}
			bad := append([]byte(nil), original...)
			bad[at] ^= 0x01
			badPath := filepath.Join(t.TempDir(), "corrupt.ape")
			if e := os.WriteFile(badPath, bad, 0600); e != nil {
				t.Fatal(e)
			}
			_, badDecoder := openFixture(t, badPath)
			out, err := badDecoder.ReadFrame(context.Background(), 0)
			if err == nil || out != nil {
				t.Fatal("损坏帧产生 PCM")
			}
			t.Logf("损坏 CRC：%v", err)
			if strings.Contains(err.Error(), "1009") {
				t.Log("SDK 1009 严格拒绝")
			}
			if out, e := badDecoder.ReadFrame(context.Background(), 0); out != nil || e == nil {
				t.Fatal("失败组件被复用")
			}
			after, e := os.ReadFile(path)
			if e != nil || sha256.Sum256(after) != before {
				t.Fatal("音源改变")
			}
		})
	}
}

func TestRealSDKProtection(t *testing.T) {
	path, pcm := fixture(t, 35, 5000)
	f, d := openFixture(t, path)
	v, e := NewWave(d, 0, d.Format().Samples)
	if e != nil {
		t.Fatal(e)
	}
	b := make([]byte, 65536)
	if _, e = v.ReadAt(b, 44); e != nil || !bytes.Equal(b, pcm[:len(b)]) {
		t.Fatal("首次读失败", e)
	}
	before := d.ReadBytes()
	if _, e = v.ReadAt(b, 44); e != nil || d.ReadBytes() != before {
		t.Fatal("暖命中重复解码或读取")
	}
	// 独立文件句柄由 Go 持有，组件从未接收路径。改变打开前的路径不能让它读新文件。
	data, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	replacement := filepath.Join(t.TempDir(), "replacement.ape")
	if e = os.WriteFile(replacement, data, 0600); e != nil {
		t.Fatal(e)
	}
	f2, d2 := openFixture(t, replacement)
	if e = f2.Close(); e != nil {
		t.Fatal(e)
	}
	if out, e := d2.ReadFrame(context.Background(), 0); out != nil || e == nil {
		t.Fatal("关闭源仍可输出")
	}
	// 取消正在处理的未缓存帧，保证不释放错误或迟到帧，进程必须回收。
	ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond)
	defer cancel()
	out, e := d.ReadFrame(ctx, 1)
	if e == nil || out != nil || !d.closed {
		t.Fatalf("取消未关闭组件：%v", e)
	}
	if _, e := v.ReadAt(b, 44); e == nil {
		t.Fatal("失败进程的缓存仍可读")
	}
	// 切片期间的原地变动必须失效，包括已缓存帧。仅修改合成副本。
	f.Close()
	_, d3 := openFixture(t, replacement)
	v3, e := NewWave(d3, 0, d3.Format().Samples)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = v3.ReadAt(b, 44); e != nil {
		t.Fatal(e)
	}
	if e = os.Chtimes(replacement, time.Now(), time.Now().Add(time.Hour)); e != nil {
		t.Fatal(e)
	}
	if n, e := v3.ReadAt(b, 44); n != 0 || e == nil {
		t.Fatal("陈旧缓存未拒绝")
	}
}

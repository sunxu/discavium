package virtualmount

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"testing"
	"time"

	gofs "github.com/hanwen/go-fuse/v3/fs"
	"github.com/hanwen/go-fuse/v3/fuse"
	"github.com/sunxu/discavium/internal/ape"
	"github.com/sunxu/discavium/internal/cue"
)

// 仅 S0 技术接入：真实平台驱动 + 实际 SDK ReaderAt，不写生产管理事实。
// 此测试不代表正式 Store 确认、冻结快照、命名及产品挂载验收。
type apeTechnicalTree struct {
	gofs.Inode
	tracks map[string]*ape.Wave
}

func (r *apeTechnicalTree) OnAdd(ctx context.Context) {
	for name, view := range r.tracks {
		node := r.NewPersistentInode(ctx, &apeTechnicalNode{view: view}, gofs.StableAttr{Mode: fuse.S_IFREG})
		r.AddChild(name, node, false)
	}
}

type apeTechnicalNode struct {
	gofs.Inode
	view *ape.Wave
}

func (n *apeTechnicalNode) Getattr(_ context.Context, _ gofs.FileHandle, out *fuse.AttrOut) syscall.Errno {
	out.Mode = fuse.S_IFREG | 0444
	out.Size = uint64(n.view.Size())
	return 0
}
func (n *apeTechnicalNode) Open(_ context.Context, flags uint32) (gofs.FileHandle, uint32, syscall.Errno) {
	if flags&uint32(os.O_WRONLY|os.O_RDWR|os.O_TRUNC|os.O_APPEND) != 0 {
		return nil, 0, syscall.EROFS
	}
	return nil, fuse.FOPEN_DIRECT_IO, 0
}
func (n *apeTechnicalNode) Read(ctx context.Context, _ gofs.FileHandle, dest []byte, off int64) (fuse.ReadResult, syscall.Errno) {
	count, err := n.view.ReadAtContext(ctx, dest, off)
	if err != nil && err != io.EOF {
		return nil, syscall.EIO
	}
	return fuse.ReadResultData(dest[:count]), 0
}

func TestRealAPETechnicalMount(t *testing.T) {
	if os.Getenv("DISCAVIUM_TEST_APE_MOUNT") != "1" {
		t.Skip("S0 实际驱动技术验证需显式启用")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	helper, encoder := os.Getenv("APE_TEST_HELPER"), os.Getenv("APE_TEST_ENCODER")
	if helper == "" || encoder == "" {
		t.Fatal("缺少实际原生组件或测试编码器")
	}
	temp, err := os.MkdirTemp("", "discavium-ape-mount-")
	if err != nil {
		t.Fatal(err)
	}
	temp, err = filepath.EvalSymlinks(temp)
	if err != nil {
		t.Fatal(err)
	}
	point := filepath.Join(temp, "mount")
	var stop, wait func() error
	mounted := false
	defer func() {
		if mounted {
			if e := stop(); e != nil {
				t.Errorf("未确认正常卸载，保留隔离目录：%v", e)
				return
			}
			if e := wait(); e != nil {
				t.Errorf("等待卸载：%v", e)
				return
			}
		}
		if e := os.RemoveAll(temp); e != nil {
			t.Error(e)
		}
	}()
	if runtime.GOOS != "windows" {
		if err = os.Mkdir(point, 0700); err != nil {
			t.Fatal(err)
		}
	}
	// c5000 两个压缩帧，切点刻意不与压缩帧对齐。
	const samples int64 = 35 * 44100
	const split int64 = 2005 * 588
	pcm := make([]byte, samples*4)
	for i := int64(0); i < samples; i++ {
		binary.LittleEndian.PutUint16(pcm[i*4:], uint16(i*97+i/17))
		binary.LittleEndian.PutUint16(pcm[i*4+2:], uint16(i*31+i/19))
	}
	wav := make([]byte, 44)
	le := binary.LittleEndian
	copy(wav, "RIFF")
	le.PutUint32(wav[4:], uint32(len(pcm)+36))
	copy(wav[8:], "WAVEfmt ")
	le.PutUint32(wav[16:], 16)
	le.PutUint16(wav[20:], 1)
	le.PutUint16(wav[22:], 2)
	le.PutUint32(wav[24:], 44100)
	le.PutUint32(wav[28:], 44100*4)
	le.PutUint16(wav[32:], 4)
	le.PutUint16(wav[34:], 16)
	copy(wav[36:], "data")
	le.PutUint32(wav[40:], uint32(len(pcm)))
	srcWav, srcAPE := filepath.Join(temp, "original.wav"), filepath.Join(temp, "original.ape")
	if err = os.WriteFile(srcWav, append(wav, pcm...), 0600); err != nil {
		t.Fatal(err)
	}
	if out, e := exec.CommandContext(ctx, encoder, srcWav, srcAPE, "5000").CombinedOutput(); e != nil {
		t.Fatalf("真实编码 %v %s", e, out)
	}
	original, err := os.ReadFile(srcAPE)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(srcAPE)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	decoder, err := ape.Open(ctx, helper, f)
	if err != nil {
		t.Fatal(err)
	}
	defer decoder.Close()
	cueBody := []byte("FILE \"original.ape\" WAVE\nTRACK 01 AUDIO\nINDEX 01 00:00:00\nTRACK 02 AUDIO\nINDEX 01 00:26:55\n")
	cuePath := filepath.Join(temp, "original.cue")
	if err = os.WriteFile(cuePath, cueBody, 0600); err != nil {
		t.Fatal(err)
	}
	fmt := decoder.Format()
	plan, _, err := cue.DecodePlan(cueBody, cue.EncodingUTF8, []cue.Source{{Name: "original.ape", Samples: fmt.Samples, Rate: int(fmt.Rate), Bits: int(fmt.Bits), Channels: int(fmt.Channels)}}, cue.AppendGap, false)
	if err != nil || len(plan.Tracks) != 2 || len(plan.Tracks[0].Spans) != 1 || len(plan.Tracks[1].Spans) != 1 {
		t.Fatal("真实 CUE 计划", err)
	}
	a, b := plan.Tracks[0].Spans[0], plan.Tracks[1].Spans[0]
	if a.Start != 0 || a.End != split || b.Start != split || b.End != samples {
		t.Fatal("实际 CUE 采样区间与独立边界不符", a, b)
	}
	first, err := ape.NewWave(decoder, a.Start, a.End)
	if err != nil {
		t.Fatal(err)
	}
	second, err := ape.NewWave(decoder, b.Start, b.End)
	if err != nil {
		t.Fatal(err)
	}
	root := &apeTechnicalTree{tracks: map[string]*ape.Wave{"01.wav": first, "02.wav": second}}
	rawWait, rawStop, err := mountPlatform(point, root, virtualMountOptions())
	if err != nil {
		t.Fatal("实际挂载驱动", err)
	}
	stop = rawStop
	done := make(chan struct{})
	go func() { rawWait(); close(done) }()
	wait = func() error {
		select {
		case <-done:
			return nil
		case <-time.After(10 * time.Second):
			return context.DeadlineExceeded
		}
	}
	mounted = true
	p2 := filepath.Join(point, "02.wav")
	p1 := filepath.Join(point, "01.wav")
	// 不先顺播第一曲，直接读取末曲靠近末尾及非对齐字节。
	h2, err := os.Open(p2)
	if err != nil {
		t.Fatal(err)
	}
	h1, err := os.Open(p1)
	if err != nil {
		h2.Close()
		t.Fatal(err)
	}
	st, err := h2.Stat()
	if err != nil || st.Size() != second.Size() {
		h1.Close()
		h2.Close()
		t.Fatal(st, err)
	}
	start := time.Now()
	offset := second.Size() - 12345
	read := make([]byte, 8192)
	n, err := h2.ReadAt(read, offset)
	if err != nil || n != len(read) || !bytes.Equal(read, pcm[split*4+offset-44:split*4+offset-44+int64(len(read))]) {
		h1.Close()
		h2.Close()
		t.Fatal("末曲直读不符", n, err)
	}
	t.Logf("APE_MOUNT_FIRST_TAIL_MS %.3f", float64(time.Since(start).Microseconds())/1000)
	// 两个内核文件句柄并发读取，比较独立来源 PCM。
	var wg sync.WaitGroup
	testErr := make(chan string, 2)
	for i, h := range []*os.File{h1, h2} {
		wg.Add(1)
		go func(i int, h *os.File) {
			defer wg.Done()
			from, end := int64(0), split
			if i == 1 {
				from, end = split, samples
			}
			data := make([]byte, 4096)
			for j := int64(0); j < 12; j++ {
				pos := (end-from)*4 - int64(len(data)) - j*997
				n, e := h.ReadAt(data, 44+pos)
				if e != nil || n != len(data) || !bytes.Equal(data, pcm[from*4+pos:from*4+pos+int64(len(data))]) {
					testErr <- "双句柄读取不符"
					return
				}
			}
		}(i, h)
	}
	wg.Wait()
	close(testErr)
	h1.Close()
	h2.Close()
	for e := range testErr {
		t.Fatal(e)
	}
	for i, path := range []string{p1, p2} {
		from, end := int64(0), split
		if i == 1 {
			from, end = split, samples
		}
		got, e := os.ReadFile(path)
		if e != nil || int64(len(got)) != 44+(end-from)*4 || !bytes.Equal(got[44:], pcm[from*4:end*4]) {
			t.Fatal("实际虚拟文件 PCM", i, e)
		}
		if runtime.GOOS == "linux" {
			ffmpeg, e := exec.LookPath("ffmpeg")
			if e != nil {
				t.Fatal("缺少独立解码验证工具 FFmpeg", e)
			}
			decoded, e := exec.CommandContext(ctx, ffmpeg, "-v", "error", "-i", path, "-f", "s16le", "-acodec", "pcm_s16le", "-").Output()
			if e != nil || sha256.Sum256(decoded) != sha256.Sum256(pcm[from*4:end*4]) {
				t.Fatal("独立解码对比失败", i, e)
			}
		}
	}
	if w, e := os.OpenFile(p1, os.O_WRONLY, 0); e == nil {
		w.Close()
		t.Fatal("允许写入虚拟文件")
	}
	if e := stop(); e != nil {
		t.Fatal("正常卸载失败", e)
	}
	if e := wait(); e != nil {
		t.Fatal(e)
	}
	mounted = false
	after, err := os.ReadFile(srcAPE)
	if err != nil || !bytes.Equal(after, original) {
		t.Fatal("原件发生变化", err)
	}
	cueAfter, e := os.ReadFile(cuePath)
	if e != nil || !bytes.Equal(cueAfter, cueBody) {
		t.Fatal("原 CUE 改变", e)
	}
	t.Log("APE_TECHNICAL_MOUNT_PASS actual_driver=true two_tracks=true tail_random=true concurrent_handles=true readonly=true normal_unmount=true source_unchanged=true")
}

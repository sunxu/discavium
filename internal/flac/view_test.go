package flac

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"sync"
	"testing"
)

func makeViewCover(t *testing.T, mime string) FrontCover {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 3, 2))
	img.Set(1, 1, color.RGBA{R: 255, A: 255})
	var body bytes.Buffer
	var err error
	if mime == "image/png" {
		err = png.Encode(&body, img)
	} else {
		err = jpeg.Encode(&body, img, nil)
	}
	if err != nil {
		t.Fatal(err)
	}
	return FrontCover{MIME: mime, Body: body.Bytes()}
}

func TestViewReadAt(t *testing.T) {
	src := fixture()
	for _, mime := range []string{"image/png", "image/jpeg"} {
		t.Run(mime, func(t *testing.T) {
			cover := makeViewCover(t, mime)
			comments := []string{"TITLE=新曲", "GENRE=Folk", "GENRE=Pop"}
			v, m, err := NewView(bytes.NewReader(src), int64(len(src)), comments, &cover)
			if err != nil {
				t.Fatal(err)
			}
			all, err := io.ReadAll(io.NewSectionReader(v, 0, v.Size()))
			if err != nil {
				t.Fatal(err)
			}
			out, err := Parse(bytes.NewReader(all), int64(len(all)))
			if err != nil || !reflect.DeepEqual(out.Comments, comments) || out.FrameOffset != v.HeaderSize() || !bytes.Equal(all[out.FrameOffset:], src[m.FrameOffset:]) || v.Size() != int64(len(all)) {
				t.Fatal("精确映射或标签不符", out, err)
			}
			pic, err := ParsePicture(bytes.NewReader(all), out.Blocks[len(out.Blocks)-1], int64(len(all)))
			if err != nil || pic.Type != 3 || pic.MIME != mime || pic.Width != 3 || pic.Height != 2 || !bytes.Equal(all[pic.DataOffset:pic.DataOffset+pic.DataLength], cover.Body) {
				t.Fatal("原图字节或描述不符", pic, err)
			}
			// 输入切片修改不影响已经构造的头部。
			cover.Body[0] ^= 255
			comments[0] = "TITLE=changed"
			var wg sync.WaitGroup
			for worker := 0; worker < 8; worker++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					for off := int64(0); off <= v.Size()+1; off++ {
						p := make([]byte, 13)
						n, err := v.ReadAt(p, off)
						want := 0
						if off < v.Size() {
							want = int(min(int64(len(p)), v.Size()-off))
						}
						if n != want || n > 0 && !bytes.Equal(p[:n], all[off:off+int64(n)]) || (n < len(p) && err != io.EOF) || (n == len(p) && err != nil) {
							t.Errorf("读取偏移 %d: %d %v", off, n, err)
							return
						}
					}
				}()
			}
			wg.Wait()
			if _, err := v.ReadAt(make([]byte, 1), -1); err == nil {
				t.Fatal("接受负偏移")
			}
		})
	}
	// 明确无封面及无标签时，不回退原始 TITLE/UNKNOWN。
	v, _, err := NewView(bytes.NewReader(src), int64(len(src)), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	m, err := Parse(v, v.Size())
	if err != nil || len(m.Comments) != 0 || len(m.Blocks) != 2 {
		t.Fatal("未知或清除字段错误回退", m, err)
	}
}

type longSource struct {
	header []byte
	length int64
	short  bool
}

func (s longSource) ReadAt(p []byte, off int64) (int, error) {
	if off >= s.length {
		return 0, io.EOF
	}
	if off < int64(len(s.header)) {
		n := copy(p, s.header[off:])
		if n == len(p) {
			return n, nil
		}
		return n, io.EOF
	}
	if s.short {
		return 0, io.EOF
	}
	n := int(min(int64(len(p)), s.length-off))
	for i := 0; i < n; i++ {
		p[i] = byte(off + int64(i))
	}
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}

func TestViewLargeAndErrors(t *testing.T) {
	b := fixture()
	m, err := Parse(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	src := longSource{header: b[:m.FrameOffset], length: 6 << 30}
	v, _, err := NewView(src, src.length, []string{"TITLE=large"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, off := range []int64{1 << 32, v.Size() - 8} {
		p := make([]byte, 8)
		n, err := v.ReadAt(p, off)
		if err != nil || n != len(p) {
			t.Fatal(n, err)
		}
		for i, got := range p {
			if got != byte(m.FrameOffset+off-v.HeaderSize()+int64(i)) {
				t.Fatal("大偏移映射错误")
			}
		}
	}
	src.short = true
	v, _, err = NewView(src, src.length, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = v.ReadAt(make([]byte, 8), v.HeaderSize()); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatal("短源读不能冒充正常 EOF", err)
	}
	src.length = math.MaxInt64
	if _, _, err = NewView(src, src.length, []string{"TITLE=" + string(bytes.Repeat([]byte("a"), 1024))}, nil); err == nil {
		t.Fatal("接受大小溢出")
	}
	if _, _, err = NewView(bytes.NewReader(b), int64(len(b)), []string{"BAD"}, nil); err == nil {
		t.Fatal("接受无效标签")
	}
	seek := make([]byte, 18)
	binary.BigEndian.PutUint16(seek[16:], 10)
	if !validSeekTable(seek, m) {
		t.Fatal("有效索引拒绝")
	}
	binary.BigEndian.PutUint64(seek[8:], uint64(m.FrameBytes))
	if validSeekTable(seek, m) {
		t.Fatal("接受越界索引")
	}
}

func TestViewIndependentFLAC(t *testing.T) {
	flac, err := exec.LookPath("flac")
	if err != nil {
		if runtime.GOOS == "linux" && os.Getenv("CI") != "" {
			t.Fatal("Linux CI 必须运行独立 FLAC 验证", err)
		}
		t.Skip("未安装独立 flac 工具")
	}
	dir := t.TempDir()
	raw, source := filepath.Join(dir, "source.raw"), filepath.Join(dir, "source.flac")
	pcm := make([]byte, 44100*2)
	for i := 0; i < len(pcm)/2; i++ {
		binary.LittleEndian.PutUint16(pcm[i*2:], uint16(i*29))
	}
	if err = os.WriteFile(raw, pcm, 0600); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) []byte {
		t.Helper()
		cmd := exec.Command(flac, args...)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if err != nil {
			t.Fatal(err, stderr.String())
		}
		return out
	}
	run("--silent", "--force-raw-format", "--endian=little", "--sign=signed", "--channels=1", "--bps=16", "--sample-rate=44100", "--tag=TITLE=old", "--tag=UNKNOWN=raw", "--seekpoint=0", "-o", source, raw)
	original, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	for _, mime := range []string{"image/png", "image/jpeg", ""} {
		var cover *FrontCover
		if mime != "" {
			c := makeViewCover(t, mime)
			cover = &c
		}
		tags := []string{"TITLE=新标题", "ALBUM=New Album", "GENRE=Folk", "GENRE=Pop"}
		v, old, err := NewView(bytes.NewReader(original), int64(len(original)), tags, cover)
		if err != nil {
			t.Fatal(err)
		}
		output := filepath.Join(dir, "view.flac")
		f, err := os.Create(output)
		if err != nil {
			t.Fatal(err)
		}
		n, err := io.Copy(f, io.NewSectionReader(v, 0, v.Size()))
		closeErr := f.Close()
		if err != nil || closeErr != nil || n != v.Size() {
			t.Fatal(n, err, closeErr)
		}
		run("--silent", "--test", output)
		decoded := run("--silent", "--decode", "--stdout", "--force-raw-format", "--endian=little", "--sign=signed", output)
		if !bytes.Equal(decoded, pcm) {
			t.Fatal("独立解码 PCM 不一致")
		}
		body, err := os.ReadFile(output)
		if err != nil {
			t.Fatal(err)
		}
		got, err := Parse(bytes.NewReader(body), int64(len(body)))
		if err != nil || !reflect.DeepEqual(got.Comments, tags) || !bytes.Equal(body[got.FrameOffset:], original[old.FrameOffset:]) || !bytes.Equal(body[8:42], original[8:42]) {
			t.Fatal("独立编码样本帧、STREAMINFO 或标签不符", err)
		}
	}
	after, err := os.ReadFile(source)
	if err != nil || !bytes.Equal(original, after) {
		t.Fatal("原件字节变化", err)
	}
	t.Log("D01_FLAC_CORE_PASS independent_decode=true pcm_equal=true frames_equal=true jpeg=true png=true suppressed=true source_unchanged=true")
}

func TestViewLayoutAndSharedCover(t *testing.T) {
	src := fixture()
	m, err := ValidateViewSource(bytes.NewReader(src), int64(len(src)))
	if err != nil {
		t.Fatal(err)
	}
	for _, mime := range []string{"image/png", "image/jpeg"} {
		image := makeViewCover(t, mime)
		cover, err := PrepareCover(image)
		if err != nil {
			t.Fatal(err)
		}
		for _, tags := range [][]string{{}, {"TITLE=one"}, {"TITLE=two", "GENRE=Folk", "GENRE=Pop"}} {
			layout, err := PlanView(m, tags, mime, int64(len(image.Body)))
			if err != nil {
				t.Fatal(err)
			}
			a, _, err := NewViewPrepared(bytes.NewReader(src), int64(len(src)), tags, cover)
			if err != nil {
				t.Fatal(err)
			}
			b, _, err := NewViewPrepared(bytes.NewReader(src), int64(len(src)), tags, cover)
			if err != nil {
				t.Fatal(err)
			}
			if a.cover != b.cover || a.cover != cover || a.Size() != layout.Size || a.HeaderSize() != layout.HeaderSize || layout.FrameBytes != m.FrameBytes || layout.FrameOffset != m.FrameOffset || int64(len(a.header)) != layout.HeaderSize-int64(len(image.Body)) {
				t.Fatal("精确属性或共享图片布局不符", layout)
			}
			all, err := io.ReadAll(io.NewSectionReader(a, 0, a.Size()))
			if err != nil {
				t.Fatal(err)
			}
			for _, off := range []int64{int64(len(a.header)) - 2, a.HeaderSize() - 2} {
				buf := make([]byte, 5)
				n, err := b.ReadAt(buf, off)
				if err != nil || n != len(buf) || !bytes.Equal(buf, all[off:off+int64(n)]) {
					t.Fatal("跨共享图像区间读取错误", off, n, err)
				}
			}
		}
	}
	if _, err = PlanView(m, nil, "image/png", 0); err == nil {
		t.Fatal("接受缺少图片正文的布局")
	}
}

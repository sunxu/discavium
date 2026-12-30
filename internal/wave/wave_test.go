package wave

import (
	"bytes"
	"errors"
	"io"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"testing"
)

func chunk(name string, b []byte) []byte {
	out := make([]byte, 8)
	copy(out, name)
	le.PutUint32(out[4:], uint32(len(b)))
	out = append(out, b...)
	if len(b)%2 != 0 {
		out = append(out, 0x9a)
	}
	return out
}
func riff(chunks ...[]byte) []byte {
	out := append([]byte("RIFF\x00\x00\x00\x00WAVE"), bytes.Join(chunks, nil)...)
	le.PutUint32(out[4:], uint32(len(out)-8))
	return out
}
func formatChunk(f Format) []byte {
	n := 16
	if f.Extensible {
		n = 40
	}
	b := make([]byte, n)
	le.PutUint16(b, 1)
	le.PutUint16(b[2:], uint16(f.Channels))
	le.PutUint32(b[4:], uint32(f.Rate))
	le.PutUint32(b[8:], uint32(f.Rate*f.Align()))
	le.PutUint16(b[12:], uint16(f.Align()))
	le.PutUint16(b[14:], uint16(f.Bits))
	if f.Extensible {
		le.PutUint16(b, 0xfffe)
		le.PutUint16(b[16:], 22)
		le.PutUint16(b[18:], uint16(f.ValidBits))
		le.PutUint32(b[20:], f.ChannelMask)
		copy(b[24:], pcmGUID[:])
	}
	return chunk("fmt ", b)
}
func TestRIFFPassthroughAndComposite(t *testing.T) {
	f := Format{Rate: 44100, Channels: 1, Bits: 8, ValidBits: 8}
	a, b := []byte{1, 3, 5, 7, 9}, []byte{2, 4, 6, 8, 10}
	list := chunk("LIST", append([]byte("INFO"), chunk("INAM", []byte("曲名\x00"))...))
	original := riff(chunk("JUNK", []byte{9, 8, 7}), formatChunk(f), list, chunk("data", a), chunk("bext", []byte{3, 2, 1, 0}))
	second := riff(formatChunk(f), chunk("data", b))
	first := bytes.NewReader(original)
	actual, err := Inspect(first, int64(len(original)))
	if err != nil {
		t.Fatal(err)
	}
	if actual.Samples != 5 || actual.Format != f || actual.Tags["INAM"][0] != "曲名" {
		t.Fatal(actual)
	}
	other, err := Inspect(bytes.NewReader(second), int64(len(second)))
	if err != nil {
		t.Fatal(err)
	}
	if len(other.Tags) != 0 || other.TagsIncomplete {
		t.Fatal("无标签不应伪造", other)
	}
	r := io.NewSectionReader(first, 0, actual.Size)
	raw, err := io.ReadAll(r)
	if err != nil || !bytes.Equal(raw, original) {
		t.Fatal("普通 WAV 字节不一致", err)
	}
	s1, err := Slice(first, actual, 1, 4)
	if err != nil {
		t.Fatal(err)
	}
	s2, err := Slice(bytes.NewReader(second), other, 0, 2)
	if err != nil {
		t.Fatal(err)
	}
	v, err := NewView(f, []Segment{s1, {Samples: 2, Silence: true}, s2})
	if err != nil {
		t.Fatal(err)
	}
	want := riff(formatChunk(f), chunk("data", []byte{3, 5, 7, 0x80, 0x80, 2, 4}))
	want[len(want)-1] = 0
	got, err := io.ReadAll(io.NewSectionReader(v, 0, v.Size()))
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("复合 WAV 不一致 %v %x %x", err, got, want)
	}
	m, err := Inspect(v, v.Size())
	if err != nil || m.Samples != 7 || m.DataBytes != 7 || m.Size != 52 {
		t.Fatal(m, err)
	}
	rng := rand.New(rand.NewSource(17))
	for i := 0; i < 500; i++ {
		off := rng.Intn(len(want) + 3)
		n := rng.Intn(15) + 1
		p := make([]byte, n)
		count, e := v.ReadAt(p, int64(off))
		k := min(n, max(len(want)-off, 0))
		if count != k || (k < n && !errors.Is(e, io.EOF)) || (k == n && e != nil) || (k > 0 && !bytes.Equal(p[:k], want[off:off+k])) {
			t.Fatal(i, off, n, count, e)
		}
	}
	_, err = v.ReadAt(make([]byte, 1), -1)
	if !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	if !bytes.Equal(original, raw) {
		t.Fatal("原件改变")
	}
}

func TestExtensibleAndBounds(t *testing.T) {
	f := Format{Rate: 96000, Channels: 2, Bits: 24, ValidBits: 20, Extensible: true, ChannelMask: 3}
	pcm := make([]byte, 24)
	for i := range pcm {
		pcm[i] = byte(i)
	}
	w := riff(formatChunk(f), chunk("data", pcm))
	source := bytes.NewReader(w)
	m, err := Inspect(source, int64(len(w)))
	if err != nil || m.Format != f || m.Samples != 4 {
		t.Fatal(m, err)
	}
	s, err := Slice(source, m, 1, 3)
	if err != nil {
		t.Fatal(err)
	}
	v, err := NewView(f, []Segment{s})
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(io.NewSectionReader(v, 0, v.Size()))
	if err != nil || !bytes.Equal(got, riff(formatChunk(f), chunk("data", pcm[6:18]))) {
		t.Fatal(err)
	}
	for name, body := range map[string][]byte{
		"malformed_length": append([]byte(nil), w[:len(w)-1]...),
		"duplicate_data":   riff(formatChunk(f), chunk("data", pcm), chunk("data", pcm)),
		"missing_fmt":      riff(chunk("data", pcm)),
		"misaligned":       riff(formatChunk(f), chunk("data", pcm[:len(pcm)-1])),
		"bad_chunk":        riff(formatChunk(f), []byte("data\xff\xff\xff\xff")),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Inspect(bytes.NewReader(body), int64(len(body))); err == nil {
				t.Fatal("无效结构被接受")
			}
		})
	}
	invalid := bytes.Clone(w)
	copy(invalid, "RF64")
	if _, err = Inspect(bytes.NewReader(invalid), int64(len(invalid))); !errors.Is(err, ErrUnsupported) {
		t.Fatal(err)
	}
	if _, err = Slice(source, m, -1, 2); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	if _, err = NewView(f, []Segment{{Silence: true, Samples: math.MaxUint32 / 6}}); !errors.Is(err, ErrUnsupported) {
		t.Fatal(err)
	}
}
func TestSparseLargeRIFFOffsets(t *testing.T) {
	// 实际稀疏文件，不写入数 GiB 数据；data 首尾的有效字节以独立 WriteAt 初始化。
	f := Format{Rate: 44100, Channels: 2, Bits: 16, ValidBits: 16}
	const dataBytes = int64(3 << 30)
	p := filepath.Join(t.TempDir(), "large.wav")
	src, err := os.OpenFile(p, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	if err = markSparse(src); err != nil {
		t.Fatal("无法标记稀疏测试文件", err)
	}
	var head [44]byte
	copy(head[:], "RIFF")
	le.PutUint32(head[4:], uint32(dataBytes+36))
	copy(head[8:], "WAVE")
	copy(head[12:], formatChunk(f))
	copy(head[36:], "data")
	le.PutUint32(head[40:], uint32(dataBytes))
	if err = src.Truncate(44 + dataBytes); err != nil {
		t.Fatal("宿主不支持测试大文件", err)
	}
	if _, err = src.WriteAt(head[:], 0); err != nil {
		t.Fatal(err)
	}
	last := []byte{17, 28, 39, 40, 51, 62, 73, 84}
	if _, err = src.WriteAt(last, 44+dataBytes-8); err != nil {
		t.Fatal(err)
	}
	m, err := Inspect(src, 44+dataBytes)
	if err != nil || m.Samples != dataBytes/4 {
		t.Fatal(m, err)
	}
	s, err := Slice(src, m, m.Samples-2, m.Samples)
	if err != nil {
		t.Fatal(err)
	}
	v, err := NewView(f, []Segment{s})
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(io.NewSectionReader(v, 0, v.Size()))
	if err != nil || !bytes.Equal(got[44:], last) {
		t.Fatal(err)
	}
}

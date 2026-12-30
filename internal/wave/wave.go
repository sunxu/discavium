// Package wave 解析整数 PCM RIFF/WAVE，并以只读采样区间生成精确虚拟 WAV。
package wave

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"sort"
	"unicode/utf8"
)

var (
	ErrInvalid     = errors.New("WAV 文件结构或采样范围无效")
	ErrUnsupported = errors.New("不支持的 WAV 编码或超出 RIFF 资源边界")
)

const (
	maxChunkCount = 65536
	maxTagBytes   = 1 << 20
)

var pcmGUID = [16]byte{1, 0, 0, 0, 0, 0, 0x10, 0, 0x80, 0, 0, 0xaa, 0, 0x38, 0x9b, 0x71}
var le = binary.LittleEndian

// Format 的 Bits 为物理存储位深，ValidBits 为实际有效精度；不重采样、不减少精度。
type Format struct {
	Rate        int64
	Channels    int64
	Bits        int64
	ValidBits   int64
	Extensible  bool
	ChannelMask uint32
}

func (f Format) Align() int64 { return f.Channels * (f.Bits / 8) }
func (f Format) valid() bool {
	return f.Rate > 0 && f.Rate <= 768000 && f.Channels > 0 && f.Channels <= 32 &&
		(f.Bits == 8 || f.Bits == 16 || f.Bits == 24 || f.Bits == 32) &&
		f.ValidBits > 0 && f.ValidBits <= f.Bits && f.Rate*f.Align() <= math.MaxUint32 &&
		(f.Extensible || (f.ValidBits == f.Bits && f.ChannelMask == 0))
}

type Info struct {
	Format     Format
	DataOffset int64
	DataBytes  int64
	Size       int64
	Samples    int64
	// 原始 INFO 的 UTF-8 内容，其他编码及额外块不转写；普通 WAV 原样透传。
	Tags           map[string][]string
	TagsIncomplete bool
}

func fullAt(r io.ReaderAt, p []byte, off int64) error {
	n, err := r.ReadAt(p, off)
	if n != len(p) {
		return fmt.Errorf("%w：意外短读", ErrInvalid)
	}
	if err != nil && err != io.EOF {
		return err
	}
	return nil
}

// Inspect 依实际容器字节识别，不用扩展名，不读取 data PCM。
func Inspect(r io.ReaderAt, size int64) (Info, error) {
	var out Info
	if r == nil || size < 12 {
		return out, ErrInvalid
	}
	var root [12]byte
	if err := fullAt(r, root[:], 0); err != nil {
		return out, err
	}
	if string(root[:4]) != "RIFF" || string(root[8:]) != "WAVE" {
		return out, ErrUnsupported
	}
	end := int64(le.Uint32(root[4:8])) + 8
	if end != size || end < 12 {
		return out, ErrInvalid
	}
	var gotFmt, gotData bool
	tagBudget := int64(maxTagBytes)
	for off, chunks := int64(12), 0; off < end; chunks++ {
		if chunks >= maxChunkCount || end-off < 8 {
			return Info{}, ErrInvalid
		}
		var head [8]byte
		if err := fullAt(r, head[:], off); err != nil {
			return Info{}, err
		}
		n := int64(le.Uint32(head[4:]))
		start := off + 8
		if n+n%2 > end-start {
			return Info{}, ErrInvalid
		}
		switch string(head[:4]) {
		case "fmt ":
			if gotFmt || n < 16 {
				return Info{}, ErrInvalid
			}
			var b [40]byte
			if err := fullAt(r, b[:min(n, 40)], start); err != nil {
				return Info{}, err
			}
			f := Format{Rate: int64(le.Uint32(b[4:])), Channels: int64(le.Uint16(b[2:])), Bits: int64(le.Uint16(b[14:]))}
			f.ValidBits = f.Bits
			switch le.Uint16(b[:]) {
			case 1:
				if n != 16 && (n < 18 || int64(le.Uint16(b[16:])) > n-18) {
					return Info{}, ErrInvalid
				}
			case 0xfffe:
				if n < 40 || le.Uint16(b[16:]) < 22 || int64(le.Uint16(b[16:])) > n-18 {
					return Info{}, ErrInvalid
				}
				if [16]byte(b[24:40]) != pcmGUID {
					return Info{}, ErrUnsupported
				}
				f.Extensible = true
				f.ValidBits = int64(le.Uint16(b[18:]))
				f.ChannelMask = le.Uint32(b[20:])
			default:
				return Info{}, ErrUnsupported
			}
			if !f.valid() {
				return Info{}, ErrUnsupported
			}
			if f.Align() != int64(le.Uint16(b[12:])) || f.Rate*f.Align() != int64(le.Uint32(b[8:])) {
				return Info{}, ErrInvalid
			}
			out.Format = f
			gotFmt = true
		case "data":
			if gotData || n == 0 {
				return Info{}, ErrInvalid
			}
			out.DataOffset = start
			out.DataBytes = n
			gotData = true
		case "id3 ", "ID3 ":
			out.TagsIncomplete = true
		case "LIST":
			if n >= 4 {
				var list [4]byte
				if err := fullAt(r, list[:], start); err != nil {
					return Info{}, err
				}
				if string(list[:]) == "INFO" {
					if err := readINFO(r, start+4, start+n, &tagBudget, &out); err != nil {
						return Info{}, err
					}
				}
			}
		}
		off = start + n + n%2
	}
	if !gotFmt || !gotData || out.DataBytes%out.Format.Align() != 0 {
		return Info{}, ErrInvalid
	}
	out.Samples = out.DataBytes / out.Format.Align()
	out.Size = size
	return out, nil
}

func readINFO(r io.ReaderAt, start, end int64, budget *int64, out *Info) error {
	for off, chunks := start, 0; off < end; chunks++ {
		if chunks >= maxChunkCount || end-off < 8 {
			return ErrInvalid
		}
		var h [8]byte
		if err := fullAt(r, h[:], off); err != nil {
			return err
		}
		n := int64(le.Uint32(h[4:]))
		data := off + 8
		if n+n%2 > end-data {
			return ErrInvalid
		}
		if n <= *budget {
			*budget -= n
			b := make([]byte, n)
			if err := fullAt(r, b, data); err != nil {
				return err
			}
			for len(b) > 0 && b[len(b)-1] == 0 {
				b = b[:len(b)-1]
			}
			if len(b) > 0 {
				if !utf8.Valid(b) {
					out.TagsIncomplete = true
				} else {
					if out.Tags == nil {
						out.Tags = map[string][]string{}
					}
					key := string(h[:4])
					out.Tags[key] = append(out.Tags[key], string(b))
				}
			}
		} else {
			out.TagsIncomplete = true
		}
		off = data + n + n%2
	}
	return nil
}

// Segment 为实际来源的连续采样帧，或明确的生成静音。PCM ReaderAt 由调用方的
// 授权源生命周期管理；不能用缺失、损坏的源假装静音。
type Segment struct {
	Reader  io.ReaderAt
	Offset  int64
	Samples int64
	Silence bool
}

func Slice(r io.ReaderAt, info Info, start, end int64) (Segment, error) {
	if r == nil || !info.Format.valid() || start < 0 || end <= start || end > info.Samples ||
		info.DataOffset < 0 || info.DataBytes <= 0 || info.Samples > math.MaxInt64/info.Format.Align() ||
		info.DataBytes != info.Samples*info.Format.Align() || info.Size < info.DataOffset || info.DataBytes > info.Size-info.DataOffset {
		return Segment{}, ErrInvalid
	}
	return Segment{Reader: r, Offset: info.DataOffset + start*info.Format.Align(), Samples: end - start}, nil
}

type View struct {
	header          []byte
	format          Format
	segments        []Segment
	ends            []int64
	size, dataBytes int64
}

// NewView 只生成头部与边界映射，不物化 PCM。多源必须在外层确认规格一致。
// 标准 PCM 使用 44 字节头；Extensible 保留有效精度、声道布局及 PCM GUID。
func NewView(f Format, segments []Segment) (*View, error) {
	if !f.valid() || len(segments) == 0 || len(segments) > maxChunkCount {
		return nil, ErrInvalid
	}
	v := &View{format: f, segments: append([]Segment(nil), segments...)}
	for _, s := range segments {
		if s.Samples <= 0 || s.Samples > math.MaxUint32/f.Align() || s.Offset < 0 ||
			(s.Silence && (s.Reader != nil || s.Offset != 0)) || (!s.Silence && (s.Reader == nil || s.Offset > math.MaxInt64-s.Samples*f.Align())) {
			return nil, ErrInvalid
		}
		n := s.Samples * f.Align()
		if v.dataBytes > math.MaxUint32-n {
			return nil, ErrUnsupported
		}
		v.dataBytes += n
		v.ends = append(v.ends, v.dataBytes)
	}
	hsize := int64(44)
	if f.Extensible {
		hsize = 68
	}
	v.size = hsize + v.dataBytes + v.dataBytes%2
	if v.size-8 > math.MaxUint32 {
		return nil, ErrUnsupported
	}
	h := make([]byte, hsize)
	v.header = h
	copy(h, "RIFF")
	le.PutUint32(h[4:], uint32(v.size-8))
	copy(h[8:], "WAVEfmt ")
	if f.Extensible {
		le.PutUint32(h[16:], 40)
		le.PutUint16(h[20:], 0xfffe)
		le.PutUint16(h[36:], 22)
		le.PutUint16(h[38:], uint16(f.ValidBits))
		le.PutUint32(h[40:], f.ChannelMask)
		copy(h[44:], pcmGUID[:])
	} else {
		le.PutUint32(h[16:], 16)
		le.PutUint16(h[20:], 1)
	}
	le.PutUint16(h[22:], uint16(f.Channels))
	le.PutUint32(h[24:], uint32(f.Rate))
	le.PutUint32(h[28:], uint32(f.Rate*f.Align()))
	le.PutUint16(h[32:], uint16(f.Align()))
	le.PutUint16(h[34:], uint16(f.Bits))
	copy(h[hsize-8:], "data")
	le.PutUint32(h[hsize-4:], uint32(v.dataBytes))
	return v, nil
}
func (v *View) Size() int64       { return v.size }
func (v *View) HeaderSize() int64 { return int64(len(v.header)) }
func (v *View) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, ErrInvalid
	}
	if len(p) == 0 {
		return 0, nil
	}
	if off >= v.size {
		return 0, io.EOF
	}
	done := 0
	remaining := p[:min(int64(len(p)), v.size-off)]
	hsize := int64(len(v.header))
	if off < hsize {
		n := copy(remaining, v.header[off:])
		done += n
		off += int64(n)
		remaining = remaining[n:]
	}
	for len(remaining) > 0 && off < hsize+v.dataBytes {
		pos := off - hsize
		i := sort.Search(len(v.ends), func(i int) bool { return v.ends[i] > pos })
		start := int64(0)
		if i > 0 {
			start = v.ends[i-1]
		}
		k := min(int64(len(remaining)), v.ends[i]-pos)
		s := v.segments[i]
		if s.Silence {
			b := byte(0)
			if v.format.Bits == 8 {
				b = 0x80
			}
			for j := range remaining[:k] {
				remaining[j] = b
			}
		} else if err := fullAt(s.Reader, remaining[:k], s.Offset+pos-start); err != nil {
			return done, err
		}
		done += int(k)
		off += k
		remaining = remaining[k:]
	}
	if len(remaining) > 0 {
		remaining[0] = 0
		done++
	}
	if done < len(p) {
		return done, io.EOF
	}
	return done, nil
}

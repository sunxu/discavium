package flac

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math"
	"strings"
	"unicode/utf8"
)

// View 将冻结元数据头部映射到原始全轨压缩帧；不拥有源句柄，不解码音频。
// 源的身份、版本及每次读取的现场保护由调用方负责。并发读取要求源支持并发 ReaderAt。
type View struct {
	src         io.ReaderAt
	header      []byte
	frameOffset int64
	size        int64
}

func (v *View) Size() int64 { return v.size }

func (v *View) HeaderSize() int64 { return int64(len(v.header)) }

// FrontCover 只接收已经通过管理侧内容校验的原始图像字节，不重新编码。
type FrontCover struct {
	MIME string
	Body []byte
}

type outputBlock struct {
	kind byte
	body []byte
}

func readBlock(src io.ReaderAt, block Block) ([]byte, error) {
	body := make([]byte, int(block.Length))
	if n, err := src.ReadAt(body, block.Offset); err != nil || n != len(body) {
		if err == nil {
			err = io.ErrUnexpectedEOF
		}
		return nil, err
	}
	return body, nil
}

// SEEKTABLE 偏移相对第一音频帧；原帧完整复用才允许保留。
// 检查结构、采样范围和单调偏移；不是独立音频帧索引证明。
func validSeekTable(body []byte, m Metadata) bool {
	if len(body)%18 != 0 {
		return false
	}
	var lastSample, lastOffset uint64
	seen, placeholder := false, false
	for len(body) != 0 {
		sample := binary.BigEndian.Uint64(body)
		offset := binary.BigEndian.Uint64(body[8:])
		count := uint64(binary.BigEndian.Uint16(body[16:]))
		body = body[18:]
		if sample == math.MaxUint64 {
			placeholder = true
			continue
		}
		if placeholder || count == 0 || offset >= uint64(m.FrameBytes) || sample >= m.TotalSamples || count > m.TotalSamples-sample || seen && (sample <= lastSample || offset <= lastOffset) {
			return false
		}
		lastSample, lastOffset, seen = sample, offset, true
	}
	return true
}

func outputComments(comments []string) ([]byte, error) {
	const vendor = "Discavium"
	if len(comments) > 65536 {
		return nil, errors.New("输出标签数量超限")
	}
	var out bytes.Buffer
	put := func(n uint32) { binary.Write(&out, binary.LittleEndian, n) }
	put(uint32(len(vendor)))
	out.WriteString(vendor)
	put(uint32(len(comments)))
	for _, comment := range comments {
		key, _, ok := strings.Cut(comment, "=")
		if !ok || key == "" || !utf8.ValidString(comment) || strings.ContainsRune(comment, 0) {
			return nil, errors.New("无效输出标签")
		}
		for _, r := range key {
			if r < 0x20 || r > 0x7d {
				return nil, errors.New("无效输出标签键")
			}
		}
		if len(comment) > 0xffffff-4-out.Len() {
			return nil, errors.New("输出标签块超限")
		}
		put(uint32(len(comment)))
		out.WriteString(comment)
	}
	return out.Bytes(), nil
}

func outputPicture(cover FrontCover) ([]byte, error) {
	if len(cover.Body) == 0 || len(cover.Body) > 8<<20 {
		return nil, errors.New("输出封面长度超限")
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(cover.Body))
	if err != nil || (format != "jpeg" && format != "png") || "image/"+format != cover.MIME || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 40000000/cfg.Height {
		return nil, errors.New("输出封面描述无效")
	}
	var out bytes.Buffer
	put := func(n uint32) { binary.Write(&out, binary.BigEndian, n) }
	put(3)
	put(uint32(len(cover.MIME)))
	out.WriteString(cover.MIME)
	put(0) // 不编造图片描述。
	put(uint32(cfg.Width))
	put(uint32(cfg.Height))
	put(0) // 未登记的色深及调色板数量用未知值，不猜测。
	put(0)
	put(uint32(len(cover.Body)))
	out.Write(cover.Body)
	return out.Bytes(), nil
}

func appendOutputBlock(w *bytes.Buffer, b outputBlock, last bool) error {
	n := len(b.body)
	if n > 0xffffff || int64(w.Len())+4+int64(n) > MetadataLimit {
		return errors.New("合成头部超限")
	}
	k := b.kind
	if last {
		k |= 0x80
	}
	w.Write([]byte{k, byte(n >> 16), byte(n >> 8), byte(n)})
	w.Write(b.body)
	return nil
}

// NewView 复用登记解析器返回的实际块位置；输出 comments 是完整明确投影，
// 不回退原始标签或封面。仅保留 STREAMINFO 和合法 SEEKTABLE，丢弃原标签、
// 图片及 padding；其他块暂不支持，明确拒绝而不默默丢失语义。
func NewView(src io.ReaderAt, length int64, comments []string, cover *FrontCover) (*View, Metadata, error) {
	m, err := Parse(src, length)
	if err != nil {
		return nil, m, err
	}
	if m.TotalSamples == 0 {
		return nil, m, errors.New("全轨采样范围未知")
	}
	blocks := make([]outputBlock, 0, 4)
	seekSeen := false
	for _, block := range m.Blocks {
		switch block.Kind {
		case 0, 3:
			body, err := readBlock(src, block)
			if err != nil {
				return nil, m, err
			}
			if block.Kind == 3 {
				if seekSeen || !validSeekTable(body, m) {
					return nil, m, errors.New("无效 SEEKTABLE")
				}
				seekSeen = true
			}
			blocks = append(blocks, outputBlock{block.Kind, body})
		case 1, 4, 6:
		default:
			return nil, m, fmt.Errorf("暂不支持 FLAC 元数据块 %d", block.Kind)
		}
	}
	commentBody, err := outputComments(comments)
	if err != nil {
		return nil, m, err
	}
	blocks = append(blocks, outputBlock{4, commentBody})
	if cover != nil {
		pictureBody, err := outputPicture(*cover)
		if err != nil {
			return nil, m, err
		}
		blocks = append(blocks, outputBlock{6, pictureBody})
	}
	var header bytes.Buffer
	header.WriteString("fLaC")
	for i, block := range blocks {
		if err = appendOutputBlock(&header, block, i == len(blocks)-1); err != nil {
			return nil, m, err
		}
	}
	h := int64(header.Len())
	if m.FrameBytes > math.MaxInt64-h {
		return nil, m, errors.New("虚拟文件长度溢出")
	}
	return &View{src: src, header: header.Bytes(), frameOffset: m.FrameOffset, size: h + m.FrameBytes}, m, nil
}

// ReadAt 沿用已验证的两区间映射：头部、原始帧。短源读不是正常虚拟 EOF。
func (v *View) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, errors.New("负读取偏移")
	}
	if len(p) == 0 {
		return 0, nil
	}
	if off >= v.size {
		return 0, io.EOF
	}
	want := int(min(int64(len(p)), v.size-off))
	n := 0
	h := int64(len(v.header))
	if off < h {
		n = copy(p[:want], v.header[off:])
		off += int64(n)
	}
	if n < want {
		m, err := v.src.ReadAt(p[n:want], v.frameOffset+(off-h))
		n += m
		if err != nil || n != want {
			if err == nil || err == io.EOF {
				err = io.ErrUnexpectedEOF
			}
			return n, err
		}
	}
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}

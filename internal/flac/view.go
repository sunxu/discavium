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
	header      []byte // 不包含共享图片正文。
	cover       *PreparedCover
	frameOffset int64
	size        int64
}

func (v *View) Size() int64 { return v.size }

func (v *View) HeaderSize() int64 {
	n := int64(len(v.header))
	if v.cover != nil {
		n += int64(len(v.cover.body))
	}
	return n
}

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

// PreparedCover 持有一份不可变图片正文；多个 View 可共享，不为每轨复制 BLOB。
type PreparedCover struct {
	mime       string
	descriptor []byte
	body       []byte
}

const maxOutputCoverBytes = 8 << 20

func validOutputCover(mime string, n int64) bool {
	return n == 0 && mime == "" || n > 0 && n <= maxOutputCoverBytes && (mime == "image/jpeg" || mime == "image/png")
}

// PrepareCover 只解析已管理图片描述；完整图像校验仍由管理侧负责。
// 复制一次输入，调用方后续修改切片不会影响已经发布的图片。
func PrepareCover(cover FrontCover) (*PreparedCover, error) {
	if len(cover.Body) == 0 || !validOutputCover(cover.MIME, int64(len(cover.Body))) {
		return nil, errors.New("输出封面长度或类型无效")
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(cover.Body))
	if err != nil || "image/"+format != cover.MIME || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 40000000/cfg.Height {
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
	return &PreparedCover{mime: cover.MIME, descriptor: out.Bytes(), body: bytes.Clone(cover.Body)}, nil
}

func appendBlockHeader(w *bytes.Buffer, kind byte, n int64, last bool) error {
	if n < 0 || n > 0xffffff || int64(w.Len())+4+n > MetadataLimit {
		return errors.New("合成头部超限")
	}
	if last {
		kind |= 0x80
	}
	w.Write([]byte{kind, byte(n >> 16), byte(n >> 8), byte(n)})
	return nil
}

func appendOutputBlock(w *bytes.Buffer, b outputBlock, last bool) error {
	if err := appendBlockHeader(w, b.kind, int64(len(b.body)), last); err != nil {
		return err
	}
	w.Write(b.body)
	return nil
}

// ViewLayout 是精确且可重建的派生属性，不包含图片、完整合成头或音频。
type ViewLayout struct {
	HeaderSize  int64
	Size        int64
	FrameOffset int64
	FrameBytes  int64
}

func planLayout(m Metadata, commentLen int64, mime string, coverLen int64) (ViewLayout, error) {
	if m.TotalSamples == 0 || m.FrameOffset < 42 || m.FrameBytes <= 0 || !validOutputCover(mime, coverLen) {
		return ViewLayout{}, errors.New("全轨布局或封面无效")
	}
	h := int64(4)
	add := func(n int64) error {
		if n < 0 || n > 0xffffff || h+4+n > MetadataLimit {
			return errors.New("合成头部超限")
		}
		h += 4 + n
		return nil
	}
	streamSeen, seekSeen := false, false
	for _, block := range m.Blocks {
		switch block.Kind {
		case 0:
			if streamSeen || block.Length != 34 {
				return ViewLayout{}, errors.New("无效 STREAMINFO 布局")
			}
			streamSeen = true
		case 3:
			if seekSeen || block.Length%18 != 0 {
				return ViewLayout{}, errors.New("无效 SEEKTABLE 布局")
			}
			seekSeen = true
		case 1, 4, 6:
			continue
		default:
			return ViewLayout{}, fmt.Errorf("暂不支持 FLAC 元数据块 %d", block.Kind)
		}
		if err := add(block.Length); err != nil {
			return ViewLayout{}, err
		}
	}
	if !streamSeen {
		return ViewLayout{}, errors.New("缺少 STREAMINFO")
	}
	if err := add(commentLen); err != nil {
		return ViewLayout{}, err
	}
	if coverLen != 0 {
		// PICTURE 固定描述：8 个 uint32 + MIME + 图片正文，无描述文字。
		if err := add(32 + int64(len(mime)) + coverLen); err != nil {
			return ViewLayout{}, err
		}
	}
	if m.FrameBytes > math.MaxInt64-h {
		return ViewLayout{}, errors.New("虚拟文件长度溢出")
	}
	return ViewLayout{HeaderSize: h, Size: h + m.FrameBytes, FrameOffset: m.FrameOffset, FrameBytes: m.FrameBytes}, nil
}

// PlanView 只根据已登记结构、输出标签和图片描述计算大小；不读取图片正文或原帧。
// 实际源块有效性仍须由 ValidateViewSource / NewViewPrepared 核查。
func PlanView(m Metadata, comments []string, mime string, coverLen int64) (ViewLayout, error) {
	body, err := outputComments(comments)
	if err != nil {
		return ViewLayout{}, err
	}
	return planLayout(m, int64(len(body)), mime, coverLen)
}

func readPreservedBlocks(src io.ReaderAt, length int64) (Metadata, []outputBlock, error) {
	m, err := Parse(src, length)
	if err != nil {
		return m, nil, err
	}
	if _, err = planLayout(m, 0, "", 0); err != nil {
		return m, nil, err
	}
	blocks := make([]outputBlock, 0, 2)
	for _, block := range m.Blocks {
		if block.Kind != 0 && block.Kind != 3 {
			continue
		}
		body, err := readBlock(src, block)
		if err != nil {
			return m, nil, err
		}
		if block.Kind == 3 && !validSeekTable(body, m) {
			return m, nil, errors.New("无效 SEEKTABLE")
		}
		blocks = append(blocks, outputBlock{block.Kind, body})
	}
	return m, blocks, nil
}

// ValidateViewSource 复用实际合成的源检查，无需生成新标签或读封面正文。
func ValidateViewSource(src io.ReaderAt, length int64) (Metadata, error) {
	m, _, err := readPreservedBlocks(src, length)
	return m, err
}

// NewView 复用登记解析器返回的实际块位置；输出 comments 是完整明确投影，
// 不回退原始标签或封面。仅保留 STREAMINFO 和合法 SEEKTABLE，丢弃原标签、
// 图片及 padding；其他块暂不支持，明确拒绝而不默默丢失语义。
func NewView(src io.ReaderAt, length int64, comments []string, cover *FrontCover) (*View, Metadata, error) {
	var prepared *PreparedCover
	if cover != nil {
		var err error
		prepared, err = PrepareCover(*cover)
		if err != nil {
			return nil, Metadata{}, err
		}
	}
	return NewViewPrepared(src, length, comments, prepared)
}

// NewViewPrepared 与 PlanView 使用同一长度规则；图片正文在独立只读区间共享。
func NewViewPrepared(src io.ReaderAt, length int64, comments []string, cover *PreparedCover) (*View, Metadata, error) {
	m, blocks, err := readPreservedBlocks(src, length)
	if err != nil {
		return nil, m, err
	}
	commentBody, err := outputComments(comments)
	if err != nil {
		return nil, m, err
	}
	var mime string
	var coverLen int64
	if cover != nil {
		mime, coverLen = cover.mime, int64(len(cover.body))
	}
	layout, err := planLayout(m, int64(len(commentBody)), mime, coverLen)
	if err != nil {
		return nil, m, err
	}
	blocks = append(blocks, outputBlock{4, commentBody})
	var header bytes.Buffer
	header.WriteString("fLaC")
	for i, block := range blocks {
		if err = appendOutputBlock(&header, block, i == len(blocks)-1 && cover == nil); err != nil {
			return nil, m, err
		}
	}
	if cover != nil {
		if err = appendBlockHeader(&header, 6, int64(len(cover.descriptor))+coverLen, true); err != nil {
			return nil, m, err
		}
		header.Write(cover.descriptor)
	}
	v := &View{src: src, header: header.Bytes(), cover: cover, frameOffset: m.FrameOffset, size: layout.Size}
	if v.HeaderSize() != layout.HeaderSize {
		return nil, m, errors.New("合成头部与布局计算不一致")
	}
	return v, m, nil
}

// ReadAt 将头部拆为小前缀与共享图片，随后是原始帧。短源读不是正常虚拟 EOF。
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
	h := v.HeaderSize()
	prefix := int64(len(v.header))
	if off < prefix {
		n = copy(p[:want], v.header[off:])
		off += int64(n)
	}
	if n < want && off < h {
		k := copy(p[n:want], v.cover.body[off-prefix:])
		n += k
		off += int64(k)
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

package flac

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"unsafe"
)

const maxIndexFrames = 1000000

var ErrFrameIndexBudget = errors.New("FLAC 帧索引超出资源预算")

// FrameIndex 只保存已验证帧的位置、摘要及共享长度前缀，不持有 PCM 或源句柄。
// 调用方负责授权、固定内容版本、索引生命周期以及每次读前后的源身份保护。
type FrameIndex struct {
	total  int64
	format frameFormat
	frames []frameInfo
	prefix []int64
}

func (i *FrameIndex) TotalSamples() int64 { return i.total }
func (i *FrameIndex) FrameCount() int     { return len(i.frames) }

// FrameEvidence 返回有序完整音频帧摘要的 SHA-256，不是整文件 SHA-256。
// 用于重新核查预览证据，不用 CRC 或文件名替代内容版本。
func (i *FrameIndex) FrameEvidence() [32]byte {
	h := sha256.New()
	for _, f := range i.frames {
		h.Write(f.digest[:])
	}
	var out [32]byte
	copy(out[:], h.Sum(nil))
	return out
}

// RetainedBytes 统计索引本体和切片容量，不是整个进程的 heap/RSS。
func (i *FrameIndex) RetainedBytes() int64 {
	return int64(unsafe.Sizeof(*i)) + int64(cap(i.frames))*int64(unsafe.Sizeof(frameInfo{})) + int64(cap(i.prefix))*8
}

func exactFrameRead(src io.ReaderAt, p []byte, off int64) error {
	n, err := src.ReadAt(p, off)
	if n != len(p) {
		if err == nil {
			return io.ErrUnexpectedEOF
		}
		return err
	}
	if err != nil && err != io.EOF {
		return err
	}
	return nil
}

// FrameIndexAlgorithmVersion 参与冻结内容版本索引键；改变索引语义时递增。
const FrameIndexAlgorithmVersion = 1

// FrameIndexBudgetHint 只读首个 STREAMINFO，估计合法帧数量的保留字节上界。
// 实际构建仍由 BuildFrameIndex 完整核验；该提示不是内容验证证据。
func FrameIndexBudgetHint(src io.ReaderAt, size int64) (int64, error) {
	if size < 42 {
		return 0, errors.New("FLAC 头部过短")
	}
	var b [42]byte
	if err := exactFrameRead(src, b[:], 0); err != nil {
		return 0, err
	}
	if string(b[:4]) != "fLaC" || b[4]&127 != 0 || b[5] != 0 || b[6] != 0 || b[7] != 34 {
		return 0, errors.New("无效 STREAMINFO")
	}
	minBlock := int64(binary.BigEndian.Uint16(b[8:10]))
	maxBlock := int64(binary.BigEndian.Uint16(b[10:12]))
	v := binary.BigEndian.Uint64(b[18:26])
	format := frameFormat{int(v >> 44), int((v>>36)&31) + 1}
	total := int64(v & 0xfffffffff)
	if minBlock < 16 || maxBlock < minBlock || maxBlock > maxFrameSamples || (v>>41)&7 != 1 || !supportedFrameFormat(format) || total <= 0 {
		return 0, errors.New("不支持的 STREAMINFO")
	}
	count := min(int64(maxIndexFrames), 1+(total-1)/minBlock)
	unit := int64(unsafe.Sizeof(frameInfo{})) + 8
	fixed := int64(unsafe.Sizeof(FrameIndex{})) + 8
	return fixed + count*unit, nil
}

// BuildFrameIndex 复用 Parse 的元数据及边界检查，逐帧校验容器、编号和 PCM。
// budget 是保留索引逻辑字节上限；调用方还需为单帧解码工作区及构建并发预留资源。
func BuildFrameIndex(ctx context.Context, src io.ReaderAt, size, budget int64) (*FrameIndex, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	unit := int64(unsafe.Sizeof(frameInfo{})) + 8
	fixed := int64(unsafe.Sizeof(FrameIndex{})) + 8
	if budget < fixed+unit {
		return nil, ErrFrameIndexBudget
	}
	limit := int(min(int64(maxIndexFrames), (budget-fixed)/unit))
	m, err := Parse(src, size)
	if err != nil {
		return nil, err
	}
	format := frameFormat{int(m.SampleRate), int(m.BitsPerSample)}
	if m.Channels != 2 || !supportedFrameFormat(format) || m.TotalSamples == 0 {
		return nil, errors.New("整轨分轨不支持此音频规格或未知采样数")
	}
	var stream [34]byte
	if err := exactFrameRead(src, stream[:], m.Blocks[0].Offset); err != nil {
		return nil, err
	}
	minBlock := int(binary.BigEndian.Uint16(stream[:]))
	maxBlock := int(binary.BigEndian.Uint16(stream[2:]))
	if minBlock < 16 || maxBlock < minBlock || maxBlock > maxFrameSamples {
		return nil, errors.New("无效 STREAMINFO 块大小")
	}
	i := &FrameIndex{total: int64(m.TotalSamples), format: format}
	r := bufio.NewReaderSize(io.NewSectionReader(src, m.FrameOffset, m.FrameBytes), 64<<10)
	var at int64
	off := m.FrameOffset
	var variable bool
	for off < size {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if len(i.frames) >= limit {
			return nil, ErrFrameIndexBudget
		}
		d, err := parseIndexedFrame(r, format)
		if err != nil {
			return nil, fmt.Errorf("帧 %d 偏移 %d：%w", len(i.frames), off, err)
		}
		f := d.info
		f.offset, f.sample = off, at
		if int64(f.length) > size-off || int64(f.count) > i.total-at {
			return nil, errors.New("帧超出实际流边界")
		}
		last := int64(f.length) == size-off
		if f.count > maxBlock || !last && f.count < minBlock {
			return nil, errors.New("帧块大小与 STREAMINFO 不符")
		}
		if len(i.frames) == 0 {
			variable = d.variable
		}
		if variable != d.variable || variable && d.number != uint64(at) || !variable && (d.number != uint64(len(i.frames)) || minBlock != maxBlock || !last && f.count != maxBlock) {
			return nil, errors.New("帧编号或块策略不一致")
		}
		if len(i.frames) == cap(i.frames) {
			// 明确控制 capacity，避免 append 的隐式扩容超出保留预算。
			next := min(limit, max(16, 2*cap(i.frames)))
			grown := make([]frameInfo, len(i.frames), next)
			copy(grown, i.frames)
			i.frames = grown
		}
		i.frames = append(i.frames, f)
		at += int64(f.count)
		off += int64(f.length)
	}
	if at != i.total || off != size || len(i.frames) == 0 {
		return nil, errors.New("实际采样数或帧长度不符")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	i.prefix = make([]int64, len(i.frames)+1)
	for k, f := range i.frames {
		i.prefix[k+1] = i.prefix[k] + int64(f.length-f.header-2)
	}
	if i.RetainedBytes() > budget {
		return nil, ErrFrameIndexBudget
	}
	return i, nil
}

// verifiedFrame 读取并校验整个当前原始帧，禁止仅使用 CRC 或缓存命中替代源摘要。
func (i *FrameIndex) verifiedFrame(src io.ReaderAt, k int) ([]byte, error) {
	if k < 0 || k >= len(i.frames) {
		return nil, errors.New("帧索引越界")
	}
	f := i.frames[k]
	b := make([]byte, f.length)
	if err := exactFrameRead(src, b, f.offset); err != nil {
		return nil, err
	}
	if sha256.Sum256(b) != f.digest {
		return nil, errors.New("原始 FLAC 帧内容已变化")
	}
	return b, nil
}

func (i *FrameIndex) decodeFrame(src io.ReaderAt, k int) ([2][]int64, error) {
	b, err := i.verifiedFrame(src, k)
	if err != nil {
		return [2][]int64{}, err
	}
	d, err := parseIndexedFrame(bufio.NewReader(bytes.NewReader(b)), i.format)
	if err != nil {
		return [2][]int64{}, err
	}
	f := i.frames[k]
	if d.info.count != f.count || d.info.length != f.length || d.info.header != f.header || d.info.digest != f.digest {
		return [2][]int64{}, errors.New("冻结帧属性冲突")
	}
	return d.pcm, nil
}

// Package ape 负责固定 SDK 解码组件与 Go 只读音源边界；不改变 FLAC 引擎。
package ape

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

const (
	maxFrameBytes = 64 << 20 // 单帧解码上限，非最终全局资源预算
	maxSeekBytes  = 16 << 20
	maxSourceRead = 1 << 20
)

var ErrUnsupported = errors.New("不支持的 APE 音频格式或超出解码资源边界")
var ErrInvalid = errors.New("APE 音源结构或采样范围无效")
var ErrDecoder = errors.New("APE 解码组件读取失败")

// Format 中 Samples、FrameSamples 以每声道采样帧计数。
type Format struct {
	Rate, Bits, Channels, Samples, FrameSamples int64
}

func (f Format) align() int64 { return f.Channels * (f.Bits / 8) }
func (f Format) valid() bool {
	return f.Rate > 0 && f.Rate <= 768000 && f.Channels > 0 && f.Channels <= 32 &&
		(f.Bits == 8 || f.Bits == 16 || f.Bits == 24 || f.Bits == 32) && f.Samples > 0 && f.FrameSamples > 0 &&
		f.FrameSamples <= maxFrameBytes/f.align() && f.Samples <= (1<<63-1)/f.align()
}

// Inspect 只读取现代整数 PCM APE 的固定描述符和 seek table，不解码音频。
// 在 SDK 接收不可信长度之前验证实际字节范围，旧式描述符及浮点变体明确拒绝。
func Inspect(r io.ReaderAt, size int64) (Format, error) {
	var f Format
	if size < 76 {
		return f, ErrInvalid
	}
	var head [52]byte
	if _, err := r.ReadAt(head[:], 0); err != nil {
		return f, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	if string(head[:4]) != "MAC " || binary.LittleEndian.Uint16(head[4:6]) != 3990 {
		return f, ErrUnsupported
	}
	le := binary.LittleEndian
	descriptor, header, seekBytes, waveHeader := int64(le.Uint32(head[8:])), int64(le.Uint32(head[12:])), int64(le.Uint32(head[16:])), int64(le.Uint32(head[20:]))
	compressed := le.Uint64(head[24:32])
	tail := int64(le.Uint32(head[32:]))
	if descriptor < 52 || header < 24 || descriptor > maxSeekBytes || header > maxSeekBytes || seekBytes < 4 || seekBytes > maxSeekBytes || seekBytes%4 != 0 || waveHeader > 8<<20 || tail > 8<<20 {
		return f, ErrInvalid
	}
	dataStart := descriptor + header + seekBytes + waveHeader
	if dataStart >= size || compressed == 0 || compressed > uint64(size-dataStart) || tail > size-dataStart-int64(compressed) {
		return f, ErrInvalid
	}
	var h [24]byte
	if _, err := r.ReadAt(h[:], descriptor); err != nil {
		return f, ErrInvalid
	}
	level := le.Uint16(h[:])
	if le.Uint16(h[2:])&(1<<12) != 0 {
		return f, ErrUnsupported
	}
	if level < 1000 || level > 5000 || level%1000 != 0 {
		return f, ErrUnsupported
	}
	per, final, frames := int64(le.Uint32(h[4:])), int64(le.Uint32(h[8:])), int64(le.Uint32(h[12:]))
	if per <= 0 || final <= 0 || final > per || frames <= 0 || frames > seekBytes/4 || frames-1 > ((1<<63-1)-final)/per {
		return f, ErrInvalid
	}
	f = Format{int64(le.Uint32(h[20:])), int64(le.Uint16(h[16:])), int64(le.Uint16(h[18:])), (frames-1)*per + final, per}
	if !f.valid() {
		return Format{}, ErrUnsupported
	}
	// 32 位 seek 表在大文件中允许合法回绕；验证每项后的 64 位实际范围。
	buf := make([]byte, min(int64(64<<10), frames*4))
	var previous, high uint64
	for i := int64(0); i < frames; {
		n := min(int64(len(buf)), (frames-i)*4)
		if _, err := r.ReadAt(buf[:n], descriptor+header+i*4); err != nil {
			return Format{}, ErrInvalid
		}
		for j := int64(0); j < n; j += 4 {
			current := uint64(le.Uint32(buf[j:])) + high
			if i > 0 && current < previous {
				high += 1 << 32
				current += 1 << 32
			}
			if current < uint64(dataStart) || current >= uint64(dataStart)+compressed || (i > 0 && current <= previous || current-previous > 128<<20) {
				return Format{}, ErrInvalid
			}
			previous = current
			i++
		}
	}
	if uint64(dataStart)+compressed-previous > 128<<20 {
		return Format{}, ErrUnsupported
	}
	return f, nil
}

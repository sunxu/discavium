package ape

import (
	"context"
	"encoding/binary"
	"io"
)

// Wave 是一个连续采样区间的虚拟整数 PCM RIFF/WAVE，不物化音频文件。
// Decoder 由挂载源生命周期管理，Wave 不负责关闭它。
// 当前切片仅单源；跨 FILE 区间在业务层组合，不改变现有 FLAC 采样引擎。
type Wave struct {
	decoder                *Decoder
	start, dataBytes, size int64
	header                 [44]byte
}

func NewWave(d *Decoder, start, end int64) (*Wave, error) {
	if d == nil {
		return nil, ErrInvalid
	}
	f := d.Format()
	align := f.align()
	if start < 0 || end <= start || end > f.Samples || align <= 0 || f.Rate*align > 0xffffffff {
		return nil, ErrInvalid
	}
	n := (end - start) * align
	padding := n % 2
	if n > 0xffffffff-36-padding {
		return nil, ErrUnsupported
	}
	w := &Wave{decoder: d, start: start * align, dataBytes: n, size: 44 + n + padding}
	le := binary.LittleEndian
	h := w.header[:]
	copy(h, "RIFF")
	le.PutUint32(h[4:], uint32(w.size-8))
	copy(h[8:], "WAVEfmt ")
	le.PutUint32(h[16:], 16)
	le.PutUint16(h[20:], 1)
	le.PutUint16(h[22:], uint16(f.Channels))
	le.PutUint32(h[24:], uint32(f.Rate))
	le.PutUint32(h[28:], uint32(f.Rate*align))
	le.PutUint16(h[32:], uint16(align))
	le.PutUint16(h[34:], uint16(f.Bits))
	copy(h[36:], "data")
	le.PutUint32(h[40:], uint32(n))
	return w, nil
}
func (w *Wave) Size() int64 { return w.size }
func (w *Wave) ReadAt(p []byte, off int64) (int, error) {
	return w.ReadAtContext(context.Background(), p, off)
}
func (w *Wave) ReadAtContext(ctx context.Context, p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, ErrInvalid
	}
	if len(p) == 0 {
		return 0, nil
	}
	if off >= w.size {
		return 0, io.EOF
	}
	// 即使读取缓存或头部，也核查现有句柄状态；失败后不复用任何缓存。
	if err := w.decoder.checkUsable(ctx); err != nil {
		return 0, err
	}
	n := 0
	want := min(int64(len(p)), w.size-off)
	remaining := p[:want]
	if off < 44 {
		k := copy(remaining, w.header[off:])
		n += k
		off += int64(k)
		remaining = remaining[k:]
	}
	frameBytes := w.decoder.format.FrameSamples * w.decoder.format.align()
	for len(remaining) > 0 && off < 44+w.dataBytes {
		pos := w.start + off - 44
		index, inside := pos/frameBytes, pos%frameBytes
		frame, err := w.decoder.cachedFrame(ctx, index)
		if err != nil {
			return n, err
		}
		if inside >= int64(len(frame)) {
			return n, ErrInvalid
		}
		k := min(int64(len(remaining)), int64(len(frame))-inside, 44+w.dataBytes-off)
		copy(remaining[:k], frame[inside:inside+k])
		remaining = remaining[k:]
		n += int(k)
		off += k
	}
	if len(remaining) > 0 { // RIFF 奇数 data chunk 的一个对齐字节，不是音频采样。
		if len(remaining) != 1 || off != 44+w.dataBytes {
			return n, ErrInvalid
		}
		remaining[0] = 0
		n++
	}
	if err := w.decoder.checkUsable(ctx); err != nil {
		return 0, err
	}
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}

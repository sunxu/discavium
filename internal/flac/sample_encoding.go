package flac

import (
	"encoding/binary"
	"math/bits"
	"sort"
)

// 变长帧采样编号的六个编码长度断点；与阶段0共享偏移实验一致。
var sampleThresholds = [...]int64{128, 2048, 65536, 2097152, 67108864, 2147483648}

func sampleNumberLength(at int64) int {
	for i, threshold := range sampleThresholds {
		if at < threshold {
			return i + 1
		}
	}
	return 7
}

func sampleNumber(at int64) []byte {
	n := sampleNumberLength(at)
	if n == 1 {
		return []byte{byte(at)}
	}
	out := make([]byte, n)
	for i := n - 1; i > 0; i-- {
		out[i] = 0x80 | byte(at&63)
		at >>= 6
	}
	out[0] = byte(0xff<<uint(8-n)) | byte(at)
	return out
}

func sampleHeader(at int64, count int, channels byte, format frameFormat) []byte {
	rate := map[int]byte{44100: 9, 48000: 10, 88200: 1, 96000: 11, 176400: 2, 192000: 3}[format.rate]
	depth := byte(4)
	if format.bps == 24 {
		depth = 6
	}
	b := []byte{0xff, 0xf9, 0x70 | rate, channels<<4 | depth<<1}
	b = append(b, sampleNumber(at)...)
	b = binary.BigEndian.AppendUint16(b, uint16(count-1))
	return append(b, frameCRC8(b))
}

func encodeBoundary(at int64, pcm [2][]int64, format frameFormat) []byte {
	b := sampleHeader(at, len(pcm[0]), 1, format)
	for _, c := range pcm {
		b = append(b, 2) // VERBATIM，仅用于边界。
		for _, x := range c {
			if format.bps == 24 {
				b = append(b, byte(x>>16))
			}
			b = binary.BigEndian.AppendUint16(b, uint16(x))
		}
	}
	return binary.BigEndian.AppendUint16(b, frameCRC16(0, b))
}

func encodeSilence(at int64, count int, format frameFormat) []byte {
	b := sampleHeader(at, count, 1, format)
	for c := 0; c < 2; c++ {
		b = append(b, make([]byte, 1+format.bps/8)...)
	}
	return binary.BigEndian.AppendUint16(b, frameCRC16(0, b))
}

// CRC 线性变换允许复用索引中已经校验的 payload CRC。
func applyFrameCRC(m [16]uint16, v uint16) (r uint16) {
	for v != 0 {
		r ^= m[bits.TrailingZeros16(v)]
		v &= v - 1
	}
	return
}

var frameZeroPowers = func() (m [32][16]uint16) {
	for i := 0; i < 16; i++ {
		m[0][i] = frameCRC16(1<<i, []byte{0})
	}
	for k := 1; k < len(m); k++ {
		for i := 0; i < 16; i++ {
			m[k][i] = applyFrameCRC(m[k-1], m[k-1][i])
		}
	}
	return
}()

func combineFrameCRC(head, payload uint16, n int) uint16 {
	for k := 0; n > 0; k++ {
		if n&1 != 0 {
			head = applyFrameCRC(frameZeroPowers[k], head)
		}
		n >>= 1
	}
	return head ^ payload
}

type compactFrames struct {
	first, end int
	changes    [6]int
}

func compactFrameRange(frames []frameInfo, first, end int, origin int64) compactFrames {
	c := compactFrames{first: first, end: end}
	for i, threshold := range sampleThresholds {
		c.changes[i] = first + sort.Search(end-first, func(j int) bool { return frames[first+j].sample-origin >= threshold })
	}
	return c
}

func (c compactFrames) bytesBefore(prefix []int64, k int) int64 {
	v := prefix[k] - prefix[c.first] + 10*int64(k-c.first)
	for _, p := range c.changes {
		if k > p {
			v += int64(k - p)
		}
	}
	return v
}

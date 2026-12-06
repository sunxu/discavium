package flac

import (
	"bufio"
	"crypto/sha256"
	"fmt"
	"math/bits"
)

// 继承阶段0有限帧解析器；不扩展为通用 FLAC codec。
const maxFrameSamples = 65535
const maxFrameBytes = 1 << 20

type frameParseError string

func frameCheck(ok bool, message string) {
	if !ok {
		panic(frameParseError(message))
	}
}

func catchFrameError(err *error) {
	if x := recover(); x != nil {
		if e, ok := x.(frameParseError); ok {
			*err = fmt.Errorf("FLAC：%s", e)
		} else {
			panic(x)
		}
	}
}

var frameCRCTable = func() (table [256]uint16) {
	for i := range table {
		v := uint16(i) << 8
		for j := 0; j < 8; j++ {
			if v&0x8000 != 0 {
				v = v<<1 ^ 0x8005
			} else {
				v <<= 1
			}
		}
		table[i] = v
	}
	return
}()

func frameCRC16(v uint16, b []byte) uint16 {
	for _, x := range b {
		v = v<<8 ^ frameCRCTable[byte(v>>8)^x]
	}
	return v
}

func frameCRC8(b []byte) byte {
	var c byte
	for _, x := range b {
		c ^= x
		for j := 0; j < 8; j++ {
			if c&128 != 0 {
				c = c<<1 ^ 7
			} else {
				c <<= 1
			}
		}
	}
	return c
}

type frameBits struct {
	r    *bufio.Reader
	raw  []byte
	b    byte
	left int
}

func (b *frameBits) octet() byte {
	frameCheck(len(b.raw) < maxFrameBytes, "音频帧字节超限")
	v, e := b.r.ReadByte()
	frameCheck(e == nil, "音频帧截断")
	b.raw = append(b.raw, v)
	return v
}

func (b *frameBits) u(n int) (v uint64) {
	frameCheck(n >= 0 && n <= 32, "无效位宽")
	for n > 0 {
		if b.left == 0 {
			b.b = b.octet()
			b.left = 8
		}
		k := min(n, b.left)
		v = v<<k | uint64((b.b>>uint(b.left-k))&byte((1<<k)-1))
		b.left -= k
		n -= k
	}
	return
}

func (b *frameBits) s(n int) int64 {
	if n == 0 {
		return 0
	}
	v := b.u(n)
	if v&(1<<uint(n-1)) != 0 {
		return int64(v) - int64(1<<uint(n))
	}
	return int64(v)
}

func (b *frameBits) unary() (q uint64) {
	for {
		if b.left == 0 {
			b.b = b.octet()
			b.left = 8
		}
		v := b.b & byte((1<<b.left)-1)
		if v == 0 {
			q += uint64(b.left)
			b.left = 0
			frameCheck(q <= 1<<23, "一元编码超限")
			continue
		}
		z := b.left - bits.Len8(v)
		q += uint64(z)
		frameCheck(q <= 1<<23, "一元编码超限")
		b.left -= z + 1
		return
	}
}

func (b *frameBits) number() uint64 {
	v := b.octet()
	if v < 128 {
		return uint64(v)
	}
	n := bits.LeadingZeros8(^v)
	frameCheck(n >= 2 && n <= 7, "无效帧编号")
	r := uint64(v & byte((1<<(7-n))-1))
	for i := 1; i < n; i++ {
		c := b.octet()
		frameCheck(c&0xc0 == 0x80, "无效帧编号续字节")
		r = r<<6 | uint64(c&63)
	}
	thresholds := [8]uint{0, 0, 7, 11, 16, 21, 26, 31}
	frameCheck(r >= uint64(1)<<thresholds[n], "帧编号编码非最短")
	return r
}

// frameSubframe 在建索引时验证实际 PCM 合法性，不能仅校验 CRC。
func frameSubframe(b *frameBits, n, width int) []int64 {
	frameCheck(b.u(1) == 0, "无效子帧填充")
	kind := int(b.u(6))
	waste := 0
	if b.u(1) != 0 {
		waste = int(b.unary()) + 1
	}
	width -= waste
	frameCheck(width > 0 && width <= 25, "无效采样位宽")
	out := make([]int64, n)
	switch kind {
	case 0:
		v := b.s(width)
		for i := range out {
			out[i] = v
		}
	case 1:
		for i := range out {
			out[i] = b.s(width)
		}
	default:
		order := 0
		lpc := false
		if kind >= 8 && kind <= 12 {
			order = kind - 8
		} else if kind >= 32 {
			order = kind - 31
			lpc = true
		} else {
			frameCheck(false, "保留子帧类型")
		}
		frameCheck(order <= n, "预测阶数超限")
		for i := 0; i < order; i++ {
			out[i] = b.s(width)
		}
		var coefficients [32]int64
		shift := 0
		if lpc {
			precision := int(b.u(4)) + 1
			frameCheck(precision <= 15, "无效 LPC 精度")
			shift = int(b.s(5))
			frameCheck(shift >= 0, "不支持负 LPC 移位")
			for i := 0; i < order; i++ {
				coefficients[i] = b.s(precision)
			}
		} else {
			switch order {
			case 1:
				coefficients[0] = 1
			case 2:
				coefficients = [32]int64{2, -1}
			case 3:
				coefficients = [32]int64{3, -3, 1}
			case 4:
				coefficients = [32]int64{4, -6, 4, -1}
			}
		}
		method := int(b.u(2))
		frameCheck(method <= 1, "无效残差编码方法")
		kbits := 4 + method
		parts := 1 << int(b.u(4))
		frameCheck(n%parts == 0 && n/parts > order, "无效残差分区")
		pos := order
		for p := 0; p < parts; p++ {
			count := n / parts
			if p == 0 {
				count -= order
			}
			k := int(b.u(kbits))
			escape := k == (1<<kbits)-1
			raw := 0
			if escape {
				raw = int(b.u(5))
			}
			for i := 0; i < count; i++ {
				var residual int64
				if escape {
					residual = b.s(raw)
				} else {
					q := b.unary()
					r := b.u(k)
					frameCheck(q <= (0xffffffff>>k), "残差溢出")
					v := q<<k | r
					frameCheck(v != 0xffffffff, "禁止最小残差值")
					residual = int64(v>>1) ^ -int64(v&1)
				}
				var pred int64
				for j := 0; j < order; j++ {
					pred += coefficients[j] * out[pos-j-1]
				}
				v := (pred >> shift) + residual
				frameCheck(v >= -(1<<uint(width-1)) && v < (1<<uint(width-1)), "解码采样溢出")
				out[pos] = v
				pos++
			}
		}
		frameCheck(pos == n, "残差采样数量不符")
	}
	for i := range out {
		out[i] <<= uint(waste)
	}
	return out
}

type frameFormat struct {
	rate, bps int
}

func supportedFrameFormat(f frameFormat) bool {
	if f.bps != 16 && f.bps != 24 {
		return false
	}
	switch f.rate {
	case 44100, 48000, 88200, 96000, 176400, 192000:
		return true
	}
	return false
}

type frameInfo struct {
	sample, offset        int64
	count, header, length int
	channels              byte
	payloadCRC            uint16
	digest                [32]byte
}

type decodedFrame struct {
	info     frameInfo
	number   uint64
	variable bool
	pcm      [2][]int64
}

func parseIndexedFrame(r *bufio.Reader, format frameFormat) (d decodedFrame, err error) {
	defer catchFrameError(&err)
	b := frameBits{r: r, raw: make([]byte, 0, 4096)}
	frameCheck(b.octet() == 0xff, "无效同步码")
	x := b.octet()
	frameCheck(x == 0xf8 || x == 0xf9, "无效同步码或块策略")
	d.variable = x&1 != 0
	v := b.octet()
	bc, rate := int(v>>4), int(v&15)
	v = b.octet()
	ch := v >> 4
	frameCheck((ch == 1 || ch >= 8 && ch <= 10) && v&1 == 0, "仅支持双声道帧")
	depth := byte(4)
	if format.bps == 24 {
		depth = 6
	}
	frameCheck((v>>1)&7 == 0 || (v>>1)&7 == depth, "帧位深不符")
	d.number = b.number()
	n := 0
	switch {
	case bc == 1:
		n = 192
	case bc >= 2 && bc <= 5:
		n = 144 << bc
	case bc == 6:
		n = int(b.octet()) + 1
	case bc == 7:
		n = int(b.octet()) << 8
		n += int(b.octet()) + 1
	case bc >= 8:
		n = 1 << bc
	default:
		frameCheck(false, "无效块编码")
	}
	frameCheck(n > 0 && n <= maxFrameSamples, "块采样数超限")
	actualRate := format.rate
	switch rate {
	case 0:
	case 12:
		actualRate = int(b.octet()) * 1000
	case 13:
		actualRate = int(b.octet())<<8 | int(b.octet())
	case 14:
		actualRate = (int(b.octet())<<8 | int(b.octet())) * 10
	case 15:
		frameCheck(false, "保留采样率编码")
	default:
		actualRate = [12]int{0, 88200, 176400, 192000, 8000, 16000, 22050, 24000, 32000, 44100, 48000, 96000}[rate]
	}
	frameCheck(actualRate == format.rate, "帧采样率不符")
	h := len(b.raw)
	frameCheck(b.octet() == frameCRC8(b.raw[:h]), "帧头 CRC 不符")
	h++
	w0, w1 := format.bps, format.bps
	if ch == 8 || ch == 10 {
		w1++
	}
	if ch == 9 {
		w0++
	}
	a := frameSubframe(&b, n, w0)
	c := frameSubframe(&b, n, w1)
	if b.left != 0 {
		frameCheck(b.u(b.left) == 0, "无效帧填充")
	}
	end := len(b.raw)
	crc := uint16(b.octet())<<8 | uint16(b.octet())
	frameCheck(frameCRC16(0, b.raw[:end]) == crc, "帧 CRC 不符")
	d.info = frameInfo{count: n, header: h, length: len(b.raw), channels: ch, payloadCRC: frameCRC16(0, b.raw[h:end]), digest: sha256.Sum256(b.raw)}
	bound := int64(1) << (format.bps - 1)
	for i := range a {
		switch ch {
		case 8:
			c[i] = a[i] - c[i]
		case 9:
			a[i] += c[i]
		case 10:
			mid := a[i]*2 | c[i]&1
			a[i] = (mid + c[i]) >> 1
			c[i] = (mid - c[i]) >> 1
		}
		frameCheck(a[i] >= -bound && a[i] < bound && c[i] >= -bound && c[i] < bound, "声道解码溢出")
	}
	d.pcm = [2][]int64{a, c}
	return
}

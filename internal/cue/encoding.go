package cue

import (
	"bytes"
	"encoding/binary"
	"errors"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// Encoding 是明确选择或由 BOM 确定的编码，不依赖系统区域设置。
type Encoding string

const (
	EncodingAuto    Encoding = ""
	EncodingUTF8    Encoding = "UTF-8"
	EncodingUTF16LE Encoding = "UTF-16LE"
	EncodingUTF16BE Encoding = "UTF-16BE"
	EncodingUTF32LE Encoding = "UTF-32LE"
	EncodingUTF32BE Encoding = "UTF-32BE"
)

var ErrEncoding = errors.New("CUE 文本编码不支持、冲突或内容无效")

// DecodeText 先检查原始字节预算，BOM 优先；无 BOM 的自动模式仅接受严格 UTF-8。
// 无 BOM 的 UTF-16/32 必须明确指定。禁止用替换字符掩盖非法字节。
func DecodeText(raw []byte, requested Encoding) (string, Encoding, error) {
	if len(raw) == 0 || len(raw) > maxBytes {
		return "", "", ErrEncoding
	}
	detected, raw := cueBOM(raw)
	if detected != EncodingAuto && requested != EncodingAuto && requested != detected {
		return "", "", ErrEncoding
	}
	actual := requested
	if detected != EncodingAuto {
		actual = detected
	}
	if actual == EncodingAuto {
		actual = EncodingUTF8
	}
	var out strings.Builder
	appendRune := func(r rune) bool {
		n := utf8.RuneLen(r)
		if n < 0 || r == 0 || r == utf8.RuneError || r == '\ufeff' || n > maxBytes-out.Len() {
			return false
		}
		out.WriteRune(r)
		return true
	}
	switch actual {
	case EncodingUTF8:
		if !utf8.Valid(raw) {
			return "", "", ErrEncoding
		}
		for _, r := range string(raw) {
			if !appendRune(r) {
				return "", "", ErrEncoding
			}
		}
	case EncodingUTF16LE, EncodingUTF16BE:
		if len(raw)%2 != 0 {
			return "", "", ErrEncoding
		}
		var order binary.ByteOrder = binary.LittleEndian
		if actual == EncodingUTF16BE {
			order = binary.BigEndian
		}
		for i := 0; i < len(raw); i += 2 {
			r := rune(order.Uint16(raw[i:]))
			if r >= 0xd800 && r <= 0xdbff {
				if i+4 > len(raw) {
					return "", "", ErrEncoding
				}
				s := rune(order.Uint16(raw[i+2:]))
				if s < 0xdc00 || s > 0xdfff {
					return "", "", ErrEncoding
				}
				r = utf16.DecodeRune(r, s)
				i += 2
			}
			if !appendRune(r) {
				return "", "", ErrEncoding
			}
		}
	case EncodingUTF32LE, EncodingUTF32BE:
		if len(raw)%4 != 0 {
			return "", "", ErrEncoding
		}
		var order binary.ByteOrder = binary.LittleEndian
		if actual == EncodingUTF32BE {
			order = binary.BigEndian
		}
		for i := 0; i < len(raw); i += 4 {
			if !appendRune(rune(order.Uint32(raw[i:]))) {
				return "", "", ErrEncoding
			}
		}
	default:
		decoded, err := decodeLegacy(raw, actual)
		if err != nil {
			return "", "", err
		}
		for _, r := range decoded {
			if !appendRune(r) {
				return "", "", ErrEncoding
			}
		}
	}
	if out.Len() == 0 {
		return "", "", ErrEncoding
	}
	return out.String(), actual, nil
}

func cueBOM(raw []byte) (Encoding, []byte) {
	for _, b := range []struct {
		mark []byte
		name Encoding
	}{
		{[]byte{0xff, 0xfe, 0, 0}, EncodingUTF32LE},
		{[]byte{0, 0, 0xfe, 0xff}, EncodingUTF32BE},
		{[]byte{0xef, 0xbb, 0xbf}, EncodingUTF8},
		{[]byte{0xff, 0xfe}, EncodingUTF16LE},
		{[]byte{0xfe, 0xff}, EncodingUTF16BE},
	} {
		if bytes.HasPrefix(raw, b.mark) {
			return b.name, raw[len(b.mark):]
		}
	}
	return EncodingAuto, raw
}

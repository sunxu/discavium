package cue

import (
	"bytes"
	"encoding/binary"
	"errors"
	"reflect"
	"testing"
	"unicode/utf16"
)

func unicodeFixture(s string, enc Encoding, bom bool) []byte {
	var b []byte
	var order interface {
		binary.ByteOrder
		binary.AppendByteOrder
	} = binary.LittleEndian
	if enc == EncodingUTF16BE || enc == EncodingUTF32BE {
		order = binary.BigEndian
	}
	switch enc {
	case EncodingUTF8:
		if bom {
			b = append(b, 0xef, 0xbb, 0xbf)
		}
		b = append(b, s...)
	case EncodingUTF16LE, EncodingUTF16BE:
		if bom {
			b = order.AppendUint16(b, 0xfeff)
		}
		for _, r := range utf16.Encode([]rune(s)) {
			b = order.AppendUint16(b, r)
		}
	case EncodingUTF32LE, EncodingUTF32BE:
		if bom {
			b = order.AppendUint32(b, 0xfeff)
		}
		for _, r := range s {
			b = order.AppendUint32(b, uint32(r))
		}
	}
	return b
}

func TestCUEUnicodeEncoding(t *testing.T) {
	const data = "REM 中文 日本語 한국어 🎵\r\nFILE \"專輯.flac\" WAVE\r\nTRACK 01 AUDIO\r\nINDEX 01 00:00:00\r\nTRACK 02 AUDIO\r\nINDEX 01 00:00:01\r\n"
	sources := []Source{{Name: "專輯.flac", Samples: 1764, Rate: 44100, Bits: 16, Channels: 2}}
	want, err := BuildPlan(data, sources, AppendGap, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, enc := range []Encoding{EncodingUTF8, EncodingUTF16LE, EncodingUTF16BE, EncodingUTF32LE, EncodingUTF32BE} {
		for _, bom := range []bool{false, true} {
			raw := unicodeFixture(data, enc, bom)
			before := bytes.Clone(raw)
			requested := enc
			if bom || enc == EncodingUTF8 {
				requested = EncodingAuto
			}
			got, actual, err := DecodeText(raw, requested)
			if err != nil || got != data || actual != enc || !bytes.Equal(raw, before) {
				t.Fatal(enc, bom, actual, err)
			}
			plan, err := BuildPlan(got, sources, AppendGap, false)
			if err != nil || !reflect.DeepEqual(plan, want) {
				t.Fatal(enc, bom, plan, err)
			}
			if enc != EncodingUTF8 && !bom {
				if _, _, err := DecodeText(raw, EncodingAuto); !errors.Is(err, ErrEncoding) {
					t.Fatal("无 BOM 不能猜测字节序", enc, err)
				}
			}
		}
	}
	t.Log("CUE_UNICODE_ENCODING_PASS cases=10 multilingual=true exact_plan=true raw_unchanged=true")
}

func TestCUEEncodingReject(t *testing.T) {
	for _, c := range []struct {
		b   []byte
		enc Encoding
	}{
		{nil, EncodingAuto},
		{[]byte{0xff}, EncodingAuto},
		{[]byte{0xc0, 0xaf}, EncodingUTF8},
		{[]byte{0xff, 0xfe, 0x41}, EncodingAuto},
		{[]byte{0xff, 0xfe, 0, 0xd8}, EncodingAuto},
		{[]byte{0xfe, 0xff, 0xdc, 0}, EncodingAuto},
		{[]byte{0xff, 0xfe, 0, 0, 0, 0, 0x11, 0}, EncodingAuto},
		{[]byte{0xff, 0xfe, 0, 0, 0, 0xd8, 0, 0}, EncodingAuto},
		{[]byte{0xef, 0xbb, 0xbf, 'A'}, EncodingUTF16LE},
		{[]byte("A\x00B"), EncodingUTF8},
		{[]byte("A\ufffdB"), EncodingUTF8},
		{[]byte("A\ufeffB"), EncodingUTF8},
		{[]byte("A"), Encoding("unknown")},
		{make([]byte, maxBytes+1), EncodingAuto},
		{bytes.Repeat([]byte{0x00, 0x4e}, maxBytes/2), EncodingUTF16LE},
	} {
		if got, enc, err := DecodeText(c.b, c.enc); !errors.Is(err, ErrEncoding) || got != "" || enc != "" {
			t.Fatal("非法编码未拒绝", c.enc, err)
		}
	}
	t.Log("CUE_ENCODING_REJECT_PASS cases=15")
}

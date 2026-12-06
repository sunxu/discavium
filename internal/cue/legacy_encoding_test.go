package cue

import (
	"bytes"
	"errors"
	"reflect"
	"testing"
)

func TestCUELegacyEncoding(t *testing.T) {
	for _, c := range legacyEncodings {
		names := map[Encoding]string{EncodingGB18030: "专辑𠀀", EncodingGBK: "专辑", EncodingBig5: "專輯", EncodingShiftJIS: "音楽", EncodingEUCJP: "音楽", EncodingEUCKR: "음악", EncodingWindows1252: "Café", EncodingWindows1251: "Музыка"}
		name := names[c.name] + ".flac"
		data := "FILE \"" + name + "\" WAVE\r\nTRACK 01 AUDIO\r\nINDEX 01 00:00:00\r\n"
		raw, err := c.codec.NewEncoder().Bytes([]byte(data))
		if err != nil {
			t.Fatal(c.name, err)
		}
		before := bytes.Clone(raw)
		src := []Source{{Name: name, Samples: 1764, Rate: 44100, Bits: 16, Channels: 2}}
		p, actual, err := DecodePlan(raw, c.name, src, AppendGap, false)
		if err != nil || actual != c.name || len(p.Tracks) != 1 || p.Tracks[0].Samples != 1764 {
			t.Fatal(c.name, actual, err)
		}
		got, err := BuildPlan(data, src, AppendGap, false)
		if err != nil || !reflect.DeepEqual(got, p) || !bytes.Equal(raw, before) {
			t.Fatal(c.name, err)
		}
		t.Logf("CUE_LEGACY_ENCODING_PASS encoding=%s raw_unchanged=true exact_binding=true", c.name)
	}
	// 独立原始 GBK 编码字节：专辑 = D7 A8 BC AD。
	raw := append([]byte("FILE \""), 0xd7, 0xa8, 0xbc, 0xad)
	raw = append(raw, []byte(".flac\" WAVE\nTRACK 01 AUDIO\nINDEX 01 00:00:00\n")...)
	src := []Source{{Name: "专辑.flac", Samples: 1764, Rate: 44100, Bits: 16, Channels: 2}}
	p, actual, err := DecodePlan(raw, EncodingAuto, src, AppendGap, false)
	if err != nil || actual != EncodingGB18030 || p.Tracks[0].Samples != 1764 {
		t.Fatal("自动精确绑定失败", actual, err)
	}
	if _, _, err = DecodePlan(raw, EncodingAuto, []Source{{Name: "wrong.flac", Samples: 1764, Rate: 44100, Bits: 16, Channels: 2}}, AppendGap, false); !errors.Is(err, ErrEncoding) {
		t.Fatal("错误绑定", err)
	}
	t.Log("CUE_LEGACY_AUTO_PASS exact_file=true equivalent_text=true wrong_file_rejected=true")
}

func TestCUELegacyAmbiguity(t *testing.T) {
	// 单独 E9 在 Windows-1251 和 Windows-1252 中是不同字符；FILE 相同也不能猜测标签。
	raw := append([]byte("TITLE \""), 0xe9)
	raw = append(raw, []byte("\"\nFILE \"A.flac\" WAVE\nTRACK 01 AUDIO\nINDEX 01 00:00:00\n")...)
	src := []Source{{Name: "A.flac", Samples: 1764, Rate: 44100, Bits: 16, Channels: 2}}
	if _, _, err := DecodePlan(raw, EncodingAuto, src, AppendGap, false); !errors.Is(err, ErrEncodingAmbiguous) {
		t.Fatal("编码歧义未拒绝", err)
	}
	for _, enc := range []Encoding{EncodingWindows1251, EncodingWindows1252} {
		if _, actual, err := DecodePlan(raw, enc, src, AppendGap, false); err != nil || actual != enc {
			t.Fatal(enc, err)
		}
	}
	for _, c := range []struct {
		enc Encoding
		b   []byte
	}{
		{EncodingGBK, []byte{0x81}},
		{EncodingGB18030, []byte{0x81, 0x30, 0x81}},
		{EncodingBig5, []byte{0x81}},
		{EncodingShiftJIS, []byte{0x82}},
		{EncodingEUCJP, []byte{0xa1}},
		{EncodingEUCKR, []byte{0xa1}},
		{EncodingWindows1252, []byte{0x81}},
	} {
		if _, _, err := DecodeText(c.b, c.enc); !errors.Is(err, ErrEncoding) {
			t.Fatal(c.enc, err)
		}
	}
	if _, _, err := DecodePlan(append([]byte{0xef, 0xbb, 0xbf}, raw...), EncodingAuto, src, AppendGap, false); !errors.Is(err, ErrEncoding) {
		t.Fatal("非法 BOM 回退", err)
	}
	if _, _, err := DecodePlan([]byte("FILE \"wrong.flac\" WAVE\nTRACK 01 AUDIO\nINDEX 01 00:00:00\n"), EncodingAuto, src, AppendGap, false); err == nil {
		t.Fatal("有效 UTF-8 不得绕过源绑定")
	}
	t.Log("CUE_LEGACY_AMBIGUITY_PASS explicit=true invalid=7 bom_priority=true")
}

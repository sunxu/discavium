package cue

import (
	"bytes"
	"testing"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/korean"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
)

func strictLegacy(raw []byte, e encoding.Encoding) (string, bool) {
	out, err := e.NewDecoder().Bytes(raw)
	if err != nil || !utf8.Valid(out) || bytes.ContainsRune(out, utf8.RuneError) || bytes.ContainsRune(out, 0) || bytes.ContainsRune(out, '\ufeff') || len(out) > maxBytes {
		return "", false
	}
	// 反向一致性为本实验的保守严格边界；非规范别名可能被拒绝，不能假称完整支持。
	back, err := e.NewEncoder().Bytes(out)
	return string(out), err == nil && bytes.Equal(raw, back)
}

func TestLegacyEncodingProbe(t *testing.T) {
	for _, c := range []struct {
		name string
		e encoding.Encoding
		file string
	}{
		{"GBK", simplifiedchinese.GBK, "专辑"},
		{"GB18030", simplifiedchinese.GB18030, "专辑𠀀"},
		{"Big5", traditionalchinese.Big5, "專輯"},
		{"Shift_JIS", japanese.ShiftJIS, "音楽"},
		{"EUC-JP", japanese.EUCJP, "音楽"},
		{"EUC-KR", korean.EUCKR, "음악"},
		{"Windows-1252", charmap.Windows1252, "Café"},
		{"Windows-1251", charmap.Windows1251, "Музыка"},
	} {
		data := "FILE \"" + c.file + ".flac\" WAVE\r\nTRACK 01 AUDIO\r\nINDEX 01 00:00:00\r\n"
		raw, err := c.e.NewEncoder().String(data)
		if err != nil {t.Fatal(c.name,err)}
		got,ok:=strictLegacy([]byte(raw),c.e)
		if !ok||got!=data {t.Fatal(c.name,"round trip")}
		p,err:=BuildPlan(got,[]Source{{Name:c.file+".flac",Samples:1764,Rate:44100,Bits:16,Channels:2}},AppendGap,false)
		if err!=nil||len(p.Tracks)!=1||p.Tracks[0].Samples!=1764{t.Fatal(c.name,err)}
		t.Logf("CUE_LEGACY_PROBE_PASS encoding=%s bytes=%d exact_name=true pcm_range=true",c.name,len(raw))
	}
	for _, c:=range []struct{e encoding.Encoding; b []byte}{
		{simplifiedchinese.GBK,[]byte{0x81}},
		{simplifiedchinese.GB18030,[]byte{0x81,0x30,0x81}},
		{traditionalchinese.Big5,[]byte{0x81}},
		{japanese.ShiftJIS,[]byte{0x82}},
		{japanese.EUCJP,[]byte{0xa1}},
		{korean.EUCKR,[]byte{0xa1}},
		{charmap.Windows1252,[]byte{0x81}},
	}{
		if _,ok:=strictLegacy(c.b,c.e);ok{t.Fatal("malformed accepted",c.b)}
	}
	a:=[]byte{0xe9}
	x,xok:=strictLegacy(a,charmap.Windows1252)
	y,yok:=strictLegacy(a,charmap.Windows1251)
	if !xok||!yok||x==y{t.Fatal("expected ambiguous legacy bytes")}
	t.Log("CUE_LEGACY_AMBIGUITY_PASS invalid=7 ambiguous=true explicit_encoding_required=true")
}

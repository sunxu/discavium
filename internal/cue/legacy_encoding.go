package cue

import (
	"bytes"
	"errors"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/korean"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
)

const (
	EncodingGB18030     Encoding = "GB18030"
	EncodingGBK         Encoding = "GBK"
	EncodingBig5        Encoding = "Big5"
	EncodingShiftJIS    Encoding = "Shift_JIS"
	EncodingEUCJP       Encoding = "EUC-JP"
	EncodingEUCKR       Encoding = "EUC-KR"
	EncodingWindows1252 Encoding = "Windows-1252"
	EncodingWindows1251 Encoding = "Windows-1251"
)

var ErrEncodingAmbiguous = errors.New("CUE 编码存在歧义，请明确选择编码")

// 顺序只用于相同文本的规范代表，不代表语言概率。
var legacyEncodings = []struct {
	name  Encoding
	codec encoding.Encoding
}{
	{EncodingGB18030, simplifiedchinese.GB18030},
	{EncodingGBK, simplifiedchinese.GBK},
	{EncodingBig5, traditionalchinese.Big5},
	{EncodingShiftJIS, japanese.ShiftJIS},
	{EncodingEUCJP, japanese.EUCJP},
	{EncodingEUCKR, korean.EUCKR},
	{EncodingWindows1252, charmap.Windows1252},
	{EncodingWindows1251, charmap.Windows1251},
}

func decodeLegacy(raw []byte, selected Encoding) (string, error) {
	for _, c := range legacyEncodings {
		if c.name != selected {
			continue
		}
		out, err := c.codec.NewDecoder().Bytes(raw)
		if err != nil || !utf8.Valid(out) || len(out) > maxBytes || bytes.ContainsRune(out, utf8.RuneError) {
			return "", ErrEncoding
		}
		// 保守拒绝不能无损往返的字节序列，不接受替换或非规范映射。
		back, err := c.codec.NewEncoder().Bytes(out)
		if err != nil || !bytes.Equal(back, raw) {
			return "", ErrEncoding
		}
		return string(out), nil
	}
	return "", ErrEncoding
}

// DecodeDocumentText 独立于音源和采样范围解析文本。BOM、明确编码、严格
// UTF-8 优先；传统编码仅在全部成功的无损解码得到相同完整文本时自动采用。
// 不根据文件名、语言概率或候选分数猜测原始资料。
func DecodeDocumentText(raw []byte, selected Encoding) (string, Encoding, error) {
	bom, _ := cueBOM(raw)
	if selected != EncodingAuto || bom != EncodingAuto || utf8.Valid(raw) {
		return DecodeText(raw, selected)
	}
	if len(raw) == 0 || len(raw) > maxBytes {
		return "", "", ErrEncoding
	}
	var chosen Encoding
	var text string
	for _, c := range legacyEncodings {
		decoded, actual, err := DecodeText(raw, c.name)
		if err != nil {
			continue
		}
		if chosen != EncodingAuto && decoded != text {
			return "", "", ErrEncodingAmbiguous
		}
		if chosen == EncodingAuto {
			chosen, text = actual, decoded
		}
	}
	if chosen == EncodingAuto {
		return "", "", ErrEncoding
	}
	return text, chosen, nil
}

// DecodePlan 先采用 BOM/严格 UTF-8 或明确指定的编码。
// 仅无 BOM、非 UTF-8 的自动输入尝试有限传统编码，且必须通过原有精确 FILE 绑定与采样检查。
// 不同完整解码文本均可绑定时拒绝，即使采样范围相同；不猜测标签内容。
func DecodePlan(raw []byte, selected Encoding, sources []Source, mode GapMode, showShortHTOA bool) (Plan, Encoding, error) {
	bom, _ := cueBOM(raw)
	if selected != EncodingAuto || bom != EncodingAuto || utf8.Valid(raw) {
		decoded, actual, err := DecodeText(raw, selected)
		if err != nil {
			return Plan{}, "", err
		}
		p, err := BuildPlan(decoded, sources, mode, showShortHTOA)
		if err != nil {
			return Plan{}, "", err
		}
		return p, actual, nil
	}
	if len(raw) == 0 || len(raw) > maxBytes {
		return Plan{}, "", ErrEncoding
	}
	var chosen Encoding
	var text string
	var plan Plan
	for _, c := range legacyEncodings {
		decoded, actual, err := DecodeText(raw, c.name)
		if err != nil {
			continue
		}
		p, err := BuildPlan(decoded, sources, mode, showShortHTOA)
		if err != nil {
			continue
		}
		if chosen != EncodingAuto && decoded != text {
			return Plan{}, "", ErrEncodingAmbiguous
		}
		if chosen == EncodingAuto {
			chosen, text, plan = actual, decoded, p
		}
	}
	if chosen == EncodingAuto {
		return Plan{}, "", ErrEncoding
	}
	return plan, chosen, nil
}

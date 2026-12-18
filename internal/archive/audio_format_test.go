package archive

import (
	"bytes"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func testPCMLabel(t *testing.T, title string) []byte {
	t.Helper()
	le := binary.LittleEndian
	pcm := make([]byte, 4410*4)
	for i := range pcm {
		pcm[i] = byte(i*17 + i/13)
	}
	chunk := func(key string, data []byte) []byte {
		b := append([]byte(key), make([]byte, 4)...)
		le.PutUint32(b[4:], uint32(len(data)))
		b = append(b, data...)
		if len(data)%2 != 0 {
			b = append(b, 0x9a)
		}
		return b
	}
	fmtData := make([]byte, 16)
	le.PutUint16(fmtData, 1)
	le.PutUint16(fmtData[2:], 2)
	le.PutUint32(fmtData[4:], 44100)
	le.PutUint32(fmtData[8:], 44100*4)
	le.PutUint16(fmtData[12:], 4)
	le.PutUint16(fmtData[14:], 16)
	b := append([]byte("RIFF\x00\x00\x00\x00WAVE"), chunk("fmt ", fmtData)...)
	b = append(b, chunk("JUNK", []byte{1, 3, 5})...)
	if title != "" {
		b = append(b, chunk("LIST", append([]byte("INFO"), chunk("INAM", append([]byte(title), 0))...))...)
	}
	b = append(b, chunk("data", pcm)...)
	le.PutUint32(b[4:], uint32(len(b)-8))
	return b
}
func TestMultiFormatScanContentFacts(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	data := t.TempDir()
	wav := testPCMLabel(t, "标签曲目")
	audio := map[string][]byte{"wrong.flac": wav, "untagged.wav": testPCMLabel(t, ""), "bad.ape": []byte("this is not APE"), "ordinary.flac": tagFixture(t, []string{"TITLE=原有 FLAC"})}
	for p, b := range audio {
		check(t, os.WriteFile(filepath.Join(root, p), b, 0600))
	}
	s, err := Open(ctx, data)
	check(t, err)
	defer s.Close()
	x, err := s.Scan(ctx, root, false)
	check(t, err)
	if x.Observed != 4 || x.ParseErrors != 1 {
		t.Fatal(x)
	}
	files, err := s.List(ctx, 0, 100)
	check(t, err)
	if len(files) != 4 {
		t.Fatal(files)
	}
	for _, f := range files {
		v, err := s.VersionDetail(ctx, f.VersionID)
		check(t, err)
		switch f.Path {
		case "wrong.flac":
			if v.Format != "wav" || v.Audio == nil || v.Metadata != nil || v.Audio.TotalSamples != 4410 || v.Audio.TagState != "parsed" || len(v.Audio.Comments) != 1 || v.Audio.Comments[0] != "TITLE=标签曲目" {
				t.Fatal(v)
			}
		case "untagged.wav":
			if v.Format != "wav" || v.Audio == nil || v.Audio.TagState != "none" || len(v.Audio.Comments) != 0 || v.ParseState != "metadata_parsed" {
				t.Fatal(v)
			}
		case "bad.ape":
			if v.ParseState != "parse_error" || v.Audio != nil || v.ParseError == nil {
				t.Fatal(v)
			}
		case "ordinary.flac":
			if v.Format != "flac" || v.Metadata == nil || v.Audio != nil || v.Metadata.Comments[0] != "TITLE=原有 FLAC" {
				t.Fatal(v)
			}
		}
		got, err := os.ReadFile(filepath.Join(root, f.Path))
		check(t, err)
		if !bytes.Equal(got, audio[f.Path]) {
			t.Fatal("原件变化", f.Path)
		}
	}
	again, err := s.Scan(ctx, root, false)
	check(t, err)
	if again.NewObservations != 0 {
		t.Fatal("稳定重新观察不应产生新版本", again)
	}
}

// 实际 SDK 编码器生成合成 APE；扫描按内容识别错误后缀并保留原件。
// 原生测试过程显式提供真实 encoder，以普通单元测试替代不得声称此项通过。
func TestRealMultiFormatAPEScan(t *testing.T) {
	encoder := os.Getenv("APE_TEST_ENCODER")
	if encoder == "" {
		t.Skip("需原生 SDK 夹具编码器")
	}
	ctx := t.Context()
	root, work, data := t.TempDir(), t.TempDir(), t.TempDir()
	wav := filepath.Join(work, "source.wav")
	check(t, os.WriteFile(wav, testPCMLabel(t, ""), 0600))
	out := filepath.Join(root, "recording.bin")
	if result, err := exec.CommandContext(ctx, encoder, wav, out, "2000").CombinedOutput(); err != nil {
		t.Fatalf("真实 SDK 编码失败 %v %s", err, result)
	}
	before, err := os.ReadFile(out)
	check(t, err)
	// 添加有独立文本编码定义的 APEv2 标签至另一合成夹具，不修改原 APE。
	le := binary.LittleEndian
	field := func(key, value string) []byte {
		b := make([]byte, 8)
		le.PutUint32(b, uint32(len(value)))
		b = append(b, []byte(key)...)
		b = append(b, 0)
		b = append(b, []byte(value)...)
		return b
	}
	fields := append(field("Title", "合成标签"), field("Artist", "Sample Artist")...)
	footer := make([]byte, 32)
	copy(footer, "APETAGEX")
	le.PutUint32(footer[8:], 2000)
	le.PutUint32(footer[12:], uint32(len(fields)+32))
	le.PutUint32(footer[16:], 2)
	le.PutUint32(footer[20:], 1<<30)
	tagged := append(bytes.Clone(before), fields...)
	tagged = append(tagged, footer...)
	taggedPath := filepath.Join(root, "tagged.ape")
	check(t, os.WriteFile(taggedPath, tagged, 0600))
	s, err := Open(ctx, data)
	check(t, err)
	defer s.Close()
	_, err = s.Scan(ctx, root, false)
	check(t, err)
	rows, err := s.List(ctx, 0, 100)
	check(t, err)
	if len(rows) != 2 {
		t.Fatal(rows)
	}
	for _, row := range rows {
		v, err := s.VersionDetail(ctx, row.VersionID)
		check(t, err)
		if v.Format != "ape" || v.Audio == nil || v.Audio.APE == nil || v.Audio.TotalSamples != 4410 || v.Audio.Channels != 2 || v.ParseState != "metadata_parsed" {
			t.Fatal(v)
		}
		if row.Path == "tagged.ape" && (v.Audio.TagState != "parsed" || len(v.Audio.Comments) != 2 || v.Audio.Comments[0] != "Title=合成标签" || v.Audio.Comments[1] != "Artist=Sample Artist") {
			t.Fatal(v.Audio)
		}
		if row.Path == "recording.bin" && (v.Audio.TagState != "none" || len(v.Audio.Comments) != 0) {
			t.Fatal("无标签 APE 被伪造", v.Audio)
		}
	}
	after, err := os.ReadFile(out)
	check(t, err)
	if !bytes.Equal(before, after) {
		t.Fatal("APE 原件改变")
	}
	after, err = os.ReadFile(taggedPath)
	check(t, err)
	if !bytes.Equal(tagged, after) {
		t.Fatal("APE 标签原件改变")
	}
}

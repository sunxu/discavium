package cue

import (
	"strings"
	"testing"
)

func TestDocumentIndependentMetadata(t *testing.T) {
	text := "\ufeffREM DATE 2021\r\nREM GENRE \"民谣\"\r\nTITLE \"专辑 Édition\"\r\nPERFORMER \"艺术家\"\r\nCATALOG 0123456789012\r\nFILE \"Disc 1.flac\" WAVE\r\n  TRACK 01 AUDIO\r\n    TITLE \"第一首\"\r\n    PERFORMER \"合唱\"\r\n    ISRC ABC123456789\r\n    INDEX 01 00:00:00\r\nFILE \"Disc 2.flac\" WAVE\r\n  TRACK 02 AUDIO\r\n    TITLE \"第二首\"\r\n    INDEX 00 00:00:00\r\n    INDEX 01 00:01:02\r\n"
	d, err := ParseDocument(text)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Issues) != 0 || len(d.Fields) != 5 || len(d.Files) != 2 || len(d.Tracks) != 2 {
		t.Fatal(d)
	}
	if d.Fields[0].Key != "REM DATE" || d.Fields[0].Value != "2021" || d.Fields[1].Value != "民谣" || d.Fields[2].Value != "专辑 Édition" || d.Fields[4].Value != "0123456789012" {
		t.Fatal("原始专辑资料错误", d.Fields)
	}
	if d.Files[0].Reference != "Disc 1.flac" || d.Files[0].Kind != "WAVE" || !d.Files[0].Safe || d.Files[1].Reference != "Disc 2.flac" {
		t.Fatal("FILE 仅文本证据错误", d.Files)
	}
	a, b := d.Tracks[0], d.Tracks[1]
	if a.Number != 1 || a.RawNumber != "01" || a.File != 0 || len(a.Fields) != 3 || a.Fields[0].Value != "第一首" || a.Fields[0].Raw != "    TITLE \"第一首\"" || a.Fields[1].Value != "合唱" || a.Fields[2].Key != "ISRC" {
		t.Fatal("曲目原始资料错误", a)
	}
	if b.File != 1 || len(b.Indexes) != 2 || b.Indexes[0].Number != 0 || b.Indexes[1].File != 1 || b.Indexes[1].Frames != 77 || b.Indexes[1].Time != "00:01:02" {
		t.Fatal("声明位置错误", b)
	}
	t.Log("V040_CUE_DOCUMENT_PASS standalone=true metadata=true raw_number=true multiple_files=true declared_frames=true no_physical_inference=true")
}

func TestDocumentIssuesAndBounds(t *testing.T) {
	text := "TITLE \"原始资料\"\nFILE \"../escape.wav\" BINARY\nTRACK 01 AUDIO\nPREGAP 00:00:02\nINDEX 01 00:00:00\nPOSTGAP 00:00:03\nFILE \"../escape.wav\" WAVE\nTRACK 03 MODE1/2352\nINDEX 01 00:00:75\nUNKNOWN value\nTRACK invalid AUDIO\nTITLE \"不能归入专辑\"\n"
	d, err := ParseDocument(text)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, v := range d.Issues {
		got[v.Code] = true
	}
	for _, code := range []string{"unsafe_file_reference", "unsupported_file_declaration", "unsupported_postgap", "duplicate_file_reference", "nonconsecutive_track", "unsupported_track_type", "invalid_index_time_or_number", "unsupported_command", "invalid_track_number", "invalid_track_scope", "missing_index_01"} {
		if !got[code] {
			t.Fatal("缺少异常证据", code, d.Issues)
		}
	}
	if len(d.Fields) != 1 || d.Fields[0].Value != "原始资料" || len(d.Tracks) != 2 || len(d.Tracks[0].Gaps) != 2 || d.Tracks[0].Gaps[0].Frames != 2 || d.Tracks[0].Gaps[1].Frames != 3 || d.Files[0].Safe || len(d.Tracks[1].Indexes) != 0 {
		t.Fatal("异常导致错误推断或原始资料污染", d)
	}
	for _, bad := range []string{"", "\x00", string([]byte{0xff}), strings.Repeat("x", maxBytes+1), strings.Repeat("x", 70000)} {
		if _, err := ParseDocument(bad); err == nil {
			t.Fatal("输入边界未拒绝", len(bad))
		}
	}
	t.Log("V040_CUE_DOCUMENT_ISSUES_PASS unsafe_ref=true unsupported=true invalid_time=true raw_preserved=true bounds=true")
}

package cue

import (
	"bufio"
	"fmt"
	"strings"
	"unicode/utf8"
)

// Document 仅表达已解码 CUE 文本的原始资料和声明位置。
// 不访问 FILE、不推断实际采样范围，也不确认任何发行或音频关系。
type Document struct {
	Fields []DocumentField `json:"fields"`
	Files  []DocumentFile  `json:"files"`
	Tracks []DocumentTrack `json:"tracks"`
	Issues []DocumentIssue `json:"issues"`
}

type DocumentField struct {
	Key   string `json:"key"`
	Value string `json:"value"`
	Raw   string `json:"raw"`
	Line  int    `json:"line"`
}

type DocumentFile struct {
	Reference string `json:"reference"`
	Kind      string `json:"kind"`
	Raw       string `json:"raw"`
	Line      int    `json:"line"`
	Safe      bool   `json:"safe"`
}

type DocumentTrack struct {
	Number    int              `json:"number"`
	RawNumber string           `json:"raw_number"`
	Kind      string           `json:"kind"`
	File      int              `json:"file"`
	Line      int              `json:"line"`
	Fields    []DocumentField  `json:"fields"`
	Indexes   []DocumentIndex  `json:"indexes"`
	Gaps      []DocumentGap    `json:"gaps"`
}

// Frames 是 CUE 的 75 Hz 声明位置，不是源文件的实际采样位置。
type DocumentIndex struct {
	Number int    `json:"number"`
	File   int    `json:"file"`
	Time   string `json:"time"`
	Frames int64  `json:"frames"`
	Line   int    `json:"line"`
}

type DocumentGap struct {
	Kind   string `json:"kind"`
	Time   string `json:"time"`
	Frames int64  `json:"frames"`
	Line   int    `json:"line"`
}

type DocumentIssue struct {
	Code string `json:"code"`
	Raw  string `json:"raw"`
	Line int    `json:"line"`
}

func documentValue(raw string) string {
	if len(raw) >= 2 && raw[0] == '"' && raw[len(raw)-1] == '"' {
		return raw[1 : len(raw)-1]
	}
	return raw
}

// ParseDocument 复用现有 safeRef、decimal、cueTime 及输入边界；
// 只提取文本事实，语法问题或规划器不支持的声明作为证据保留。
// 只有后续 BuildPlan 能判定实际音频规格、逻辑采样范围及间隙策略。
func ParseDocument(data string) (Document, error) {
	out := Document{Fields: []DocumentField{}, Files: []DocumentFile{}, Tracks: []DocumentTrack{}, Issues: []DocumentIssue{}}
	if len(data) == 0 || len(data) > maxBytes || !utf8.ValidString(data) || strings.ContainsRune(data, 0) {
		return Document{}, fmt.Errorf("CUE：文本输入无效或超限")
	}
	file, track := -1, -1
	trackStarted := false
	seenFiles := map[string]bool{}
	sc := bufio.NewScanner(strings.NewReader(strings.TrimPrefix(data, "\ufeff")))
	lineNo := 0
	for sc.Scan() {
		lineNo++
		raw := sc.Text()
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		f := strings.Fields(line)
		command := strings.ToUpper(f[0])
		rest := strings.TrimSpace(line[len(f[0]):])
		issue := func(code string) {
			out.Issues = append(out.Issues, DocumentIssue{Code: code, Raw: raw, Line: lineNo})
		}
		field := func(key, value string) {
			v := DocumentField{Key: key, Value: documentValue(value), Raw: raw, Line: lineNo}
			if track >= 0 {
				out.Tracks[track].Fields = append(out.Tracks[track].Fields, v)
			} else if !trackStarted {
				out.Fields = append(out.Fields, v)
			} else {
				issue("invalid_track_scope")
			}
		}
		switch command {
		case "FILE":
			file = -1
			if len(out.Files) >= maxSources {
				return Document{}, fmt.Errorf("CUE：FILE 数量超限")
			}
			// 与现有采样规划的 quoted FILE 语义一致；不展开路径或访问源。
			if !strings.HasPrefix(rest, "\"") {
				issue("file_requires_quotes")
				continue
			}
			q := strings.Index(rest[1:], "\"")
			if q < 1 {
				issue("invalid_file")
				continue
			}
			q++
			name := rest[1:q]
			kind := strings.TrimSpace(rest[q+1:])
			safe := safeRef(name)
			if !safe {
				issue("unsafe_file_reference")
			}
			if seenFiles[name] {
				issue("duplicate_file_reference")
			}
			if !strings.EqualFold(kind, "WAVE") {
				issue("unsupported_file_declaration")
			}
			seenFiles[name] = true
			out.Files = append(out.Files, DocumentFile{Reference: name, Kind: kind, Raw: raw, Line: lineNo, Safe: safe})
			file = len(out.Files) - 1
		case "TRACK":
			trackStarted, track = true, -1
			if len(out.Tracks) >= maxTracks {
				return Document{}, fmt.Errorf("CUE：TRACK 数量超限")
			}
			if len(f) != 3 {
				issue("invalid_track")
				continue
			}
			n, err := decimal(f[1])
			if err != nil || n < 1 || n > 99 {
				issue("invalid_track_number")
				continue
			}
			if n != int64(len(out.Tracks)+1) {
				issue("nonconsecutive_track")
			}
			if file < 0 {
				issue("track_without_file")
			}
			if !strings.EqualFold(f[2], "AUDIO") {
				issue("unsupported_track_type")
			}
			out.Tracks = append(out.Tracks, DocumentTrack{Number: int(n), RawNumber: f[1], Kind: f[2], File: file, Line: lineNo, Fields: []DocumentField{}, Indexes: []DocumentIndex{}, Gaps: []DocumentGap{}})
			track = len(out.Tracks) - 1
		case "INDEX":
			if track < 0 || file < 0 || len(f) != 3 || len(f[1]) != 2 {
				issue("invalid_index")
				continue
			}
			n, err := decimal(f[1])
			frames, timeErr := cueTime(f[2], 75)
			if err != nil || n > 99 || timeErr != nil {
				issue("invalid_index_time_or_number")
				continue
			}
			indexes := out.Tracks[track].Indexes
			if len(indexes) >= 100 {
				return Document{}, fmt.Errorf("CUE：INDEX 数量超限")
			}
			if len(indexes) == 0 && n > 1 || len(indexes) > 0 && n != int64(indexes[len(indexes)-1].Number+1) {
				issue("nonconsecutive_index")
			}
			out.Tracks[track].Indexes = append(indexes, DocumentIndex{Number: int(n), File: file, Time: f[2], Frames: frames, Line: lineNo})
		case "PREGAP", "POSTGAP":
			if track < 0 || len(f) != 2 {
				issue("invalid_gap")
				continue
			}
			frames, err := cueTime(f[1], 75)
			if err != nil || frames <= 0 {
				issue("invalid_gap_time")
				continue
			}
			if command == "POSTGAP" {
				issue("unsupported_postgap")
			}
			out.Tracks[track].Gaps = append(out.Tracks[track].Gaps, DocumentGap{Kind: command, Time: f[1], Frames: frames, Line: lineNo})
		case "TITLE", "PERFORMER", "SONGWRITER", "CATALOG", "ISRC", "CDTEXTFILE", "FLAGS":
			field(command, rest)
		case "REM":
			if len(f) < 2 {
				issue("invalid_rem")
				continue
			}
			field("REM "+strings.ToUpper(f[1]), strings.TrimSpace(rest[len(f[1]):]))
		default:
			issue("unsupported_command")
		}
	}
	if err := sc.Err(); err != nil {
		return Document{}, fmt.Errorf("CUE：输入行超限：%w", err)
	}
	for _, t := range out.Tracks {
		has01 := false
		for _, idx := range t.Indexes {
			has01 = has01 || idx.Number == 1
		}
		if !has01 {
			out.Issues = append(out.Issues, DocumentIssue{Code: "missing_index_01", Line: t.Line})
		}
	}
	if len(out.Files) == 0 || len(out.Tracks) == 0 {
		out.Issues = append(out.Issues, DocumentIssue{Code: "incomplete_document"})
	}
	return out, nil
}

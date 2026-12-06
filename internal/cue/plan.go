// Package cue 将外部 CUE 与调用方已绑定的音频源转换为精确采样区间。
// 不访问文件系统，不确认发行归属，不改变任何原件。
package cue

import (
	"bufio"
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxSamples = int64(1 << 36)
	maxBytes   = 1 << 20
	maxSources = 100
	maxTracks  = 99
)

// Source 由调用方从已授权的固定内容版本提供，Name 必须精确匹配 FILE。
// Samples 为每声道实际采样数，不能使用 CUE 声明时长。
type Source struct {
	Name                 string
	Samples              int64
	Rate, Bits, Channels int
}

type GapMode int

const (
	AppendGap GapMode = iota
	PrependGap
	OmitGap
)

// Span 使用半开区间；Source=-1 表示声明静音而非原件。
type Span struct {
	Source     int
	Start, End int64
}

type Track struct {
	Number  int
	Spans   []Span
	Samples int64
}

type Index struct {
	Number, Source     int
	Relative, Absolute int64
	Declared           bool
}

// Plan 保留源时间轴、索引和首轨前区间，即使策略不输出对应音频。
// Index.Absolute 包含明确声明的静音，Relative 是物理源内采样位置。
type Plan struct {
	Tracks   []Track
	Hidden   []Span
	Timeline []Span
	Indexes  [][]Index
}

func supported(s Source) bool {
	if s.Bits != 16 && s.Bits != 24 || s.Channels != 2 {
		return false
	}
	switch s.Rate {
	case 44100, 48000, 88200, 96000, 176400, 192000:
		return true
	default:
		return false
	}
}

func safeRef(s string) bool {
	if s == "" || len(s) > 4096 || !utf8.ValidString(s) || strings.Contains(s, ":") || strings.IndexFunc(s, unicode.IsControl) >= 0 {
		return false
	}
	for _, p := range strings.Split(strings.ReplaceAll(s, "\\", "/"), "/") {
		if p == "" || p == "." || p == ".." {
			return false
		}
	}
	return true
}

func decimal(s string) (int64, error) {
	if s == "" || strings.IndexFunc(s, func(r rune) bool { return r < '0' || r > '9' }) >= 0 {
		return 0, fmt.Errorf("无效十进制数字")
	}
	return strconv.ParseInt(s, 10, 64)
}

func cueTime(s string, rate int) (int64, error) {
	fields := strings.Split(s, ":")
	if len(fields) != 3 {
		return 0, fmt.Errorf("无效 CUE 时间")
	}
	var v [3]int64
	for i, x := range fields {
		n, err := decimal(x)
		if err != nil || n > 1000000 {
			return 0, fmt.Errorf("CUE 时间超限")
		}
		v[i] = n
	}
	if v[1] >= 60 || v[2] >= 75 {
		return 0, fmt.Errorf("无效 CUE 秒或帧")
	}
	return ((v[0]*60+v[1])*75 + v[2]) * int64(rate/75), nil
}

func hasIndex01(indexes []Index) bool {
	for _, p := range indexes {
		if p.Number == 1 {
			return true
		}
	}
	return false
}

// BuildPlan 继承阶段0已验证的 CUETools 兼容间隙策略。
// 限定同碟同规格 UTF-8 AUDIO、quoted FILE WAVE；每个 FILE 首索引必须为0。
// PREGAP 仅支持位于当前 FILE 首物理索引之前、当前曲目尚无索引的情形。
func BuildPlan(data string, sources []Source, mode GapMode, showShortHTOA bool) (Plan, error) {
	var out Plan
	bad := func(s string) (Plan, error) { return Plan{}, fmt.Errorf("CUE：%s", s) }
	if len(data) > maxBytes || !utf8.ValidString(data) || strings.ContainsRune(data, 0) || len(sources) == 0 || len(sources) > maxSources || mode < AppendGap || mode > OmitGap {
		return bad("输入无效或超限")
	}
	spec := sources[0]
	if !supported(spec) {
		return bad("不支持的音频规格")
	}
	names := make(map[string]int, len(sources))
	for i, s := range sources {
		if _, exists := names[s.Name]; exists || !safeRef(s.Name) || s.Samples <= 0 || s.Samples >= maxSamples || s.Rate != spec.Rate || s.Bits != spec.Bits || s.Channels != spec.Channels {
			return bad("源重复、无效或规格不一致")
		}
		names[s.Name] = i
	}
	used := make(map[int]bool, len(sources))
	fi := -1
	seen := false
	var total, base int64
	last := int64(-1)
	finish := func() bool {
		if fi < 0 {
			return true
		}
		if !seen || sources[fi].Samples >= maxSamples-total {
			return false
		}
		total += sources[fi].Samples
		return true
	}
	sc := bufio.NewScanner(strings.NewReader(strings.TrimPrefix(data, "\ufeff")))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		f := strings.Fields(line)
		switch strings.ToUpper(f[0]) {
		case "REM", "TITLE", "PERFORMER", "SONGWRITER", "CATALOG", "ISRC", "CDTEXTFILE", "FLAGS":
			// 非采样字段不参与区间规划；尤其 CDTEXTFILE 不是文件访问授权。
		case "FILE":
			if !finish() {
				return bad("空 FILE 或时间轴超限")
			}
			rest := strings.TrimSpace(line[len(f[0]):])
			if !strings.HasPrefix(rest, "\"") {
				return bad("FILE 必须使用引号")
			}
			q := strings.Index(rest[1:], "\"")
			if q < 1 {
				return bad("无效 FILE")
			}
			q++
			name := rest[1:q]
			if strings.ToUpper(strings.TrimSpace(rest[q+1:])) != "WAVE" {
				return bad("不支持的 FILE 类型")
			}
			id, ok := names[name]
			if !ok || used[id] {
				return bad("FILE 未绑定或重复")
			}
			fi, seen, base = id, false, total
			used[id] = true
		case "TRACK":
			if fi < 0 || len(f) != 3 || strings.ToUpper(f[2]) != "AUDIO" || len(out.Indexes) >= maxTracks {
				return bad("不支持的 TRACK")
			}
			n, err := decimal(f[1])
			if err != nil || n != int64(len(out.Indexes)+1) {
				return bad("曲目编号不连续")
			}
			if len(out.Indexes) > 0 && !hasIndex01(out.Indexes[len(out.Indexes)-1]) {
				return bad("缺少 INDEX 01")
			}
			out.Indexes = append(out.Indexes, nil)
		case "PREGAP":
			if fi < 0 || seen || len(out.Indexes) == 0 || len(f) != 2 || len(out.Indexes[len(out.Indexes)-1]) != 0 {
				return bad("PREGAP 与物理索引冲突或位置不支持")
			}
			n, err := cueTime(f[1], spec.Rate)
			if err != nil || n <= 0 || n >= maxSamples-total {
				return bad("无效 PREGAP")
			}
			i := len(out.Indexes) - 1
			out.Indexes[i] = append(out.Indexes[i], Index{Number: 0, Source: -1, Absolute: total, Declared: true})
			out.Timeline = append(out.Timeline, Span{-1, 0, n})
			last = total
			total += n
			base = total
		case "POSTGAP":
			return bad("暂不支持 POSTGAP 自动分轨")
		case "INDEX":
			if fi < 0 || len(out.Indexes) == 0 || len(f) != 3 || len(f[1]) != 2 {
				return bad("无效 INDEX")
			}
			n, err := decimal(f[1])
			if err != nil || n > 99 {
				return bad("无效 INDEX 编号")
			}
			pos, err := cueTime(f[2], spec.Rate)
			if err != nil || pos >= sources[fi].Samples || pos >= maxSamples-base {
				return bad("索引超出实际采样或时间轴")
			}
			if !seen {
				if pos != 0 {
					return bad("FILE 首物理索引必须为0")
				}
				out.Timeline = append(out.Timeline, Span{fi, 0, sources[fi].Samples})
				seen = true
			}
			i := len(out.Indexes) - 1
			points := out.Indexes[i]
			if len(points) == 0 {
				if n > 1 {
					return bad("缺少 INDEX 01")
				}
			} else if n != int64(points[len(points)-1].Number+1) {
				return bad("索引编号不连续")
			}
			at := base + pos
			if at < last || len(points) > 0 && at == last && n != 1 {
				return bad("索引时间乱序")
			}
			last = at
			out.Indexes[i] = append(points, Index{int(n), fi, pos, at, false})
		default:
			return bad("不支持的命令")
		}
	}
	if err := sc.Err(); err != nil {
		return bad("输入行超限")
	}
	if !finish() || len(out.Indexes) == 0 || len(used) != len(sources) {
		return bad("FILE 或曲目不完整")
	}
	start0, start1 := make([]int64, len(out.Indexes)), make([]int64, len(out.Indexes))
	for i, indexes := range out.Indexes {
		if !hasIndex01(indexes) {
			return bad("缺少 INDEX 01")
		}
		start0[i] = indexes[0].Absolute
		for _, p := range indexes {
			if p.Number == 1 {
				start1[i] = p.Absolute
			}
		}
		if i > 0 && start0[i] <= start1[i-1] || i+1 == len(out.Indexes) && start1[i] >= total {
			return bad("空曲目或区间冲突")
		}
	}
	if start0[0] != 0 {
		return bad("首段采样未被描述")
	}
	slice := func(a, b int64) []Span {
		var spans []Span
		var at int64
		for _, s := range out.Timeline {
			n := s.End - s.Start
			lo, hi := max(a, at), min(b, at+n)
			if hi > lo {
				spans = append(spans, Span{s.Source, s.Start + lo - at, s.Start + hi - at})
			}
			at += n
		}
		return spans
	}
	// 仅实际原件采样属于 HTOA，声明静音不冒充隐藏音轨。
	out.Hidden = slice(0, start1[0])
	var real int64
	for _, s := range out.Hidden {
		if s.Source >= 0 {
			real += s.End - s.Start
		}
	}
	if mode == AppendGap && real > 0 && (showShortHTOA || real > 5*int64(spec.Rate)) {
		out.Tracks = append(out.Tracks, Track{0, out.Hidden, start1[0]})
	}
	for i := range out.Indexes {
		a, b := start1[i], total
		if mode == PrependGap {
			a = start0[i]
		}
		if i+1 < len(start1) {
			b = start1[i+1]
			if mode != AppendGap {
				b = start0[i+1]
			}
		}
		if b <= a {
			return bad("输出曲目为空")
		}
		out.Tracks = append(out.Tracks, Track{i + 1, slice(a, b), b - a})
	}
	return out, nil
}

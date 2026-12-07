package archive

import (
	"strconv"
	"strings"

	"github.com/sunxu/discavium/internal/discogs"
	"github.com/sunxu/discavium/internal/externalid"
	"github.com/sunxu/discavium/internal/musicbrainz"
)

// 只比较明确选中的外部碟与一个 CUE 采样计划，不推断发行身份或物理归属。
// Discogs 原位置并非全局 Track ID，非简单数字位置及层级不进行猜测或展开。
type CUEExternalTrackEvidence struct {
	CUENumber     int    `json:"cue_number,omitempty"`
	ExternalRow   int    `json:"external_row,omitempty"`
	RawPosition   string `json:"raw_position,omitempty"`
	ExternalKind  string `json:"external_kind,omitempty"`
	ChildRows     int    `json:"child_rows,omitempty"`
	ExternalID    string `json:"external_track_id,omitempty"`
	ExternalTitle string `json:"external_title,omitempty"`
	CUETitle      string `json:"cue_title,omitempty"`
	Samples       int64  `json:"samples,omitempty"`
	Rate          int    `json:"rate,omitempty"`
	DurationMS    *int64 `json:"external_duration_ms,omitempty"`
	PrecisionMS   int64  `json:"external_precision_ms,omitempty"`
	PositionState string `json:"position_state"`
	TitleState    string `json:"title_state"`
	DurationState string `json:"duration_state"`
}

type CUEExternalComparison struct {
	PreviewToken    string                     `json:"preview_token,omitempty"`
	FetchedAt       string                     `json:"fetched_at,omitempty"`
	Release         externalid.Key             `json:"release"`
	MediumPosition  *int                       `json:"medium_position,omitempty"`
	ComparisonScope string                     `json:"comparison_scope"`
	StructureState  string                     `json:"structure_state"`
	Rows            []CUEExternalTrackEvidence `json:"rows"`
}

type externalTrackEvidence struct {
	number    int
	row       CUEExternalTrackEvidence
	ambiguous bool
}

// MusicBrainz：只接受明确选中的碟号；缺失或重复碟号不能以数组顺序代替。
// 仅在完整返回的选中碟内比较位置，不以录音长度冒充 Track 长度。
func compareCUEMusicBrainz(p CUERegistrationProposal, r musicbrainz.Release, medium int) (CUEExternalComparison, error) {
	if !r.ValidCore() || medium <= 0 {
		return CUEExternalComparison{}, ErrInvalidReleaseData
	}
	out := CUEExternalComparison{Release: externalid.Key{Namespace: externalid.MusicBrainz, ObjectType: externalid.Release, ExternalID: r.ID}, MediumPosition: &medium, ComparisonScope: "selected_musicbrainz_medium"}
	var selected *musicbrainz.Medium
	for i := range r.Media {
		m := &r.Media[i]
		if m.Position != nil && *m.Position == medium {
			if selected != nil {
				return CUEExternalComparison{}, ErrReleaseConflict
			}
			selected = m
		}
	}
	if selected == nil {
		return CUEExternalComparison{}, ErrReleaseConflict
	}
	complete := selected.TrackCount != nil && *selected.TrackCount > 0 && *selected.TrackCount == len(selected.Tracks) && (selected.TrackOffset == nil || *selected.TrackOffset == 0)
	rows := make([]externalTrackEvidence, 0, len(selected.Tracks))
	for i, t := range selected.Tracks {
		row := CUEExternalTrackEvidence{ExternalRow: i + 1, ExternalID: t.ID, DurationMS: t.Length, PrecisionMS: 1}
		if t.Number != nil {
			row.RawPosition = *t.Number
		}
		if t.Title != nil {
			row.ExternalTitle = *t.Title
		}
		n := 0
		if t.Position != nil {
			n = *t.Position
		}
		if n < 1 || selected.TrackCount == nil || n > *selected.TrackCount {
			complete = false
		}
		rows = append(rows, externalTrackEvidence{number: n, row: row})
	}
	return compareCUEExternalRows(p, out, rows, complete), nil
}

// Discogs：只处理合成白名单响应，无网络或持久化入口。
// 必须由调用方明确选择整个简单数字列表作为单一 CUE 的比较对象。
// 不从位置推断碟数，不处理 A1/CD1-1/层级曲目，不将未知当缺轨。
func compareCUEDiscogs(p CUERegistrationProposal, raw []byte) (CUEExternalComparison, error) {
	r, err := discogs.ParseRelease(raw)
	if err != nil {
		return CUEExternalComparison{}, err
	}
	out := CUEExternalComparison{Release: externalid.Key{Namespace: externalid.Discogs, ObjectType: externalid.Release, ExternalID: strconv.FormatInt(r.ID, 10)}, ComparisonScope: "explicit_discogs_returned_list"}
	rows := make([]externalTrackEvidence, 0, len(r.Tracklist))
	complete := len(r.Tracklist) > 0
	for i, t := range r.Tracklist {
		row := CUEExternalTrackEvidence{ExternalRow: i + 1, RawPosition: t.Position, ExternalTitle: t.Title, PrecisionMS: 1000, ExternalKind: t.Type, ChildRows: len(t.SubTracks)}
		if d, ok := t.DurationSeconds(); ok {
			ms := d * 1000
			row.DurationMS = &ms
		}
		n, e := strconv.Atoi(t.Position)
		ambiguous := t.Type != "track" || len(t.SubTracks) > 0 || e != nil || n <= 0 || n > 500 || strconv.Itoa(n) != t.Position
		if ambiguous {
			n, complete = 0, false
		}
		rows = append(rows, externalTrackEvidence{number: n, row: row, ambiguous: ambiguous})
	}
	// 简单数字列表也仅是返回位置证据；不证明 Discogs 已描述完整发行。
	return compareCUEExternalRows(p, out, rows, complete), nil
}

func compareCUEExternalRows(p CUERegistrationProposal, out CUEExternalComparison, external []externalTrackEvidence, complete bool) CUEExternalComparison {
	out.Rows = []CUEExternalTrackEvidence{}
	out.StructureState = "partial_or_unknown"
	cueCounts, extCounts := map[int]int{}, map[int]int{}
	for _, t := range p.Preview.Tracks {
		cueCounts[t.Number]++
	}
	for _, t := range external {
		if t.number > 0 {
			extCounts[t.number]++
		}
	}
	for n, count := range extCounts {
		if count != 1 || n > len(external) {
			complete = false
		}
	}
	localComplete := len(p.Preview.Tracks) > 0
	for n, count := range cueCounts {
		if n <= 0 || count != 1 || n > len(p.Preview.Tracks) {
			localComplete = false
		}
	}
	// 保留外部原始行号、位置及未展开的层级标记；只为唯一位置建立比较，不自动选择确认关系。
	matched := map[int]bool{}
	allEqual := complete && localComplete && len(external) == len(p.Preview.Tracks)
	for _, t := range p.Preview.Tracks {
		row := CUEExternalTrackEvidence{CUENumber: t.Number, PositionState: "unknown", TitleState: "unknown", DurationState: "unknown"}
		for _, raw := range p.Document.Tracks {
			if raw.Number == t.Number {
				if title := uniqueCUEField(raw.Fields, "TITLE"); title != nil {
					row.CUETitle = *title
				}
				break
			}
		}
		if t.Confirmable && t.Samples > 0 && t.Samples < 1<<36 && p.Preview.Rate > 0 && p.Preview.Rate <= 655350 {
			row.Samples, row.Rate = t.Samples, p.Preview.Rate
		}
		switch {
		case t.Number <= 0 || cueCounts[t.Number] != 1 || extCounts[t.Number] > 1:
			row.PositionState = "ambiguous"
		case extCounts[t.Number] == 1:
			for i, e := range external {
				if e.number != t.Number {
					continue
				}
				matched[i] = true
				row.ExternalRow, row.RawPosition, row.ExternalID, row.ExternalTitle = e.row.ExternalRow, e.row.RawPosition, e.row.ExternalID, e.row.ExternalTitle
				row.DurationMS, row.PrecisionMS = e.row.DurationMS, e.row.PrecisionMS
				row.ExternalKind, row.ChildRows = e.row.ExternalKind, e.row.ChildRows
				row.PositionState = "position_equal"
				row.TitleState = compareCUEExternalTitle(row.CUETitle, row.ExternalTitle)
				if row.Samples > 0 && row.DurationMS != nil {
					// 比较采样精确值的毫秒表达与外部来源精度，不把近似时长当同录音。
					local := (row.Samples*1000 + int64(row.Rate)/2) / int64(row.Rate)
					delta := local - *row.DurationMS
					if delta < 0 {
						delta = -delta
					}
					row.DurationState = "different"
					if delta == 0 {
						row.DurationState = "equal_at_reported_precision"
					} else if delta <= row.PrecisionMS {
						row.DurationState = "within_source_precision"
					}
				}
				break
			}
		case complete:
			row.PositionState = "position_absent"
		}
		allEqual = allEqual && row.PositionState == "position_equal"
		out.Rows = append(out.Rows, row)
	}
	for i, e := range external {
		if matched[i] {
			continue
		}
		row := e.row
		row.PositionState, row.TitleState, row.DurationState = "unknown", "not_compared", "not_compared"
		if e.ambiguous || e.number > 0 && (extCounts[e.number] > 1 || cueCounts[e.number] > 1) {
			row.PositionState = "ambiguous"
		} else if e.number > 0 && localComplete && cueCounts[e.number] == 0 {
			row.PositionState = "cue_position_absent"
		}
		out.Rows = append(out.Rows, row)
	}
	if allEqual {
		out.StructureState = "positions_equal"
	}
	return out
}

func compareCUEExternalTitle(left, right string) string {
	if strings.TrimSpace(left) == "" || strings.TrimSpace(right) == "" {
		return "unknown"
	}
	if strings.EqualFold(strings.TrimSpace(left), strings.TrimSpace(right)) {
		return "equal"
	}
	return "different"
}

type CUEMusicBrainzComparisonRequest struct {
	Preview        CUEPreviewRequest `json:"preview"`
	Token          string            `json:"token"`
	ReleaseMBID    string            `json:"release_mbid"`
	MediumPosition int               `json:"medium_position"`
}

// 仅使用服务端重新得到的预览和现有会话详情，不是确认/采用接口。
func CompareReviewedCUEMusicBrainz(p CUERegistrationProposal, input CUEMusicBrainzComparisonRequest, source musicbrainz.SourceResult[musicbrainz.Release]) (CUEExternalComparison, error) {
	if input.Token == "" || p.Preview.Token != input.Token || source.Value.ID != input.ReleaseMBID {
		return CUEExternalComparison{}, ErrReleaseConflict
	}
	out, err := compareCUEMusicBrainz(p, source.Value, input.MediumPosition)
	if err != nil {
		return CUEExternalComparison{}, err
	}
	out.PreviewToken, out.FetchedAt = p.Preview.Token, source.FetchedAt
	return out, nil
}

package musicbrainz

import (
	"strings"
	"unicode"
)

// 仅白名单核心字段可进入类型化结果；未知 JSON 键不会被保存。
// 搜索分数只存在临时搜索结果，不属于详情或未来采用凭据。
type SearchResult struct {
	Count    *int            `json:"count"`
	Offset   *int            `json:"offset"`
	Releases []SearchRelease `json:"releases"`
}

type SearchRelease struct {
	Release
	Score *int `json:"score,omitempty"`
}

type Artist struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type Credit struct {
	Name       *string `json:"name"`
	JoinPhrase *string `json:"joinphrase"`
	Artist     Artist  `json:"artist"`
}

type ReleaseGroup struct {
	ID             string   `json:"id"`
	Title          string   `json:"title"`
	PrimaryType    *string  `json:"primary-type"`
	SecondaryTypes []string `json:"secondary-types"`
}

type Label struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type LabelInfo struct {
	CatalogNumber *string `json:"catalog-number"`
	Label         *Label  `json:"label"`
}

type Recording struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Length *int64 `json:"length"`
}

type Track struct {
	ID           string     `json:"id"`
	Position     *int       `json:"position"`
	Number       *string    `json:"number"`
	Title        *string    `json:"title"`
	Length       *int64     `json:"length"`
	ArtistCredit []Credit   `json:"artist-credit"`
	Recording    *Recording `json:"recording"`
}

type Medium struct {
	Position    *int    `json:"position"`
	Format      *string `json:"format"`
	TrackCount  *int    `json:"track-count"`
	TrackOffset *int    `json:"track-offset"`
	Tracks      []Track `json:"tracks"`
}

type Release struct {
	ID             string        `json:"id"`
	Title          string        `json:"title"`
	Status         *string       `json:"status"`
	Date           *string       `json:"date"`
	Country        *string       `json:"country"`
	Barcode        *string       `json:"barcode"`
	Disambiguation *string       `json:"disambiguation"`
	ArtistCredit   []Credit      `json:"artist-credit"`
	ReleaseGroup   *ReleaseGroup `json:"release-group"`
	LabelInfo      []LabelInfo   `json:"label-info"`
	Media          []Medium      `json:"media"`
}

func optionalText(v *string) bool {
	return v == nil || *v == "" || validText(*v, 4096)
}

func validCredits(v []Credit) bool {
	if len(v) > 100 {
		return false
	}
	for _, c := range v {
		if !validID(c.Artist.ID) || !validText(c.Artist.Name, 4096) || !optionalText(c.Name) || c.JoinPhrase != nil && (len(*c.JoinPhrase) > 4096 || strings.ContainsFunc(*c.JoinPhrase, unicode.IsControl)) {
			return false
		}
	}
	return true
}

func positive(v *int) bool    { return v == nil || *v > 0 }
func nonnegative(v *int) bool { return v == nil || *v >= 0 }
func duration(v *int64) bool  { return v == nil || *v >= 0 }

// ValidCore 校验可信客户端解析后的核心字段；持久化入口复用同一边界。
func (r Release) ValidCore() bool { return validRelease(r) }

func validRelease(r Release) bool {
	if !validID(r.ID) || !validText(r.Title, 4096) || !validCredits(r.ArtistCredit) || len(r.Media) > 50 || len(r.LabelInfo) > 100 {
		return false
	}
	for _, v := range []*string{r.Status, r.Date, r.Country, r.Barcode, r.Disambiguation} {
		if !optionalText(v) {
			return false
		}
	}
	if g := r.ReleaseGroup; g != nil {
		if !validID(g.ID) || !validText(g.Title, 4096) || !optionalText(g.PrimaryType) || len(g.SecondaryTypes) > 100 {
			return false
		}
		for _, v := range g.SecondaryTypes {
			if !validText(v, 4096) {
				return false
			}
		}
	}
	for _, label := range r.LabelInfo {
		if !optionalText(label.CatalogNumber) || label.Label != nil && (!validID(label.Label.ID) || !validText(label.Label.Name, 4096)) {
			return false
		}
	}
	count := 0
	ids := map[string]bool{}
	for _, m := range r.Media {
		count += len(m.Tracks)
		if count > 500 || !positive(m.Position) || !optionalText(m.Format) || !nonnegative(m.TrackCount) || !nonnegative(m.TrackOffset) {
			return false
		}
		if m.TrackCount != nil && (len(m.Tracks) > *m.TrackCount || m.TrackOffset != nil && *m.TrackOffset > *m.TrackCount-len(m.Tracks)) {
			return false
		}
		for _, t := range m.Tracks {
			if !validID(t.ID) || ids[t.ID] || !positive(t.Position) || !optionalText(t.Number) || !optionalText(t.Title) || !duration(t.Length) || !validCredits(t.ArtistCredit) {
				return false
			}
			ids[t.ID] = true
			if v := t.Recording; v != nil && (!validID(v.ID) || !validText(v.Title, 4096) || !duration(v.Length)) {
				return false
			}
		}
	}
	return true
}

// StructureState 仅指已返回的碟轨结构，不推断音频、收藏或发行身份。
// 缺失、分页或重复位置明确标为 partial_or_unknown。
func (r Release) StructureState() string {
	if len(r.Media) == 0 {
		return "partial_or_unknown"
	}
	discs := map[int]bool{}
	for _, m := range r.Media {
		if m.Position == nil || discs[*m.Position] || m.TrackCount == nil || *m.TrackCount == 0 || m.Tracks == nil || len(m.Tracks) != *m.TrackCount || m.TrackOffset != nil && *m.TrackOffset != 0 {
			return "partial_or_unknown"
		}
		discs[*m.Position] = true
		positions := map[int]bool{}
		for _, t := range m.Tracks {
			if t.Position == nil || *t.Position < 1 || *t.Position > *m.TrackCount || positions[*t.Position] || t.Recording == nil {
				return "partial_or_unknown"
			}
			positions[*t.Position] = true
		}
	}
	return "returned_positions_complete"
}

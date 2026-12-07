// Package discogs 仅处理核心音乐文字资料的有界合成响应；不联网或持久化。
package discogs

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"unicode"

	"github.com/sunxu/discavium/internal/externalid"
)

const (
	MaxResponseBytes = 2 << 20
	maxRows          = 500
	maxDepth         = 4
	maxCredits       = 100
	maxText          = 4096
)

// Credit 保留来源署名、别名、连接词和角色，不按姓名合并身份。
type Credit struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	ANV  string `json:"anv"`
	Join string `json:"join"`
	Role string `json:"role"`
}

type Label struct {
	Name      string `json:"name"`
	CatalogNo string `json:"catno"`
}

type Track struct {
	Type      string   `json:"type_"`
	Position  string   `json:"position"`
	Title     string   `json:"title"`
	Duration  string   `json:"duration"`
	Artists   []Credit `json:"artists"`
	Extra     []Credit `json:"extraartists"`
	SubTracks []Track  `json:"sub_tracks"`
}

type Release struct {
	ID        int64    `json:"id"`
	MasterID  int64    `json:"master_id"`
	Title     string   `json:"title"`
	Released  string   `json:"released"`
	Year      int      `json:"year"`
	Country   string   `json:"country"`
	Artists   []Credit `json:"artists"`
	Extra     []Credit `json:"extraartists"`
	Labels    []Label  `json:"labels"`
	Tracklist []Track  `json:"tracklist"`
}

// ParseRelease 只返回明确的白名单字段；缺失、层级和原始位置仍是来源证据。
// 合成响应的可解析性不表示资料可永久采用、发行身份已确认或音轨完整。
func ParseRelease(raw []byte) (Release, error) {
	var r Release
	if len(raw) == 0 || len(raw) > MaxResponseBytes {
		return r, errors.New("Discogs 响应长度超限")
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return Release{}, errors.New("Discogs 核心响应格式无效")
	}
	if !validID(externalid.Release, r.ID) || r.MasterID < 0 ||
		r.MasterID > 0 && !validID(externalid.Master, r.MasterID) ||
		strings.TrimSpace(r.Title) == "" || !validText(r.Title, r.Released, r.Country) ||
		r.Year < 0 || r.Year > 9999 || len(r.Labels) > maxCredits ||
		!validCredits(r.Artists) || !validCredits(r.Extra) {
		return Release{}, errors.New("Discogs 核心发行资料无效")
	}
	for _, label := range r.Labels {
		if !validText(label.Name, label.CatalogNo) {
			return Release{}, errors.New("Discogs 厂牌资料无效")
		}
	}
	count := 0
	if !validTracks(r.Tracklist, 1, &count) {
		return Release{}, errors.New("Discogs 曲目层级或资料无效")
	}
	return r, nil
}

func validID(kind externalid.ObjectType, id int64) bool {
	return (externalid.Key{Namespace: externalid.Discogs, ObjectType: kind, ExternalID: strconv.FormatInt(id, 10)}).Valid()
}

func validText(values ...string) bool {
	for _, value := range values {
		if len(value) > maxText || strings.ContainsFunc(value, unicode.IsControl) {
			return false
		}
	}
	return true
}

func validCredits(credits []Credit) bool {
	if len(credits) > maxCredits {
		return false
	}
	for _, c := range credits {
		if !validID(externalid.Artist, c.ID) || strings.TrimSpace(c.Name) == "" || !validText(c.Name, c.ANV, c.Join, c.Role) {
			return false
		}
	}
	return true
}

func validTracks(tracks []Track, depth int, count *int) bool {
	if len(tracks) == 0 {
		return true
	}
	if depth > maxDepth || len(tracks) > maxRows-*count {
		return false
	}
	*count += len(tracks)
	for _, t := range tracks {
		switch t.Type {
		case "track", "heading", "index":
		default:
			return false
		}
		if !validText(t.Position, t.Title, t.Duration) || !validCredits(t.Artists) ||
			!validCredits(t.Extra) || !validTracks(t.SubTracks, depth+1, count) {
			return false
		}
	}
	return true
}

// DurationSeconds 仅解释明确 M:SS 或 H:MM:SS；不确定值保留原文并返回未知。
func (t Track) DurationSeconds() (int64, bool) {
	parts := strings.Split(t.Duration, ":")
	if len(parts) != 2 && len(parts) != 3 {
		return 0, false
	}
	var seconds int64
	for i, part := range parts {
		if len(part) == 0 || len(part) > 6 || i > 0 && len(part) != 2 {
			return 0, false
		}
		for _, c := range part {
			if c < '0' || c > '9' {
				return 0, false
			}
		}
		v, err := strconv.ParseInt(part, 10, 64)
		if err != nil || i > 0 && v >= 60 {
			return 0, false
		}
		seconds = seconds*60 + v
	}
	return seconds, true
}

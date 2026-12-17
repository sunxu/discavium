package musicbrainz

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"strconv"
	"time"
)

type CatalogReleaseGroup struct {
	ReleaseGroup
	FirstReleaseDate *string  `json:"first-release-date"`
	ArtistCredit     []Credit `json:"artist-credit"`
	OfficialEvidence bool     `json:"official_evidence"`
}

type ArtistDirectory struct {
	ArtistID string                `json:"artist_id"`
	Groups   []CatalogReleaseGroup `json:"groups"`
}

type groupBrowsePage struct {
	Count  *int                  `json:"release-group-count"`
	Offset *int                  `json:"release-group-offset"`
	Groups []CatalogReleaseGroup `json:"release-groups"`
}

const directoryPageSize = 100
const maxDirectoryGroups = 10000
const maxDirectoryBytes = 8 << 20

func (g CatalogReleaseGroup) validForArtist(artistID string) bool {
	if !validID(g.ID) || !validText(g.Title, 4096) || !optionalText(g.PrimaryType) || !optionalText(g.FirstReleaseDate) ||
		len(g.SecondaryTypes) > 100 || !validCredits(g.ArtistCredit) {
		return false
	}
	for _, typ := range g.SecondaryTypes {
		if !validText(typ, 4096) {
			return false
		}
	}
	// 源未提供署名、或实际署名不含请求身份时，不猜测目录归属。
	for _, credit := range g.ArtistCredit {
		if credit.Artist.ID == artistID {
			return true
		}
	}
	return false
}

func (d ArtistDirectory) ValidCore() bool {
	if !validID(d.ArtistID) || d.Groups == nil || len(d.Groups) > maxDirectoryGroups {
		return false
	}
	seen := make(map[string]bool, len(d.Groups))
	for _, g := range d.Groups {
		if !g.validForArtist(d.ArtistID) || seen[g.ID] {
			return false
		}
		seen[g.ID] = true
	}
	return true
}

// 完整分页才交付可信目录。任何失败、重复、总数或页偏移变化均没有可确认快照。
// 不从 release-group 主类型推断发行正式性；具体版本与轨清单不在此处获取。
func (c *Client) BrowseArtistDirectory(ctx context.Context, id string) (ArtistDirectory, error) {
	if !validID(id) {
		return ArtistDirectory{}, &Error{Kind: Invalid}
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	result := ArtistDirectory{ArtistID: id, Groups: make([]CatalogReleaseGroup, 0)}
	count := -1
	bytes := 0
	seen := make(map[string]bool)
	for {
		offset := len(result.Groups)
		q := url.Values{"fmt": {"json"}, "artist": {id}, "inc": {"artist-credits"}, "release-group-status": {"all"}, "limit": {strconv.Itoa(directoryPageSize)}, "offset": {strconv.Itoa(offset)}}
		var page groupBrowsePage
		if err := c.get(ctx, endpoint+"release-group?"+q.Encode(), &page); err != nil {
			return ArtistDirectory{}, err
		}
		if page.Count == nil || *page.Count < 0 || *page.Count > maxDirectoryGroups || page.Offset == nil || *page.Offset != offset || page.Groups == nil || len(page.Groups) > directoryPageSize {
			return ArtistDirectory{}, &Error{Kind: Malformed}
		}
		if count < 0 {
			count = *page.Count
		}
		if *page.Count != count || len(page.Groups) > count-offset || (len(page.Groups) == 0 && offset < count) {
			return ArtistDirectory{}, &Error{Kind: Malformed}
		}
		for _, group := range page.Groups {
			group.OfficialEvidence = false // 来源组类型或未经约定的字段不能证明正式发行。
			if !group.validForArtist(id) || seen[group.ID] {
				return ArtistDirectory{}, &Error{Kind: Malformed}
			}
			raw, err := json.Marshal(group)
			if err != nil {
				return ArtistDirectory{}, &Error{Kind: Malformed}
			}
			bytes += len(raw) + 1
			if bytes > maxDirectoryBytes {
				return ArtistDirectory{}, &Error{Kind: Malformed}
			}
			seen[group.ID] = true
			result.Groups = append(result.Groups, group)
		}
		if len(result.Groups) == count {
			break
		}
	}
	// 独立的官方状态检索以发行组索引中任一发行的状态为依据。
	// 仅采用与完整目录交集的正向证据；不把搜索中缺失的组推断为非正式。
	if len(result.Groups) > 0 {
		official, err := c.officialArtistGroups(ctx, id)
		if err != nil {
			return ArtistDirectory{}, err
		}
		for i := range result.Groups {
			result.Groups[i].OfficialEvidence = official[result.Groups[i].ID]
		}
	}
	return result, nil

}

// MusicBrainz release-group search 的 status 字段是组内任一发行的状态；
// browse 的 release-group-status=website-default 不是 official 的等价过滤。
func (c *Client) officialArtistGroups(ctx context.Context, id string) (map[string]bool, error) {
	result := map[string]bool{}
	count := -1
	for {
		offset := len(result)
		q := url.Values{"fmt": {"json"}, "query": {"arid:" + id + " AND status:official"}, "limit": {strconv.Itoa(directoryPageSize)}, "offset": {strconv.Itoa(offset)}}
		var page struct {
			Count  *int `json:"count"`
			Offset *int `json:"offset"`
			Groups []struct {
				ID string `json:"id"`
			} `json:"release-groups"`
		}
		if err := c.get(ctx, endpoint+"release-group?"+q.Encode(), &page); err != nil {
			return nil, err
		}
		if page.Count == nil || *page.Count < 0 || *page.Count > maxDirectoryGroups || page.Offset == nil || *page.Offset != offset || page.Groups == nil || len(page.Groups) > directoryPageSize {
			return nil, &Error{Kind: Malformed}
		}
		if count < 0 {
			count = *page.Count
		}
		if *page.Count != count || len(page.Groups) > count-offset || len(page.Groups) == 0 && offset < count {
			return nil, &Error{Kind: Malformed}
		}
		for _, g := range page.Groups {
			if !validID(g.ID) || result[g.ID] {
				return nil, &Error{Kind: Malformed}
			}
			result[g.ID] = true
		}
		if len(result) == count {
			return result, nil
		}
	}
}

type directoryQueryClient interface {
	BrowseArtistDirectory(context.Context, string) (ArtistDirectory, error)
}

type DirectoryPreviewSource struct {
	Token    string                        `json:"token"`
	Snapshot SourceResult[ArtistDirectory] `json:"snapshot"`
}

// 每次用户主动更新均重新获取；令牌只用于访问当前会话可信的完整冻结快照。
func (s *Service) FetchArtistDirectory(ctx context.Context, id string) (DirectoryPreviewSource, error) {
	if !validID(id) {
		return DirectoryPreviewSource{}, &Error{Kind: Invalid}
	}
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return DirectoryPreviewSource{}, &Error{Kind: Unavailable}
	}
	token := hex.EncodeToString(raw)
	out, err := load(ctx, s, "artist-directory:"+token, func(ctx context.Context, client queryClient) (ArtistDirectory, time.Duration, error) {
		c, ok := client.(directoryQueryClient)
		if !ok {
			return ArtistDirectory{}, 0, &Error{Kind: Unavailable}
		}
		value, err := c.BrowseArtistDirectory(ctx, id)
		if err == nil && !value.ValidCore() {
			return ArtistDirectory{}, 0, &Error{Kind: Malformed}
		}
		return value, detailTTL, err
	})
	if err != nil {
		return DirectoryPreviewSource{}, err
	}
	return DirectoryPreviewSource{Token: token, Snapshot: out}, nil
}

func (s *Service) WithCachedArtistDirectory(ctx context.Context, token string, use func(SourceResult[ArtistDirectory]) error) error {
	if len(token) != 32 {
		return &Error{Kind: Invalid}
	}
	if _, err := hex.DecodeString(token); err != nil {
		return &Error{Kind: Invalid}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if ctx.Err() != nil {
		return &Error{Kind: Canceled}
	}
	if s.client == nil {
		return &Error{Kind: Disabled}
	}
	s.prune(s.now())
	entry, ok := s.entries["artist-directory:"+token]
	if !ok {
		return &Error{Kind: Review}
	}
	var out SourceResult[ArtistDirectory]
	if err := json.Unmarshal(entry.raw, &out.Value); err != nil || !out.Value.ValidCore() {
		return &Error{Kind: Malformed}
	}
	out.FetchedAt, out.Cached = entry.fetched.UTC().Format(time.RFC3339Nano), true
	return use(out)
}

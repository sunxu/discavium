package musicbrainz

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// CatalogArtist 白名单仅包含用于识别和消歧的 MusicBrainz 核心资料。
type CatalogArtist struct {
	ID             string          `json:"id"`
	Name           string          `json:"name"`
	SortName       string          `json:"sort-name"`
	Disambiguation string          `json:"disambiguation"`
	Country        string          `json:"country"`
	Type           string          `json:"type"`
	LifeSpan       *ArtistLifeSpan `json:"life-span"`
	Aliases        []ArtistAlias   `json:"aliases"`
}

type ArtistLifeSpan struct {
	Begin *string `json:"begin"`
	End   *string `json:"end"`
	Ended *bool   `json:"ended"`
}

type ArtistAlias struct {
	Name     string  `json:"name"`
	SortName string  `json:"sort-name"`
	Locale   *string `json:"locale"`
}

func optionalCatalogText(v string) bool { return v == "" || validText(v, 4096) }

func (a CatalogArtist) ValidCore() bool {
	if !validID(a.ID) || !validText(a.Name, 4096) || !optionalCatalogText(a.SortName) || !optionalCatalogText(a.Disambiguation) ||
		!optionalCatalogText(a.Country) || !optionalCatalogText(a.Type) || len(a.Aliases) > 500 {
		return false
	}
	if a.LifeSpan != nil && (!optionalText(a.LifeSpan.Begin) || !optionalText(a.LifeSpan.End)) {
		return false
	}
	for _, alias := range a.Aliases {
		if !validText(alias.Name, 4096) || !optionalCatalogText(alias.SortName) || !optionalText(alias.Locale) {
			return false
		}
	}
	return true
}

type ArtistSearchQuery struct {
	Name   string `json:"name"`
	Offset int    `json:"offset"`
}

type ArtistSearchCandidate struct {
	CatalogArtist
	Score *int `json:"score,omitempty"`
}

type ArtistSearchResult struct {
	Count   *int                    `json:"count"`
	Offset  *int                    `json:"offset"`
	Artists []ArtistSearchCandidate `json:"artists"`
}

func artistSearchURL(q ArtistSearchQuery) (string, error) {
	q.Name = strings.TrimSpace(q.Name)
	if !validText(q.Name, 256) || q.Offset < 0 || q.Offset > 1000 {
		return "", &Error{Kind: Invalid}
	}
	v := url.Values{"fmt": {"json"}, "query": {"artist:" + lucene(q.Name)}, "limit": {"20"}, "offset": {strconv.Itoa(q.Offset)}}
	return endpoint + "artist?" + v.Encode(), nil
}

func (c *Client) SearchArtists(ctx context.Context, q ArtistSearchQuery) (ArtistSearchResult, error) {
	var out ArtistSearchResult
	target, err := artistSearchURL(q)
	if err != nil {
		return out, err
	}
	if err = c.get(ctx, target, &out); err != nil {
		return ArtistSearchResult{}, err
	}
	if out.Count == nil || *out.Count < 0 || out.Offset == nil || *out.Offset != q.Offset || out.Artists == nil || len(out.Artists) > 20 ||
		(len(out.Artists) > 0 && *out.Count < q.Offset+len(out.Artists)) {
		return ArtistSearchResult{}, &Error{Kind: Malformed}
	}
	seen := make(map[string]bool)
	for _, a := range out.Artists {
		if !a.ValidCore() || seen[a.ID] || a.Score != nil && (*a.Score < 0 || *a.Score > 100) {
			return ArtistSearchResult{}, &Error{Kind: Malformed}
		}
		seen[a.ID] = true
	}
	return out, nil
}

func (c *Client) LookupArtist(ctx context.Context, id string) (CatalogArtist, error) {
	var out CatalogArtist
	if !validID(id) {
		return out, &Error{Kind: Invalid}
	}
	q := url.Values{"fmt": {"json"}, "inc": {"aliases"}}
	if err := c.get(ctx, endpoint+"artist/"+id+"?"+q.Encode(), &out); err != nil {
		return CatalogArtist{}, err
	}
	if out.ID != id || !out.ValidCore() {
		return CatalogArtist{}, &Error{Kind: Malformed}
	}
	return out, nil
}

type artistQueryClient interface {
	SearchArtists(context.Context, ArtistSearchQuery) (ArtistSearchResult, error)
	LookupArtist(context.Context, string) (CatalogArtist, error)
}

func (s *Service) SearchArtists(ctx context.Context, q ArtistSearchQuery) (SourceResult[ArtistSearchResult], error) {
	key, err := artistSearchURL(q)
	if err != nil {
		return SourceResult[ArtistSearchResult]{}, err
	}
	return load(ctx, s, key, func(ctx context.Context, client queryClient) (ArtistSearchResult, time.Duration, error) {
		c, ok := client.(artistQueryClient)
		if !ok {
			return ArtistSearchResult{}, 0, &Error{Kind: Unavailable}
		}
		out, err := c.SearchArtists(ctx, q)
		ttl := searchTTL
		if len(out.Artists) == 0 {
			ttl = emptyTTL
		}
		return out, ttl, err
	})
}

func (s *Service) LookupArtist(ctx context.Context, id string) (SourceResult[CatalogArtist], error) {
	if !validID(id) {
		return SourceResult[CatalogArtist]{}, &Error{Kind: Invalid}
	}
	return load(ctx, s, "artist-detail:"+id, func(ctx context.Context, client queryClient) (CatalogArtist, time.Duration, error) {
		c, ok := client.(artistQueryClient)
		if !ok {
			return CatalogArtist{}, 0, &Error{Kind: Unavailable}
		}
		out, err := c.LookupArtist(ctx, id)
		return out, detailTTL, err
	})
}

// 确认只能读取当前会话中可信的未过期资料；不由客户端提交来源正文。
func (s *Service) WithCachedArtist(ctx context.Context, id string, use func(SourceResult[CatalogArtist]) error) error {
	if !validID(id) {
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
	entry, ok := s.entries["artist-detail:"+id]
	if !ok {
		return &Error{Kind: Review}
	}
	var out SourceResult[CatalogArtist]
	if err := json.Unmarshal(entry.raw, &out.Value); err != nil || out.Value.ID != id || !out.Value.ValidCore() {
		return &Error{Kind: Malformed}
	}
	out.FetchedAt, out.Cached = entry.fetched.UTC().Format(time.RFC3339Nano), true
	return use(out)
}

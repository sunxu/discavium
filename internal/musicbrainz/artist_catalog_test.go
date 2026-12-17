package musicbrainz

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestArtistCatalogIdentityQuery(t *testing.T) {
	calls := 0
	c := testClient(t, func(r *http.Request) (*http.Response, error) {
		calls++
		q := r.URL.Query()
		if r.URL.Host != "musicbrainz.org" || q.Get("fmt") != "json" {
			t.Fatal(r.URL)
		}
		switch r.URL.Path {
		case "/ws/2/artist":
			if q.Get("query") != `artist:"A\+B"` || q.Get("limit") != "20" || q.Get("offset") != "0" {
				t.Fatal(r.URL)
			}
			return response(200, `{"count":2,"offset":0,"artists":[{"id":"`+releaseID+`","name":"同名","disambiguation":"甲","score":100},{"id":"`+recordingID+`","name":"同名","disambiguation":"乙","score":90}]}`), nil
		case "/ws/2/artist/" + releaseID:
			if q.Get("inc") != "aliases" {
				t.Fatal(r.URL)
			}
			return response(200, `{"id":"`+releaseID+`","name":"同名","sort-name":"A","aliases":[{"name":"別名","locale":"ja"}],"life-span":{"begin":"2000","end":null,"ended":false},"tags":[{"name":"discard"}]}`), nil
		default:
			t.Fatal(r.URL)
			return nil, nil
		}
	})
	s := NewService()
	s.enable(c)
	ctx := t.Context()
	result, err := s.SearchArtists(ctx, ArtistSearchQuery{Name: "A+B"})
	if err != nil || len(result.Value.Artists) != 2 || result.Value.Artists[0].ID == result.Value.Artists[1].ID {
		t.Fatal(result, err)
	}
	requireKind(t, s.WithCachedArtist(ctx, releaseID, func(SourceResult[CatalogArtist]) error { t.Fatal("搜索结果不能直接采用"); return nil }), Review)
	detail, err := s.LookupArtist(ctx, releaseID)
	if err != nil || len(detail.Value.Aliases) != 1 {
		t.Fatal(detail, err)
	}
	raw, _ := json.Marshal(detail.Value)
	if strings.Contains(string(raw), "discard") || strings.Contains(string(raw), "score") {
		t.Fatal(string(raw))
	}
	if err = s.WithCachedArtist(ctx, releaseID, func(v SourceResult[CatalogArtist]) error {
		if v.Value.ID != releaseID || v.FetchedAt != detail.FetchedAt {
			t.Fatal(v)
		}
		return nil
	}); err != nil || calls != 2 {
		t.Fatal(err, calls)
	}
	s.Disable()
	requireKind(t, s.WithCachedArtist(ctx, releaseID, func(SourceResult[CatalogArtist]) error { t.Fatal("禁用后仍采用"); return nil }), Disabled)
}

func TestArtistCatalogFailureNotEmpty(t *testing.T) {
	c := testClient(t, func(r *http.Request) (*http.Response, error) { return response(503, "unavailable"), nil })
	s := NewService()
	s.enable(c)
	out, err := s.SearchArtists(t.Context(), ArtistSearchQuery{Name: "同名"})
	requireKind(t, err, Unavailable)
	if out.Value.Artists != nil || s.Status().CacheEntries != 0 {
		t.Fatal(out, s.Status())
	}
	c.http.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return response(200, `{"count":0,"offset":0,"artists":[]}`), nil
	})
	out, err = s.SearchArtists(t.Context(), ArtistSearchQuery{Name: "同名"})
	if err != nil || out.Value.Artists == nil || len(out.Value.Artists) != 0 {
		t.Fatal(out, err)
	}
}

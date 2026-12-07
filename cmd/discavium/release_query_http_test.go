package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/sunxu/discavium/internal/archive"
)

func TestReleaseQueryHTTP(t *testing.T) {
	ctx := t.Context()
	s, err := archive.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	artist, err := s.CreateArtist(ctx, archive.Artist{Name: "Édith"})
	if err != nil {
		t.Fatal(err)
	}
	r, err := s.CreateRelease(ctx, archive.Release{Title: "Ｃafé"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetReleaseCredits(ctx, r.ID, []archive.ArtistCredit{{ArtistID: artist.ID, CreditedName: "Édith"}}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	registerReleaseRoutes(mux, s)
	get := func(path string, status int) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != status {
			t.Fatalf("%s: %d != %d: %s", path, w.Code, status, w.Body.String())
		}
		return w
	}
	values := url.Values{"title": {"cafe\u0301"}, "artist": {"édith"}, "ungrouped": {"true"}}
	w := get("/api/releases/query?"+values.Encode(), 200)
	var results []archive.Release
	if err := json.Unmarshal(w.Body.Bytes(), &results); err != nil || len(results) != 1 || results[0].ID != r.ID || results[0].Title != r.Title {
		t.Fatal(w.Body.String(), err)
	}
	get("/api/releases/query?title=a&title=b", 400)
	get("/api/releases/query?group_id=1&ungrouped=true", 400)
	get("/api/releases/query?artist_id=0", 400)
	get("/api/releases/query?unknown=1", 400)
	get("/api/releases/query?holding=playable", 400)
	get("/api/releases/query?source_conflict=unknown", 400)
	get("/api/releases/query?source_conflict=true&source_conflict=false", 400)
	w = get("/api/releases/query?source_conflict=true", 200)
	if err := json.Unmarshal(w.Body.Bytes(), &results); err != nil || len(results) != 0 {
		t.Fatal("未知音源被误判为冲突", w.Body.String(), err)
	}
	get("/api/releases/query?holding=held&holding=unknown", 400)
	w = get("/api/releases/query?holding=unassociated", 200)
	if err := json.Unmarshal(w.Body.Bytes(), &results); err != nil || len(results) != 1 || results[0].ID != r.ID {
		t.Fatal("无活动归属查询错误", w.Body.String(), err)
	}
	w = get("/api/releases/query?holding=held", 200)
	if err := json.Unmarshal(w.Body.Bytes(), &results); err != nil || len(results) != 0 {
		t.Fatal("资料登记被误判为持有", w.Body.String(), err)
	}
	get("/api/releases/query?after=-1", 400)
	get("/api/releases/query?limit=501", 400)
	w = get("/api/releases?q="+url.QueryEscape("Café"), 200)
	if err := json.Unmarshal(w.Body.Bytes(), &results); err != nil || len(results) != 0 {
		t.Fatal("旧查询语义改变", w.Body.String(), err)
	}
	t.Log("V040_RELEASE_QUERY_HTTP_PASS combined=true input_boundary=true legacy=true")
}

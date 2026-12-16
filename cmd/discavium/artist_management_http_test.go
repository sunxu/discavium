package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sunxu/discavium/internal/archive"
)

func TestArtistManagementHTTP(t *testing.T) {
	s, err := archive.Open(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	mux := http.NewServeMux()
	registerReleaseRoutes(mux, s)
	h := localAPIHandler(mux, "localhost:18590", "localhost:18590")
	request := func(method, path, body, write string, want int) []byte {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Host = "localhost:18590"
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Discavium-Write", write)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: %d != %d %s", method, path, w.Code, want, w.Body.String())
		}
		return w.Body.Bytes()
	}
	var config archive.CollectionScopeProfiles
	if err := json.Unmarshal(request("GET", "/api/collection-scope/profiles", "", "", 200), &config); err != nil || config.DefaultProfileID <= 0 {
		t.Fatal(config, err)
	}
	body := fmt.Sprintf(`{"name":"同名艺术家","profile_id":%d}`, config.DefaultProfileID)
	request("POST", "/api/artist-management/local", body, "", 403)
	request("POST", "/api/artist-management/local", `{"name":"无效","profile_id":-1}`, "1", 400)
	request("POST", "/api/artist-management/local", `{"name":"无效","profile_id":1,"dynamic_enabled":true}`, "1", 400)
	var a, b, c archive.ArtistManagement
	if err := json.Unmarshal(request("POST", "/api/artist-management/local", body, "1", 200), &a); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(request("POST", "/api/artist-management/local", body, "1", 200), &b); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(request("GET", fmt.Sprintf("/api/artist-management/%d", a.ID), "", "", 200), &c); err != nil {
		t.Fatal(err)
	}
	if a.ID == b.ID || a != c || a.DirectoryState != "unknown" || a.DynamicEnabled {
		t.Fatal(a, b, c)
	}
	request("GET", "/api/artist-management/9999", "", "", 404)
	var summary archive.CollectionSummary
	if err := json.Unmarshal(request("GET", "/api/collections/summary", "", "", 200), &summary); err != nil {
		t.Fatal(err)
	}
	if summary.RegisteredArtists != 2 || summary.RegisteredAlbums != 0 || summary.RegisteredReleases != 0 || summary.RegisteredArchives != 0 {
		t.Fatal(summary)
	}
}

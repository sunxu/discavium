package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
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
	if a.ID == b.ID || !reflect.DeepEqual(a, c) || a.DirectoryState != "unknown" || a.DynamicEnabled {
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

func TestCollectionScopeProfileHTTP(t *testing.T) {
	s, err := archive.Open(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	mux := http.NewServeMux()
	registerReleaseRoutes(mux, s)
	h := localAPIHandler(mux, "localhost:18590", "localhost:18590")
	request := func(method, path, body string, want int, out any) {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Host = "localhost:18590"
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Discavium-Write", "1")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: %d != %d %s", method, path, w.Code, want, w.Body.String())
		}
		if out != nil {
			if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
	}
	request("POST", "/api/collection-scope/profiles", `{"name":"缺少类型"}`, 400, nil)
	var profile archive.CollectionScopeProfile
	request("POST", "/api/collection-scope/profiles", `{"name":"EP","types":["ep"]}`, 200, &profile)
	var first archive.ArtistManagement
	request("POST", "/api/artist-management/local", `{"name":"原引用","profile_id":1}`, 200, &first)
	request("PUT", "/api/collection-scope/default", fmt.Sprintf(`{"profile_id":%d,"expected_default_id":1}`, profile.ID), 204, nil)
	var profiles archive.CollectionScopeProfiles
	request("GET", "/api/collection-scope/profiles", "", 200, &profiles)
	if profiles.DefaultProfileID != profile.ID || profiles.Profiles[0].ReferencedArtists != 1 {
		t.Fatal(profiles)
	}
	request("DELETE", "/api/collection-scope/profiles/1", "", 409, nil)
	request("DELETE", fmt.Sprintf("/api/collection-scope/profiles/%d", profile.ID), "", 409, nil)
	request("PUT", "/api/collection-scope/default", `{"profile_id":1,"expected_default_id":1}`, 409, nil)
	var created archive.ArtistManagement
	request("POST", "/api/artist-management/local", fmt.Sprintf(`{"name":"新引用","profile_id":%d}`, profile.ID), 200, &created)
	request("GET", fmt.Sprintf("/api/artist-management/%d", first.ID), "", 200, &first)
	if first.ProfileID != 1 || created.ProfileID != profile.ID {
		t.Fatal(first, created)
	}
	var empty archive.CollectionScopeProfile
	request("POST", "/api/collection-scope/profiles", `{"name":"空范围","types":[]}`, 200, &empty)
	request("DELETE", fmt.Sprintf("/api/collection-scope/profiles/%d", empty.ID), "", 204, nil)
	draft := fmt.Sprintf(`{"mode":"switch_profile","profile_id":%d,"artist_ids":[%d]}`, profile.ID, first.ID)
	var preview archive.CollectionScopePreview
	request("POST", "/api/collection-scope/preview", draft, 200, &preview)
	if len(preview.Artists) != 1 || preview.Artists[0].ArtistID != first.ID || preview.Artists[0].BeforeReleased != nil {
		t.Fatal(preview)
	}
	request("GET", fmt.Sprintf("/api/artist-management/%d", first.ID), "", 200, &first)
	if first.ProfileID != 1 {
		t.Fatal("预览改变引用", first)
	}
	body := fmt.Sprintf(`{"change":%s,"evidence_key":%q,"request_key":"http-scope-fixed-key"}`, draft, preview.EvidenceKey)
	request("POST", "/api/collection-scope/confirm", body, 200, &preview)
	request("POST", "/api/collection-scope/confirm", body, 200, &preview)
	request("GET", fmt.Sprintf("/api/artist-management/%d", first.ID), "", 200, &first)
	if first.ProfileID != profile.ID {
		t.Fatal(first)
	}
	request("DELETE", "/api/collection-scope/profiles/1", "", 204, nil)
	t.Log("V090_SCOPE_DEFAULT_HTTP_PASS shared_reference=true stale_default_rejected=true empty_allowed=true protected_delete=true")
}

func TestCollectionMetadataWriteClassification(t *testing.T) {
	for _, v := range []struct {
		method, path string
		want         bool
	}{
		{"POST", "/api/artist-management/local", true}, {"POST", "/api/musicbrainz/artist-confirm", true},
		{"POST", "/api/musicbrainz/artist-directory-confirm", true}, {"POST", "/api/collection-scope/profiles", true},
		{"POST", "/api/releases/3/collection-evidence/reopen", true}, {"POST", "/api/releases/3/collection-evidence/exclude", false}, {"POST", "/api/releases/3/collection-evidence/undo-recheck", false}, {"POST", "/api/collection-group-candidates/preview", true}, {"POST", "/api/collection-group-candidates/confirm", true}, {"POST", "/api/collection-scope/preview", true}, {"POST", "/api/collection-scope/confirm", true}, {"PUT", "/api/collection-scope/default", true}, {"DELETE", "/api/collection-scope/profiles/1", true},
		{"PUT", "/api/artists/1", false}, {"PUT", "/api/collection-scope/profiles/1", false},
		{"POST", "/api/musicbrainz/import-confirm", false}, {"DELETE", "/api/collection-scope/profiles/1/other", false},
	} {
		if got := isCollectionMetadataOnlyWrite(httptest.NewRequest(v.method, v.path, nil)); got != v.want {
			t.Fatal(v, got)
		}
	}
}

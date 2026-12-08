package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sunxu/discavium/internal/musicbrainz"
)

func TestMusicBrainzLocalAuthorization(t *testing.T) {
	s, err := musicbrainz.NewDefaultService("test")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Disable()
	if !s.Status().Enabled || s.Status().CacheEntries != 0 {
		t.Fatal("默认客户端状态不符")
	}
	mux := http.NewServeMux()
	registerMusicBrainzRoutes(mux, s)
	h := localAPIHandler(mux, "localhost:18590", "localhost:18590")
	request := func(path, body, intent, origin string, want int) string {
		t.Helper()
		r := httptest.NewRequest("POST", "/api/musicbrainz/"+path, strings.NewReader(body))
		r.Host = "localhost:18590"
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Discavium-Write", intent)
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatal(path, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	request("search", `{"title":"Fixture"}`, "1", "", 403)
	request("search", `{"title":"Fixture"}`, "", "", 403)
	request("search", `{"title":"Fixture"}`, "1", "https://example.org", 403)
	request("search", `{"title":"Fixture","path":"/private"}`, "1", "", 400)
	request("lookup", `{"id":"../private"}`, "1", "", 400)
	request("enable", `{}`, "1", "", 404)
	request("disable", `{}`, "1", "", 404)
	if !s.Status().Enabled || s.Status().CacheEntries != 0 {
		t.Fatal("非法请求改变外部来源状态")
	}
	t.Log("N03_LOCAL_AUTHORIZATION_PASS default_available=true cross_site_rejected=true unknown_fields_rejected=true legacy_controls_removed=true no_network=true")
}

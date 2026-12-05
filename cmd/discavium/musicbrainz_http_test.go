package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sunxu/discavium/internal/musicbrainz"
)

func TestMusicBrainzLocalAuthorization(t *testing.T) {
	s := musicbrainz.NewService()
	defer s.Disable()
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
	request("enable", `{"authorized":true,"contact":"https://example.org/contact"}`, "", "", 403)
	request("enable", `{"authorized":true,"contact":"https://example.org/contact"}`, "1", "https://example.org", 403)
	request("enable", `{"authorized":false,"contact":"https://example.org/contact"}`, "1", "", 403)
	request("enable", `{"authorized":true,"contact":"http://example.org"}`, "1", "", 400)
	request("search", `{"title":"Fixture","path":"/private"}`, "1", "", 400)
	request("enable", `{"authorized":true,"contact":"https://example.org/contact"}`, "1", "", 200)
	if !s.Status().Enabled {
		t.Fatal("授权未生效")
	}
	request("lookup", `{"id":"../private"}`, "1", "", 400)
	request("disable", `{}`, "1", "", 200)
	request("search", `{"title":"Fixture"}`, "1", "", 403)
	if s.Status().Enabled {
		t.Fatal("禁用未生效")
	}
	t.Log("N03_LOCAL_AUTHORIZATION_PASS opt_in=true cross_site_rejected=true unknown_fields_rejected=true disabled=true no_network=true")
}

package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sunxu/discavium/internal/archive"
)

func TestFixedSourceReplacementHTTPBoundary(t *testing.T) {
	s, err := archive.Open(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	mux := http.NewServeMux()
	registerReleaseRoutes(mux, s)
	h := localAPIHandler(mux, "127.0.0.1:18590", "localhost:18590")
	for _, tc := range []struct {
		path string
		body string
	}{
		{"local-preview", `{"archive_id":1,"match":{"release_id":2}}`},
		{"local-confirm", `{"archive_id":1,"replacement":{"match":{"release_id":2}}}`},
		{"cue-preview", `{"expected_release_id":2}`},
		{"cue-confirm", `{"review":{"expected_release_id":2}}`},
	} {
		for _, v := range []struct {
			write bool
			body  string
			want  int
		}{{false, tc.body, 403}, {true, tc.body, 400}, {true, "null", 400}} {
			r := httptest.NewRequest("POST", "/api/releases/1/fixed-source-replacement/"+tc.path, strings.NewReader(v.body))
			r.Host = "127.0.0.1:18590"
			if v.write {
				r.Header.Set("X-Discavium-Write", "1")
				r.Header.Set("Content-Type", "application/json")
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != v.want {
				t.Fatalf("%s: got %d want %d: %s", tc.path, w.Code, v.want, w.Body.String())
			}
		}
	}
}

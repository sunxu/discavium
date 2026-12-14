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

func TestReleasePreferenceHTTP(t *testing.T) {
	ctx := t.Context()
	s, err := archive.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	g, err := s.CreateReleaseGroup(ctx, archive.ReleaseGroup{Title: "Album"})
	if err != nil {
		t.Fatal(err)
	}
	a, err := s.CreateRelease(ctx, archive.Release{Title: "A", GroupID: &g.ID})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	registerReleaseRoutes(mux, s)
	h := localAPIHandler(mux, "127.0.0.1:18590", "localhost:18590")
	path := fmt.Sprintf("/api/release-groups/%d/preference", g.ID)
	req := func(method, path, body string, write bool, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Host = "127.0.0.1:18590"
		if write {
			r.Header.Set("X-Discavium-Write", "1")
			r.Header.Set("Content-Type", "application/json")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: %d != %d: %s", method, path, w.Code, want, w.Body)
		}
		return w
	}
	body := fmt.Sprintf("{\"expected_revision\":0,\"release_id\":%d}", a.ID)
	req("PUT", path, body, false, 403)
	req("PUT", path, "null", true, 400)
	req("PUT", path, "{}", true, 400)
	req("PUT", path, "{\"expected_revision\":0}", true, 400)
	req("PUT", path, "{\"release_id\":null}", true, 400)
	req("PUT", path, "{\"expected_revision\":0,\"release_id\":999999}", true, 409)
	w := req("PUT", path, body, true, 200)
	var p archive.ReleasePreference
	if err = json.Unmarshal(w.Body.Bytes(), &p); err != nil || p.Revision <= 0 || p.ReleaseID == nil || *p.ReleaseID != a.ID {
		t.Fatal("设置偏好响应错误", p, err)
	}
	req("PUT", path, "{\"expected_revision\":0,\"release_id\":null}", true, 409)
	req("PUT", path, fmt.Sprintf("{\"expected_revision\":%d,\"release_id\":null}", p.Revision), true, 200)
	w = req("GET", path, "", false, 200)
	if err = json.Unmarshal(w.Body.Bytes(), &p); err != nil || p.ReleaseID != nil {
		t.Fatal("清除偏好响应错误", p, err)
	}
	req("GET", path+"/changes", "", false, 200)
	req("GET", "/api/release-groups/999999/preference", "", false, 404)
}

package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sunxu/discavium/internal/archive"
)

func TestReleaseManagementHTTP(t *testing.T) {
	s, err := archive.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	mux := http.NewServeMux()
	registerReleaseRoutes(mux, s)
	h := localAPIHandler(mux, "127.0.0.1:18590", "localhost:18590")
	request := func(method, path, body, host, origin, header, contentType string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Host = host
		r.Header.Set("Origin", origin)
		r.Header.Set("X-Discavium-Write", header)
		r.Header.Set("Content-Type", contentType)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: got %d want %d: %s", method, path, w.Code, want, w.Body.String())
		}
		return w
	}
	const host = "127.0.0.1:18590"
	const path = "/api/releases"
	const body = `{"title":"album"}`
	const media = "application/json"
	request("POST", path, body, "evil.test", "", "1", media, 403)
	request("POST", path, body, host, "http://evil.test", "1", media, 403)
	request("POST", path, body, host, "", "", media, 403)
	request("POST", path, body, host, "", "1", "text/plain", 415)
	request("POST", path, body+" {}", host, "", "1", media, 400)
	request("POST", path, `{"title":"album","unknown":1}`, host, "", "1", media, 400)
	request("POST", path, `{"title":"`+strings.Repeat("x", 1<<20)+`"}`, host, "", "1", media, 413)
	request("POST", path, "null", host, "", "1", media, 400)
	w := request("GET", path, "", host, "", "", "", 200)
	if strings.TrimSpace(w.Body.String()) != "[]" {
		t.Fatal("拒绝的请求仍然写入", w.Body.String())
	}
	w = request("POST", path, body, host, "http://"+host, "1", media, 201)
	var r archive.Release
	if err = json.Unmarshal(w.Body.Bytes(), &r); err != nil || r.ID != 1 {
		t.Fatal(r, err)
	}
	request("PUT", path+"/1", `{"id":2,"title":"wrong"}`, host, "", "1", media, 400)
	request("PUT", path+"/1", `{"title":"edited"}`, host, "", "1", media, 204)
	request("PUT", path+"/1/group", `{}`, host, "", "1", media, 400)
	request("PUT", path+"/1/group", `{"expected_group_id":null,"group_id":null}`, host, "", "1", media, 204)
	request("POST", "/api/discs", `{"release_id":999,"number":1}`, host, "", "1", media, 409)
	request("POST", "/api/discs", `{"release_id":1,"number":1}`, host, "", "1", media, 201)
	request("POST", "/api/discs", `{"release_id":1,"number":1}`, host, "", "1", media, 409)
	request("GET", "/api/releases/1/discs", "", host, "", "", "", 200)
	request("GET", path+"/999", "", host, "", "", "", 404)
	request("PUT", path+"/1/credits", "null", host, "", "1", media, 400)
	request("PUT", path+"/1/credits", "[]", host, "", "1", media, 204)
	request("GET", path+"/1/credits", "", host, "", "", "", 200)
}

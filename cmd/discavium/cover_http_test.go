package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sunxu/discavium/internal/archive"
)

func TestCoverHTTP(t *testing.T) {
	ctx := context.Background()
	s, err := archive.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	r, err := s.CreateRelease(ctx, archive.Release{Title: "album"})
	if err != nil {
		t.Fatal(err)
	}
	var body bytes.Buffer
	if err = png.Encode(&body, image.NewRGBA(image.Rect(0, 0, 3, 3))); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	registerReleaseRoutes(mux, s)
	const host = "127.0.0.1:18590"
	h := localAPIHandler(mux, host, "localhost:18590")
	path := fmt.Sprintf("/api/releases/%d/cover", r.ID)
	request := func(method, path, media, origin, intent string, data []byte, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, bytes.NewReader(data))
		req.Host = host
		req.Header.Set("Content-Type", media)
		req.Header.Set("Origin", origin)
		req.Header.Set("X-Discavium-Write", intent)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s %s: %d != %d: %s", method, path, w.Code, want, w.Body.String())
		}
		return w
	}
	request("POST", path+"/preview", "application/json", "", "", []byte("null"), 403)
	request("POST", path+"/preview", "application/json", "http://evil.test", "1", []byte("null"), 403)
	request("POST", path+"/preview", "application/json", "", "1", []byte("null"), 400)
	request("POST", path+"/preview", "application/json", "", "1", []byte("{\"kind\":\"directory\",\"source\":{\"location_id\":1,\"archive_member_id\":1,\"content_version_id\":1}}"), 409)
	request("POST", path+"/adopt", "application/json", "", "", []byte("null"), 403)
	request("POST", path+"/adopt", "application/json", "", "1", []byte("null"), 400)
	request("POST", path+"/adopt", "application/json", "", "1", []byte("{\"kind\":\"directory\",\"source\":{\"location_id\":1,\"archive_member_id\":1,\"content_version_id\":1}}"), 409)
	request("POST", path+"/upload", "image/png", "", "", body.Bytes(), 403)
	request("POST", path+"/upload", "image/png", "http://evil.test", "1", body.Bytes(), 403)
	request("POST", path+"/upload", "image/svg+xml", "", "1", body.Bytes(), 415)
	request("POST", path+"/upload", "image/png", "", "1", []byte("invalid"), 400)
	request("POST", path+"/upload", "image/png", "", "1", make([]byte, archive.MaxCoverBytes+1), 413)
	w := request("POST", path+"/upload", "application/octet-stream", "", "1", body.Bytes(), 200)
	var v archive.CoverView
	if err = json.Unmarshal(w.Body.Bytes(), &v); err != nil || v.Effective.Image == nil || v.Effective.Image.MIME != "image/png" {
		t.Fatal(w.Body.String(), err)
	}
	w = request("GET", fmt.Sprintf("/api/cover-images/%d", v.Effective.Image.ID), "", "", "", nil, 200)
	if !bytes.Equal(w.Body.Bytes(), body.Bytes()) || w.Header().Get("Content-Type") != "image/png" || w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("图片输出不一致")
	}
	request("PUT", path, "application/json", "", "1", []byte("{\"mode\":\"cleared\"}"), 200)
	request("GET", path+"/history", "", "", "", nil, 200)
	request("PUT", path, "application/json", "", "1", []byte("{\"mode\":\"restore\",\"history_id\":999}"), 409)
	request("GET", "/api/cover-images/999", "", "", "", nil, 404)
}

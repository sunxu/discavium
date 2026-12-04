package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEmbeddedWeb(t *testing.T) {
	mux := http.NewServeMux()
	registerWebRoutes(mux)
	h := localAPIHandler(mux, "127.0.0.1:18590", "localhost:18590")
	request := func(path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		r.Host = "127.0.0.1:18590"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	w := request("/")
	if w.Code == http.StatusServiceUnavailable {
		t.Skip("未构建 Vite 静态资源")
	}
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Discavium") || !strings.Contains(w.Body.String(), "/assets/") || w.Header().Get("Content-Security-Policy") == "" {
		t.Fatal(w.Code, w.Body.String())
	}
	if w = request("/api/unknown"); w.Code != 404 {
		t.Fatal("未知 API 不应返回前端", w.Code)
	}
}

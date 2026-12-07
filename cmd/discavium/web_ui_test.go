package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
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
	if os.Getenv("DISCAVIUM_REQUIRE_WEB") == "0" && w.Code != http.StatusServiceUnavailable {
		t.Fatal("无前端专项必须实际返回 503", w.Code)
	}
	if w.Code == http.StatusServiceUnavailable {
		if os.Getenv("DISCAVIUM_REQUIRE_WEB") == "1" {
			t.Fatal("正式 CI 必须内嵌实际前端产物")
		}
		if request("/api/unknown").Code != 404 {
			t.Fatal("未知 API 不应返回前端")
		}
		return
	}
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Discavium") || !strings.Contains(w.Body.String(), "/assets/") || w.Header().Get("Content-Security-Policy") == "" {
		t.Fatal(w.Code, w.Body.String())
	}
	assets := regexp.MustCompile("(src|href)=\"(/assets/[^\" ]+)\"").FindAllStringSubmatch(w.Body.String(), -1)
	if len(assets) < 2 {
		t.Fatal("首页缺少构建后的 JS/CSS")
	}
	for _, asset := range assets {
		response := request(asset[2])
		if response.Code != 200 || response.Body.Len() == 0 {
			t.Fatal("内嵌资源不可读", asset[2], response.Code)
		}
	}
	if repeat := request("/"); repeat.Code != 200 || repeat.Body.String() != w.Body.String() {
		t.Fatal("真实内嵌首页重复读取不一致")
	}
	if w = request("/api/unknown"); w.Code != 404 {
		t.Fatal("未知 API 不应返回前端", w.Code)
	}
}

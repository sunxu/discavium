package main

import (
	"embed"
	"io/fs"
	"net/http"
	"strings"
)

// 源码构建允许无前端产物；正式构建必须先执行 Vite build。
//
// 整个 web 目录由占位文件保证可内嵌，dist 允许不存在。
//
//go:embed web
var webAssets embed.FS

func registerWebRoutes(mux *http.ServeMux) {
	root, err := fs.Sub(webAssets, "web/dist")
	if err != nil {
		panic(err)
	}
	files := http.FileServer(http.FS(root))
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/api" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' blob:; object-src 'none'; base-uri 'none'; frame-ancestors 'none'")
		if _, err := fs.Stat(root, "index.html"); err != nil {
			http.Error(w, "Web UI 尚未构建；请先执行 web 目录的前端构建", http.StatusServiceUnavailable)
			return
		}
		if r.URL.Path != "/" && !strings.HasPrefix(r.URL.Path, "/assets/") {
			http.NotFound(w, r)
			return
		}
		files.ServeHTTP(w, r)
	})
}

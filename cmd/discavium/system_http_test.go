package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sunxu/discavium/internal/archive"
	"github.com/sunxu/discavium/internal/virtualmount"
)

func TestSystemDiagnosticsPrivacy(t *testing.T) {
	ctx := context.Background()
	data, root := t.TempDir(), t.TempDir()
	private := "PRIVATE-MUSIC-TITLE"
	if err := os.WriteFile(filepath.Join(root, private+".log"), []byte(private), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := archive.Open(ctx, data)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err = s.Scan(ctx, root, false); err != nil {
		t.Fatal(err)
	}
	if _, err = s.CreateRelease(ctx, archive.Release{Title: private}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	registerSystemRoutes(mux, s, virtualmount.NewManager(s), 18590)
	h := localAPIHandler(mux, "localhost:18590", "localhost:18590")
	r := httptest.NewRequest("GET", "/api/system/diagnostics", nil)
	r.Host = "localhost:18590"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	body := w.Body.String()
	if w.Code != 200 || !strings.Contains(body, `"database_available":true`) || !strings.Contains(body, `"storages":1`) {
		t.Fatal(w.Code, body)
	}
	if !strings.Contains(body, `"snapshot_releases":100000`) || !strings.Contains(body, `"snapshot_tracks":100000`) {
		t.Fatal("诊断容量未统一", body)
	}
	for _, secret := range []string{private, root, data} {
		if strings.Contains(body, secret) {
			t.Fatal("诊断泄露私有资料")
		}
	}
	if strings.Contains(logErrorType(&os.PathError{Op: "open", Path: private, Err: os.ErrNotExist}), private) {
		t.Fatal("日志错误类型泄露路径")
	}
}

func TestInvalidRuntimeConfigDoesNotCreateDatabase(t *testing.T) {
	for _, args := range [][]string{
		{"-virtual-handles", "129"}, {"-virtual-image-mib", "0"}, {"-virtual-header-mib", "65"},
		{"-virtual-builders", "3"}, {"-virtual-naming", "../escape"}, {"-port", "0"},
		{"-mount-path", "relative", "-mount-release-ids", "1"}, {"-mount-path", string(filepath.Separator), "-mount-release-ids", "1,1"},
	} {
		data := t.TempDir()
		if err := run(context.Background(), append([]string{"-data-dir", data}, args...)); err == nil {
			t.Fatal("无效启动配置被接受", args)
		}
		entries, err := os.ReadDir(data)
		if err != nil || len(entries) != 0 {
			t.Fatal("无效配置修改管理目录", args, entries, err)
		}
	}
}

func TestSystemConfigDraft(t *testing.T) {
	ctx := context.Background()
	s, err := archive.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	mux := http.NewServeMux()
	registerSystemRoutes(mux, s, virtualmount.NewManager(s), 18590)
	h := localAPIHandler(mux, "localhost:18590", "localhost:18590")
	request := func(body, intent, origin string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest("POST", "/api/system/config/validate", strings.NewReader(body))
		r.Host = "localhost:18590"
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Discavium-Write", intent)
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatal(w.Code, want, w.Body.String())
		}
		return w
	}
	valid := `{"port":18591,"virtual_config":{"max_handles":64,"image_mib":32,"header_mib":32,"builders":1,"naming":"title-only"}}`
	request(valid, "", "", 403)
	request(valid, "1", "http://evil.test", 403)
	request("null", "1", "", 400)
	request(strings.Replace(valid, "18591", "65536", 1), "1", "", 400)
	request(strings.Replace(valid, "64", "129", 1), "1", "", 400)
	request(strings.Replace(valid, "title-only", "../escape", 1), "1", "", 400)
	w := request(valid, "1", "", 200)
	var v struct {
		RestartRequired bool     `json:"restart_required"`
		Args            []string `json:"args"`
	}
	if err = json.Unmarshal(w.Body.Bytes(), &v); err != nil || !v.RestartRequired || strings.Join(v.Args, " ") != "-port 18591 -virtual-handles 64 -virtual-image-mib 32 -virtual-header-mib 32 -virtual-builders 1 -virtual-naming title-only" {
		t.Fatal(w.Body.String(), err)
	}
	if s.VirtualConfig() != archive.DefaultVirtualConfig() {
		t.Fatal("草稿改变实际配置")
	}
}

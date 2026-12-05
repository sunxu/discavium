package main

import (
	"context"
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

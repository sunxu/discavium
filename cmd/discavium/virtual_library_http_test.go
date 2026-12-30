package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/sunxu/discavium/internal/archive"
	"github.com/sunxu/discavium/internal/virtualmount"
)

func TestVirtualLibraryConfigHTTP(t *testing.T) {
	ctx := t.Context()
	s, err := archive.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	mount := virtualmount.NewManager(s)
	previews := new(virtualPreviewCache)
	defer previews.clear()
	mux := http.NewServeMux()
	registerVirtualMountRoutes(mux, s, mount, previews)
	h := localAPIHandler(markMountChanges(mux, mount, previews), "127.0.0.1:18590", "localhost:18590")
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
			t.Fatalf("%s %s got=%d want=%d %s", method, path, w.Code, want, w.Body)
		}
		return w
	}
	body := func(v any) string {
		t.Helper()
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	var configs []archive.VirtualLibraryConfig
	if err = json.Unmarshal(req("GET", libraryConfigAPI+"?limit=10", "", false, 200).Body.Bytes(), &configs); err != nil || len(configs) != 1 {
		t.Fatal("初始配置错误", configs, err)
	}
	cfg := configs[0]
	req("POST", libraryConfigAPI+"/1/copy", `{"revision":1}`, false, 403)
	w := req("POST", libraryConfigAPI+"/1/copy", `{"revision":1}`, true, 200)
	var copied archive.VirtualLibraryConfig
	if err = json.Unmarshal(w.Body.Bytes(), &copied); err != nil || copied.ID != 2 || copied.Settings != cfg.Settings {
		t.Fatal("复制失败", copied, err)
	}
	cfg.Name = "Renamed"
	req("PUT", libraryConfigAPI+"/2", body(cfg), true, 400)
	req("PUT", libraryConfigAPI+"/1", body(cfg), false, 403)
	w = req("PUT", libraryConfigAPI+"/1", body(cfg), true, 200)
	var saved archive.VirtualLibraryConfig
	if err = json.Unmarshal(w.Body.Bytes(), &saved); err != nil || saved.Revision != cfg.Revision+1 {
		t.Fatal("保存失败", saved, err)
	}
	req("PUT", libraryConfigAPI+"/1", body(cfg), true, 409)
	draft := saved
	draft.Name = "Unsaved preview"
	for _, tc := range []struct {
		field, expression, detail string
	}{
		{"track_template", "{track.title}.flac", "音频扩展名"},
		{"disc_template", "Disc {track.title}", "作用域错误"},
		{"release_template", "/{release.title}", "相对路径"},
	} {
		bad := draft
		switch tc.field {
		case "track_template":
			bad.Settings.Naming.TrackTemplate = tc.expression
		case "disc_template":
			bad.Settings.Naming.DiscTemplate = tc.expression
		case "release_template":
			bad.Settings.Naming.ReleaseTemplate = tc.expression
		}
		for _, endpoint := range []struct{ method, path string }{
			{"POST", mountAPI + "/config-preview"},
			{"PUT", libraryConfigAPI + "/1"},
		} {
			response := req(endpoint.method, endpoint.path, body(bad), true, 400)
			if !strings.Contains(response.Body.String(), "命名规则/"+tc.field+": ") || !strings.Contains(response.Body.String(), tc.detail) {
				t.Fatal("命名错误未保留具体原因或字段", response.Body.String())
			}
		}
	}
	t.Log("IR080_NAMING_ERROR_HTTP_PASS exact_field=true exact_reason=true preview_and_save=true")
	req("POST", mountAPI+"/config-preview", body(draft), false, 403)
	w = req("POST", mountAPI+"/config-preview", body(draft), true, 200)
	var preview struct {
		ID     string                              `json:"preview_id"`
		Impact *archive.VirtualLibraryImpactCounts `json:"impact"`
	}
	if err = json.Unmarshal(w.Body.Bytes(), &preview); err != nil || preview.ID == "" || preview.Impact != nil {
		t.Fatal("未挂载预览或未知影响表示错误", w.Body.String(), err)
	}
	prefix := mountAPI + "/config-preview/" + preview.ID
	req("GET", prefix+"/tree?limit=1", "", false, 200)
	req("GET", prefix+"/tree?parent=unknown", "", false, 404)
	req("GET", prefix+"/issues?after=-1", "", false, 400)
	req("GET", prefix+"/issues?group_id=0", "", false, 400)
	req("GET", prefix+"/issues?group_id=123", "", false, 200)
	req("GET", prefix+"/impact", "", false, 409)
	current, err := s.VirtualLibraryConfig(ctx, saved.ID)
	if err != nil || current != saved {
		t.Fatal("预览写入草稿", current, err)
	}
	req("DELETE", libraryConfigAPI+"/2", `{"revision":1}`, false, 403)
	req("DELETE", libraryConfigAPI+"/2", `{"revision":1}`, true, 204)
	req("GET", libraryConfigAPI+"/2", "", false, 404)
	req("GET", prefix+"/tree", "", false, 404)
	// 空输出不能启动实际会话；合法草稿仍保存。路径记忆保持空。
	saved.Name = "Draft retained"
	mountPoint, err := archive.CanonicalDir(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		mountPoint = filepath.Join(mountPoint, "not-yet-created")
	}
	apply := body(map[string]any{"config": saved, "path": mountPoint})
	req("POST", mountAPI+"/apply", apply, false, 403)
	req("POST", mountAPI+"/apply", apply, true, 400)
	actual, err := s.VirtualLibraryConfig(ctx, saved.ID)
	if err != nil || actual.Name != saved.Name || actual.Revision != saved.Revision+1 || mount.Status().State != "idle" {
		t.Fatal("失败后配置或实际挂载状态错误", actual, err, mount.Status())
	}
	actual.Name = "Saved even if path invalid"
	badPathReq := body(map[string]any{"config": actual, "path": "relative-invalid"})
	failure := req("POST", mountAPI+"/apply", badPathReq, true, 409)
	if !strings.Contains(failure.Body.String(), "挂载路径/format:") {
		t.Fatal("未提供可操作路径错误", failure.Body.String())
	}
	afterBad, err := s.VirtualLibraryConfig(ctx, actual.ID)
	if err != nil || afterBad.Name != actual.Name || afterBad.Revision != actual.Revision+1 || mount.Status().State != "idle" {
		t.Fatal("路径预检失败导致草稿或实际状态错误", err, afterBad, mount.Status())
	}
	if !strings.Contains(req("GET", mountAPI+"/last-path", "", false, 200).Body.String(), `"path":""`) {
		t.Fatal("失败更新最近成功路径")
	}
}

func TestLibraryMountColdBudgetAndCancellation(t *testing.T) {
	parent, cancelParent := context.WithCancel(t.Context())
	defer cancelParent()
	r := httptest.NewRequest(http.MethodPost, mountAPI+"/apply", nil).WithContext(parent)
	ctx, cancel := libraryMountContext(httptest.NewRecorder(), r)
	defer cancel()
	deadline, ok := ctx.Deadline()
	if !ok || time.Until(deadline) < 29*time.Minute || time.Until(deadline) > 30*time.Minute {
		t.Fatal("配置化冷准备预算不足或无界", deadline)
	}
	legacy, stop := mountContext(httptest.NewRecorder(), r)
	defer stop()
	oldDeadline, ok := legacy.Deadline()
	if !ok || time.Until(oldDeadline) < 4*time.Minute || time.Until(oldDeadline) > 5*time.Minute {
		t.Fatal("旧入口预算被意外修改")
	}
	cancelParent()
	<-ctx.Done()
	<-legacy.Done()
	if ctx.Err() != context.Canceled || legacy.Err() != context.Canceled {
		t.Fatal("客户端取消未传入准备操作")
	}
}

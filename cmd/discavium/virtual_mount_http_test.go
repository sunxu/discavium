package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sunxu/discavium/internal/archive"
	"github.com/sunxu/discavium/internal/virtualmount"
)

func TestVirtualMountHTTP(t *testing.T) {
	ctx := context.Background()
	s, err := archive.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err = s.CreateRelease(ctx, archive.Release{Title: "preview"}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	manager := virtualmount.NewManager(s)
	previews := new(virtualPreviewCache)
	defer previews.clear()
	registerVirtualMountRoutes(mux, s, manager, previews)
	h := localAPIHandler(mux, "127.0.0.1:18590", "localhost:18590")
	request := func(method, path, body, header string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Host = "127.0.0.1:18590"
		r.Header.Set("X-Discavium-Write", header)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: %d want %d: %s", method, path, w.Code, want, w.Body.String())
		}
		return w
	}
	status := request("GET", mountAPI, "", "", 200)
	ids := request("GET", mountAPI+"/selection?q=preview", "", "", 200)
	if strings.TrimSpace(ids.Body.String()) != "[1]" {
		t.Fatal("明确选择结果错误", ids.Body.String())
	}
	request("GET", mountAPI+"/selection?q=unmatched", "", "", 200)
	// 仅选择请求的解码上限扩展；当前 Store 生产容量仍然有界。
	request("POST", mountAPI+"/preview", `{"release_ids":[1]}`+strings.Repeat(" ", 1<<20), "1", 200)
	request("POST", mountAPI+"/preview", `{"release_ids":[1]}`+strings.Repeat(" ", maxMountSelectionBytes), "1", 413)
	request("POST", mountAPI+"/refresh", "{}"+strings.Repeat(" ", 1<<20), "1", 413)
	if strings.Contains(status.Body.String(), "\"files\"") || strings.Contains(status.Body.String(), "\"issues\"") {
		t.Fatal("状态仍返回完整清单")
	}
	request("POST", mountAPI+"/preview", `{"release_ids":[1]}`, "", 403)
	request("POST", mountAPI+"/preview", "null", "1", 400)
	request("POST", mountAPI+"/preview", `{"release_ids":[1,1]}`, "1", 400)
	preview := request("POST", mountAPI+"/preview", `{"release_ids":[1]}`, "1", 200)
	var body struct {
		SnapshotID string `json:"snapshot_id"`
	}
	if err := json.Unmarshal(preview.Body.Bytes(), &body); err != nil || body.SnapshotID == "" {
		t.Fatal("预览摘要无效", err, preview.Body.String())
	}
	if strings.Contains(preview.Body.String(), "\"files\"") || strings.Contains(preview.Body.String(), "\"issues\"") {
		t.Fatal("预览仍返回全量清单")
	}
	page := mountAPI + "/previews/" + body.SnapshotID
	request("GET", page+"/files?limit=1", "", "", 200)
	request("GET", page+"/issues?limit=501", "", "", 400)
	request("GET", page+"/issues?after=-1", "", "", 400)
	request("GET", mountAPI+"/published/unknown/files", "", "", 409)
	old := previews.get(body.SnapshotID)
	if old == nil {
		t.Fatal("预览未保留")
	}
	generation := previews.clear()
	previews.clear()
	if previews.store(generation, old) {
		t.Fatal("失效中的旧准备结果重新进入缓存")
	}
	request("GET", page+"/issues", "", "", 404)
	request("POST", mountAPI+"/mount", `{"release_ids":[1],"path":""}`, "1", 400)
	request("POST", mountAPI+"/mount", `{"release_ids":[1],"path":"relative"}`, "1", 409)
	request("POST", mountAPI+"/refresh", "null", "1", 400)
	request("POST", mountAPI+"/refresh", "{}", "1", 409)
	request("POST", mountAPI+"/unmount", "{}", "1", 200)
	if manager.Status().State != "idle" {
		t.Fatal(manager.Status())
	}
}

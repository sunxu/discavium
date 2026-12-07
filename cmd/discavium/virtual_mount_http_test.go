package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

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
	registerCoverRoutes(mux, s)
	registerSystemRoutes(mux, s, manager, 18590)
	registerBackupRoutes(mux, s, ctx)
	h := localAPIHandler(markMountChanges(mux, manager, previews), "127.0.0.1:18590", "localhost:18590")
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
	if !strings.Contains(status.Body.String(), `"release_limit":100000`) {
		t.Fatal("Web 容量未与 Store 上限统一", status.Body.String())
	}
	ids := request("GET", mountAPI+"/selection?q=preview", "", "", 200)
	if strings.TrimSpace(ids.Body.String()) != "[1]" {
		t.Fatal("明确选择结果错误", ids.Body.String())
	}
	request("GET", mountAPI+"/selection?q=unmatched", "", "", 200)
	// 准备不发布挂载或预览；同一显式范围可重试、查询进度。
	request("POST", mountAPI+"/prepare", `{"release_ids":[1]}`, "", 403)
	initial := request("POST", mountAPI+"/preparation", `{"release_ids":[1]}`, "1", 200)
	if !strings.Contains(initial.Body.String(), `"current_releases":0`) {
		t.Fatal("初始准备进度不符", initial.Body.String())
	}
	done := request("POST", mountAPI+"/prepare", `{"release_ids":[1]}`, "1", 200)
	if !strings.Contains(done.Body.String(), `"current_releases":1`) || !strings.Contains(done.Body.String(), `"prepared_this_step":1`) {
		t.Fatal("准备进度不符", done.Body.String())
	}
	retry := request("POST", mountAPI+"/prepare", `{"release_ids":[1]}`, "1", 200)
	if !strings.Contains(retry.Body.String(), `"prepared_this_step":0`) || manager.Status().State != "idle" {
		t.Fatal("重复准备或隐式发布", retry.Body.String())
	}
	request("POST", mountAPI+"/prepare", `{"release_ids":[1,1]}`, "1", 400)
	t.Log("PROJECTION_PREPARATION_HTTP_PASS explicit=true progress=true resume=true idle=true auth=true")
	// 仅选择请求的解码上限扩展；当前 Store 生产容量仍然有界。
	request("POST", mountAPI+"/preview", `{"release_ids":[1]}`+strings.Repeat(" ", 1<<20), "1", 200)
	request("POST", mountAPI+"/preview", `{"release_ids":[1]}`+strings.Repeat(" ", maxMountSelectionBytes), "1", 413)
	request("POST", mountAPI+"/refresh", "{}"+strings.Repeat(" ", 1<<20), "1", 413)
	// 十万长 ID 请求应进入真实 Store 查找（夹具中没有这些 ID）。
	largeIDs := make([]int64, archive.MaxVirtualSnapshotReleases)
	for i := range largeIDs {
		largeIDs[i] = 9000000000000000000 + int64(i)
	}
	largeBody, err := json.Marshal(map[string]any{"release_ids": largeIDs})
	if err != nil || len(largeBody) <= 1<<20 || len(largeBody) > maxMountSelectionBytes {
		t.Fatal("十万 ID 请求体夹具无效", len(largeBody), err)
	}
	request("POST", mountAPI+"/preview", string(largeBody), "1", 404)
	largeIDs = append(largeIDs, largeIDs[len(largeIDs)-1]+1)
	overflow, err := json.Marshal(map[string]any{"release_ids": largeIDs})
	if err != nil {
		t.Fatal(err)
	}
	request("POST", mountAPI+"/preview", string(overflow), "1", 400)
	// 十万条实际搜索及超限拒绝由 Store 的轻量数据库边界测试覆盖。
	if strings.Contains(status.Body.String(), "\"files\"") || strings.Contains(status.Body.String(), "\"issues\"") || strings.Contains(status.Body.String(), "\"release_ids\"") {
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
	// 两个只读封面预览路由不得使已准备的虚拟快照失效。
	request("POST", "/api/releases/1/cover/preview", "null", "1", 400)
	request("POST", "/api/release-tracks/1/cover/preview", "null", "1", 400)
	request("POST", "/api/system/config/validate", "null", "1", 400)
	request("POST", backupAPI, "{}", "1", 200)
	request("POST", backupAPI+"/verify", "null", "1", 400)
	request("POST", backupAPI+"/restore", "null", "1", 400)
	if previews.get(body.SnapshotID) != old {
		t.Fatal("只读封面预览使虚拟快照失效")
	}
	if old == nil {
		t.Fatal("预览未保留")
	}
	generation := previews.clear()
	request("POST", "/api/releases/1/cover/adopt", "null", "1", 400)
	if previews.get(body.SnapshotID) != nil {
		t.Fatal("封面采用未使虚拟快照失效")
	}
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

type mountDeadlineRecorder struct {
	*httptest.ResponseRecorder
	deadline time.Time
}

func (w *mountDeadlineRecorder) SetWriteDeadline(deadline time.Time) error {
	w.deadline = deadline
	return nil
}

func TestMountOperationBudgetAndContention(t *testing.T) {
	r := httptest.NewRequest("POST", mountAPI+"/refresh", strings.NewReader("{}"))
	recorder := &mountDeadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
	ctx, cancel := mountContext(recorder, r)
	defer cancel()
	deadline, ok := ctx.Deadline()
	if !ok || time.Until(deadline) > mountWorkTimeout || time.Until(deadline) < mountWorkTimeout-time.Second {
		t.Fatal("挂载工作预算错误")
	}
	if recorder.deadline.Sub(deadline) != 5*time.Second {
		t.Fatal("响应写入余量错误", recorder.deadline, deadline)
	}
	parent, stop := context.WithCancel(context.Background())
	r = r.WithContext(parent)
	child, cancelChild := mountContext(httptest.NewRecorder(), r)
	defer cancelChild()
	stop()
	if child.Err() != context.Canceled {
		t.Fatal("客户端取消未传播")
	}
	var gate sync.Mutex
	calls := 0
	handler := tryMountOperation(&gate, func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.WriteHeader(http.StatusNoContent)
	})
	gate.Lock()
	w := httptest.NewRecorder()
	handler(w, r)
	gate.Unlock()
	if w.Code != http.StatusConflict || calls != 0 {
		t.Fatal("竞争操作不应排队或执行", w.Code, calls)
	}
	w = httptest.NewRecorder()
	handler(w, r)
	if w.Code != http.StatusNoContent || calls != 1 {
		t.Fatal("操作槽未归还", w.Code, calls)
	}
}

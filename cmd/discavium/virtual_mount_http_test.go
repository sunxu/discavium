package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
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
	request("GET", mountAPI+"/published/unknown/issues", "", "", 409)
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

func TestVirtualIssueDisplayHTTP(t *testing.T) {
	ctx := t.Context()
	s, err := archive.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	r, err := s.CreateRelease(ctx, archive.Release{Title: "问题项发行版"})
	if err != nil {
		t.Fatal(err)
	}
	n := int64(1)
	discRaw := "CD 01"
	d, err := s.CreateDisc(ctx, archive.Disc{ReleaseID: r.ID, Number: &n, RawNumber: &discRaw})
	if err != nil {
		t.Fatal(err)
	}
	title := "未输出曲目 A"
	a, err := s.CreateReleaseTrack(ctx, archive.ReleaseTrack{DiscID: d.ID, Number: &n, Title: &title})
	if err != nil {
		t.Fatal(err)
	}
	raw := "A2"
	b, err := s.CreateReleaseTrack(ctx, archive.ReleaseTrack{DiscID: d.ID, RawNumber: &raw})
	if err != nil {
		t.Fatal(err)
	}
	manager := virtualmount.NewManager(s)
	previews := new(virtualPreviewCache)
	defer previews.clear()
	mux := http.NewServeMux()
	registerVirtualMountRoutes(mux, s, manager, previews)
	body := `{"release_ids":[` + strconv.FormatInt(r.ID, 10) + `]}`
	req := httptest.NewRequest("POST", mountAPI+"/preview", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	var result struct {
		SnapshotID string `json:"snapshot_id"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &result); w.Code != 200 || err != nil || result.SnapshotID == "" {
		t.Fatal("预览失败", w.Code, w.Body.String(), err)
	}
	read := func(after string) []archive.VirtualIssueDisplay {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", mountAPI+"/previews/"+result.SnapshotID+"/issues?limit=1&after="+after, nil))
		var rows []archive.VirtualIssueDisplay
		if err := json.Unmarshal(w.Body.Bytes(), &rows); w.Code != 200 || err != nil {
			t.Fatal("问题页读取失败", w.Code, w.Body.String(), err)
		}
		return rows
	}
	first := read("0")
	if len(first) != 1 || first[0].TrackID != a.ID || first[0].Reason != "missing_asset_link" || first[0].Current == nil {
		t.Fatal("首条问题项身份或原因不符", first)
	}
	v := first[0].Current
	if v.ReleaseTitle != r.Title || v.DiscNumber == nil || *v.DiscNumber != n || v.DiscRaw == nil || *v.DiscRaw != discRaw || v.TrackNumber == nil || *v.TrackNumber != n || v.TrackTitle == nil || *v.TrackTitle != title {
		t.Fatal("当前登记资料不符", v)
	}
	second := read(strconv.FormatInt(a.ID, 10))
	if len(second) != 1 || second[0].TrackID != b.ID || second[0].Current == nil || second[0].Current.TrackNumber != nil || second[0].Current.TrackRaw == nil || *second[0].Current.TrackRaw != raw || second[0].Current.TrackTitle != nil || len(read(strconv.FormatInt(b.ID, 10))) != 0 {
		t.Fatal("分页或未知资料不符", second)
	}
	missing, err := s.DescribeVirtualIssues(ctx, []archive.VirtualIssue{{TrackID: 99999, Reason: "missing_asset_link"}})
	if err != nil || len(missing) != 1 || missing[0].Current != nil || missing[0].Reason != "missing_asset_link" {
		t.Fatal("缺失登记不得伪造身份", missing, err)
	}
	tooMany := make([]archive.VirtualIssue, 501)
	if _, err := s.DescribeVirtualIssues(ctx, tooMany); err == nil {
		t.Fatal("问题项身份查询未限制分页规模")
	}
	changed := "当前已修改的标题"
	a.Title = &changed
	if err := s.UpdateReleaseTrack(ctx, a); err != nil {
		t.Fatal(err)
	}
	current := read("0")
	if len(current) != 1 || current[0].Current == nil || current[0].Current.TrackTitle == nil || *current[0].Current.TrackTitle != changed || current[0].Reason != first[0].Reason || manager.Status().State != "idle" {
		t.Fatal("当前登记与冻结问题事实混淆", current)
	}
	t.Log("V060_VIRTUAL_ISSUE_DISPLAY_PASS paged=true current_identity=true unknown=true raw_position=true bounded=true snapshot_reason_unchanged=true idle=true")
}

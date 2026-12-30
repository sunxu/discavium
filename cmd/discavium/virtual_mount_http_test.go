package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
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

// TestMountPathHTTPIdentityAndErrors 覆盖 HTTP 挂载入口的尾分隔符归一与逐原因错误区分。
// Windows 专属原因（exists、parent_missing、parent_invalid）走 absent 分支，仅在 Windows
// 语义下可达；本机（POSIX）以注释说明，不做伪造。changed 原因为 TOCTOU 竞态，无法在测试
// 中确定性触发；真实权限场景需受限账户，本地以 chmod 模拟并在日志中标明。
func TestMountPathHTTPIdentityAndErrors(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX 语义专项；Windows 专属原因与语义另行验收")
	}
	ctx := context.Background()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dataDir := filepath.Join(root, "data")
	base := filepath.Join(root, "mounts")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(base, 0o755); err != nil {
		t.Fatal(err)
	}
	s, err := archive.Open(ctx, dataDir)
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

	doMount := func(path string) *httptest.ResponseRecorder {
		body, err := json.Marshal(map[string]any{"release_ids": []int64{999}, "path": path})
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, mountAPI+"/mount", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Discavium-Write", "1")
		req.Host = "127.0.0.1:18590"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	// 负例：按具体原因断言 409 与错误前缀，防止多原因合并成同一泛化错误。
	negative := func(caseName, path, reason string) {
		w := doMount(path)
		resp := w.Body.String()
		if w.Code != http.StatusConflict || !strings.Contains(resp, "挂载路径/"+reason+": ") {
			t.Fatalf("%s: 期望 409 挂载路径/%s，实际 %d %s", caseName, reason, w.Code, resp)
		}
	}

	// format：Clean 不等价、相对路径与根路径统一归入格式拒绝。
	// 必须用原始拼接而非 filepath.Join：Join 会清理 /. 与 // 段，使非规范输入
	// 无法到达处理器的 filepath.Clean(path) != path 检查。
	fmtDir := filepath.Join(base, "fmt")
	if err := os.MkdirAll(fmtDir, 0o755); err != nil {
		t.Fatal(err)
	}
	negative("format_dot_segment", fmtDir+"/.", "format")
	negative("format_double_slash", base+"//a//b", "format")
	negative("format_relative", "relative/dir", "format")
	negative("format_root", string(filepath.Separator), "format")

	// missing：父目录存在但目标不存在。
	negative("missing", filepath.Join(base, "absent-dir"), "missing")

	// unknown：目标路径中段不是目录（ENOTDIR 非 EACCES/EEXIST 类），归入未知原因。
	filePath := filepath.Join(base, "regular-file")
	if err := os.WriteFile(filePath, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	negative("unknown_enotdir", filepath.Join(filePath, "child"), "unknown")

	// not_directory：目标本身是普通文件。
	negative("not_directory", filePath, "not_directory")

	// not_empty：目标为非空目录。
	notEmpty := filepath.Join(base, "not-empty")
	if err := os.MkdirAll(notEmpty, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(notEmpty, "occupied"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	negative("not_empty", notEmpty, "not_empty")

	// permission：chmod 模拟受限目录（真实受限账户场景转 O2 现场验证，此处标明为模拟）。
	permDir := filepath.Join(base, "perm-denied")
	if err := os.MkdirAll(permDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(permDir, 0o000); err != nil {
		t.Fatal(err)
	}
	negative("permission_simulated_chmod", permDir, "permission")
	if err := os.Chmod(permDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// unsafe：经链接目录访问时 CanonicalDir 与输入不一致。
	realDir := filepath.Join(base, "realdir")
	childDir := filepath.Join(realDir, "child")
	if err := os.MkdirAll(childDir, 0o755); err != nil {
		t.Fatal(err)
	}
	linkPath := filepath.Join(base, "link")
	if err := os.Symlink(realDir, linkPath); err != nil {
		t.Fatal(err)
	}
	negative("unsafe_via_symlink", filepath.Join(linkPath, "child"), "unsafe")

	// conflict：dataDir 内部空子目录与存储重叠。
	dataSub := filepath.Join(dataDir, "data-sub")
	if err := os.MkdirAll(dataSub, 0o755); err != nil {
		t.Fatal(err)
	}
	negative("conflict_datadir_overlap", dataSub, "conflict")

	// conflict：既有预留占位与 HTTP 挂载冲突；失败挂载不创建预留，单一占位即可。
	reserved := filepath.Join(base, "reserved")
	if err := os.MkdirAll(reserved, 0o755); err != nil {
		t.Fatal(err)
	}
	release, releaseFn, err := s.ReserveVirtualMount(ctx, reserved)
	if err != nil {
		t.Fatal(err)
	}
	_ = release
	negative("conflict_reservation", reserved, "conflict")
	// 栅栏必须立即释放，不能留到测试结束：首挂载要求零已有栅栏，
	// 且 ownPath=="" 时任何活跃栅栏都会拒绝新路径（virtual_mount.go 预留检查）。
	// 若 defer 至此，后续正例会被本栅栏误判为冲突（实测确认，勿改回 defer）。
	if err := releaseFn(); err != nil {
		t.Fatal(err)
	}

	// 正例：路径本身合法，应通过路径检查进入后续发布校验；本机无 /dev/fuse，
	// 实际挂载成功转 O1/O2 现场验收，此处只证明路径层无错误。
	// release_ids 统一为 999：合法路径应越过路径检查，在发布校验处得到 404。
	okPlain := filepath.Join(base, "ok-plain")
	if err := os.MkdirAll(okPlain, 0o755); err != nil {
		t.Fatal(err)
	}
	cjkDir := filepath.Join(base, "中文 空格")
	if err := os.MkdirAll(cjkDir, 0o755); err != nil {
		t.Fatal(err)
	}
	positive := func(caseName, path string) {
		w := doMount(path)
		resp := w.Body.String()
		if strings.Contains(resp, "挂载路径/") {
			t.Fatalf("%s: 合法路径不得触发挂载路径错误：%d %s", caseName, w.Code, resp)
		}
		t.Logf("%s status=%d body=%q", caseName, w.Code, resp)
	}
	positive("positive_plain", okPlain)
	positive("positive_cjk_space", cjkDir)
	// 尾分隔符归一：带尾分隔符的合法路径与去分隔符路径为同一身份，不应报路径错误。
	positive("positive_trailing_separator", okPlain+string(filepath.Separator))
	t.Log("V070_MOUNT_PATH_HTTP_IDENTITY_PASS reasons=format|missing|unknown|not_directory|not_empty|permission_simulated|unsafe|conflict_datadir|conflict_reservation positives=identity_only_no_dev_fuse windows_causes=comment_only changed=toctou_not_deterministic")
}

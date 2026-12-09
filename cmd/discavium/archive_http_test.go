package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/sunxu/discavium/internal/archive"
)

func TestArchiveMemberHTTP(t *testing.T) {
	ctx := context.Background()
	root, data := t.TempDir(), t.TempDir()
	source := filepath.Join(root, "original.log")
	if err := os.WriteFile(source, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := archive.Open(ctx, data)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.Scan(ctx, root, false); err != nil {
		t.Fatal(err)
	}
	files, err := s.List(ctx, 0, 50)
	if err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
	mux := http.NewServeMux()
	registerArchiveRoutes(mux, s)
	h := localAPIHandler(mux, "localhost:18590", "localhost:18590")
	req := func(path, body, intent string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest("POST", path, strings.NewReader(body))
		r.Host = "localhost:18590"
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Discavium-Write", intent)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s: %d != %d: %s", path, w.Code, want, w.Body.String())
		}
		return w
	}
	req("/api/archives", `{"name":"Fixture"}`, "", 403)
	req("/api/archives", `{"name":" "}`, "1", 400)
	req("/api/archives", `{"name":"Fixture","source_kind":"rip"}`, "1", 400)
	var g archive.Group
	w := req("/api/archives", `{"name":"Fixture"}`, "1", 201)
	if err := json.Unmarshal(w.Body.Bytes(), &g); err != nil || g.ID <= 0 || g.SourceKind != "unknown" || g.CollectionState != "unknown" {
		t.Fatal(g, err)
	}
	for _, tc := range []struct {
		query string
		code  int
		count int
	}{
		{"?kind=unidentified&limit=1", 200, 1},
		{"?kind=unidentified&after=" + strconv.FormatInt(g.ID, 10), 200, 0},
		{"?kind=additional_source", 200, 0},
		{"?kind=invalid", 400, 0},
		{"?kind=unidentified&limit=501", 400, 0},
	} {
		r := httptest.NewRequest("GET", "/api/archives/pending"+tc.query, nil)
		r.Host = "localhost:18590"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.code {
			t.Fatal(tc.query, w.Code, w.Body.String())
		}
		if tc.code == 200 {
			var rows []archive.Group
			if err := json.Unmarshal(w.Body.Bytes(), &rows); err != nil || len(rows) != tc.count || (tc.count == 1 && rows[0].ID != g.ID) {
				t.Fatal(tc.query, rows, err)
			}
		}
	}
	memberPath := "/api/archives/" + strconv.FormatInt(g.ID, 10) + "/members"
	id := strconv.FormatInt(files[0].OriginalFileID, 10)
	add := `{"original_file_ids":[` + id + `]}`
	req(memberPath, add, "", 403)
	req(memberPath, `{"original_file_ids":[]}`, "1", 400)
	req(memberPath, `{"original_file_ids":[0]}`, "1", 400)
	req(memberPath, `{"original_file_ids":[`+id+`,999999]}`, "1", 409)
	read := func() []archive.Member {
		t.Helper()
		out, err := s.Members(ctx, g.ID, 0, 50)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if len(read()) != 0 {
		t.Fatal("失败批次未整体回滚")
	}
	req(memberPath, add, "1", 204)
	req(memberPath, add, "1", 204)
	first := read()
	if len(first) != 1 || first[0].EndedAt != nil {
		t.Fatal(first)
	}
	end := memberPath + "/" + strconv.FormatInt(first[0].ID, 10) + "/end"
	req(end, "{}", "", 403)
	req(end, "null", "1", 400)
	req("/api/archives/999999/members/"+strconv.FormatInt(first[0].ID, 10)+"/end", "{}", "1", 409)
	req(end, "{}", "1", 204)
	req(memberPath, add, "1", 204)
	req(end, "{}", "1", 409)
	history := read()
	if len(history) != 2 || history[0].EndedAt == nil || history[1].EndedAt != nil || history[0].OriginalFileID != history[1].OriginalFileID {
		t.Fatal("旧解除请求影响新关系或历史丢失", history)
	}
	evidencePath := "/api/archives/" + strconv.FormatInt(g.ID, 10) + "/member-evidence"
	getEvidence := func(query string, want int) []archive.MemberEvidence {
		t.Helper()
		r := httptest.NewRequest("GET", evidencePath+query, nil)
		r.Host = "localhost:18590"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("member evidence: %d != %d: %s", w.Code, want, w.Body.String())
		}
		var rows []archive.MemberEvidence
		if want == 200 {
			if err := json.Unmarshal(w.Body.Bytes(), &rows); err != nil {
				t.Fatal(err)
			}
		}
		return rows
	}
	page := getEvidence("?limit=1", 200)
	if len(page) != 1 || page[0].ID != history[0].ID || page[0].EndedAt == nil || page[0].LocationCount != 1 || page[0].RelativePath != "original.log" || page[0].Size != 8 || page[0].ObservationState != "observed_unverified" {
		t.Fatal(page)
	}
	next := getEvidence("?limit=1&after="+strconv.FormatInt(page[0].ID, 10), 200)
	if len(next) != 1 || next[0].ID != history[1].ID || next[0].EndedAt != nil || next[0].OriginalFileID != files[0].OriginalFileID {
		t.Fatal(next)
	}
	getEvidence("?limit=501", 400)
	getEvidence("?after=-1", 400)
	body, err := os.ReadFile(source)
	if err != nil || string(body) != "original" {
		t.Fatal("原件变化", err)
	}
}

func TestUngroupedPreviewHTTP(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.log"), []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := archive.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	scan, err := s.Scan(ctx, root, false)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	registerArchiveRoutes(mux, s)
	h := localAPIHandler(mux, "localhost:18590", "localhost:18590")
	get := func(query string, want int) []archive.Entry {
		t.Helper()
		r := httptest.NewRequest("GET", "/api/archives/ungrouped-files"+query, nil)
		r.Host = "localhost:18590"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s: %d != %d: %s", query, w.Code, want, w.Body.String())
		}
		var rows []archive.Entry
		if want == 200 {
			if err := json.Unmarshal(w.Body.Bytes(), &rows); err != nil {
				t.Fatal(err)
			}
		}
		return rows
	}
	rows := get("?limit=1", 200)
	if len(rows) != 1 || rows[0].StorageID != scan.StorageID {
		t.Fatal(rows)
	}
	storage := strconv.FormatInt(scan.StorageID, 10)
	if len(get("?storage_id="+storage+"&dir=.", 200)) != 1 {
		t.Fatal("明确目录查询未返回登记记录")
	}
	for _, query := range []string{"?dir=.", "?storage_id=" + storage, "?storage_id=" + storage + "&dir=../", "?limit=501", "?after=-1"} {
		get(query, 400)
	}
	g, err := s.CreateGroup(ctx, "Fixture")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddMember(ctx, g.ID, rows[0].OriginalFileID); err != nil {
		t.Fatal(err)
	}
	if len(get("", 200)) != 0 {
		t.Fatal("已归组文件仍在预览中")
	}
}

func TestUngroupedEvidenceHTTP(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "rip.log"), []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := archive.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.Scan(ctx, root, false); err != nil {
		t.Fatal(err)
	}
	files, err := s.ListUngrouped(ctx, 0, "", 0, 50)
	if err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
	mux := http.NewServeMux()
	registerArchiveRoutes(mux, s)
	h := localAPIHandler(mux, "localhost:18590", "localhost:18590")
	post := func(body, intent string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest("POST", "/api/archives/ungrouped-preview", strings.NewReader(body))
		r.Host = "localhost:18590"
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Discavium-Write", intent)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%d != %d: %s", w.Code, want, w.Body.String())
		}
		return w
	}
	f := files[0]
	source := archive.UngroupedSource{LocationID: f.ID, OriginalFileID: f.OriginalFileID, VersionID: f.VersionID}
	body := func(sources ...archive.UngroupedSource) string {
		b, err := json.Marshal(map[string][]archive.UngroupedSource{"sources": sources})
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	post(body(source), "", 403)
	post("null", "1", 400)
	post(body(source, source), "1", 400)
	post(`{"sources":[],"unknown":true}`, "1", 400)
	stale := source
	stale.VersionID++
	post(body(stale), "1", 409)
	localPost := func(src archive.UngroupedSource, intent string, want int) {
		t.Helper()
		data, err := json.Marshal(map[string]any{"sources": []archive.UngroupedSource{src}, "conditions": map[string]string{"text": "Album"}})
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("POST", "/api/archives/ungrouped-local-candidates", strings.NewReader(string(data)))
		r.Host = "localhost:18590"
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Discavium-Write", intent)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%d != %d: %s", w.Code, want, w.Body.String())
		}
	}
	localPost(source, "", 403)
	localPost(source, "1", 400)
	localPost(stale, "1", 409)
	w := post(body(source), "1", 200)
	var rows []archive.UngroupedEvidence
	if err := json.Unmarshal(w.Body.Bytes(), &rows); err != nil || len(rows) != 1 || rows[0].TagState != "not_available" || rows[0].File.VersionID != f.VersionID {
		t.Fatal(rows, err)
	}
	g, err := s.CreateGroup(ctx, "confirmed")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddMember(ctx, g.ID, f.OriginalFileID); err != nil {
		t.Fatal(err)
	}
	post(body(source), "1", 409)
}

func TestAtomicArchiveHTTP(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "rip.log"), []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := archive.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.Scan(ctx, root, false); err != nil {
		t.Fatal(err)
	}
	files, err := s.ListUngrouped(ctx, 0, "", 0, 50)
	if err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
	mux := http.NewServeMux()
	registerArchiveRoutes(mux, s)
	h := localAPIHandler(mux, "localhost:18590", "localhost:18590")
	post := func(body, intent string, want int) string {
		t.Helper()
		r := httptest.NewRequest("POST", "/api/archives/ungrouped-confirm", strings.NewReader(body))
		r.Host = "localhost:18590"
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Discavium-Write", intent)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%d != %d: %s", w.Code, want, w.Body.String())
		}
		return w.Body.String()
	}
	f := files[0]
	input := archive.ReviewedArchive{RequestKey: "archive-http-0001", Name: "Fixture", Sources: []archive.UngroupedSource{{LocationID: f.ID, OriginalFileID: f.OriginalFileID, VersionID: f.VersionID}}}
	body := func() string {
		b, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	post(body(), "", 403)
	post("null", "1", 400)
	post(`{"name":"Fixture","sources":[],"unknown":true}`, "1", 400)
	input.Sources[0].VersionID++
	post(body(), "1", 409)
	input.Sources[0].VersionID--
	first := post(body(), "1", 200)
	if replay := post(body(), "1", 200); replay != first {
		t.Fatal("同键重试返回不同凭据", replay)
	}
	input.Name = "Changed"
	post(body(), "1", 409)
	input.RequestKey = "archive-http-0002"
	post(body(), "1", 409)
	groups, err := s.Groups(ctx, 0, 50)
	if err != nil || len(groups) != 1 {
		t.Fatal(groups, err)
	}
}

// 通过正式 HTTP 路由确认超过旧 50 成员限制的完整档案。
func TestLargeAtomicArchiveHTTP(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	for i := 0; i < 51; i++ {
		name := strconv.Itoa(i) + ".log"
		if err := os.WriteFile(filepath.Join(root, name), []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
	}
	s, err := archive.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.Scan(ctx, root, false); err != nil {
		t.Fatal(err)
	}
	files, err := s.ListUngrouped(ctx, 0, "", 0, 100)
	if err != nil || len(files) != 51 {
		t.Fatal(len(files), err)
	}
	sources := make([]archive.UngroupedSource, 0, len(files))
	for _, f := range files {
		sources = append(sources, archive.UngroupedSource{LocationID: f.ID, OriginalFileID: f.OriginalFileID, VersionID: f.VersionID})
	}
	mux := http.NewServeMux()
	registerArchiveRoutes(mux, s)
	h := localAPIHandler(mux, "localhost:18590", "localhost:18590")
	post := func(path string, value any, want int) string {
		t.Helper()
		body, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("POST", path, strings.NewReader(string(body)))
		r.Host = "localhost:18590"
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Discavium-Write", "1")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%d != %d: %s", w.Code, want, w.Body.String())
		}
		return w.Body.String()
	}
	var rows []archive.UngroupedEvidence
	if err := json.Unmarshal([]byte(post("/api/archives/ungrouped-preview", map[string]any{"sources": sources}, 200)), &rows); err != nil || len(rows) != 51 {
		t.Fatal(len(rows), err)
	}
	input := archive.ReviewedArchive{RequestKey: "archive-large-http-0001", Name: "大档案", Sources: sources}
	first := post("/api/archives/ungrouped-confirm", input, 200)
	var receipt archive.ArchiveCreationReceipt
	if err := json.Unmarshal([]byte(first), &receipt); err != nil || len(receipt.Sources) != 51 {
		t.Fatal(len(receipt.Sources), err)
	}
	if replay := post("/api/archives/ungrouped-confirm", input, 200); replay != first {
		t.Fatal("重放凭据变化")
	}
	input.RequestKey = "archive-large-http-0002"
	post("/api/archives/ungrouped-confirm", input, 409)
	groups, err := s.Groups(ctx, 0, 100)
	if err != nil || len(groups) != 1 {
		t.Fatal(groups, err)
	}
	t.Log("V070_LARGE_ARCHIVE_HTTP_PASS members=51 replay=true exclusive=true")
}

func TestArchiveCandidatesHTTP(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	for _, name := range []string{"album", "album-other"} {
		dir := filepath.Join(root, name)
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "rip.log"), []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
	}
	s, err := archive.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	scan, err := s.Scan(ctx, root, false)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	registerArchiveRoutes(mux, s)
	h := localAPIHandler(mux, "localhost:18590", "localhost:18590")
	get := func(query string, want int) string {
		t.Helper()
		r := httptest.NewRequest("GET", "/api/archives/ungrouped-candidates"+query, nil)
		r.Host = "localhost:18590"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%d != %d: %s", w.Code, want, w.Body.String())
		}
		return w.Body.String()
	}
	scope := "?storage_id=" + strconv.FormatInt(scan.StorageID, 10)
	get("", 400)
	get(scope+"&dir=../", 400)
	var rows []archive.ArchiveCandidate
	if err := json.Unmarshal([]byte(get(scope+"&dir=album", 200)), &rows); err != nil || len(rows) != 1 || rows[0].Directory != "album" || len(rows[0].Members) != 1 {
		t.Fatal(rows, err)
	}
	f := rows[0].Members[0]
	_, err = s.ConfirmUngroupedArchive(ctx, archive.ReviewedArchive{RequestKey: "archive-candidate-http-0001", Name: "Album", Sources: []archive.UngroupedSource{{LocationID: f.ID, OriginalFileID: f.OriginalFileID, VersionID: f.VersionID}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(get(scope+"&dir=album", 200)), &rows); err != nil || len(rows) != 0 {
		t.Fatal("已确认成员仍进入候选", rows, err)
	}
	t.Log("V070_ARCHIVE_CANDIDATES_HTTP_PASS exact_scope=true invalid_rejected=true registered_excluded=true")
}

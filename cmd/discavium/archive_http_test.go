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
	body, err := os.ReadFile(source)
	if err != nil || string(body) != "original" {
		t.Fatal("原件变化", err)
	}
}

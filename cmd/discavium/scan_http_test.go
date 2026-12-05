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
)

func TestRegisteredScanHTTP(t *testing.T) {
	ctx := context.Background()
	root, data := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "source.log"), []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := archive.Open(ctx, data)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	first, err := s.Scan(ctx, root, false)
	if err != nil || first.StorageID != 1 {
		t.Fatal(first, err)
	}
	mux := http.NewServeMux()
	registerScanRoutes(mux, s, ctx)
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
	const path = "/api/storages/1/scan"
	req(path, "{}", "", 403)
	req(path, `{"path":"/not-authorized"}`, "1", 400)
	req(path, "null", "1", 400)
	req("/api/storages/999/scan", "{}", "1", 404)
	w := req(path, `{"full":true}`, "1", 200)
	var out struct {
		OK     bool               `json:"ok"`
		Result archive.ScanResult `json:"result"`
	}
	if err = json.Unmarshal(w.Body.Bytes(), &out); err != nil || !out.OK || out.Result.Unchanged != 1 || out.Result.NewObservations != 0 {
		t.Fatal(out, err)
	}
	req("/api/scans/1/abandon", "{}", "1", 409)
	tasks, err := s.Tasks(ctx, 0, 100)
	if err != nil || len(tasks) != 2 || tasks[1].State != "complete" {
		t.Fatal(tasks, err)
	}
	body, err := os.ReadFile(filepath.Join(root, "source.log"))
	if err != nil || string(body) != "original" {
		t.Fatal("原件变化", err)
	}
}

func TestAuthorizedRootScanHTTP(t *testing.T) {
	ctx := context.Background()
	root, data := t.TempDir(), t.TempDir()
	nested := filepath.Join(root, "nested")
	if err := os.Mkdir(nested, 0700); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(nested, "original.log")
	if err := os.WriteFile(source, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := archive.Open(ctx, data)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	mux := http.NewServeMux()
	registerScanRoutes(mux, s, ctx)
	h := localAPIHandler(mux, "localhost:18590", "localhost:18590")
	req := func(body, intent string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest("POST", "/api/storages/scan", strings.NewReader(body))
		r.Host = "localhost:18590"
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Discavium-Write", intent)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("登记扫描：%d != %d: %s", w.Code, want, w.Body.String())
		}
		return w
	}
	payload := func(path string, authorized bool) string {
		body, err := json.Marshal(map[string]any{"path": path, "authorized": authorized, "full": false})
		if err != nil {
			t.Fatal(err)
		}
		return string(body)
	}
	req(payload(root, true), "", 403)
	req(payload(root, false), "1", 400)
	req(payload("relative", true), "1", 400)
	req("null", "1", 400)
	req(payload(data, true), "1", 409)
	storages, err := s.Storages(ctx)
	if err != nil || len(storages) != 0 {
		t.Fatal("未授权或重叠请求创建登记", storages, err)
	}
	read := func(w *httptest.ResponseRecorder) archive.ScanResult {
		t.Helper()
		var out struct {
			OK     bool               `json:"ok"`
			Result archive.ScanResult `json:"result"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || !out.OK {
			t.Fatal(out, err)
		}
		return out.Result
	}
	first := read(req(payload(root, true), "1", 200))
	if first.StorageID <= 0 || first.Observed != 1 || first.NewObservations != 1 {
		t.Fatal(first)
	}
	req(payload(nested, true), "1", 409)
	repeat := read(req(payload(root, true), "1", 200))
	if repeat.StorageID != first.StorageID || repeat.Unchanged != 1 || repeat.NewObservations != 0 {
		t.Fatal("重试产生重复身份", repeat)
	}
	storages, err = s.Storages(ctx)
	if err != nil || len(storages) != 1 {
		t.Fatal(storages, err)
	}
	files, err := s.List(ctx, 0, 50)
	if err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
	body, err := os.ReadFile(source)
	if err != nil || string(body) != "original" {
		t.Fatal("原件变化", err)
	}
}

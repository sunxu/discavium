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

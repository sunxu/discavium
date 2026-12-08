package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sunxu/discavium/internal/archive"
)

func TestLocalBackupHTTP(t *testing.T) {
	ctx := context.Background()
	s, err := archive.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	mux := http.NewServeMux()
	registerBackupRoutes(mux, s, ctx)
	h := localAPIHandler(mux, "localhost:18590", "localhost:18590")
	request := func(method, path, body, intent, origin string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Host = "localhost:18590"
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Discavium-Write", intent)
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatal(method, path, w.Code, want, w.Body.String())
		}
		return w
	}
	request("POST", backupAPI, "{}", "", "", 403)
	request("POST", backupAPI, "{}", "1", "http://evil.test", 403)
	request("POST", backupAPI, `{"directory":"/tmp"}`, "1", "", 400)
	request("POST", backupAPI+"/verify", `{"name":"../other"}`, "1", "", 400)
	request("GET", backupAPI+"?after=../other", "", "", "", 400)
	w := request("POST", backupAPI, "{}", "1", "", 200)
	var receipt struct {
		Name     string                 `json:"name"`
		Manifest archive.BackupManifest `json:"manifest"`
	}
	if err = json.Unmarshal(w.Body.Bytes(), &receipt); err != nil || receipt.Name == "" || receipt.Manifest.DatabaseSHA256 == "" {
		t.Fatal(w.Body.String(), err)
	}
	w = request("GET", backupAPI, "", "", "", 200)
	if !strings.Contains(w.Body.String(), receipt.Name) {
		t.Fatal("未列出备份", w.Body.String())
	}
	w = request("GET", backupAPI+"/inventory", "", "", "", 200)
	var inventory []archive.LocalBackupObservation
	if err := json.Unmarshal(w.Body.Bytes(), &inventory); err != nil || len(inventory) != 1 || inventory[0].Name != receipt.Name || inventory[0].State != "unverified" {
		t.Fatal(w.Body.String(), err)
	}
	request("GET", backupAPI+"/inventory?after=../other", "", "", "", 400)
	request("POST", backupAPI+"/verify", `{"name":"`+receipt.Name+`"}`, "1", "", 200)
	request("POST", backupAPI+"/restore", `{"name":"`+receipt.Name+`","expected_sha256":"`+strings.Repeat("0", 64)+`"}`, "1", "", 409)
	request("POST", backupAPI+"/restore", `{"name":"`+receipt.Name+`","expected_sha256":"`+receipt.Manifest.DatabaseSHA256+`","parent":"/tmp"}`, "1", "", 400)
	request("POST", backupAPI+"/restore", `{"name":"`+receipt.Name+`","expected_sha256":"`+receipt.Manifest.DatabaseSHA256+`"}`, "1", "", 200)
}

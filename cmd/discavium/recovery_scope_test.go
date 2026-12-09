package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sunxu/discavium/internal/archive"
)

func TestRecoveryScopeHTTP(t *testing.T) {
	s, err := archive.Open(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	scope, err := s.RecoveryScope()
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	registerRecoveryScope(mux, scope)
	registerReleaseRoutes(mux, s)
	h := localAPIHandler(recoveryScopeGuard(mux, scope), "localhost:18590", "localhost:18590")
	request := func(method, path, body, header string, status int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Host = "localhost:18590"
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Discavium-Write", "1")
		if header != "" {
			r.Header.Set(recoveryScopeHeader, header)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %s: %d != %d: %s", method, path, w.Code, status, w.Body.String())
		}
		return w
	}
	var response map[string]string
	w := request("GET", "/api/recovery-scope", "", "", 200)
	if err = json.Unmarshal(w.Body.Bytes(), &response); err != nil || response["scope"] != scope {
		t.Fatal("恢复域响应不符", err)
	}
	request("POST", "/api/releases", `{"title":"wrong instance"}`, strings.Repeat("f", 64), 412)
	request("GET", "/api/releases", "", strings.Repeat("f", 64), 412)
	w = request("GET", "/api/releases", "", scope, 200)
	if w.Body.String() != "[]\n" {
		t.Fatal("错误恢复域产生写入", w.Body.String())
	}
	request("POST", "/api/releases", `{"title":"current instance"}`, scope, 201)
	request("POST", "/api/releases", `{"title":"legacy local client"}`, "", 201)
	t.Log("V070_RECOVERY_SCOPE_HTTP_PASS stale_read_rejected=true stale_write_rejected=true current=true legacy_local_api=true")
}

package main

import (
	"encoding/json"
	"fmt"
	"github.com/sunxu/discavium/internal/archive"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCollectionTargetsHTTP(t *testing.T) {
	s, e := archive.Open(t.Context(), t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	mux := http.NewServeMux()
	registerReleaseRoutes(mux, s)
	h := localAPIHandler(mux, "localhost:18590", "localhost:18590")
	req := func(method, path string, body any, write string, status int, out any) {
		t.Helper()
		var raw []byte
		if body != nil {
			raw, _ = json.Marshal(body)
		}
		r := httptest.NewRequest(method, path, strings.NewReader(string(raw)))
		r.Host = "localhost:18590"
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Discavium-Write", write)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %s: %d != %d %s", method, path, w.Code, status, w.Body.String())
		}
		if out != nil {
			if e := json.Unmarshal(w.Body.Bytes(), out); e != nil {
				t.Fatal(e)
			}
		}
	}
	g, e := s.CreateReleaseGroup(t.Context(), archive.ReleaseGroup{Title: "愿望测试"})
	if e != nil {
		t.Fatal(e)
	}
	key := fmt.Sprintf("g:%d", g.ID)
	yes := true
	change := archive.ManualTargetChange{Keys: []string{key}, Enable: &yes}
	var p archive.ManualTargetPreview
	req("POST", "/api/collection-targets/preview", change, "", 403, nil)
	req("POST", "/api/collection-targets/preview", change, "1", 200, &p)
	var v archive.CollectionTarget
	req("GET", "/api/collection-targets/"+key, nil, "", 200, &v)
	if v.Manual {
		t.Fatal(v)
	}
	confirm := map[string]any{"change": change, "evidence_key": p.EvidenceKey, "request_key": "manual-http-fixed-key"}
	req("POST", "/api/collection-targets/confirm", confirm, "1", 200, &p)
	req("POST", "/api/collection-targets/confirm", confirm, "1", 200, &p)
	req("GET", "/api/collection-targets/"+key, nil, "", 200, &v)
	if !v.Manual || v.Status != "review" {
		t.Fatal(v)
	}
	var list archive.CollectionTargetList
	req("GET", "/api/collection-targets?status=pending&limit=1", nil, "", 200, &list)
	if list.Total != 1 {
		t.Fatal(list)
	}
	req("GET", "/api/collection-targets?offset=-1", nil, "", 400, nil)
	req("GET", "/api/collection-targets/g:01", nil, "", 400, nil)
}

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

func TestReleaseBatchHTTP(t *testing.T) {
	ctx := context.Background()
	s, err := archive.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, title := range []string{"A", "B", "C"} {
		if _, err := s.CreateRelease(ctx, archive.Release{Title: title}); err != nil {
			t.Fatal(err)
		}
	}
	mux := http.NewServeMux()
	registerReleaseRoutes(mux, s)
	h := localAPIHandler(mux, "127.0.0.1:18590", "localhost:18590")
	request := func(method, path, body, header string, status int) string {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Host = "127.0.0.1:18590"
		r.Header.Set("X-Discavium-Write", header)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %s: %d want %d: %s", method, path, w.Code, status, w.Body.String())
		}
		return w.Body.String()
	}
	const body = `{"release_ids":[2,1],"field":"label","operation":"set","value":"Shared"}`
	request("POST", releaseBatchAPI+"/preview", body, "", 403)
	request("POST", releaseBatchAPI+"/preview", "null", "1", 400)
	request("POST", releaseBatchAPI+"/preview", strings.TrimSuffix(body, "}")+`,"extra":true}`, "1", 400)
	request("POST", releaseBatchAPI+"/preview", `{"release_ids":[1,1],"field":"label","operation":"cleared"}`, "1", 400)
	request("GET", releaseBatchAPI+"?after=-1", "", "", 400)
	var p archive.ReleaseBatchPreview
	if err := json.Unmarshal([]byte(request("POST", releaseBatchAPI+"/preview", body, "1", 200)), &p); err != nil {
		t.Fatal(err)
	}
	if p.ObjectCount != 2 || p.ChangedCount != 2 {
		t.Fatal(p)
	}
	if current, err := s.Release(ctx, 1); err != nil || current.Label != nil {
		t.Fatal(current, err)
	}
	v := archive.ReleaseBatchConfirm{RequestKey: "cross-release-http-fixture", Token: p.Token, Request: p.Request}
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	request("POST", releaseBatchAPI+"/confirm", string(raw), "", 403)
	confirmed := request("POST", releaseBatchAPI+"/confirm", string(raw), "1", 200)
	if replay := request("POST", releaseBatchAPI+"/confirm", string(raw), "1", 200); replay != confirmed {
		t.Fatal("确认重放不一致")
	}
	if current, err := s.Release(ctx, 3); err != nil || current.Label != nil {
		t.Fatal(current, err)
	}
	var list []archive.ReleaseBatchSummary
	if err := json.Unmarshal([]byte(request("GET", releaseBatchAPI+"?limit=1", "", "", 200)), &list); err != nil || len(list) != 1 || list[0].ReleaseCount != 2 {
		t.Fatal(list, err)
	}
	request("POST", releaseBatchAPI+"/1/restore", "{}", "", 403)
	request("POST", releaseBatchAPI+"/1/restore", "null", "1", 400)
	request("GET", releaseBatchAPI+"/999", "", "", 404)
	restored := request("POST", releaseBatchAPI+"/1/restore", "{}", "1", 200)
	if replay := request("POST", releaseBatchAPI+"/1/restore", "{}", "1", 200); replay != restored {
		t.Fatal("恢复重放不一致")
	}
	if got := request("GET", releaseBatchAPI+"/1", "", "", 200); got != restored {
		t.Fatal("历史读取不一致")
	}
	t.Log("N04_RELEASE_BATCH_HTTP_PASS explicit_intent=true strict_json=true read_only=true bounded_history=true replay=true scope_protected=true restore=true")
}

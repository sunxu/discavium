package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/sunxu/discavium/internal/archive"
)

func TestVerificationBatchHTTP(t *testing.T) {
	ctx := t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	root := t.TempDir()
	must(os.WriteFile(filepath.Join(root, "a.log"), []byte("abc"), 0600))
	s, err := archive.Open(ctx, t.TempDir())
	must(err)
	defer s.Close()
	_, err = s.Scan(ctx, root, false)
	must(err)
	files, err := s.List(ctx, 0, 100)
	must(err)
	if len(files) != 1 {
		t.Fatal(files)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/files/{id}/availability", func(w http.ResponseWriter, r *http.Request) {})
	registerVerificationRoutes(mux, s, ctx)
	h := localAPIHandler(mux, "127.0.0.1:18590", "localhost:18590")
	body, err := json.Marshal(map[string]any{"targets": []archive.VerificationTarget{{LocationID: files[0].ID, VersionID: files[0].VersionID}}})
	must(err)
	post := func(data []byte, write, origin string, status int) []byte {
		t.Helper()
		r := httptest.NewRequest("POST", "/api/files/verify-batch", bytes.NewReader(data))
		r.Host = "127.0.0.1:18590"
		r.Header.Set("X-Discavium-Write", write)
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("HTTP %d want %d: %s", w.Code, status, w.Body.String())
		}
		return w.Body.Bytes()
	}
	getReview := func(path string, status int) []archive.Entry {
		t.Helper()
		r := httptest.NewRequest("GET", "/api/files/review"+path, nil)
		r.Host = "127.0.0.1:18590"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("HTTP %d want %d: %s", w.Code, status, w.Body.String())
		}
		var rows []archive.Entry
		if status == 200 {
			must(json.Unmarshal(w.Body.Bytes(), &rows))
		}
		return rows
	}
	if rows := getReview("?state=no_baseline&limit=1", 200); len(rows) != 1 || rows[0] != files[0] {
		t.Fatal(rows)
	}
	if rows := getReview("?state=no_baseline&after="+fmt.Sprint(files[0].ID), 200); len(rows) != 0 {
		t.Fatal(rows)
	}
	if rows := getReview("?state=observation_attention", 200); len(rows) != 0 {
		t.Fatal(rows)
	}
	for _, path := range []string{"", "?state=offline", "?state=no_baseline&state=observation_attention", "?state=no_baseline&path=/tmp", "?state=no_baseline&limit=501", "?state=no_baseline&after=-1", "?state=no_baseline&limit=1&limit=2"} {
		getReview(path, 400)
	}
	post(body, "", "", 403)
	post(body, "1", "http://evil.test", 403)
	post([]byte("null"), "1", "", 400)
	post([]byte("{\"targets\":[],\"path\":\"/tmp\"}"), "1", "", 400)
	post([]byte("{\"targets\":[]}"), "1", "", 400)
	var result archive.VerificationBatch
	must(json.Unmarshal(post(body, "1", "", 200), &result))
	if len(result.Items) != 1 || result.Items[0].State != "baseline" || result.Items[0].Verification == nil || result.Items[0].Verification.VersionID != files[0].VersionID {
		t.Fatal(result)
	}
	if rows := getReview("?state=no_baseline", 200); len(rows) != 0 {
		t.Fatal("已有基准不再待首次校验", rows)
	}
	t.Log("V050_FILE_REVIEW_HTTP_PASS bounded=true current_binding=true invalid_rejected=true read_only=true")
	t.Log("V050_VERIFY_BATCH_HTTP_PASS same_origin=true explicit_versions=true no_path=true")
}

func TestVerifiedCopyComparisonHTTP(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	for _, name := range []string{"a.log", "b.log"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("same"), 0600); err != nil {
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
	files, err := s.List(ctx, 0, 100)
	if err != nil || len(files) != 2 {
		t.Fatal(files, err)
	}
	var ids []int64
	for _, file := range files {
		v, err := s.VerifyFile(ctx, file.ID)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, v.ID)
	}
	mux := http.NewServeMux()
	registerVerificationRoutes(mux, s, ctx)
	h := localAPIHandler(mux, "127.0.0.1:18590", "localhost:18590")
	q := fmt.Sprintf("left=%d&right=%d", ids[0], ids[1])
	get := func(query string, status int) []byte {
		t.Helper()
		r := httptest.NewRequest("GET", "/api/files/copy-comparison?"+query, nil)
		r.Host = "127.0.0.1:18590"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("HTTP %d want %d: %s", w.Code, status, w.Body.String())
		}
		return w.Body.Bytes()
	}
	get(q+"&path=/tmp", 400)
	get(q+"&left=1", 400)
	get("left=0&right=1", 400)
	get("left=999999&right=1", 404)
	get(fmt.Sprintf("left=%d&right=%d", ids[0], ids[0]), 400)
	var result archive.VerifiedCopyComparison
	if err := json.Unmarshal(get(q, 200), &result); err != nil {
		t.Fatal(err)
	}
	if result.Left.ID != ids[0] || result.Right.ID != ids[1] || result.Bytes != "equal_at_verification" || result.IndependentFaultDomain != "unknown" || result.CurrentHealth != "not_verified" {
		t.Fatal(result)
	}
	request := func(method, path, body, write, origin string, status int) []byte {
		t.Helper()
		r := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		r.Host = "127.0.0.1:18590"
		r.Header.Set("X-Discavium-Write", write)
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("HTTP %d want %d: %s", w.Code, status, w.Body.String())
		}
		return w.Body.Bytes()
	}
	path := fmt.Sprintf("/api/files/copy-candidates?verification_id=%d", ids[0])
	var candidates []archive.VerifiedCopyCandidate
	if err := json.Unmarshal(request("GET", path+"&limit=1", "", "", "", 200), &candidates); err != nil || len(candidates) != 1 || candidates[0].ID != ids[1] || candidates[0].RelativePath != "b.log" || candidates[0].SameObservedKey {
		t.Fatal(candidates, err)
	}
	if err := json.Unmarshal(request("GET", path+"&after="+fmt.Sprint(candidates[0].LocationID), "", "", "", 200), &candidates); err != nil || len(candidates) != 0 {
		t.Fatal(candidates, err)
	}
	for _, invalid := range []string{path+"&path=/tmp", path+"&verification_id=1", path+"&after=-1", path+"&limit=501", "/api/files/copy-candidates?verification_id=0"} {
		request("GET", invalid, "", "", "", 400)
	}
	t.Log("V050_COPY_CANDIDATES_HTTP_PASS explicit=true paged=true no_path=true no_write=true")
	if !result.Confirmable || result.DomainDeclarationAllowed {
		t.Fatal("同设备确认资格", result)
	}
	in := archive.ReviewedCopyConfirmation{RequestKey: "copy-confirm-http-1", LeftID: ids[0], RightID: ids[1], Token: result.Token, Confirmed: true}
	body, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	const endpoint = "/api/copy-confirmations"
	request("POST", endpoint, string(body), "", "", 403)
	request("POST", endpoint, string(body), "1", "http://evil.test", 403)
	request("POST", endpoint, "null", "1", "", 400)
	request("POST", endpoint, string(body[:len(body)-1])+",\"path\":\"/tmp\"}", "1", "", 400)
	var receipt archive.CopyConfirmation
	if err = json.Unmarshal(request("POST", endpoint, string(body), "1", "", 200), &receipt); err != nil || receipt.ID <= 0 {
		t.Fatal(receipt, err)
	}
	detail := fmt.Sprintf("%s/%d", endpoint, receipt.ID)
	var state archive.CopyConfirmationStatus
	if err = json.Unmarshal(request("GET", detail, "", "", "", 200), &state); err != nil || state.State != "registration_matches" {
		t.Fatal(state, err)
	}
	request("DELETE", detail, "", "", "", 403)
	request("DELETE", detail, "", "1", "", 204)
	request("POST", endpoint, string(body), "1", "", 200)
	if err = json.Unmarshal(request("GET", detail, "", "", "", 200), &state); err != nil || state.State != "ended" || state.Confirmation.EndedAt == nil {
		t.Fatal(state, err)
	}
	t.Log("V050_COPY_CONFIRMATION_HTTP_PASS same_origin=true no_path=true historical_replay=true ended=true")
	t.Log("V050_COPY_COMPARISON_HTTP_PASS explicit=true no_path=true read_only=true domain_unknown=true")
}

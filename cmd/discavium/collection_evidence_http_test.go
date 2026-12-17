package main

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/sunxu/discavium/internal/archive"
)

func TestIndependentEvidenceHTTPReceipt(t *testing.T) {
	ctx := context.Background()
	dir, root := t.TempDir(), t.TempDir()
	raw, err := hex.DecodeString("664c614380000022024c024c0000000000000ac442f0000006e400000000000000000000000000000000fff8701000024b1100000100ffffd197fff8701001024b7a00000200fffe6036fff8701002024bc700000300fffde2d3")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(root, "audio.flac"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	s, err := archive.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { s.Close() }()
	if _, err = s.Scan(ctx, root, true); err != nil {
		t.Fatal(err)
	}
	files, err := s.List(ctx, 0, 10)
	if err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
	a, err := s.CreateGroup(ctx, "原始档案")
	if err != nil {
		t.Fatal(err)
	}
	if err = s.AddMember(ctx, a.ID, files[0].OriginalFileID); err != nil {
		t.Fatal(err)
	}
	members, err := s.Members(ctx, a.ID, 0, 10)
	if err != nil || len(members) != 1 {
		t.Fatal(members, err)
	}
	release, err := s.CreateRelease(ctx, archive.Release{Title: "证据测试"})
	if err != nil {
		t.Fatal(err)
	}
	disc, err := s.CreateDisc(ctx, archive.Disc{ReleaseID: release.ID})
	if err != nil {
		t.Fatal(err)
	}
	n := int64(1)
	track, err := s.CreateReleaseTrack(ctx, archive.ReleaseTrack{DiscID: disc.ID, Number: &n})
	if err != nil {
		t.Fatal(err)
	}
	link, err := s.ConfirmArchiveRelease(ctx, a.ID, release.ID, "partial")
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.ConfirmTrackAsset(ctx, track.ID, link, members[0].ID, files[0].VersionID)
	if err != nil {
		t.Fatal(err)
	}
	// A first confirmation is separately undoable through the actual HTTP API.
	firstEvidence, err := s.ReleaseIndependentCollectionEvidence(ctx, release.ID, 0, 10)
	if err != nil || len(firstEvidence) != 1 || !firstEvidence[0].CanUndoConfirmation {
		t.Fatal(firstEvidence, err)
	}
	undoBody, err := json.Marshal(map[string]any{"evidence": firstEvidence[0], "request_key": "http-first-confirmation-undo"})
	if err != nil {
		t.Fatal(err)
	}
	httpCall := func(method, route string, body []byte, allowWrite bool) *httptest.ResponseRecorder {
		mux := http.NewServeMux()
		registerReleaseRoutes(mux, s)
		h := localAPIHandler(mux, "localhost:18590", "localhost:18590")
		req := httptest.NewRequest(method, route, bytes.NewReader(body))
		req.Host = "localhost:18590"
		req.Header.Set("Content-Type", "application/json")
		if allowWrite {
			req.Header.Set("X-Discavium-Write", "1")
		}
		out := httptest.NewRecorder()
		h.ServeHTTP(out, req)
		return out
	}
	undoRoute := "/api/releases/1/collection-evidence/undo-confirmation"
	if w := httpCall("POST", undoRoute, undoBody, false); w.Code != 403 {
		t.Fatal(w.Code, w.Body.String())
	}
	beforeUndo := httpCall("GET", "/api/releases/1/collection-evidence?state=needs_review", nil, false)
	if beforeUndo.Code != 200 || beforeUndo.Body.String() != "[]\n" {
		t.Fatal(beforeUndo.Code, beforeUndo.Body.String())
	}
	undo := httpCall("POST", undoRoute, undoBody, true)
	if undo.Code != 200 {
		t.Fatal(undo.Code, undo.Body.String())
	}
	var undone archive.IndependentCollectionEvidence
	if err = json.Unmarshal(undo.Body.Bytes(), &undone); err != nil || undone.State != "needs_review" || undone.EvidenceID != firstEvidence[0].EvidenceID || undone.ActiveLinks != 0 {
		t.Fatal(undone, err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = archive.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	replayUndo := httpCall("POST", undoRoute, undoBody, true)
	if replayUndo.Code != 200 || replayUndo.Body.String() != undo.Body.String() {
		t.Fatal(replayUndo.Code, replayUndo.Body.String())
	}
	pending := httpCall("GET", "/api/releases/1/collection-evidence?state=needs_review", nil, false)
	var pendingRows []archive.IndependentCollectionEvidence
	if pending.Code != 200 || json.Unmarshal(pending.Body.Bytes(), &pendingRows) != nil || len(pendingRows) != 1 || pendingRows[0].EvidenceID != undone.EvidenceID {
		t.Fatal(pending.Code, pending.Body.String())
	}
	if err = s.EndMember(ctx, a.ID, members[0].ID); err != nil {
		t.Fatal(err)
	}
	evidence, err := s.ReleaseIndependentCollectionEvidence(ctx, release.ID, 0, 10)
	if err != nil || len(evidence) != 1 || evidence[0].State != "needs_review" {
		t.Fatal(evidence, err)
	}
	body, err := json.Marshal(map[string]any{"evidence": evidence[0], "request_key": "http-independent-evidence-01"})
	if err != nil {
		t.Fatal(err)
	}
	call := func(write bool) *httptest.ResponseRecorder {
		mux := http.NewServeMux()
		registerReleaseRoutes(mux, s)
		h := localAPIHandler(mux, "localhost:18590", "localhost:18590")
		req := httptest.NewRequest("POST", "/api/releases/1/collection-evidence/exclude", bytes.NewReader(body))
		req.Host = "localhost:18590"
		req.Header.Set("Content-Type", "application/json")
		if write {
			req.Header.Set("X-Discavium-Write", "1")
		}
		out := httptest.NewRecorder()
		h.ServeHTTP(out, req)
		return out
	}
	if w := call(false); w.Code != 403 {
		t.Fatal(w.Code, w.Body.String())
	}
	first := call(true)
	if first.Code != 200 {
		t.Fatal(first.Code, first.Body.String())
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = archive.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	second := call(true)
	if second.Code != 200 || first.Body.String() != second.Body.String() {
		t.Fatal(first.Code, first.Body.String(), second.Code, second.Body.String())
	}
	var ended archive.IndependentCollectionEvidence
	if err = json.Unmarshal(first.Body.Bytes(), &ended); err != nil || !ended.CanReopen {
		t.Fatal(ended, err)
	}
	reopenBody, err := json.Marshal(map[string]any{"evidence": ended, "request_key": "http-reopen-evidence-01"})
	if err != nil {
		t.Fatal(err)
	}
	callReopen := func() *httptest.ResponseRecorder {
		mux := http.NewServeMux()
		registerReleaseRoutes(mux, s)
		h := localAPIHandler(mux, "localhost:18590", "localhost:18590")
		req := httptest.NewRequest("POST", "/api/releases/1/collection-evidence/reopen", bytes.NewReader(reopenBody))
		req.Host = "localhost:18590"
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Discavium-Write", "1")
		out := httptest.NewRecorder()
		h.ServeHTTP(out, req)
		return out
	}
	reopened := callReopen()
	if reopened.Code != 200 {
		t.Fatal(reopened.Code, reopened.Body.String())
	}
	var value archive.IndependentCollectionEvidence
	if err = json.Unmarshal(reopened.Body.Bytes(), &value); err != nil || value.State != "needs_review" || value.ActiveLinks != 0 {
		t.Fatal(value, err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = archive.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	again := callReopen()
	if again.Code != 200 || again.Body.String() != reopened.Body.String() {
		t.Fatal(again.Code, again.Body.String())
	}
	history, err := s.EvidenceReviewHistory(ctx, release.ID, ended.EvidenceID)
	if err != nil || len(history) != 3 || history[0].Action != "reopen" || history[2].Action != "undo" {
		t.Fatal(history, err)
	}
	after, err := os.ReadFile(filepath.Join(root, "audio.flac"))
	if err != nil || !bytes.Equal(raw, after) {
		t.Fatal("原件发生变化", err)
	}
}

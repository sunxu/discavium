package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sunxu/discavium/internal/archive"
	"github.com/sunxu/discavium/internal/musicbrainz"
)

type cachedDetailFixture struct {
	value   musicbrainz.SourceResult[musicbrainz.Release]
	enabled bool
}

func (s *cachedDetailFixture) WithCachedDetail(_ context.Context, id string, use func(musicbrainz.SourceResult[musicbrainz.Release]) error) error {
	if !s.enabled {
		return &musicbrainz.Error{Kind: musicbrainz.Disabled}
	}
	if s.value.Value.ID != id {
		return &musicbrainz.Error{Kind: musicbrainz.Review}
	}
	return use(s.value)
}

func TestReviewedMusicBrainzImportHTTP(t *testing.T) {
	ctx := context.Background()
	s, err := archive.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	one := 1
	releaseID := "11111111-1111-4111-8111-111111111111"
	source := &cachedDetailFixture{enabled: true, value: musicbrainz.SourceResult[musicbrainz.Release]{
		FetchedAt: "2026-01-01T00:00:00Z",
		Value: musicbrainz.Release{ID: releaseID, Title: "Fixture", Media: []musicbrainz.Medium{{Position: &one, TrackCount: &one, Tracks: []musicbrainz.Track{
			{ID: "22222222-2222-4222-8222-222222222222", Position: &one, Recording: &musicbrainz.Recording{ID: "33333333-3333-4333-8333-333333333333", Title: "Recording"}},
		}}}},
	}}
	mux := http.NewServeMux()
	registerMusicBrainzImportRoutes(mux, source, s)
	h := localAPIHandler(mux, "localhost:18590", "localhost:18590")
	request := func(method, path, body, intent string, want int) string {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Host = "localhost:18590"
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Discavium-Write", intent)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatal(path, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	previewPath := "/api/musicbrainz/import-preview"
	confirmPath := "/api/musicbrainz/import-confirm"
	body := `{"id":"` + releaseID + `"}`
	request("POST", previewPath, body, "", 403)
	var preview archive.MusicBrainzImportPreview
	if err := json.Unmarshal([]byte(request("POST", previewPath, body, "1", 200)), &preview); err != nil {
		t.Fatal(err)
	}
	input := archive.ReviewedMusicBrainzImport{RequestKey: "fixture-import-http-key", ReleaseMBID: releaseID, EvidenceKey: preview.EvidenceKey}
	raw, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	request("POST", confirmPath, strings.TrimSuffix(string(raw), "}")+`,"source":{"title":"forged"}}`, "1", 400)
	source.value.Value.Title = "Changed after review"
	request("POST", confirmPath, string(raw), "1", 409)
	releases, err := s.Releases(ctx, 0, 10)
	if err != nil || len(releases) != 0 {
		t.Fatal(releases, err)
	}
	source.value.Value.Title = "Fixture"
	first := request("POST", confirmPath, string(raw), "1", 200)
	source.enabled = false
	if again := request("POST", confirmPath, string(raw), "1", 200); again != first {
		t.Fatal("offline replay mismatch")
	}
	releases, err = s.Releases(ctx, 0, 10)
	if err != nil || len(releases) != 1 {
		t.Fatal(releases, err)
	}
	request("POST", previewPath, body, "1", 403)
	request("GET", "/api/releases/1/musicbrainz-import", "", "", 200)
	t.Log("N03_IMPORT_HTTP_PASS server_evidence=true forged_rejected=true stale_rejected=true explicit_intent=true replay_offline=true one_release=true no_network=true")

	// 字段采用沿用真实 Store 及同一 HTTP 本机权限防护。
	source.enabled = true
	source.value.Value.Title = "External revised"
	previewPath = "/api/musicbrainz/field-preview"
	confirmPath = "/api/musicbrainz/field-confirm"
	fieldBody := `{"release_id":1,"release_mbid":"` + releaseID + `"}`
	request("POST", previewPath, fieldBody, "", 403)
	var fieldPreview archive.MusicBrainzFieldPreview
	if err := json.Unmarshal([]byte(request("POST", previewPath, fieldBody, "1", 200)), &fieldPreview); err != nil {
		t.Fatal(err)
	}
	fieldInput := struct {
		ReleaseID int64 `json:"release_id"`
		archive.ReviewedMusicBrainzFields
	}{1, archive.ReviewedMusicBrainzFields{RequestKey: "fixture-field-http-key", ReleaseMBID: releaseID, Token: fieldPreview.Token, Fields: []string{"title"}}}
	fieldRaw, err := json.Marshal(fieldInput)
	if err != nil {
		t.Fatal(err)
	}
	request("POST", confirmPath, strings.TrimSuffix(string(fieldRaw), "}")+`,"source_value":"forged"}`, "1", 400)
	source.value.Value.Title = "Changed again"
	request("POST", confirmPath, string(fieldRaw), "1", 409)
	current, err := s.Release(ctx, 1)
	if err != nil || current.Title != "Fixture" {
		t.Fatal(current, err)
	}
	source.value.Value.Title = "External revised"
	request("POST", confirmPath, string(fieldRaw), "", 403)
	adopted := request("POST", confirmPath, string(fieldRaw), "1", 200)
	current, err = s.Release(ctx, 1)
	if err != nil || current.Title != "External revised" {
		t.Fatal(current, err)
	}
	current.Title = "Later manual"
	if err := s.UpdateRelease(ctx, current); err != nil {
		t.Fatal(err)
	}
	source.enabled = false
	request("POST", previewPath, fieldBody, "1", 403)
	if again := request("POST", confirmPath, string(fieldRaw), "1", 200); again != adopted {
		t.Fatal("offline field replay mismatch")
	}
	current, err = s.Release(ctx, 1)
	if err != nil || current.Title != "Later manual" {
		t.Fatal("offline replay overwrote manual value", current, err)
	}
	if got := request("GET", "/api/releases/1/musicbrainz-fields/fixture-field-http-key", "", "", 200); got != adopted {
		t.Fatal("persistent provenance mismatch")
	}
	request("GET", "/api/releases/2/musicbrainz-fields/fixture-field-http-key", "", "", 404)
	t.Log("N03_FIELD_HTTP_PASS server_evidence=true forged_rejected=true source_stale_rejected=true explicit_intent=true offline_replay=true manual_protected=true scoped_receipt=true no_network=true")

	source.enabled = true
	source.value.Value.ID = "44444444-4444-4444-8444-444444444444"
	source.value.Value.Title = "Existing External"
	local, err := s.CreateRelease(ctx, archive.Release{Title: "Existing Local"})
	if err != nil || local.ID != 2 {
		t.Fatal(local, err)
	}
	bindingBody := `{"release_id":2,"release_mbid":"` + source.value.Value.ID + `"}`
	previewPath = "/api/musicbrainz/binding-preview"
	confirmPath = "/api/musicbrainz/binding-confirm"
	request("POST", previewPath, bindingBody, "", 403)
	var bindingPreview archive.MusicBrainzBindingPreview
	if err := json.Unmarshal([]byte(request("POST", previewPath, bindingBody, "1", 200)), &bindingPreview); err != nil {
		t.Fatal(err)
	}
	bindingInput := struct {
		ReleaseID int64 `json:"release_id"`
		archive.ReviewedMusicBrainzBinding
	}{2, archive.ReviewedMusicBrainzBinding{RequestKey: "fixture-binding-http-key", ReleaseMBID: source.value.Value.ID, Token: bindingPreview.Token}}
	bindingRaw, err := json.Marshal(bindingInput)
	if err != nil {
		t.Fatal(err)
	}
	request("POST", confirmPath, strings.TrimSuffix(string(bindingRaw), "}")+`,"source":{"title":"forged"}`, "1", 400)
	request("POST", confirmPath, string(bindingRaw), "", 403)
	source.value.Value.Title = "Changed source"
	request("POST", confirmPath, string(bindingRaw), "1", 409)
	source.value.Value.Title = "Existing External"
	bound := request("POST", confirmPath, string(bindingRaw), "1", 200)
	var bindingReceipt archive.MusicBrainzBindingReceipt
	if err := json.Unmarshal([]byte(bound), &bindingReceipt); err != nil || bindingReceipt.ID <= 0 {
		t.Fatal("未取得实际绑定凭据 ID", bindingReceipt, err)
	}
	bindingEvidencePath := fmt.Sprintf("/api/releases/2/musicbrainz-bindings/%d", bindingReceipt.ID)
	wrongBindingEvidencePath := fmt.Sprintf("/api/releases/1/musicbrainz-bindings/%d", bindingReceipt.ID)
	current, err = s.Release(ctx, local.ID)
	if err != nil || current.Title != "Existing Local" {
		t.Fatal(current, err)
	}
	source.enabled = false
	if again := request("POST", confirmPath, string(bindingRaw), "1", 200); again != bound {
		t.Fatal("binding replay mismatch")
	}
	request("GET", wrongBindingEvidencePath, "", "", 404)
	request("POST", bindingEvidencePath+"/end", "{}", "", 403)
	request("POST", bindingEvidencePath+"/end", "{}", "1", 204)
	if again := request("POST", confirmPath, string(bindingRaw), "1", 200); again != bound {
		t.Fatal("ended binding replay mismatch")
	}
	var state struct {
		Active *archive.MusicBrainzBindingReceipt `json:"active"`
	}
	if err := json.Unmarshal([]byte(request("GET", "/api/releases/2/musicbrainz-binding", "", "", 200)), &state); err != nil || state.Active != nil {
		t.Fatal("ended binding reactivated", state, err)
	}
	request("GET", bindingEvidencePath, "", "", 200)
	t.Log("N03_BINDING_HTTP_PASS explicit_intent=true server_evidence=true stale_rejected=true forged_rejected=true offline_replay=true no_reactivation=true scoped_history=true")
}

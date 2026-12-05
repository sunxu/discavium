package main

import (
	"context"
	"encoding/json"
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
}

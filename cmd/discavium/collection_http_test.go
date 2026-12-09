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

func TestCollectionHTTP(t *testing.T) {
	ctx := context.Background()
	s, err := archive.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	g, err := s.CreateGroup(ctx, "fixture")
	if err != nil || g.ID != 1 {
		t.Fatal(g, err)
	}
	mux := http.NewServeMux()
	registerReleaseRoutes(mux, s)
	h := localAPIHandler(mux, "localhost:18590", "localhost:18590")
	request := func(method, path, body, origin, write string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Host = "localhost:18590"
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", origin)
		r.Header.Set("X-Discavium-Write", write)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: %d != %d: %s", method, path, w.Code, want, w.Body.String())
		}
		return w
	}
	const path = "/api/archives/1/collection"
	const body = `{"source_kind":"rip","collection_state":"held","expected_revision":0}`
	request("PUT", path, body, "", "", 403)
	request("PUT", path, body, "http://evil.test", "1", 403)
	request("PUT", path, `{"source_kind":"rip","collection_state":"held"}`, "", "1", 400)
	request("PUT", path, "null", "", "1", 400)
	w := request("GET", path, "", "", "", 200)
	var v archive.ArchiveCollection
	if err = json.Unmarshal(w.Body.Bytes(), &v); err != nil || v.CollectionState != "unknown" {
		t.Fatal(v, err)
	}
	request("PUT", path, body, "", "1", 200)
	request("PUT", path, body, "", "1", 200)
	request("PUT", path, `{"source_kind":"digital","collection_state":"held","expected_revision":0}`, "", "1", 409)
	w = request("GET", path+"-changes", "", "", "", 200)
	var changes []archive.CollectionChange
	if err = json.Unmarshal(w.Body.Bytes(), &changes); err != nil || len(changes) != 1 {
		t.Fatal(changes, err)
	}
	request("GET", "/api/collections/summary", "", "", "", 200)
	request("GET", "/api/collections/albums?after=1", "", "", "", 400)
	request("GET", "/api/collections/albums?after_kind=group", "", "", "", 400)
	request("POST", "/api/releases", `{"title":"same","edition":"CD","catalog_number":"A-01"}`, "", "1", 201)
	request("POST", "/api/releases", `{"title":"same","edition":"Digital","catalog_number":"B-02"}`, "", "1", 201)
	w = request("GET", "/api/releases?q=B-02", "", "", "", 200)
	var releases []archive.Release
	if err = json.Unmarshal(w.Body.Bytes(), &releases); err != nil || len(releases) != 1 || releases[0].ID != 2 {
		t.Fatal(releases, err)
	}
	w = request("GET", "/api/collections/albums?q=same&limit=1", "", "", "", 200)
	var albums []archive.CollectionAlbum
	if err = json.Unmarshal(w.Body.Bytes(), &albums); err != nil || len(albums) != 1 || albums[0].Kind != "release" || albums[0].ID != 1 {
		t.Fatal(albums, err)
	}
	w = request("GET", "/api/collections/albums?q=same&limit=1&after_kind=release&after=1", "", "", "", 200)
	if err = json.Unmarshal(w.Body.Bytes(), &albums); err != nil || len(albums) != 1 || albums[0].ID != 2 {
		t.Fatal(albums, err)
	}
	w = request("GET", "/api/collections/summary", "", "", "", 200)
	var summary archive.CollectionSummary
	if err = json.Unmarshal(w.Body.Bytes(), &summary); err != nil || summary.RegisteredAlbums != 2 || summary.RegisteredReleases != 2 || summary.RegisteredArchives != 1 || summary.HeldAssociatedReleases != 0 {
		t.Fatal(summary, err)
	}
	t.Log("V070_COLLECTION_ALBUM_HTTP_PASS pagination=true cursor_rejected=true global_stats=true")
	w = request("GET", "/api/collections/artists?limit=1", "", "", "", 200)
	var artists []archive.CollectionArtist
	if err = json.Unmarshal(w.Body.Bytes(), &artists); err != nil || artists == nil || len(artists) != 0 {
		t.Fatal(artists, err)
	}
	request("GET", "/api/collections/artists?sort=invalid", "", "", "", 400)
	request("GET", "/api/collections/artists?sort=count", "", "", "", 200)
	request("GET", "/api/collections/artists/0", "", "", "", 400)
	request("GET", "/api/collections/artists/999", "", "", "", 404)
	request("GET", "/api/collections/tracks?after=-1", "", "", "", 400)
	w = request("GET", "/api/collections/tracks", "", "", "", 200)
	var tracks []archive.CollectionTrack
	if err = json.Unmarshal(w.Body.Bytes(), &tracks); err != nil || tracks == nil || len(tracks) != 0 {
		t.Fatal(tracks, err)
	}
	request("GET", "/api/releases/1/collection", "", "", "", 200)
	w = request("GET", "/api/releases/1/collection-archives?limit=1", "", "", "", 200)
	var coverage []archive.HeldArchiveCoverage
	if err = json.Unmarshal(w.Body.Bytes(), &coverage); err != nil || coverage == nil || len(coverage) != 0 {
		t.Fatal(coverage, err)
	}
	request("GET", "/api/releases/999/collection-archives", "", "", "", 404)
	request("GET", "/api/releases/999/collection", "", "", "", 404)
	const refPath = "/api/releases/1/collection-reference"
	w = request("GET", refPath, "", "", "", 200)
	var status archive.CollectionReferenceStatus
	if err = json.Unmarshal(w.Body.Bytes(), &status); err != nil || status.State != "unknown" || status.CoveredTracks != nil {
		t.Fatal(status, err)
	}
	number := int64(1)
	d, err := s.CreateDisc(ctx, archive.Disc{ReleaseID: 1, Number: &number})
	if err != nil {
		t.Fatal(err)
	}
	rawPosition := "A1"
	if _, err = s.CreateReleaseTrack(ctx, archive.ReleaseTrack{DiscID: d.ID, RawNumber: &rawPosition}); err != nil {
		t.Fatal(err)
	}
	w = request("GET", refPath+"-preview", "", "", "", 200)
	var preview archive.CollectionReferencePreview
	if err = json.Unmarshal(w.Body.Bytes(), &preview); err != nil || len(preview.Tracks) != 1 {
		t.Fatal(preview, err)
	}
	input := archive.CollectionReferenceRequest{RequestKey: "reference-http-fixture", Token: preview.Token, Confirmed: true}
	raw, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	request("POST", refPath, string(raw), "", "", 403)
	request("POST", refPath, string(raw), "http://evil.test", "1", 403)
	first := request("POST", refPath, string(raw), "", "1", 200)
	replay := request("POST", refPath, string(raw), "", "1", 200)
	if first.Body.String() != replay.Body.String() {
		t.Fatal("确认重放改变凭据")
	}
	w = request("GET", refPath, "", "", "", 200)
	if err = json.Unmarshal(w.Body.Bytes(), &status); err != nil || status.State != "confirmed" || status.CoveredTracks == nil || *status.CoveredTracks != 0 || status.CompleteArchives == nil || *status.CompleteArchives != 0 {
		t.Fatal(status, err)
	}
	w = request("GET", refPath+"-history?limit=10", "", "", "", 200)
	var history []archive.CollectionReference
	if err = json.Unmarshal(w.Body.Bytes(), &history); err != nil || len(history) != 1 {
		t.Fatal(history, err)
	}
	if _, err = s.CreateReleaseTrack(ctx, archive.ReleaseTrack{DiscID: d.ID, Number: &number}); err != nil {
		t.Fatal(err)
	}
	w = request("GET", refPath, "", "", "", 200)
	if err = json.Unmarshal(w.Body.Bytes(), &status); err != nil || status.State != "stale" || status.CoveredTracks != nil || status.CompleteArchives != nil {
		t.Fatal(status, err)
	}
	t.Log("V050_COLLECTION_REFERENCE_HTTP_PASS explicit=true replay=true stale=true origin_guard=true")
}

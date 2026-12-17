package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sunxu/discavium/internal/archive"
	"github.com/sunxu/discavium/internal/musicbrainz"
)

const testCatalogArtistID = "11111111-1111-4111-8111-111111111111"
const testCatalogGroupID = "22222222-2222-4222-8222-222222222222"

type artistCatalogFixture struct {
	artist         musicbrainz.SourceResult[musicbrainz.CatalogArtist]
	directory      musicbrainz.SourceResult[musicbrainz.ArtistDirectory]
	failure        bool
	lookup         bool
	directoryReady bool
}

func (f *artistCatalogFixture) SearchArtists(context.Context, musicbrainz.ArtistSearchQuery) (musicbrainz.SourceResult[musicbrainz.ArtistSearchResult], error) {
	count, offset := 1, 0
	return musicbrainz.SourceResult[musicbrainz.ArtistSearchResult]{Value: musicbrainz.ArtistSearchResult{Count: &count, Offset: &offset, Artists: []musicbrainz.ArtistSearchCandidate{{CatalogArtist: f.artist.Value}}}, FetchedAt: f.artist.FetchedAt}, nil
}
func (f *artistCatalogFixture) LookupArtist(_ context.Context, id string) (musicbrainz.SourceResult[musicbrainz.CatalogArtist], error) {
	if id != f.artist.Value.ID {
		return musicbrainz.SourceResult[musicbrainz.CatalogArtist]{}, &musicbrainz.Error{Kind: musicbrainz.Invalid}
	}
	f.lookup = true
	return f.artist, nil
}
func (f *artistCatalogFixture) WithCachedArtist(_ context.Context, id string, fn func(musicbrainz.SourceResult[musicbrainz.CatalogArtist]) error) error {
	if !f.lookup || id != f.artist.Value.ID {
		return &musicbrainz.Error{Kind: musicbrainz.Review}
	}
	return fn(f.artist)
}
func (f *artistCatalogFixture) FetchArtistDirectory(_ context.Context, id string) (musicbrainz.DirectoryPreviewSource, error) {
	if id != f.artist.Value.ID || f.failure {
		return musicbrainz.DirectoryPreviewSource{}, &musicbrainz.Error{Kind: musicbrainz.Unavailable}
	}
	f.directoryReady = true
	return musicbrainz.DirectoryPreviewSource{Token: "fixture-token", Snapshot: f.directory}, nil
}
func (f *artistCatalogFixture) WithCachedArtistDirectory(_ context.Context, token string, fn func(musicbrainz.SourceResult[musicbrainz.ArtistDirectory]) error) error {
	if token != "fixture-token" || !f.directoryReady {
		return &musicbrainz.Error{Kind: musicbrainz.Review}
	}
	return fn(f.directory)
}

func TestArtistCatalogDirectoryHTTP(t *testing.T) {
	s, err := archive.Open(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	stamp := time.Now().UTC().Format(time.RFC3339Nano)
	f := &artistCatalogFixture{
		artist:    musicbrainz.SourceResult[musicbrainz.CatalogArtist]{Value: musicbrainz.CatalogArtist{ID: testCatalogArtistID, Name: "协议夹具"}, FetchedAt: stamp},
		directory: musicbrainz.SourceResult[musicbrainz.ArtistDirectory]{Value: musicbrainz.ArtistDirectory{ArtistID: testCatalogArtistID, Groups: []musicbrainz.CatalogReleaseGroup{{ReleaseGroup: musicbrainz.ReleaseGroup{ID: testCatalogGroupID, Title: "独立发行组"}, ArtistCredit: []musicbrainz.Credit{{Artist: musicbrainz.Artist{ID: testCatalogArtistID, Name: "协议夹具"}}}}}}, FetchedAt: stamp},
	}
	mux := http.NewServeMux()
	registerReleaseRoutes(mux, s)
	registerArtistCatalogRoutes(mux, f, s)
	registerArtistDirectoryRoutes(mux, f, s)
	h := localAPIHandler(mux, "localhost:18590", "localhost:18590")
	req := func(method, path string, body any, want int, out any) {
		t.Helper()
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(method, path, strings.NewReader(string(raw)))
		r.Host = "localhost:18590"
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Discavium-Write", "1")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: %d != %d %s", method, path, w.Code, want, w.Body.String())
		}
		if out != nil {
			if err = json.Unmarshal(w.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
	}
	req("POST", "/api/musicbrainz/artist-search", map[string]any{"name": "协议夹具", "offset": 0}, 200, nil)
	var preview archive.CatalogArtistPreview
	req("POST", "/api/musicbrainz/artist-preview", map[string]string{"id": testCatalogArtistID}, 200, &preview)
	in := archive.ConfirmCatalogArtistRequest{MBID: testCatalogArtistID, EvidenceKey: preview.EvidenceKey, ProfileID: 1}
	var accepted archive.ConfirmCatalogArtistResult
	req("POST", "/api/musicbrainz/artist-confirm", in, 200, &accepted)
	if accepted.Existing || accepted.Artist.MusicBrainzID != testCatalogArtistID {
		t.Fatal(accepted)
	}
	var second archive.ConfirmCatalogArtistResult
	req("POST", "/api/musicbrainz/artist-confirm", in, 200, &second)
	if !second.Existing || second.Artist.ID != accepted.Artist.ID {
		t.Fatal(second)
	}
	var profile archive.ArtistProfile
	req("GET", "/api/artist-management/1/profile", nil, 200, &profile)
	if profile.Fields["name"].Value != "协议夹具" {
		t.Fatal(profile)
	}
	f.artist.Value.Country = "CN"
	var source archive.ArtistProfileSource
	req("POST", "/api/musicbrainz/artist-profile-source", map[string]int{"artist_id": 1}, 200, &source)
	change := archive.ArtistProfileChange{ArtistID: 1, Adopt: []string{"country"}, SourceKey: source.EvidenceKey, SourceMBID: source.MBID}
	var profilePreview archive.ArtistProfilePreview
	req("POST", "/api/artist-management/profile-preview", change, 200, &profilePreview)
	profileRequest := map[string]any{"change": change, "evidence_key": profilePreview.EvidenceKey, "request_key": "77777777-7777-4777-8777-777777777777"}
	req("POST", "/api/artist-management/profile-confirm", profileRequest, 200, nil)
	f.lookup = false
	req("POST", "/api/artist-management/profile-confirm", profileRequest, 200, nil)
	req("GET", "/api/artist-management/1/profile", nil, 200, &profile)
	if profile.Fields["country"].Origin != "musicbrainz" || profile.Fields["country"].Value != "CN" {
		t.Fatal(profile)
	}
	path := "/api/artist-management/1/directory"
	var page archive.ArtistDirectoryPage
	req("GET", path, nil, 200, &page)
	if page.State != "unknown" {
		t.Fatal(page)
	}
	var update struct {
		Token   string                   `json:"token"`
		Preview archive.DirectoryPreview `json:"preview"`
	}
	req("POST", "/api/musicbrainz/artist-directory-preview", map[string]int{"artist_id": 1}, 200, &update)
	req("GET", path, nil, 200, &page)
	if page.State != "unknown" {
		t.Fatal("预览不应写入资料", page)
	}
	req("POST", "/api/musicbrainz/artist-directory-confirm", map[string]any{"artist_id": 1, "token": update.Token, "evidence_key": update.Preview.EvidenceKey}, 200, nil)
	f.directoryReady = false
	req("POST", "/api/musicbrainz/artist-directory-confirm", map[string]any{"artist_id": 1, "token": update.Token, "evidence_key": update.Preview.EvidenceKey}, 200, nil)
	req("GET", path, nil, 200, &page)
	if page.State != "known" || page.KnownGroups != 1 || page.FetchedAt != stamp {
		t.Fatal(page)
	}
	f.failure = true
	req("POST", "/api/musicbrainz/artist-directory-preview", map[string]int{"artist_id": 1}, 503, nil)
	var after archive.ArtistDirectoryPage
	req("GET", path, nil, 200, &after)
	if after.State != page.State || after.FetchedAt != page.FetchedAt || len(after.Items) != 1 || after.Items[0].GroupID != page.Items[0].GroupID {
		t.Fatal("失败覆盖旧数据", after)
	}
	var summary archive.CollectionSummary
	req("GET", "/api/collections/summary", nil, 200, &summary)
	if summary.RegisteredArtists != 1 || summary.RegisteredAlbums != 1 || summary.RegisteredReleases != 0 || summary.RegisteredArchives != 0 {
		t.Fatal(summary)
	}
	t.Log("V090_ARTIST_DIRECTORY_FIXTURE_HTTP_PASS same_identity=true preview_readonly=true complete_commit=true failure_preserves=true no_fake_hold=true")
	local, err := s.CreateLocalManagedArtist(t.Context(), archive.LocalManagedArtistRequest{Name: "本地保留名称", ProfileID: 1})
	if err != nil {
		t.Fatal(err)
	}
	f.artist.Value.ID = "abababab-abab-4bab-8bab-abababababab"
	f.artist.Value.Name = "外部来源名称"
	var bind archive.CatalogArtistPreview
	req("POST", "/api/musicbrainz/artist-preview", map[string]any{"id": f.artist.Value.ID, "bind_artist_id": local.ID}, 200, &bind)
	if bind.BindArtistID != local.ID || bind.ExistingArtistID != 0 {
		t.Fatal(bind)
	}
	binding := archive.ConfirmCatalogArtistRequest{MBID: f.artist.Value.ID, EvidenceKey: bind.EvidenceKey, BindArtistID: local.ID}
	var bound archive.ConfirmCatalogArtistResult
	req("POST", "/api/musicbrainz/artist-confirm", binding, 200, &bound)
	if bound.Artist.ID != local.ID || bound.Artist.Name != local.Name || bound.Artist.MusicBrainzID != f.artist.Value.ID || bound.Existing {
		t.Fatal(bound)
	}
	req("POST", "/api/musicbrainz/artist-confirm", binding, 200, &bound)
	if !bound.Existing || bound.Artist.ID != local.ID {
		t.Fatal(bound)
	}
	t.Log("V090_EXISTING_ARTIST_BIND_HTTP_PASS fixed_identity=true no_overwrite=true receipt_replay=true")

}

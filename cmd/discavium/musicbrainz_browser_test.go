package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"sync"
	"testing"

	"github.com/sunxu/discavium/internal/archive"
	"github.com/sunxu/discavium/internal/musicbrainz"
)

// 仅测试二进制包含合成来源；真实管理路由、数据库及嵌入前端保持不变。
type browserMusicBrainzSource struct {
	mu      sync.Mutex
	enabled bool
	seen    map[string]bool
	detail  musicbrainz.SourceResult[musicbrainz.Release]
	second  musicbrainz.SourceResult[musicbrainz.Release]
}

func (s *browserMusicBrainzSource) Status() musicbrainz.ServiceStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	return musicbrainz.ServiceStatus{Enabled: s.enabled}
}

func (s *browserMusicBrainzSource) Enable(version, contact string) error {
	if _, err := musicbrainz.NewClient(true, version, contact); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.enabled = true
	return nil
}

func (s *browserMusicBrainzSource) Disable() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.enabled, s.seen = false, nil
}

func (s *browserMusicBrainzSource) Search(_ context.Context, q musicbrainz.SearchQuery) (musicbrainz.SourceResult[musicbrainz.SearchResult], error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var result musicbrainz.SourceResult[musicbrainz.SearchResult]
	if !s.enabled {
		return result, &musicbrainz.Error{Kind: musicbrainz.Disabled}
	}
	detail := s.detail
	if q.Title == s.second.Value.Title {
		detail = s.second
	}
	if q.Title != detail.Value.Title || q.Offset != 0 {
		return result, &musicbrainz.Error{Kind: musicbrainz.Invalid}
	}
	count, offset := 1, 0
	result.Value = musicbrainz.SearchResult{Count: &count, Offset: &offset, Releases: []musicbrainz.SearchRelease{{Release: detail.Value}}}
	result.FetchedAt = detail.FetchedAt
	return result, nil
}

func (s *browserMusicBrainzSource) Lookup(_ context.Context, id string) (musicbrainz.SourceResult[musicbrainz.Release], error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.enabled {
		return musicbrainz.SourceResult[musicbrainz.Release]{}, &musicbrainz.Error{Kind: musicbrainz.Disabled}
	}
	detail := s.detail
	if id == s.second.Value.ID {
		detail = s.second
	}
	if id != detail.Value.ID {
		return musicbrainz.SourceResult[musicbrainz.Release]{}, &musicbrainz.Error{Kind: musicbrainz.Review}
	}
	if s.seen == nil {
		s.seen = make(map[string]bool)
	}
	s.seen[id] = true
	return detail, nil
}

func (s *browserMusicBrainzSource) WithCachedDetail(_ context.Context, id string, use func(musicbrainz.SourceResult[musicbrainz.Release]) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.enabled {
		return &musicbrainz.Error{Kind: musicbrainz.Disabled}
	}
	if !s.seen[id] {
		return &musicbrainz.Error{Kind: musicbrainz.Review}
	}
	if id == s.second.Value.ID {
		return use(s.second)
	}
	return use(s.detail)
}

func TestMusicBrainzPositiveBrowser(t *testing.T) {
	if os.Getenv("DISCAVIUM_TEST_MB_BROWSER") != "1" {
		t.Skip("仅真实浏览器验收步骤运行")
	}
	ctx := context.Background()
	s, err := archive.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	one := 1
	trackTitle := "Fixture Track"
	artistName, join := "Fixture Artist", ""
	source := &browserMusicBrainzSource{detail: musicbrainz.SourceResult[musicbrainz.Release]{
		FetchedAt: "2026-01-01T00:00:00Z",
		Value: musicbrainz.Release{
			ID: "11111111-1111-4111-8111-111111111111", Title: "Browser External Fixture",
			ArtistCredit: []musicbrainz.Credit{{Artist: musicbrainz.Artist{ID: "55555555-5555-4555-8555-555555555555", Name: artistName}, Name: &artistName, JoinPhrase: &join}},
			Media: []musicbrainz.Medium{{Position: &one, TrackCount: &one, Tracks: []musicbrainz.Track{
				{ID: "22222222-2222-4222-8222-222222222222", Position: &one, Title: &trackTitle, ArtistCredit: []musicbrainz.Credit{{Artist: musicbrainz.Artist{ID: "55555555-5555-4555-8555-555555555555", Name: artistName}, Name: &artistName, JoinPhrase: &join}}, Recording: &musicbrainz.Recording{ID: "33333333-3333-4333-8333-333333333333", Title: trackTitle}},
			}}},
		},
	}}
	source.second = source.detail
	source.second.Value.ID = "44444444-4444-4444-8444-444444444444"
	source.second.Value.Title = "Existing Edition External"
	// 不同发行的 Track 身份必须独立；Recording 仍可相同。
	source.second.Value.Media = append([]musicbrainz.Medium(nil), source.detail.Value.Media...)
	source.second.Value.Media[0].Tracks = append([]musicbrainz.Track(nil), source.detail.Value.Media[0].Tracks...)
	source.second.Value.Media[0].Tracks[0].ID = "66666666-6666-4666-8666-666666666666"
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, map[string]string{"status": "ok"}) })
	registerReleaseRoutes(mux, s)
	registerMusicBrainzRoutes(mux, source)
	registerMusicBrainzImportRoutes(mux, source, s)
	registerWebRoutes(mux)
	server := httptest.NewUnstartedServer(mux)
	addr := server.Listener.Addr().String()
	server.Config.Handler = localAPIHandler(mux, addr, addr)
	server.Start()
	defer server.Close()
	cmd := exec.CommandContext(ctx, "node", "../../web/tests/musicbrainz-import.cjs", server.URL)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	releases, err := s.Releases(ctx, 0, 10)
	if err != nil || len(releases) != 2 {
		t.Fatal(releases, err)
	}
	receipt, err := s.MusicBrainzImportReceipt(ctx, releases[0].ID)
	if err != nil || receipt.Namespace != "musicbrainz" || len(receipt.Discs) != 1 || len(receipt.Discs[0].Tracks) != 1 {
		t.Fatal(receipt, err)
	}
	links, err := s.ArchiveReleaseLinks(ctx, releases[0].ID, 0, 10)
	if err != nil || len(links) != 0 {
		t.Fatal(links, err)
	}
	t.Log("N03_POSITIVE_BROWSER_STORE_PASS one_imported_release=true receipt=true unauthorized_archive_links=0")
	bindings, err := s.MusicBrainzBindingHistory(ctx, releases[1].ID, 0, 10)
	if err != nil || len(bindings) != 1 || bindings[0].EndedAt == nil || releases[1].Title != "Existing Edition External" {
		t.Fatal(bindings, releases[1], err)
	}
	t.Log("N03_BINDING_BROWSER_STORE_PASS existing_release=true history_ended=true metadata_kept=true")
	mappings, err := s.MusicBrainzTrackMappingHistory(ctx, releases[1].ID, 0, 10)
	if err != nil || len(mappings) != 1 || mappings[0].EndedAt == nil || mappings[0].MBID != "66666666-6666-4666-8666-666666666666" {
		t.Fatal("浏览器曲目对应历史不一致", mappings, err)
	}
	t.Log("V050_MB_TRACK_MAPPING_BROWSER_STORE_PASS historical=true ended=true exact_track=true")
	track, err := s.ReleaseTrack(ctx, mappings[0].TrackID)
	if err != nil || track.Title == nil || *track.Title != "Fixture Track" {
		t.Fatal("解除绑定改变曲目采用值", track, err)
	}
	credits, err := s.TrackCredits(ctx, mappings[0].TrackID)
	if err != nil || len(credits) != 1 || credits[0].CreditedName != "Fixture Artist" {
		t.Fatal("解除绑定改变曲目署名", credits, err)
	}
	t.Log("V050_MB_MAPPED_TRACK_FIELDS_BROWSER_STORE_PASS end_preserved=true title=true credits=true")
}

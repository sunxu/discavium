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
	seen    bool
	detail  musicbrainz.SourceResult[musicbrainz.Release]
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
	s.enabled, s.seen = false, false
}

func (s *browserMusicBrainzSource) Search(_ context.Context, q musicbrainz.SearchQuery) (musicbrainz.SourceResult[musicbrainz.SearchResult], error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var result musicbrainz.SourceResult[musicbrainz.SearchResult]
	if !s.enabled {
		return result, &musicbrainz.Error{Kind: musicbrainz.Disabled}
	}
	if q.Title != s.detail.Value.Title || q.Offset != 0 {
		return result, &musicbrainz.Error{Kind: musicbrainz.Invalid}
	}
	count, offset := 1, 0
	result.Value = musicbrainz.SearchResult{Count: &count, Offset: &offset, Releases: []musicbrainz.SearchRelease{{Release: s.detail.Value}}}
	result.FetchedAt = s.detail.FetchedAt
	return result, nil
}

func (s *browserMusicBrainzSource) Lookup(_ context.Context, id string) (musicbrainz.SourceResult[musicbrainz.Release], error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.enabled {
		return musicbrainz.SourceResult[musicbrainz.Release]{}, &musicbrainz.Error{Kind: musicbrainz.Disabled}
	}
	if id != s.detail.Value.ID {
		return musicbrainz.SourceResult[musicbrainz.Release]{}, &musicbrainz.Error{Kind: musicbrainz.Review}
	}
	s.seen = true
	return s.detail, nil
}

func (s *browserMusicBrainzSource) WithCachedDetail(_ context.Context, id string, use func(musicbrainz.SourceResult[musicbrainz.Release]) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.enabled {
		return &musicbrainz.Error{Kind: musicbrainz.Disabled}
	}
	if !s.seen || id != s.detail.Value.ID {
		return &musicbrainz.Error{Kind: musicbrainz.Review}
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
	source := &browserMusicBrainzSource{detail: musicbrainz.SourceResult[musicbrainz.Release]{
		FetchedAt: "2026-01-01T00:00:00Z",
		Value: musicbrainz.Release{
			ID: "11111111-1111-4111-8111-111111111111", Title: "Browser External Fixture",
			Media: []musicbrainz.Medium{{Position: &one, TrackCount: &one, Tracks: []musicbrainz.Track{
				{ID: "22222222-2222-4222-8222-222222222222", Position: &one, Title: &trackTitle, Recording: &musicbrainz.Recording{ID: "33333333-3333-4333-8333-333333333333", Title: trackTitle}},
			}}},
		},
	}}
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
	if err != nil || len(releases) != 1 {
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
	t.Log("N03_POSITIVE_BROWSER_STORE_PASS one_release=true receipt=true unauthorized_archive_links=0")
}

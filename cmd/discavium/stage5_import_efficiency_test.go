package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strconv"
	"testing"

	"github.com/sunxu/discavium/internal/archive"
	"github.com/sunxu/discavium/internal/musicbrainz"
)

// 固定合成外部文字资料与旧版手工录入的有限操作对照，不访问公网。
func TestStage5ImportEfficiency(t *testing.T) {
	old := os.Getenv("DISCAVIUM_STAGE5_OLD_BINARY")
	if old == "" {
		t.Skip("仅阶段5独立效率专项运行")
	}
	for _, count := range []int{1, 3, 10} {
		t.Run(strconv.Itoa(count), func(t *testing.T) {
			ctx := context.Background()
			s, err := archive.Open(ctx, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			one := 1
			date, catalog, label := "2021-03", "FIX-001", "Fixture Label"
			medium := musicbrainz.Medium{Position: &one, TrackCount: &count}
			for i := 1; i <= count; i++ {
				position := i
				number, title := fmt.Sprintf("%02d", i), fmt.Sprintf("Fixture Track %02d", i)
				medium.Tracks = append(medium.Tracks, musicbrainz.Track{
					ID: fmt.Sprintf("22222222-2222-4222-8222-%012x", i), Position: &position, Number: &number, Title: &title,
					Recording: &musicbrainz.Recording{ID: fmt.Sprintf("33333333-3333-4333-8333-%012x", i), Title: title},
				})
			}
			source := &browserMusicBrainzSource{detail: musicbrainz.SourceResult[musicbrainz.Release]{
				FetchedAt: "2026-01-01T00:00:00Z",
				Value: musicbrainz.Release{
					ID: "11111111-1111-4111-8111-111111111111", Title: "Browser Import Fixture", Date: &date,
					LabelInfo: []musicbrainz.LabelInfo{{CatalogNumber: &catalog, Label: &musicbrainz.Label{ID: "44444444-4444-4444-8444-444444444444", Name: label}}},
					Media:     []musicbrainz.Medium{medium},
				},
			}}
			mux := http.NewServeMux()
			mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
				writeJSON(w, map[string]string{"status": "ok"})
			})
			registerReleaseRoutes(mux, s)
			registerMusicBrainzRoutes(mux, source)
			registerMusicBrainzImportRoutes(mux, source, s)
			registerWebRoutes(mux)
			server := httptest.NewUnstartedServer(mux)
			addr := server.Listener.Addr().String()
			server.Config.Handler = localAPIHandler(mux, addr, addr)
			server.Start()
			defer server.Close()
			cmd := exec.CommandContext(ctx, "node", "../../web/tests/stage5-import-efficiency.cjs", old, server.URL, strconv.Itoa(count))
			cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
			if err = cmd.Run(); err != nil {
				t.Fatal(err)
			}
			releases, err := s.Releases(ctx, 0, 10)
			if err != nil || len(releases) != 1 {
				t.Fatal(releases, err)
			}
			receipt, err := s.MusicBrainzImportReceipt(ctx, releases[0].ID)
			if err != nil || len(receipt.Discs) != 1 || len(receipt.Discs[0].Tracks) != count {
				t.Fatal(receipt, err)
			}
		})
	}
	t.Log("N09_EFFICIENCY_N03_PASS cases=3 actual_browser=true shared_text_structure=true no_network=true human_time_not_measured=true")
}

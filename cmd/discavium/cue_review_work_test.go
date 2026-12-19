package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sunxu/discavium/internal/archive"
	"github.com/sunxu/discavium/internal/cue"
	"github.com/sunxu/discavium/internal/musicbrainz"
)

func TestCUEExternalReviewWork(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	s, err := archive.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	audio, err := hex.DecodeString("664c614380000022024c024c0000000000000ac442f0000006e400000000000000000000000000000000fff8701000024b1100000100ffffd197fff8701001024b7a00000200fffe6036fff8701002024bc700000300fffde2d3")
	if err != nil {
		t.Fatal(err)
	}
	split := "00:00:01"
	rounds := 1
	if p := os.Getenv("DISCAVIUM_FIX01_SAMPLE"); p != "" {
		audio, err = os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		split = "03:00:00"
		rounds = 3
	}
	cueBytes := []byte("TITLE \"Album\"\nFILE \"Audio.flac\" WAVE\nTRACK 01 AUDIO\nTITLE \"First\"\nINDEX 01 00:00:00\nTRACK 02 AUDIO\nTITLE \"Second\"\nINDEX 01 " + split + "\n")
	sourcePath := filepath.Join(root, "Audio.flac")
	cuePath := filepath.Join(root, "Audio.cue")
	if err = os.WriteFile(sourcePath, audio, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(cuePath, cueBytes, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Scan(ctx, root, false); err != nil {
		t.Fatal(err)
	}
	files, err := s.ListUngrouped(ctx, 0, "", 0, 100)
	if err != nil || len(files) != 2 {
		t.Fatal(files, err)
	}
	req := archive.UngroupedCUEPlanRequest{Mode: cue.AppendGap, Encoding: cue.EncodingUTF8}
	for _, f := range files {
		x := archive.UngroupedSource{LocationID: f.ID, OriginalFileID: f.OriginalFileID, VersionID: f.VersionID}
		if f.Path == "Audio.flac" {
			req.Audio = x
		} else if f.Path == "Audio.cue" {
			req.CUE = x
		}
	}
	one, two := 1, 2
	title1, title2 := "First", "Second"
	releaseID := "11111111-1111-4111-8111-111111111111"
	recording := &musicbrainz.Recording{ID: "33333333-3333-4333-8333-333333333333", Title: "Recording"}
	mb := &cachedDetailFixture{enabled: true, value: musicbrainz.SourceResult[musicbrainz.Release]{
		FetchedAt: "2026-01-01T00:00:00Z",
		Value: musicbrainz.Release{ID: releaseID, Title: "Album", Media: []musicbrainz.Medium{{Position: &one, TrackCount: &two, Tracks: []musicbrainz.Track{
			{ID: "22222222-2222-4222-8222-222222222222", Position: &one, Title: &title1, Recording: recording},
			{ID: "44444444-4444-4444-8444-444444444444", Position: &two, Title: &title2, Recording: recording},
		}}}},
	}}
	mux := http.NewServeMux()
	registerCUERoutes(mux, s)
	registerMusicBrainzImportRoutes(mux, mb, s)
	server := httptest.NewUnstartedServer(mux)
	host := server.Listener.Addr().String()
	server.Config.Handler = localAPIHandler(mux, host, host)
	server.Start()
	defer server.Close()
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	defer slog.SetDefault(previous)
	call := func(path string, input any, output any, expect int) float64 {
		t.Helper()
		data, e := json.Marshal(input)
		if e != nil {
			t.Fatal(e)
		}
		r, e := http.NewRequestWithContext(ctx, http.MethodPost, server.URL+path, bytes.NewReader(data))
		if e != nil {
			t.Fatal(e)
		}
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Discavium-Write", "1")
		start := time.Now()
		resp, e := server.Client().Do(r)
		if e != nil {
			t.Fatal(e)
		}
		defer resp.Body.Close()
		body, e := io.ReadAll(resp.Body)
		if e != nil || resp.StatusCode != expect {
			t.Fatal(path, resp.StatusCode, string(body), e)
		}
		ms := float64(time.Since(start).Microseconds()) / 1000
		if output != nil {
			if e = json.Unmarshal(body, output); e != nil {
				t.Fatal(e)
			}
		}
		return ms
	}
	t.Logf("sample_bytes=%d sha256=%x rounds=%d page_cache_uncontrolled=true", len(audio), sha256.Sum256(audio), rounds)
	for i := 0; i < rounds; i++ {
		logs.Reset()
		var plan archive.UngroupedCUEPlan
		planMS := call("/api/archives/ungrouped-cue-plan", req, &plan, 200)
		if len(plan.Samples) != 2 || len(plan.Token) != 64 {
			t.Fatal(plan)
		}
		var ext archive.UngroupedCUEMusicBrainzPreview
		previewBody := map[string]any{"plan": req, "token": plan.Token, "release_mbid": releaseID}
		previewMS := call("/api/musicbrainz/ungrouped-cue-preview", previewBody, &ext, 200)
		if ext.PlanToken != plan.Token || len(ext.Comparisons) != 1 || len(ext.Comparisons[0].Rows) != 2 {
			t.Fatal(ext)
		}
		trace := logs.String()
		t.Logf("round=%d http_plan_ms=%.3f http_preview_ms=%.3f total_ms=%.3f\n%s", i+1, planMS, previewMS, planMS+previewMS, trace)
		if strings.Count(trace, " builds=1 ") != 2 || strings.Count(trace, " reused=0 ") != 2 {
			t.Fatal("修正前完整构建次数不符", trace)
		}
	}
	for p, expected := range map[string][]byte{sourcePath: audio, cuePath: cueBytes} {
		got, e := os.ReadFile(p)
		if e != nil || sha256.Sum256(got) != sha256.Sum256(expected) {
			t.Fatal("原件变化", fmt.Sprint(e))
		}
	}
	releases, err := s.Releases(ctx, 0, 10)
	if err != nil || len(releases) != 0 {
		t.Fatal("只读预览写入发行", releases, err)
	}
}

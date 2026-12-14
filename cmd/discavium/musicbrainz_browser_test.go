package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/sunxu/discavium/internal/archive"
	"github.com/sunxu/discavium/internal/musicbrainz"
	"golang.org/x/text/encoding/simplifiedchinese"
)

// 仅测试二进制包含合成来源；真实管理路由、数据库及嵌入前端保持不变。
type browserMusicBrainzSource struct {
	mu         sync.Mutex
	enabled    bool
	seen       map[string]bool
	detail     musicbrainz.SourceResult[musicbrainz.Release]
	second     musicbrainz.SourceResult[musicbrainz.Release]
	third      musicbrainz.SourceResult[musicbrainz.Release]
	fourth     musicbrainz.SourceResult[musicbrainz.Release]
	fifth      musicbrainz.SourceResult[musicbrainz.Release]
	large      musicbrainz.SourceResult[musicbrainz.Release]
	dependency musicbrainz.SourceResult[musicbrainz.Release]
	partial    musicbrainz.SourceResult[musicbrainz.Release]
	continuous musicbrainz.SourceResult[musicbrainz.Release]
	mixed      musicbrainz.SourceResult[musicbrainz.Release]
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
	} else if q.Title == s.fourth.Value.Title {
		detail = s.fourth
	} else if q.Title == s.partial.Value.Title {
		detail = s.partial
	} else if q.Title == s.dependency.Value.Title {
		detail = s.dependency
	} else if q.Title == s.continuous.Value.Title {
		detail = s.continuous
	} else if q.Title == s.mixed.Value.Title {
		detail = s.mixed
	} else if q.Title == s.large.Value.Title {
		detail = s.large
	}
	if q.Title != detail.Value.Title || q.Offset != 0 {
		return result, &musicbrainz.Error{Kind: musicbrainz.Invalid}
	}
	count, offset := 1, 0
	result.Value = musicbrainz.SearchResult{Count: &count, Offset: &offset, Releases: []musicbrainz.SearchRelease{{Release: detail.Value}}}
	if q.Title == s.detail.Value.Title {
		count = 2
		result.Value.Releases = append(result.Value.Releases, musicbrainz.SearchRelease{Release: s.third.Value})
	}
	if q.Title == s.fourth.Value.Title {
		count = 2
		result.Value.Releases = append(result.Value.Releases, musicbrainz.SearchRelease{Release: s.fifth.Value})
	}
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
	} else if id == s.third.Value.ID {
		detail = s.third
	} else if id == s.fourth.Value.ID {
		detail = s.fourth
	} else if id == s.fifth.Value.ID {
		detail = s.fifth
	} else if id == s.partial.Value.ID {
		detail = s.partial
	} else if id == s.dependency.Value.ID {
		detail = s.dependency
	} else if id == s.continuous.Value.ID {
		detail = s.continuous
	} else if id == s.mixed.Value.ID {
		detail = s.mixed
	} else if id == s.large.Value.ID {
		detail = s.large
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
	if id == s.third.Value.ID {
		return use(s.third)
	}
	if id == s.fourth.Value.ID {
		return use(s.fourth)
	}
	if id == s.fifth.Value.ID {
		return use(s.fifth)
	}
	if id == s.partial.Value.ID {
		return use(s.partial)
	}
	if id == s.dependency.Value.ID {
		return use(s.dependency)
	}
	if id == s.continuous.Value.ID {
		return use(s.continuous)
	}
	if id == s.mixed.Value.ID {
		return use(s.mixed)
	}
	if id == s.large.Value.ID {
		return use(s.large)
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
	length, recordingLength := int64(1234), int64(4321)
	trackTitle := "Fixture Track"
	artistName, join := "Fixture Artist", ""
	source := &browserMusicBrainzSource{enabled: true, detail: musicbrainz.SourceResult[musicbrainz.Release]{
		FetchedAt: "2026-01-01T00:00:00Z",
		Value: musicbrainz.Release{
			ID: "11111111-1111-4111-8111-111111111111", Title: "Browser External Fixture",
			ArtistCredit: []musicbrainz.Credit{{Artist: musicbrainz.Artist{ID: "55555555-5555-4555-8555-555555555555", Name: artistName}, Name: &artistName, JoinPhrase: &join}},
			Media: []musicbrainz.Medium{{Position: &one, TrackCount: &one, Tracks: []musicbrainz.Track{
				{ID: "22222222-2222-4222-8222-222222222222", Position: &one, Title: &trackTitle, Length: &length, ArtistCredit: []musicbrainz.Credit{{Artist: musicbrainz.Artist{ID: "55555555-5555-4555-8555-555555555555", Name: artistName}, Name: &artistName, JoinPhrase: &join}}, Recording: &musicbrainz.Recording{ID: "33333333-3333-4333-8333-333333333333", Title: trackTitle, Length: &recordingLength}},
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
	firstDate, firstCountry, thirdDate, thirdCountry := "2020", "JP", "2021", "DE"
	source.detail.Value.Date, source.detail.Value.Country = &firstDate, &firstCountry
	source.third = source.detail
	source.third.Value.ID = "77777777-7777-4777-8777-777777777777"
	source.third.Value.Date, source.third.Value.Country = &thirdDate, &thirdCountry
	source.third.Value.Media = append([]musicbrainz.Medium(nil), source.detail.Value.Media...)
	source.third.Value.Media[0].Tracks = append([]musicbrainz.Track(nil), source.detail.Value.Media[0].Tracks...)
	source.third.Value.Media[0].Tracks[0].ID = "88888888-8888-4888-8888-888888888888"
	source.fourth = source.detail
	source.fourth.Value.ID = "99999999-9999-4999-8999-999999999999"
	source.fourth.Value.Title = "External CUE Fixture"
	source.fourth.Value.Media = append([]musicbrainz.Medium(nil), source.detail.Value.Media...)
	source.fourth.Value.Media[0].Tracks = append([]musicbrainz.Track(nil), source.detail.Value.Media[0].Tracks...)
	source.fourth.Value.Media[0].Tracks[0].ID = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	// 第二个 CUE 发行仅供并列审核：两张碟、未知时长及不同曲名，禁止按全局轨号猜碟。
	two := 2
	crossTitle, crossNumber := "Explicit alternate track", "2"
	source.fourth.Value.Media[0].TrackCount = &two
	source.fourth.Value.Media[0].Tracks = append(source.fourth.Value.Media[0].Tracks, musicbrainz.Track{ID: "aaaaaaaa-aaaa-4aaa-8aaa-000000000002", Position: &two, Number: &crossNumber, Title: &crossTitle, Recording: &musicbrainz.Recording{ID: "aaaaaaaa-aaaa-4aaa-8aaa-000000000003", Title: crossTitle}})
	cdFormat, dvdFormat := "CD", "DVD"
	cdCatalog, dvdCatalog := "FIX-CD", "FIX-CD-DVD"
	cdBarcode, dvdBarcode := "1111111111111", "2222222222222"
	source.fourth.Value.Media[0].Format = &cdFormat
	source.fourth.Value.LabelInfo = []musicbrainz.LabelInfo{{CatalogNumber: &cdCatalog}}
	source.fourth.Value.Barcode = &cdBarcode
	if _, err := archive.BuildMusicBrainzImportPreview(source.fourth); err != nil {
		t.Fatalf("CUE 跨曲位测试发行结构无效: %v", err)
	}
	otherTitle := "Alternate Track"
	source.fifth = source.fourth
	source.fifth.Value.ID = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	source.fifth.Value.LabelInfo = []musicbrainz.LabelInfo{{CatalogNumber: &dvdCatalog}}
	source.fifth.Value.Barcode = &dvdBarcode
	source.fifth.Value.Media = []musicbrainz.Medium{
		{Position: &one, Format: &cdFormat, TrackCount: &one, Tracks: []musicbrainz.Track{{ID: "cccccccc-cccc-4ccc-8ccc-cccccccccccc", Position: &one, Title: &otherTitle}}},
		{Position: &two, Format: &dvdFormat, TrackCount: &one, Tracks: []musicbrainz.Track{{ID: "dddddddd-dddd-4ddd-8ddd-dddddddddddd", Position: &one, Title: &trackTitle}}},
	}

	source.large = musicbrainz.SourceResult[musicbrainz.Release]{FetchedAt: "2026-01-01T00:00:00Z", Value: musicbrainz.Release{ID: "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee", Title: "Large external browser album"}}
	for i := 0; i < 60; i++ {
		if i%20 == 0 {
			position, count := i/20+1, 20
			source.large.Value.Media = append(source.large.Value.Media, musicbrainz.Medium{Position: &position, TrackCount: &count})
		}
		position, number, title := i%20+1, fmt.Sprint(i%20+1), fmt.Sprintf("Large track %d", i+1)
		id := fmt.Sprintf("ffffffff-ffff-4fff-8fff-%012d", i+1)
		recording := musicbrainz.Recording{ID: fmt.Sprintf("eeeeeeee-eeee-4eee-8eee-%012d", i+1), Title: title}
		source.large.Value.Media[i/20].Tracks = append(source.large.Value.Media[i/20].Tracks, musicbrainz.Track{ID: id, Position: &position, Number: &number, Title: &title, Recording: &recording})
	}

	scope, err := s.RecoveryScope()
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	registerRecoveryScope(mux, scope)
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, map[string]string{"status": "ok"}) })
	// 真实 FLAC 观察；浏览器使用同一管理库及测试专用外部来源。
	root := t.TempDir()
	pcm := filepath.Join(t.TempDir(), "audio.raw")
	if err := os.WriteFile(pcm, make([]byte, 4410*2), 0600); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(root, "01.flac")
	encode := exec.CommandContext(ctx, "flac", "--silent", "--force-raw-format", "--endian=little", "--sign=signed", "--channels=1", "--bps=16", "--sample-rate=44100", "-T", "ALBUM=Browser External Fixture", "-T", "TITLE=Fixture Track", "-T", "DISCNUMBER=1", "-T", "TRACKNUMBER=1", "-o", output, pcm)
	if body, err := encode.CombinedOutput(); err != nil {
		t.Fatal(string(body), err)
	}
	original, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Scan(ctx, root, false); err != nil {
		t.Fatal(err)
	}
	// 独立整轨来源，避免普通分轨夹具与 CUE 共享档案或待审核目录。
	cueRoot := t.TempDir()
	cueAudio := filepath.Join(cueRoot, "whole.flac")
	cueFile := filepath.Join(cueRoot, "whole.cue")
	cueBytes := []byte("TITLE \"External CUE Fixture\"\nPERFORMER \"Fixture Artist\"\nFILE \"whole.flac\" WAVE\nTRACK 01 AUDIO\nTITLE \"Fixture Track\"\nINDEX 01 00:00:00\n")
	if err := os.WriteFile(cueFile, cueBytes, 0600); err != nil {
		t.Fatal(err)
	}
	// CUE 内核当前正式支持双声道；保留 4410 个每声道采样。
	cuePCM := filepath.Join(t.TempDir(), "cue-stereo.raw")
	if err := os.WriteFile(cuePCM, make([]byte, 4410*2*2), 0600); err != nil {
		t.Fatal(err)
	}
	encodeCUE := exec.CommandContext(ctx, "flac", "--silent", "--force-raw-format", "--endian=little", "--sign=signed", "--channels=2", "--bps=16", "--sample-rate=44100", "-T", "ALBUM=External CUE Fixture", "-T", "ALBUMARTIST=Fixture Artist", "-o", cueAudio, cuePCM)
	if body, err := encodeCUE.CombinedOutput(); err != nil {
		t.Fatal(string(body), err)
	}
	cueOriginal, err := os.ReadFile(cueAudio)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Scan(ctx, cueRoot, false); err != nil {
		t.Fatal(err)
	}
	largeRoot := t.TempDir()
	largeOriginals := make(map[string][]byte)
	for i := 0; i < 60; i++ {
		name := filepath.Join(largeRoot, fmt.Sprintf("%03d.flac", i+1))
		encode := exec.CommandContext(ctx, "flac", "--silent", "--force-raw-format", "--endian=little", "--sign=signed", "--channels=1", "--bps=16", "--sample-rate=44100", "-T", "ALBUM=Large external browser album", "-T", fmt.Sprintf("TITLE=Large track %d", i+1), "-T", fmt.Sprintf("DISCNUMBER=%d", i/20+1), "-T", fmt.Sprintf("TRACKNUMBER=%d", i%20+1), "-o", name, pcm)
		if body, err := encode.CombinedOutput(); err != nil {
			t.Fatal(string(body), err)
		}
		body, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		largeOriginals[name] = body
	}
	if _, err := s.Scan(ctx, largeRoot, false); err != nil {
		t.Fatal(err)
	}
	// 独立双 FILE、三轨、同名目标，实际离线 MusicBrainz Store，不使用浏览器模拟响应。
	source.dependency = source.detail
	source.dependency.Value.ID = "12121212-1212-4121-8121-121212121212"
	source.dependency.Value.Title = "External CUE dependency fixture"
	three := 3
	source.dependency.Value.Media = []musicbrainz.Medium{{Position: &one, Format: &cdFormat, TrackCount: &three}}
	for n := 1; n <= 3; n++ {
		pos := n
		title, number := "Same title", fmt.Sprint(n)
		source.dependency.Value.Media[0].Tracks = append(source.dependency.Value.Media[0].Tracks, musicbrainz.Track{ID: fmt.Sprintf("13131313-1313-4131-8131-%012d", n), Position: &pos, Number: &number, Title: &title, Recording: &musicbrainz.Recording{ID: fmt.Sprintf("14141414-1414-4141-8141-%012d", n), Title: title}})
	}
	if _, err := archive.BuildMusicBrainzImportPreview(source.dependency); err != nil {
		t.Fatal(err)
	}
	dependencyRoot := t.TempDir()
	dependencyOriginals := map[string][]byte{}
	for i, name := range []string{"A", "B"} {
		raw := filepath.Join(t.TempDir(), name+".raw")
		samples := make([]byte, 4410*4)
		samples[0] = byte(1 + i)
		if err := os.WriteFile(raw, samples, 0600); err != nil {
			t.Fatal(err)
		}
		target := filepath.Join(dependencyRoot, name+".flac")
		cmd := exec.CommandContext(ctx, "flac", "--silent", "--force-raw-format", "--endian=little", "--sign=signed", "--channels=2", "--bps=16", "--sample-rate=44100", "-T", "ALBUM=External CUE dependency fixture", "-o", target, raw)
		if body, err := cmd.CombinedOutput(); err != nil {
			t.Fatal(string(body), err)
		}
		body, err := os.ReadFile(target)
		if err != nil {
			t.Fatal(err)
		}
		dependencyOriginals[target] = body
	}
	dependencyCue := filepath.Join(dependencyRoot, "whole.cue")
	dependencyOriginals[dependencyCue] = []byte("TITLE \"External CUE dependency fixture\"\nFILE \"A.flac\" WAVE\nTRACK 01 AUDIO\nTITLE \"Same title\"\nINDEX 01 00:00:00\nTRACK 02 AUDIO\nTITLE \"Same title\"\nINDEX 01 00:00:03\nFILE \"B.flac\" WAVE\nTRACK 03 AUDIO\nTITLE \"Same title\"\nINDEX 01 00:00:00\n")
	if err := os.WriteFile(dependencyCue, dependencyOriginals[dependencyCue], 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Scan(ctx, dependencyRoot, false); err != nil {
		t.Fatal(err)
	}
	// CF05：独立八轨、单 FILE、GB18030 合成原件。所有已知时长精确相等，第二轨外部时长未知。
	continuousRoot := t.TempDir()
	continuousAudio := filepath.Join(continuousRoot, "whole.flac")
	continuousCue := filepath.Join(continuousRoot, "whole.cue")
	continuousPCM := filepath.Join(t.TempDir(), "continuous.raw")
	const continuousTitle = "连续导入合成专辑"
	eight := 8
	source.continuous = musicbrainz.SourceResult[musicbrainz.Release]{FetchedAt: source.detail.FetchedAt, Value: musicbrainz.Release{ID: "15151515-1515-4151-8151-151515151515", Title: continuousTitle, Media: []musicbrainz.Medium{{Position: &one, Format: &cdFormat, TrackCount: &eight}}}}
	var cueText strings.Builder
	fmt.Fprintf(&cueText, "TITLE \"%s\"\nPERFORMER \"合成艺术家\"\nFILE \"whole.flac\" WAVE\n", continuousTitle)
	for n := 1; n <= eight; n++ {
		pos, number, title := n, fmt.Sprint(n), fmt.Sprintf("合成曲目 %d", n)
		if n == 3 {
			title += " · A long English title with several words and an uninterrupted " + strings.Repeat("LongTitle", 8)
		}
		if n == 5 {
			title += " · " + strings.Repeat("长中文曲名用于验证审核后曲目展示的完整可读性", 4)
		}
		duration := int64(1000)
		track := musicbrainz.Track{ID: fmt.Sprintf("16161616-1616-4161-8161-%012d", n), Position: &pos, Number: &number, Title: &title, Length: &duration, Recording: &musicbrainz.Recording{ID: fmt.Sprintf("17171717-1717-4171-8171-%012d", n), Title: title}}
		if n == 2 {
			track.Length = nil
		}
		source.continuous.Value.Media[0].Tracks = append(source.continuous.Value.Media[0].Tracks, track)
		fmt.Fprintf(&cueText, "TRACK %02d AUDIO\nTITLE \"%s\"\nINDEX 01 00:%02d:00\n", n, title, n-1)
	}
	if _, err := archive.BuildMusicBrainzImportPreview(source.continuous); err != nil {
		t.Fatal(err)
	}
	// 同一 CUE 的独立外部版本：标题和可信时长各一处局部差异，另有一轨缺失时长。
	source.mixed = musicbrainz.SourceResult[musicbrainz.Release]{FetchedAt: source.detail.FetchedAt, Value: musicbrainz.Release{ID: "18181818-1818-4181-8181-181818181818", Title: "连续导入差异版本", Media: []musicbrainz.Medium{{Position: &one, Format: &cdFormat, TrackCount: &eight}}}}
	for i, track := range source.continuous.Value.Media[0].Tracks {
		track.ID = fmt.Sprintf("19191919-1919-4191-8191-%012d", i+1)
		title := *track.Title
		if i == 0 {
			title += "（版本差异）"
		}
		track.Title = &title
		track.Recording = &musicbrainz.Recording{ID: fmt.Sprintf("20202020-2020-4202-8202-%012d", i+1), Title: title}
		if i == 3 {
			duration := int64(3000)
			track.Length = &duration
		}
		source.mixed.Value.Media[0].Tracks = append(source.mixed.Value.Media[0].Tracks, track)
	}
	if _, err := archive.BuildMusicBrainzImportPreview(source.mixed); err != nil {
		t.Fatal(err)
	}
	encodedCue, err := simplifiedchinese.GB18030.NewEncoder().Bytes([]byte(cueText.String()))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(continuousCue, encodedCue, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(continuousPCM, make([]byte, eight*44100*4), 0600); err != nil {
		t.Fatal(err)
	}
	if body, err := exec.CommandContext(ctx, "flac", "--silent", "--force-raw-format", "--endian=little", "--sign=signed", "--channels=2", "--bps=16", "--sample-rate=44100", "--no-utf8-convert", "-T", "ALBUM="+continuousTitle, "-o", continuousAudio, continuousPCM).CombinedOutput(); err != nil {
		t.Fatal(string(body), err)
	}
	continuousHashes := map[string][32]byte{}
	for _, name := range []string{continuousCue, continuousAudio} {
		body, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		continuousHashes[name] = sha256.Sum256(body)
	}
	if _, err := s.Scan(ctx, continuousRoot, false); err != nil {
		t.Fatal(err)
	}
	// Independent synthetic FILE-loss scenario; preserve the existing two-map repair regression.
	const partialTitle = "External CUE partial fixture"
	source.partial = source.dependency
	source.partial.Value.ID = "24242424-2424-4242-8242-242424242424"
	source.partial.Value.Title = partialTitle
	source.partial.Value.Media = []musicbrainz.Medium{{Position: &one, Format: &cdFormat, TrackCount: &three}}
	for n := 1; n <= 3; n++ {
		pos := n
		title, number := "Same title", fmt.Sprint(n)
		source.partial.Value.Media[0].Tracks = append(source.partial.Value.Media[0].Tracks, musicbrainz.Track{ID: fmt.Sprintf("25252525-2525-4252-8252-%012d", n), Position: &pos, Number: &number, Title: &title, Recording: &musicbrainz.Recording{ID: fmt.Sprintf("26262626-2626-4262-8262-%012d", n), Title: title}})
	}
	if _, err := archive.BuildMusicBrainzImportPreview(source.partial); err != nil {
		t.Fatal(err)
	}
	partialRoot := t.TempDir()
	partialOriginals := map[string][32]byte{}
	for i, name := range []string{"A", "B"} {
		raw := filepath.Join(t.TempDir(), name+".raw")
		samples := make([]byte, 4410*4)
		samples[0] = byte(51 + i)
		if err := os.WriteFile(raw, samples, 0600); err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(partialRoot, name+".flac")
		cmd := exec.CommandContext(ctx, "flac", "--silent", "--force-raw-format", "--endian=little", "--sign=signed", "--channels=2", "--bps=16", "--sample-rate=44100", "-T", "ALBUM="+partialTitle, "-o", file, raw)
		if body, err := cmd.CombinedOutput(); err != nil {
			t.Fatal(string(body), err)
		}
		body, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		partialOriginals[file] = sha256.Sum256(body)
	}
	partialCue := filepath.Join(partialRoot, "whole.cue")
	partialBytes := []byte(strings.ReplaceAll(string(dependencyOriginals[dependencyCue]), "External CUE dependency fixture", partialTitle))
	if err := os.WriteFile(partialCue, partialBytes, 0600); err != nil {
		t.Fatal(err)
	}
	partialOriginals[partialCue] = sha256.Sum256(partialBytes)
	if _, err := s.Scan(ctx, partialRoot, false); err != nil {
		t.Fatal(err)
	}
	mux.HandleFunc("GET /api/storages", func(w http.ResponseWriter, r *http.Request) {
		items, err := s.Storages(r.Context())
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, items)
	})
	mux.HandleFunc("GET /api/archives", func(w http.ResponseWriter, r *http.Request) {
		servePage(w, r, s.Groups)
	})
	registerArchiveRoutes(mux, s)
	registerReleaseRoutes(mux, s)
	registerMusicBrainzRoutes(mux, source)
	mux.HandleFunc("POST /api/test/musicbrainz-clear-cache", func(w http.ResponseWriter, r *http.Request) {
		source.mu.Lock()
		source.seen = nil
		source.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	registerMusicBrainzImportRoutes(mux, source, s)
	registerWebRoutes(mux)
	server := httptest.NewUnstartedServer(mux)
	addr := server.Listener.Addr().String()
	server.Config.Handler = localAPIHandler(recoveryScopeGuard(mux, scope), addr, addr)
	server.Start()
	defer server.Close()
	cmd := exec.CommandContext(ctx, "node", "../../web/tests/musicbrainz-import.cjs", server.URL)
	cmd.Env = append(os.Environ(), "DISCAVIUM_TEST_PARTIAL_FILE="+filepath.Join(partialRoot, "A.flac"))
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	releases, err := s.Releases(ctx, 0, 10)
	if err != nil || len(releases) != 8 {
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
	if receipt.Preview.Source.ID != source.detail.Value.ID {
		t.Fatal("同名发行采用错误身份", receipt.Preview.Source.ID)
	}
	for _, identity := range receipt.Identities {
		if identity.ExternalID == source.third.Value.ID || identity.ExternalID == source.third.Value.Media[0].Tracks[0].ID {
			t.Fatal("取消的同名发行进入确认凭据", identity)
		}
	}
	t.Log("WCI02_SAME_TITLE_IMPORT_STORE_PASS exact_receipt=true cancelled_identity_excluded=true")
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
	firstRecordings, err := s.TrackRecordingLinks(ctx, receipt.Discs[0].Tracks[0].ID, 0, 10)
	if err != nil || len(firstRecordings) != 1 {
		t.Fatal(firstRecordings, err)
	}
	secondRecordings, err := s.TrackRecordingLinks(ctx, mappings[0].TrackID, 0, 10)
	if err != nil || len(secondRecordings) != 1 || secondRecordings[0].RecordingID != firstRecordings[0].RecordingID ||
		secondRecordings[0].EndedAt != nil || secondRecordings[0].ExternalRequestKey == nil {
		t.Fatal("录音身份与来源关系不一致", secondRecordings, err)
	}
	rec, err := s.MusicBrainzRecordingReceipt(ctx, releases[1].ID, *secondRecordings[0].ExternalRequestKey)
	if err != nil || len(rec.Applied) != 1 || rec.Applied[0].LinkID != secondRecordings[0].ID {
		t.Fatal(rec, err)
	}
	t.Log("V050_MB_RECORDING_BROWSER_STORE_PASS shared_identity=true independent_relation=true provenance=true")
	thirdReceipt, err := s.MusicBrainzImportReceipt(ctx, releases[2].ID)
	if err != nil || thirdReceipt.Preview.Source.ID != source.third.Value.ID || len(thirdReceipt.Discs) != 1 || len(thirdReceipt.Discs[0].Tracks) != 1 {
		t.Fatal(thirdReceipt, err)
	}
	thirdLinks, err := s.ArchiveReleaseLinks(ctx, releases[2].ID, 0, 10)
	if err != nil || len(thirdLinks) != 1 {
		t.Fatal(thirdLinks, err)
	}
	groups, err := s.Groups(ctx, 0, 10)
	if err != nil || len(groups) != 6 {
		t.Fatal(groups, err)
	}
	for _, group := range groups[:5] {
		if group.CollectionState != "held" {
			t.Fatal("既有档案的明确持有事实被改变", group)
		}
	}
	if groups[5].Name != partialTitle || groups[5].CollectionState != "unknown" {
		t.Fatal("局部确认不得根据已建立的关系推断持有事实", groups[5])
	}
	body, err := os.ReadFile(output)
	if err != nil || string(body) != string(original) {
		t.Fatal("原件被修改", err)
	}
	t.Log("V070_ATOMIC_MB_BROWSER_STORE_PASS explicit_third=true held=true archive_link=true original_unchanged=true")
	fourthReceipt, err := s.MusicBrainzImportReceipt(ctx, releases[3].ID)
	if err != nil || fourthReceipt.Preview.Source.ID != source.fourth.Value.ID || len(fourthReceipt.Discs) != 1 || len(fourthReceipt.Discs[0].Tracks) != 2 {
		t.Fatal(fourthReceipt, err)
	}
	for _, track := range fourthReceipt.Discs[0].Tracks {
		if track.Number == nil || (*track.Number != 1 && *track.Number != 2) {
			t.Fatal("外部目标曲位不一致", track)
		}
		links, err := s.TrackAssetLinks(ctx, track.ID, 0, 10)
		want := 0
		if *track.Number == 2 {
			want = 1
		}
		if err != nil || len(links) != want {
			t.Fatal("人工跨曲位持久音源不一致", track, links, err)
		}
	}
	fourthLinks, err := s.ArchiveReleaseLinks(ctx, releases[3].ID, 0, 10)
	if err != nil || len(fourthLinks) != 1 || fourthLinks[0].Coverage != "whole" {
		t.Fatal(fourthLinks, err)
	}
	for name, expected := range map[string][]byte{cueAudio: cueOriginal, cueFile: cueBytes} {
		body, err := os.ReadFile(name)
		if err != nil || string(body) != string(expected) {
			t.Fatal("CUE 原件被修改", err)
		}
	}
	t.Log("V070_ATOMIC_CUE_MB_BROWSER_STORE_PASS exact_release=true explicit_whole=true original_unchanged=true")
	largeReceipt, err := s.MusicBrainzImportReceipt(ctx, releases[4].ID)
	if err != nil || largeReceipt.Preview.Source.ID != source.large.Value.ID || len(largeReceipt.Discs) != 3 {
		t.Fatal(largeReceipt, err)
	}
	for _, d := range largeReceipt.Discs {
		if len(d.Tracks) != 20 {
			t.Fatal(d)
		}
		for _, track := range d.Tracks {
			links, err := s.TrackAssetLinks(ctx, track.ID, 0, 10)
			if err != nil || len(links) != 1 {
				t.Fatal(track, links, err)
			}
		}
	}
	for name, expected := range largeOriginals {
		body, err := os.ReadFile(name)
		if err != nil || string(body) != string(expected) {
			t.Fatal("大专辑原件被修改", name, err)
		}
	}
	t.Log("V070_LARGE_EXTERNAL_BROWSER_STORE_PASS tracks=60 discs=3 originals_unchanged=true")
	dependencyReceipt, err := s.MusicBrainzImportReceipt(ctx, releases[5].ID)
	if err != nil || dependencyReceipt.Preview.Source.ID != source.dependency.Value.ID || len(dependencyReceipt.Discs) != 1 || len(dependencyReceipt.Discs[0].Tracks) != 3 {
		t.Fatal(dependencyReceipt, err)
	}
	for _, track := range dependencyReceipt.Discs[0].Tracks {
		if track.Number == nil {
			t.Fatal(track)
		}
		want := 0
		if *track.Number == 2 || *track.Number == 3 {
			want = 1
		}
		links, err := s.TrackAssetLinks(ctx, track.ID, 0, 10)
		if err != nil || len(links) != want {
			t.Fatal(track, links, err)
		}
	}
	dependencyLinks, err := s.ArchiveReleaseLinks(ctx, releases[5].ID, 0, 10)
	if err != nil || len(dependencyLinks) != 1 || dependencyLinks[0].Coverage != "unknown" {
		t.Fatal(dependencyLinks, err)
	}
	for name, expected := range dependencyOriginals {
		body, err := os.ReadFile(name)
		if err != nil || string(body) != string(expected) {
			t.Fatal("双 FILE 原件被修改", name, err)
		}
	}
	t.Log("CUE_EXTERNAL_DEPENDENCY_REPAIR_STORE_PASS links=2 original_unchanged=true coverage=unknown")
	continuousReceipt, err := s.MusicBrainzImportReceipt(ctx, releases[6].ID)
	if err != nil || continuousReceipt.Preview.Source.ID != source.continuous.Value.ID || len(continuousReceipt.Discs) != 1 || len(continuousReceipt.Discs[0].Tracks) != 8 {
		t.Fatal(continuousReceipt, err)
	}
	for _, track := range continuousReceipt.Discs[0].Tracks {
		links, err := s.TrackAssetLinks(ctx, track.ID, 0, 10)
		if err != nil || len(links) != 1 {
			t.Fatal(track, links, err)
		}
	}
	continuousLinks, err := s.ArchiveReleaseLinks(ctx, releases[6].ID, 0, 10)
	if err != nil || len(continuousLinks) != 1 || continuousLinks[0].Coverage != "unknown" {
		t.Fatal(continuousLinks, err)
	}
	for name, expected := range continuousHashes {
		body, err := os.ReadFile(name)
		if err != nil || sha256.Sum256(body) != expected {
			t.Fatal("八轨原件摘要变化", name, err)
		}
	}
	t.Log("CF05_CONTINUOUS_CUE_STORE_PASS tracks=8 links=8 coverage=unknown originals_sha256_unchanged=true")
	partialReceipt, err := s.MusicBrainzImportReceipt(ctx, releases[7].ID)
	if err != nil || partialReceipt.Preview.Source.ID != source.partial.Value.ID || len(partialReceipt.Discs) != 1 || len(partialReceipt.Discs[0].Tracks) != 3 {
		t.Fatal(partialReceipt, err)
	}
	for _, track := range partialReceipt.Discs[0].Tracks {
		if track.Number == nil {
			t.Fatal(track)
		}
		want := 0
		if *track.Number == 3 {
			want = 1
		}
		links, err := s.TrackAssetLinks(ctx, track.ID, 0, 10)
		if err != nil || len(links) != want {
			t.Fatal(track, links, err)
		}
	}
	partialLinks, err := s.ArchiveReleaseLinks(ctx, releases[7].ID, 0, 10)
	if err != nil || len(partialLinks) != 1 || partialLinks[0].ArchiveID != groups[5].ID || partialLinks[0].Coverage != "unknown" {
		t.Fatal("局部确认的档案身份及未知归属范围不一致", partialLinks, err)
	}
	for name, expected := range partialOriginals {
		body, err := os.ReadFile(name)
		if err != nil || sha256.Sum256(body) != expected {
			t.Fatal("局部确认合成原件摘要变化", name, err)
		}
	}
	t.Log("TF_CUE_PARTIAL_BROWSER_STORE_PASS links=1 original_unchanged=true")
}

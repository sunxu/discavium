package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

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
	request("GET", "/api/collections/albums?holding=invalid", "", "", "", 400)
	w = request("GET", "/api/collections/albums?holding=held", "", "", "", 200)
	if err = json.Unmarshal(w.Body.Bytes(), &albums); err != nil || len(albums) != 0 {
		t.Fatal("无持有关系不能推断持有", albums, err)
	}
	w = request("GET", "/api/collections/albums?holding=not_held", "", "", "", 200)
	if err = json.Unmarshal(w.Body.Bytes(), &albums); err != nil || len(albums) != 2 {
		t.Fatal("未声明持有筛选错误", albums, err)
	}
	w = request("GET", "/api/collections/albums/release/1", "", "", "", 200)
	var detail archive.CollectionAlbum
	if err = json.Unmarshal(w.Body.Bytes(), &detail); err != nil || detail.Kind != "release" || detail.ID != 1 || detail.RegisteredReleases != 1 {
		t.Fatal(detail, err)
	}
	request("GET", "/api/collections/albums/group/1", "", "", "", 404)
	request("GET", "/api/collections/albums/release/999", "", "", "", 404)
	request("GET", "/api/collections/albums/unknown/1", "", "", "", 400)
	request("GET", "/api/collections/albums/release/0", "", "", "", 400)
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
	w = request("GET", "/api/releases/1/collection-evidence?limit=1", "", "", "", 200)
	var evidence []archive.IndependentCollectionEvidence
	if err = json.Unmarshal(w.Body.Bytes(), &evidence); err != nil || evidence == nil || len(evidence) != 0 {
		t.Fatal(evidence, err)
	}
	request("POST", "/api/releases/1/collection-evidence/exclude", "{}", "", "", 403)
	request("POST", "/api/releases/1/collection-evidence/exclude", "null", "", "1", 400)
	request("POST", "/api/releases/1/collection-evidence/exclude", "{}", "", "1", 400)
	request("GET", "/api/releases/999/collection-evidence", "", "", "", 404)
	request("GET", "/api/releases/1/collection-evidence?after=-1", "", "", "", 400)
	w = request("GET", "/api/releases/1/collection-state", "", "", "", 200)
	var releaseState archive.ReleaseCollectionState
	if err = json.Unmarshal(w.Body.Bytes(), &releaseState); err != nil || releaseState.State != "not_held" || releaseState.ReferenceTracks != nil || releaseState.ReviewEvidence != 0 {
		t.Fatal(releaseState, err)
	}
	request("GET", "/api/releases/999/collection-state", "", "", "", 404)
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

// 复用现行 HTTP 路由及真实本代 SQLite 定义，只生成临时登记关系。
// 不生成原件、不建立固定音源或虚拟投影，不替代十万首挂载验收。
func TestCollectionHTTPManagementCapacity(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	s, err := archive.Open(ctx, dir)
	must(err)
	must(s.Close())
	// 与 Store 使用相同 SQLite 路径及约束；只在隔离的新库内批量布置已知真值。
	p := filepath.ToSlash(filepath.Join(dir, "discavium.db"))
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	u := url.URL{Scheme: "file", Path: p}
	q := u.Query()
	q.Add("_pragma", "foreign_keys(1)")
	q.Add("_pragma", "recursive_triggers(1)")
	u.RawQuery = q.Encode()
	db, err := sql.Open("sqlite", u.String())
	must(err)
	defer db.Close()
	db.SetMaxOpenConns(1)
	tx, err := db.BeginTx(ctx, nil)
	must(err)
	defer tx.Rollback()
	const total int64 = 100000
	const limit int64 = 500
	for _, stmt := range []string{
		"WITH RECURSIVE n(id) AS (SELECT 1 UNION ALL SELECT id+1 FROM n WHERE id<100000) INSERT INTO release(id,title) SELECT id,'Café capacity' FROM n",
		"INSERT INTO disc(id,release_id) SELECT id,id FROM release",
		"INSERT INTO release_track(id,disc_id) SELECT id,id FROM disc",
		"INSERT INTO archive(id,name,source_kind,created_at,collection_state) VALUES (1,'held A','rip','2026-01-01T00:00:00Z','held'),(2,'held B','digital','2026-01-01T00:00:00Z','held'),(3,'unknown','unknown','2026-01-01T00:00:00Z','unknown')",
		"INSERT INTO archive_release_link(archive_id,release_id,coverage,confirmed_at) SELECT 1,id,'partial','2026-01-01T00:00:00Z' FROM release WHERE id%2=0",
		"INSERT INTO archive_release_link(archive_id,release_id,coverage,confirmed_at) SELECT 2,id,'partial','2026-01-01T00:00:00Z' FROM release WHERE id%4=0",
		"INSERT INTO archive_release_link(archive_id,release_id,coverage,confirmed_at) SELECT 3,id,'unknown','2026-01-01T00:00:00Z' FROM release WHERE id%2=1",
		"INSERT INTO archive_release_link(archive_id,release_id,coverage,confirmed_at,ended_at) VALUES (1,1,'partial','2026-01-01T00:00:00Z','2026-01-02T00:00:00Z')",
	} {
		_, err = tx.ExecContext(ctx, stmt)
		must(err)
	}
	must(tx.Commit())
	must(db.Close())
	s, err = archive.Open(ctx, dir)
	must(err)
	defer s.Close()
	mux := http.NewServeMux()
	registerReleaseRoutes(mux, s)
	h := localAPIHandler(mux, "localhost:18590", "localhost:18590")
	get := func(path string, out any, want int) {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.Host = "localhost:18590"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s: %d != %d: %s", path, w.Code, want, w.Body.String())
		}
		if out != nil {
			must(json.Unmarshal(w.Body.Bytes(), out))
		}
	}
	start := time.Now()
	search := url.QueryEscape("ＣＡＦＥ\u0301 capacity")
	var maxPageMS int64
	for after := int64(0); ; after += limit {
		pageStart := time.Now()
		cursor := fmt.Sprintf("&limit=%d&after=%d", limit, after)
		var albums []archive.CollectionAlbum
		albumCursor := cursor
		if after > 0 {
			albumCursor += "&after_kind=release"
		}
		get("/api/collections/albums?q="+search+albumCursor, &albums, 200)
		var tracks []archive.CollectionTrack
		get("/api/collections/tracks?q="+search+cursor, &tracks, 200)
		var releases []archive.CollectionRelease
		get("/api/releases/query?view=collection&q="+search+cursor, &releases, 200)
		want := int(min(limit, total-after))
		if len(albums) != want || len(tracks) != want || len(releases) != want {
			t.Fatal("十万 HTTP 分页缺项", after, len(albums), len(tracks), len(releases))
		}
		for i, album := range albums {
			id := after + int64(i) + 1
			held, related := int64(0), int64(1)
			if id%2 == 0 {
				held = 1
			}
			if id%4 == 0 {
				related = 2
			}
			heldArchives := int64(0)
			if held != 0 {
				heldArchives = related
			}
			if releases[i].HeldArchives != heldArchives || releases[i].RelatedArchives != related || releases[i].HasActiveAudio || releases[i].CreditText != "" || releases[i].CoverImageID != nil {
				t.Fatal("十万发行摘要事实错误", id, releases[i])
			}
			if album.Kind != "release" || album.ID != id || album.RegisteredReleases != 1 ||
				album.HeldReleases != held || album.RelatedArchives != related ||
				tracks[i].ID != id || tracks[i].ReleaseID != id || releases[i].ID != id {
				t.Fatal("十万 HTTP 身份或持有去重错误", id, album, tracks[i], releases[i])
			}
		}
		maxPageMS = max(maxPageMS, time.Since(pageStart).Milliseconds())
		if want == 0 {
			break
		}
	}
	// 使用实际持有过滤接口遍历全部匹配项；同一发行多个 held 档案不能重复。
	for _, holding := range []string{"held", "not_held"} {
		var after, count int64
		for {
			var page []archive.Release
			get(fmt.Sprintf("/api/releases/query?holding=%s&after=%d&limit=%d", holding, after, limit), &page, 200)
			if len(page) == 0 {
				break
			}
			for _, row := range page {
				count++
				want := count * 2
				if holding == "not_held" {
					want--
				}
				if row.ID != want || row.ID <= after {
					t.Fatal("持有过滤分页错误", holding, row.ID, want)
				}
				after = row.ID
			}
		}
		if count != total/2 {
			t.Fatal("持有过滤总数错误", holding, count)
		}
	}
	var summary archive.CollectionSummary
	get("/api/collections/summary", &summary, 200)
	if summary.RegisteredAlbums != total || summary.RegisteredReleases != total ||
		summary.RegisteredArchives != 3 || summary.HeldAssociatedReleases != total/2 {
		t.Fatal("十万 HTTP 全库统计错误", summary)
	}
	get("/api/collections/albums?after=1", nil, 400)
	get("/api/collections/tracks?after=-1", nil, 400)
	get("/api/releases/query?view=invalid", nil, 400)
	get("/api/releases/query?view=collection&view=collection", nil, 400)
	get("/api/releases/query?view=collection&limit=501", nil, 400)
	t.Logf("V070_COLLECTION_HTTP_CAPACITY_PASS releases=%d tracks=%d albums=%d held_releases=%d full_pages=true held_dedup=true ended_excluded=true unknown_not_held=true unicode=true no_originals_generated=true release_summary=true max_three_pages_ms=%d total_ms=%d", total, total, total, total/2, maxPageMS, time.Since(start).Milliseconds())
}

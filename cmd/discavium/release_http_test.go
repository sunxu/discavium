package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sunxu/discavium/internal/archive"
)

func TestReleaseManagementHTTP(t *testing.T) {
	s, err := archive.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	mux := http.NewServeMux()
	registerReleaseRoutes(mux, s)
	h := localAPIHandler(mux, "127.0.0.1:18590", "localhost:18590")
	request := func(method, path, body, host, origin, header, contentType string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Host = host
		r.Header.Set("Origin", origin)
		r.Header.Set("X-Discavium-Write", header)
		r.Header.Set("Content-Type", contentType)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: got %d want %d: %s", method, path, w.Code, want, w.Body.String())
		}
		return w
	}
	const host = "127.0.0.1:18590"
	const path = "/api/releases"
	const body = `{"title":"album"}`
	const media = "application/json"
	request("POST", path, body, "evil.test", "", "1", media, 403)
	request("POST", path, body, host, "http://evil.test", "1", media, 403)
	request("POST", path, body, host, "", "", media, 403)
	request("POST", path, body, host, "", "1", "text/plain", 415)
	request("POST", path, body+" {}", host, "", "1", media, 400)
	request("POST", path, `{"title":"album","unknown":1}`, host, "", "1", media, 400)
	request("POST", path, `{"title":"`+strings.Repeat("x", 1<<20)+`"}`, host, "", "1", media, 413)
	request("POST", path, "null", host, "", "1", media, 400)
	w := request("GET", path, "", host, "", "", "", 200)
	if strings.TrimSpace(w.Body.String()) != "[]" {
		t.Fatal("拒绝的请求仍然写入", w.Body.String())
	}
	w = request("POST", path, body, host, "http://"+host, "1", media, 201)
	var r archive.Release
	if err = json.Unmarshal(w.Body.Bytes(), &r); err != nil || r.ID != 1 {
		t.Fatal(r, err)
	}
	request("PUT", path+"/1", `{"id":2,"title":"wrong"}`, host, "", "1", media, 400)
	request("PUT", path+"/1", `{"title":"edited"}`, host, "", "1", media, 204)
	request("PUT", path+"/1/group", `{}`, host, "", "1", media, 400)
	request("PUT", path+"/1/group", `{"expected_group_id":null,"group_id":null}`, host, "", "1", media, 204)
	request("POST", "/api/discs", `{"release_id":999,"number":1}`, host, "", "1", media, 409)
	request("POST", "/api/discs", `{"release_id":1,"number":1}`, host, "", "1", media, 201)
	request("POST", "/api/discs", `{"release_id":1,"number":1}`, host, "", "1", media, 409)
	request("GET", "/api/releases/1/discs", "", host, "", "", "", 200)
	request("GET", path+"/999", "", host, "", "", "", 404)
	request("PUT", path+"/1/credits", "null", host, "", "1", media, 400)
	request("PUT", path+"/1/credits", "[]", host, "", "1", media, 204)
	request("GET", path+"/1/credits", "", host, "", "", "", 200)
	request("POST", path+"/1/metadata/batch-preview", "null", host, "", "", media, 403)
	request("POST", path+"/1/metadata/batch-preview", "null", host, "", "1", media, 400)
	request("POST", path+"/1/metadata/batch-preview", `{"track_ids":[999999],"field":"comment","operation":"cleared"}`, host, "", "1", media, 409)
	request("POST", path+"/1/metadata/batch-confirm", "null", host, "", "", media, 403)
	request("POST", path+"/1/metadata/batch-confirm", "null", host, "", "1", media, 400)
	request("GET", path+"/1/metadata/batches/999", "", host, "", "", "", 404)
	request("POST", path+"/1/metadata/batches/999/restore", "{}", host, "", "", media, 403)
	request("POST", path+"/1/metadata/batches/999/restore", "null", host, "", "1", media, 400)
	request("POST", path+"/1/metadata/batches/999/restore", "{}", host, "", "1", media, 404)
	request("POST", path+"/1/metadata/parent-preview", "null", host, "", "", media, 403)
	request("POST", path+"/1/metadata/parent-preview", "null", host, "", "1", media, 400)
	request("POST", path+"/1/metadata/parent-preview", `{"kind":"release","parent_id":999,"field":"title","operation":"cleared"}`, host, "", "1", media, 409)
	request("POST", path+"/1/metadata/parent-confirm", "null", host, "", "", media, 403)
	request("POST", path+"/1/metadata/parent-confirm", "null", host, "", "1", media, 400)
	request("GET", path+"/1/metadata/batches", "", host, "", "", "", 200)
	request("GET", path+"/1/metadata/batches?after=-1", "", host, "", "", "", 400)
	metadataPath := path + "/1/metadata"
	metadataBody := `{"declared_total":1,"genres":["Folk","Rock"]}`
	request("PUT", metadataPath, metadataBody, host, "", "", media, 403)
	request("PUT", metadataPath, metadataBody, host, "http://evil.test", "1", media, 403)
	request("PUT", metadataPath, "null", host, "", "1", media, 400)
	request("PUT", metadataPath, metadataBody, host, "", "1", media, 204)
	request("PUT", metadataPath, metadataBody, host, "", "1", media, 204)
	request("PUT", path+"/1", `{"title":"edited again"}`, host, "", "1", media, 204)
	w = request("GET", metadataPath, "", host, "", "", "", 200)
	var fields archive.MetadataFields
	if err = json.Unmarshal(w.Body.Bytes(), &fields); err != nil || fields.DeclaredTotal == nil || *fields.DeclaredTotal != 1 || len(fields.Genres) != 2 || fields.Genres[0] != "Folk" || fields.Genres[1] != "Rock" {
		t.Fatal("既有 PUT 破坏新增资料", w.Body.String(), err)
	}
	w = request("GET", metadataPath+"/history", "", host, "", "", "", 200)
	var history []archive.MetadataChange
	if err = json.Unmarshal(w.Body.Bytes(), &history); err != nil || len(history) != 4 {
		t.Fatal("历史或重复提交错误", w.Body.String(), err)
	}
	request("POST", "/api/discs", `{"release_id":1,"number":2}`, host, "", "1", media, 409)
	request("PUT", "/api/discs/1/metadata", `{"genres":["Folk"]}`, host, "", "1", media, 400)
	request("GET", path+"/999/metadata", "", host, "", "", "", 404)
	request("GET", path+"/999/metadata/effective", "", host, "", "", "", 404)
	request("PUT", metadataPath+"/mode", "null", host, "", "", media, 403)
	request("PUT", metadataPath+"/mode", "null", host, "", "1", media, 400)
	request("PUT", metadataPath+"/mode", `{"field":"title","mode":"cleared"}`, host, "", "1", media, 204)
	request("PUT", metadataPath+"/mode", `{"field":"title","mode":"default"}`, host, "", "1", media, 204)
	request("GET", metadataPath+"/mode-history", "", host, "", "", "", 200)
	request("POST", metadataPath+"/restore", "null", host, "", "", media, 403)
	request("POST", metadataPath+"/restore", "null", host, "", "1", media, 400)
	request("POST", metadataPath+"/restore", `{"history_id":999999,"side":"value"}`, host, "", "1", media, 409)
	w = request("GET", metadataPath+"/effective", "", host, "", "", "", 200)
	var effective archive.EffectiveMetadata
	if err = json.Unmarshal(w.Body.Bytes(), &effective); err != nil || effective.ID != 1 || len(effective.Fields) == 0 {
		t.Fatal("生效预览接口错误", w.Body.String(), err)
	}
	request("POST", metadataPath+"/adopt-credit", "null", host, "", "", media, 403)
	request("POST", metadataPath+"/adopt-credit", "null", host, "http://evil.test", "1", media, 403)
	request("POST", metadataPath+"/adopt-credit", "null", host, "", "1", media, 400)
	request("GET", metadataPath+"/credit-history", "", host, "", "", "", 200)
	request("POST", metadataPath+"/restore-credits", "null", host, "", "", media, 403)
	request("POST", metadataPath+"/restore-credits", "null", host, "", "1", media, 400)
	request("POST", metadataPath+"/restore-credits", `{"history_ids":[999999]}`, host, "", "1", media, 409)
}

func TestAssociationHTTP(t *testing.T) {
	ctx := context.Background()
	s, err := archive.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	root := t.TempDir()
	var stream [34]byte
	binary.BigEndian.PutUint64(stream[10:18], uint64(44100)<<44|1<<41|15<<36|44100)
	original := append([]byte("fLaC"), 0x80, 0, 0, 34)
	original = append(original, stream[:]...)
	original = append(original, 0xff, 0xf8, 0)
	file := filepath.Join(root, "track.flac")
	if err = os.WriteFile(file, original, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Scan(ctx, root, false); err != nil {
		t.Fatal(err)
	}
	files, err := s.List(ctx, 0, 100)
	if err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
	g, err := s.CreateGroup(ctx, "archive")
	if err != nil {
		t.Fatal(err)
	}
	if err = s.AddMember(ctx, g.ID, files[0].OriginalFileID); err != nil {
		t.Fatal(err)
	}
	members, err := s.Members(ctx, g.ID, 0, 100)
	if err != nil || len(members) != 1 {
		t.Fatal(members, err)
	}
	release, err := s.CreateRelease(ctx, archive.Release{Title: "release"})
	if err != nil {
		t.Fatal(err)
	}
	disc, err := s.CreateDisc(ctx, archive.Disc{ReleaseID: release.ID})
	if err != nil {
		t.Fatal(err)
	}
	track, err := s.CreateReleaseTrack(ctx, archive.ReleaseTrack{DiscID: disc.ID})
	if err != nil {
		t.Fatal(err)
	}
	recording, err := s.CreateRecording(ctx, archive.Recording{Title: "recording"})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	registerReleaseRoutes(mux, s)
	h := localAPIHandler(mux, "127.0.0.1:18590", "localhost:18590")
	request := func(method, path, body, origin, intent string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Host = "127.0.0.1:18590"
		r.Header.Set("Origin", origin)
		r.Header.Set("X-Discavium-Write", intent)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: got %d want %d: %s", method, path, w.Code, want, w.Body.String())
		}
		return w
	}
	idFrom := func(w *httptest.ResponseRecorder) int64 {
		t.Helper()
		var v struct {
			ID int64 `json:"id"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil || v.ID <= 0 {
			t.Fatal(w.Body.String(), err)
		}
		return v.ID
	}
	arPath := fmt.Sprintf("/api/releases/%d/archive-links", release.ID)
	assetPath := fmt.Sprintf("/api/release-tracks/%d/asset-links", track.ID)
	recPath := fmt.Sprintf("/api/release-tracks/%d/recording-links", track.ID)
	arBody := fmt.Sprintf(`{"archive_id":%d,"coverage":"partial"}`, g.ID)
	request("POST", arPath, arBody, "http://evil.test", "1", 403)
	request("POST", arPath, arBody, "", "", 403)
	request("POST", arPath, `{"archive_id":1,"coverage":"invalid"}`, "", "1", 400)
	ar := idFrom(request("POST", arPath, arBody, "", "1", 200))
	if idFrom(request("POST", arPath, arBody, "", "1", 200)) != ar {
		t.Fatal("重复确认")
	}
	assetBody := fmt.Sprintf(`{"archive_release_link_id":%d,"archive_member_id":%d,"content_version_id":%d}`, ar, members[0].ID, files[0].VersionID)
	asset := idFrom(request("POST", assetPath, assetBody, "", "1", 200))
	recBody := fmt.Sprintf(`{"recording_id":%d,"position":1}`, recording.ID)
	rec := idFrom(request("POST", recPath, recBody, "", "1", 200))
	var assets []archive.TrackAssetLink
	w := request("GET", assetPath, "", "", "", 200)
	if err = json.Unmarshal(w.Body.Bytes(), &assets); err != nil || len(assets) != 1 || assets[0].ID != asset || assets[0].ContentVersionID != files[0].VersionID {
		t.Fatal(assets, err)
	}
	arDelete := fmt.Sprintf("/api/archive-release-links/%d", ar)
	request("DELETE", arDelete, "", "http://evil.test", "1", 403)
	request("DELETE", arDelete, "", "", "", 403)
	request("DELETE", arDelete, "", "", "1", 204)
	request("DELETE", arDelete, "", "", "1", 204)
	request("POST", assetPath, assetBody, "", "1", 409)
	w = request("GET", assetPath, "", "", "", 200)
	if err = json.Unmarshal(w.Body.Bytes(), &assets); err != nil || len(assets) != 1 || assets[0].ObservationState != "archive_link_ended" {
		t.Fatal(assets, err)
	}
	request("DELETE", fmt.Sprintf("/api/track-asset-links/%d", asset), "", "", "1", 204)
	request("DELETE", fmt.Sprintf("/api/track-recording-links/%d", rec), "", "", "1", 204)
	request("GET", recPath, "", "", "", 200)
	// 使用同一真实登记 fixture 验证标签预览、审核提交及来源凭据。
	previewPath := fmt.Sprintf("/api/archives/%d/tag-preview", g.ID)
	confirmPath := fmt.Sprintf("/api/archives/%d/tag-confirm", g.ID)
	source := archive.TagSource{MemberID: members[0].ID, VersionID: files[0].VersionID}
	previewBody, err := json.Marshal(map[string][]archive.TagSource{"sources": {source}})
	if err != nil {
		t.Fatal(err)
	}
	request("POST", previewPath, string(previewBody), "", "1", 200)
	review := archive.ReviewedTagRelease{
		RequestKey: "http-reviewed-request-1",
		Release:    archive.Release{Title: "reviewed"},
		Discs: []archive.ReviewedTagDisc{
			{Tracks: []archive.ReviewedTagTrack{{Source: source}}},
		},
	}
	body, err := json.Marshal(review)
	if err != nil {
		t.Fatal(err)
	}
	request("POST", confirmPath, string(body), "http://evil.test", "1", 403)
	request("POST", confirmPath, string(body), "", "", 403)
	w = request("POST", confirmPath, string(body), "", "1", 200)
	var result map[string]int64
	if err = json.Unmarshal(w.Body.Bytes(), &result); err != nil || result["release_id"] <= 0 {
		t.Fatal(w.Body.String(), err)
	}
	w2 := request("POST", confirmPath, string(body), "", "1", 200)
	if w2.Body.String() != w.Body.String() {
		t.Fatal("重试返回不同发行 ID")
	}
	request("GET", fmt.Sprintf("/api/releases/%d/tag-import", result["release_id"]), "", "", "", 200)
	got, err := os.ReadFile(file)
	if err != nil || string(got) != string(original) {
		t.Fatal("管理请求修改原件", err)
	}
}

func TestNamedIdentitySearchHTTP(t *testing.T) {
	s, err := archive.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	mux := http.NewServeMux()
	registerReleaseRoutes(mux, s)
	h := localAPIHandler(mux, "localhost:18590", "localhost:18590")
	req := func(method, path, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Host = "localhost:18590"
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Discavium-Write", "1")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s: %d != %d: %s", path, w.Code, want, w.Body.String())
		}
		return w
	}
	for _, v := range []struct{ path, field string }{
		{"/api/artists", "name"},
		{"/api/release-groups", "title"},
		{"/api/recordings", "title"},
	} {
		for _, name := range []string{"Other", "Same % Name", "Same % Name", "Same X Name"} {
			req("POST", v.path, fmt.Sprintf("{%q:%q}", v.field, name), 201)
		}
		read := func(query string) []struct {
			ID int64 `json:"id"`
		} {
			t.Helper()
			w := req("GET", v.path+query, "", 200)
			var rows []struct {
				ID int64 `json:"id"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &rows); err != nil {
				t.Fatal(err)
			}
			return rows
		}
		all := read("")
		first := read("?q=same%20%25&limit=1")
		if len(all) != 4 || len(first) != 1 || first[0].ID != all[1].ID {
			t.Fatal("搜索或兼容列表错误", all, first)
		}
		next := read(fmt.Sprintf("?q=same%%20%%25&after=%d", first[0].ID))
		if len(next) != 1 || next[0].ID != all[2].ID {
			t.Fatal("同名身份合并、通配符误匹配或分页错误", next)
		}
		if len(read("?q=absent")) != 0 {
			t.Fatal("无匹配未返回空数组")
		}
		req("GET", v.path+"?q="+strings.Repeat("x", 4097), "", 400)
	}
}

func TestReleaseDetailExactTrackHTTP(t *testing.T) {
	ctx := t.Context()
	s, err := archive.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	mux := http.NewServeMux()
	registerReleaseRoutes(mux, s)
	h := localAPIHandler(mux, "127.0.0.1:18590", "localhost:18590")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	r, err := s.CreateRelease(ctx, archive.Release{Title: "Target"})
	must(err)
	other, err := s.CreateRelease(ctx, archive.Release{Title: "Target"})
	must(err)
	d, err := s.CreateDisc(ctx, archive.Disc{ReleaseID: r.ID})
	must(err)
	d2, err := s.CreateDisc(ctx, archive.Disc{ReleaseID: other.ID})
	must(err)
	makeTrack := func(discID, number int64) archive.ReleaseTrack {
		t.Helper()
		title := "Same title"
		v, err := s.CreateReleaseTrack(ctx, archive.ReleaseTrack{DiscID: discID, Number: &number, Title: &title})
		must(err)
		return v
	}
	first := makeTrack(d.ID, 1)
	foreign := makeTrack(d2.ID, 1)
	last := makeTrack(d.ID, 100)
	for n := int64(2); n < 60; n++ {
		makeTrack(d.ID, n)
	}
	if last.ID-1 != foreign.ID {
		t.Fatal("fixture did not reproduce invalid arithmetic cursor")
	}
	req := func(path string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest("GET", path, nil)
		r.Host = "127.0.0.1:18590"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s: got %d want %d: %s", path, w.Code, want, w.Body)
		}
		return w
	}
	for _, track := range []archive.ReleaseTrack{first, last} {
		w := req(fmt.Sprintf("/api/releases/%d/detail-tracks/%d", r.ID, track.ID), 200)
		var actual archive.DiscTrackEvidence
		must(json.Unmarshal(w.Body.Bytes(), &actual))
		if actual.ID != track.ID || actual.DiscID != d.ID || actual.Title == nil || *actual.Title != "Same title" || actual.SourceState != "unassociated" {
			t.Fatal(actual)
		}
	}
	req(fmt.Sprintf("/api/releases/%d/detail-tracks/%d", r.ID, foreign.ID), 404)
	req(fmt.Sprintf("/api/releases/%d/detail-tracks/%d", other.ID, last.ID), 404)
	req(fmt.Sprintf("/api/releases/%d/detail-tracks/999999", r.ID), 404)
	req(fmt.Sprintf("/api/releases/%d/detail-tracks/0", r.ID), 400)
	req(fmt.Sprintf("/api/releases/%d/detail-tracks/%d?after=0", r.ID, first.ID), 400)
	req(fmt.Sprintf("/api/discs/%d/detail-tracks?after=%d&limit=1", d.ID, foreign.ID), 404)
	t.Log("A080_02_EXACT_TRACK_HTTP_PASS first=true nonconsecutive=true nonfirst_page=true same_title=true foreign_rejected=true old_cursor_contract=true")
}

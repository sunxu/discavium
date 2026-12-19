package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/sunxu/discavium/internal/archive"
)

func TestLibraryPreviewTreePagination(t *testing.T) {
	var files []archive.VirtualFile
	for i := 1; i <= 1001; i++ {
		files = append(files, archive.VirtualFile{TrackID: int64(i), Path: fmt.Sprintf("Artist/Album/%04d.flac", i)})
	}
	files = append(files, archive.VirtualFile{TrackID: 1, HTOAConfirmationID: 9, Path: "Artist/Album/00 - HTOA.flac"},
		archive.VirtualFile{TrackID: 1002, Path: "Artist/Other/Track.flac"})
	tree, err := buildLibraryPreviewTree(files)
	if err != nil {
		t.Fatal(err)
	}
	if len(tree[""]) != 1 || tree[""][0].FileCount != 1003 ||
		len(tree["Artist"]) != 2 || tree["Artist"][0].FileCount != 1002 {
		t.Fatal("目录计数不符", tree[""], tree["Artist"])
	}
	items := tree["Artist/Album"]
	if len(items) != 1002 || items[0].HiddenID != 9 || items[0].TrackID != 0 {
		t.Fatal("独立00身份不符")
	}
	seen := map[string]bool{}
	var after int64
	for {
		page := previewPage(items, after, 137)
		if len(page) == 0 {
			break
		}
		for _, item := range page {
			if seen[item.Path] || item.CursorID <= after {
				t.Fatal("分页重复或倒序", item)
			}
			seen[item.Path] = true
			after = item.CursorID
		}
	}
	if len(seen) != 1002 || after != 1002 {
		t.Fatal("分页未覆盖完整目录", len(seen), after)
	}
	if _, err = buildLibraryPreviewTree(append(files, files[0])); err == nil {
		t.Fatal("重复路径未拒绝")
	}
}

// 新预览定位以实际问题身份为依据，跨预览游标、同名或不同原因不能替代。
func TestLibraryPreviewIssueLocate(t *testing.T) {
	cache := new(virtualPreviewCache)
	defer cache.clear()
	mux := http.NewServeMux()
	registerLibraryPreviewRoutes(mux, nil, nil, cache, new(sync.Mutex))
	row := func(cursor, release, track int64, reason string) libraryIssueItem {
		return libraryIssueItem{CursorID: cursor, VirtualLibraryIssue: archive.VirtualLibraryIssue{ReleaseID: release, TrackID: track, Reason: reason}}
	}
	generation := cache.clear()
	if !cache.storeLibrary(generation, &libraryPreviewView{id: "new", issues: []libraryIssueItem{row(1, 2, 3, "missing_asset_link"), row(52, 1, 4, "missing_asset_link"), row(53, 1, 3, "source_conflict"), row(54, 1, 0, "release_no_tracks"), row(55, 3, 5, "source_conflict"), row(56, 3, 5, "source_conflict")}}) {
		t.Fatal("无法建立当前预览")
	}
	read := func(id, query string, status int) []libraryIssueItem {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", mountAPI+"/config-preview/"+id+"/issues/locate?"+query, nil))
		if w.Code != status {
			t.Fatalf("定位 %s %s: %d %s", id, query, w.Code, w.Body)
		}
		var result []libraryIssueItem
		if status == 200 && json.Unmarshal(w.Body.Bytes(), &result) != nil {
			t.Fatal(w.Body.String())
		}
		return result
	}
	if got := read("new", "release_id=1&track_id=4&reason=missing_asset_link", 200); len(got) != 1 || got[0].CursorID != 52 {
		t.Fatal("未返回实际新游标", got)
	}
	if got := read("new", "release_id=1&track_id=0&reason=release_no_tracks", 200); len(got) != 1 || got[0].CursorID != 54 {
		t.Fatal("发行级问题混淆", got)
	}
	for _, q := range []string{"release_id=1&track_id=3&reason=missing_asset_link", "release_id=2&track_id=4&reason=missing_asset_link", "release_id=1&track_id=4&reason=source_conflict"} {
		if got := read("new", q, 200); len(got) != 0 {
			t.Fatal("错误身份/原因不应命中", q, got)
		}
	}
	if got := read("new", "release_id=3&track_id=5&reason=source_conflict", 200); len(got) != 2 {
		t.Fatal("重复身份须显式返回歧义", got)
	}
	read("old", "release_id=1&track_id=4&reason=missing_asset_link", 404)
	read("new", "release_id=1&track_id=-1&reason=missing_asset_link", 400)
	read("new", "release_id=1&reason=missing_asset_link", 400)
	read("new", "release_id=1&track_id=4", 400)
}

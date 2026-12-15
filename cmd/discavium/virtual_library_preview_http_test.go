package main

import (
	"fmt"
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

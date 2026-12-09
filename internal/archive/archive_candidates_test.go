package archive

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestArchiveCandidates(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	original := make(map[string][]byte)
	write := func(name string, data []byte) {
		t.Helper()
		full := filepath.Join(root, filepath.FromSlash(name))
		check(t, os.MkdirAll(filepath.Dir(full), 0700))
		check(t, os.WriteFile(full, data, 0600))
		original[name] = data
	}
	track := func(album, title string, number int) []byte {
		return tagFixture(t, []string{"ALBUM=" + album, "ALBUMARTIST=Artist", "TITLE=" + title, "DISCNUMBER=1", fmt.Sprintf("TRACKNUMBER=%d", number)})
	}
	for i := 0; i < 100; i++ {
		dir := fmt.Sprintf("album-%03d", i)
		for n := 1; n <= 6; n++ {
			name := fmt.Sprintf("%s/%02d.flac", dir, n)
			write(name, track("Same name", name, n))
		}
	}
	write("mixed/a.flac", track("A", "one", 1))
	write("mixed/b.flac", track("B", "two", 1))
	write("mixed/cover.jpg", []byte("cover"))
	write("multi/CD1/a.flac", track("Multi", "disc1", 1))
	write("multi/CD2/b.flac", track("Multi", "disc2", 1))
	write("cue/album.flac", track("CUE", "whole", 1))
	write("cue/album.cue", []byte("FILE \"album.flac\" WAVE"))
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	scan, err := s.Scan(ctx, root, false)
	check(t, err)
	rows, err := s.ArchiveCandidates(ctx, scan.StorageID, ".")
	check(t, err)
	if len(rows) != 106 {
		t.Fatal("候选数量不符", len(rows))
	}
	seen := map[int64]bool{}
	mixed, multi, cue := 0, 0, 0
	for _, r := range rows {
		if r.Name == "" || len(r.Reasons) == 0 || len(r.Members) == 0 {
			t.Fatal("候选证据缺失", r)
		}
		if len(r.Directory) >= 6 && r.Directory[:6] == "album-" && len(r.Members) != 6 {
			t.Fatal("分页边界拆散档案", r)
		}
		if r.Directory == "mixed" {
			mixed++
			if len(r.Members) != 1 {
				t.Fatal("混合目录错误合并", r)
			}
		}
		if r.Directory == "multi/CD1" || r.Directory == "multi/CD2" {
			multi++
		}
		if r.Directory == "cue" {
			cue++
			if len(r.Members) != 2 {
				t.Fatal("CUE 附属建议不符", r)
			}
			found := false
			for _, reason := range r.Reasons {
				if reason == "cue_review_required" {
					found = true
				}
			}
			if !found {
				t.Fatal("CUE 被错误视为已确认", r)
			}
		}
		for _, f := range r.Members {
			if f.ID <= 0 || f.VersionID <= 0 || seen[f.ID] {
				t.Fatal("候选位置重复或缺少固定版本", f)
			}
			seen[f.ID] = true
		}
	}
	if len(seen) != len(original) || mixed != 3 || multi != 2 || cue != 1 {
		t.Fatal("来源覆盖不完整", len(seen), mixed, multi, cue)
	}
	groups, err := s.Groups(ctx, 0, 100)
	check(t, err)
	if len(groups) != 0 {
		t.Fatal("候选分析写入档案", groups)
	}
	chosen := rows[0].Members[0]
	_, err = s.ConfirmUngroupedArchive(ctx, ReviewedArchive{RequestKey: "archive-discover-0001", Name: rows[0].Name, Sources: []UngroupedSource{{LocationID: chosen.ID, OriginalFileID: chosen.OriginalFileID, VersionID: chosen.VersionID}}})
	check(t, err)
	next, err := s.ArchiveCandidates(ctx, scan.StorageID, ".")
	check(t, err)
	for _, r := range next {
		for _, f := range r.Members {
			if f.OriginalFileID == chosen.OriginalFileID {
				t.Fatal("已登记成员再次进入候选", f)
			}
		}
	}
	for name, want := range original {
		got, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
		check(t, err)
		if string(got) != string(want) {
			t.Fatal("原件改变", name)
		}
	}
	t.Log("V070_ARCHIVE_CANDIDATES_PASS distinct_directories=100 across_pages=true mixed=true multidisc_review=true cue_review=true registered_excluded=true source_unchanged=true")
}

package archive

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestReviewedTagRelease(t *testing.T) {
	ctx := context.Background()
	root, data := t.TempDir(), t.TempDir()
	original := tagFixture(t, []string{"ALBUM=unreviewed", "TRACKNUMBER=01/2"})
	for _, name := range []string{"a.flac", "b.flac"} {
		check(t, os.WriteFile(filepath.Join(root, name), original, 0600))
	}
	s, err := Open(ctx, data)
	check(t, err)
	defer s.Close()
	scan, err := s.Scan(ctx, root, false)
	check(t, err)
	files, err := s.List(ctx, 0, 100)
	check(t, err)
	if len(files) != 2 {
		t.Fatal(files)
	}
	g, err := s.CreateGroup(ctx, "archive")
	check(t, err)
	for _, f := range files {
		check(t, s.AddMember(ctx, g.ID, f.OriginalFileID))
	}
	members, err := s.Members(ctx, g.ID, 0, 100)
	check(t, err)
	var sources []TagSource
	for _, m := range members {
		for _, f := range files {
			if m.OriginalFileID == f.OriginalFileID {
				sources = append(sources, TagSource{MemberID: m.ID, VersionID: f.VersionID})
			}
		}
	}
	if len(sources) != 2 {
		t.Fatal(sources)
	}
	artist, err := s.CreateArtist(ctx, Artist{Name: "Artist"})
	check(t, err)
	title, date, label, catalog, raw := "Reviewed", "2021-03", "Label", "CD001", "01/2"
	one, two := int64(1), int64(2)
	credit := []ArtistCredit{{ArtistID: artist.ID, CreditedName: "Artist"}}
	input := ReviewedTagRelease{
		RequestKey: "review-test-request-1",
		Release:    Release{Title: title, Date: &date, Label: &label, CatalogNumber: &catalog},
		Credits:    credit,
		Discs: []ReviewedTagDisc{
			{Disc: Disc{Number: &one}, Tracks: []ReviewedTagTrack{{Track: ReleaseTrack{Number: &one, RawNumber: &raw, Title: &title}, Source: sources[0], Credits: credit}}},
			{Disc: Disc{Number: &two}, Tracks: []ReviewedTagTrack{{Track: ReleaseTrack{}, Source: sources[1]}}},
		},
	}
	// 后段无效署名须回滚前段发行、碟轨和导入凭据。
	input.Discs[1].Tracks[0].Credits = []ArtistCredit{{ArtistID: 99999, CreditedName: "bad"}}
	if _, err = s.ConfirmTagRelease(ctx, g.ID, input); err == nil {
		t.Fatal("无效署名仍完成导入")
	}
	releases, err := s.Releases(ctx, 0, 100)
	check(t, err)
	if len(releases) != 0 {
		t.Fatal("失败后残留发行", releases)
	}
	input.Discs[1].Tracks[0].Credits = nil
	id, err := s.ConfirmTagRelease(ctx, g.ID, input)
	check(t, err)
	again, err := s.ConfirmTagRelease(ctx, g.ID, input)
	check(t, err)
	if again != id {
		t.Fatal("重复提交创建新发行")
	}
	input.Release.Title = "changed"
	if _, err = s.ConfirmTagRelease(ctx, g.ID, input); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("同键不同内容", err)
	}
	input.Release.Title = title
	got, err := s.Release(ctx, id)
	check(t, err)
	if got.Title != title || got.Date == nil || *got.Date != date || got.Label == nil || *got.Label != label || got.CatalogNumber == nil || *got.CatalogNumber != catalog {
		t.Fatal(got)
	}
	discs, err := s.Discs(ctx, id, 0, 100)
	check(t, err)
	if len(discs) != 2 {
		t.Fatal(discs)
	}
	track, err := s.ReleaseTracks(ctx, discs[1].ID, 0, 100)
	check(t, err)
	if len(track) != 1 || track[0].Number != nil {
		t.Fatal("未知编号被补造", track)
	}
	receipt, err := s.TagImportReceipt(ctx, id)
	check(t, err)
	if len(receipt.Sources) != 2 || receipt.Sources[0].TagSource != sources[0] || receipt.Sources[1].TagSource != sources[1] {
		t.Fatal(receipt)
	}
	links, err := s.ArchiveReleaseLinks(ctx, id, 0, 100)
	check(t, err)
	if len(links) != 0 {
		t.Fatal("标签录入自动确认归属", links)
	}
	for _, name := range []string{"a.flac", "b.flac"} {
		body, err := os.ReadFile(filepath.Join(root, name))
		check(t, err)
		if !bytes.Equal(body, original) {
			t.Fatal("修改原件", name)
		}
	}
	check(t, os.WriteFile(filepath.Join(root, files[0].Path), append(append([]byte(nil), original...), 1), 0600))
	_, err = s.ScanRegistered(ctx, scan.StorageID, false)
	check(t, err)
	input.RequestKey = "review-test-request-2"
	if _, err = s.ConfirmTagRelease(ctx, g.ID, input); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("旧版本可新确认", err)
	}
	input.RequestKey = "review-test-request-1"
	check(t, s.Close())
	s, err = Open(ctx, data)
	check(t, err)
	defer s.Close()
	again, err = s.ConfirmTagRelease(ctx, g.ID, input)
	check(t, err)
	if again != id {
		t.Fatal("重启后重试创建重复发行")
	}
	receipt, err = s.TagImportReceipt(ctx, id)
	check(t, err)
	if len(receipt.Sources) != 2 {
		t.Fatal("重启后来源丢失")
	}
}

func TestReleaseDatePrecision(t *testing.T) {
	for _, tc := range []struct {
		date string
		ok   bool
	}{{"2021", true}, {"2021-03", true}, {"2020-02-29", true}, {"2021-02-29", false}, {"2021-00", false}, {"0000", false}, {"2021-3", false}} {
		if validReleaseDate(&tc.date) != tc.ok {
			t.Fatal(tc)
		}
	}
}

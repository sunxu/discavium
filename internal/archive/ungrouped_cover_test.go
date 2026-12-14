package archive

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestUngroupedCoverAtomicAdoption(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	png := coverFixture(t, "png")
	flac := coverFLACFixture(t, png)
	check(t, os.WriteFile(filepath.Join(root, "track.flac"), flac, 0600))
	check(t, os.WriteFile(filepath.Join(root, "cover.png"), png, 0600))
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	_, err = s.Scan(ctx, root, false)
	check(t, err)
	files, err := s.ListUngrouped(ctx, 0, "", 0, 10)
	check(t, err)
	if len(files) != 2 {
		t.Fatal(files)
	}
	var audio, picture UngroupedSource
	for _, f := range files {
		v := UngroupedSource{LocationID: f.ID, OriginalFileID: f.OriginalFileID, VersionID: f.VersionID}
		if f.Format == "flac" {
			audio = v
		} else {
			picture = v
		}
	}
	sources := []UngroupedSource{audio, picture}
	found, err := s.ListUngroupedCovers(ctx, sources)
	check(t, err)
	if len(found.Candidates) != 1 || len(found.Candidates[0].Sources) != 2 || len(found.Issues) != 0 {
		t.Fatal(found)
	}
	selection := found.Candidates[0].Sources[1]
	if selection.Kind != "directory" {
		t.Fatal(selection)
	}
	preview, body, err := s.PreviewUngroupedCover(ctx, selection)
	check(t, err)
	if !bytes.Equal(body, png) || preview.SHA256 != selection.ExpectedSHA256 {
		t.Fatal(preview)
	}
	one := int64(1)
	draft := ReviewedUngroupedRelease{Release: Release{Title: "cover import"}, Discs: []ReviewedUngroupedNewDisc{{Disc: Disc{Number: &one}, Tracks: []ReviewedUngroupedNewTrack{{Track: ReleaseTrack{Number: &one}, Source: audio}}}}, Coverage: "whole", FixedSources: []UngroupedSource{audio}}
	input := ReviewedArchive{RequestKey: "ungrouped-cover-atomic-01", Name: "cover archive", Sources: sources, NewRelease: &draft, Cover: &selection}
	assertEmpty := func() {
		t.Helper()
		for _, table := range []string{"archive", "release", "cover_image", "archive_creation"} {
			var n int
			check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&n))
			if n != 0 {
				t.Fatalf("unexpected rows in %s: %d", table, n)
			}
		}
	}
	assertEmpty()
	bad := selection
	bad.ExpectedSHA256 = ""
	input.Cover = &bad
	if _, err = s.ConfirmUngroupedArchive(ctx, input); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("digest required", err)
	}
	bad = selection
	bad.ExpectedSHA256 = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	input.Cover = &bad
	if _, err = s.ConfirmUngroupedArchive(ctx, input); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("stale digest accepted", err)
	}
	input.Cover = &selection
	input.Sources = []UngroupedSource{audio}
	if _, err = s.ConfirmUngroupedArchive(ctx, input); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("out of scope accepted", err)
	}
	assertEmpty()
	input.Sources = sources
	receipt, err := s.ConfirmUngroupedArchive(ctx, input)
	check(t, err)
	if receipt.Cover == nil || receipt.Cover.Current.Image == nil || receipt.Cover.Current.Image.SHA256 != preview.SHA256 || receipt.Cover.OwnerID != receipt.NewRelease.ReleaseID || receipt.Cover.Current.Source == nil || receipt.Cover.Current.Source.VersionID != picture.VersionID {
		t.Fatal(receipt)
	}
	// 历史回执先于现场重新读取；来源后来不可读也不重复写入。
	check(t, os.Remove(filepath.Join(root, "cover.png")))
	replay, err := s.ConfirmUngroupedArchive(ctx, input)
	check(t, err)
	a, _ := json.Marshal(receipt)
	b, _ := json.Marshal(replay)
	if !bytes.Equal(a, b) {
		t.Fatal("replay changed")
	}
	input.Cover = nil
	if _, err = s.ConfirmUngroupedArchive(ctx, input); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("changed payload accepted", err)
	}
	var n int
	check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM cover_image").Scan(&n))
	if n != 1 {
		t.Fatal(n)
	}
}

func TestUngroupedCoverPreservesExistingHistory(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	release, err := s.CreateRelease(ctx, Release{Title: "existing"})
	check(t, err)
	selected, err := s.UploadCover(ctx, "release", release.ID, coverFixture(t, "png"))
	check(t, err)
	attempt := func() {
		t.Helper()
		tx, err := s.db.BeginTx(ctx, nil)
		check(t, err)
		defer tx.Rollback()
		work := &ungroupedCoverWork{}
		if _, err = work.adopt(ctx, tx, ArchiveCreationReceipt{LocalMatch: &LocalMatchReceipt{ReleaseID: release.ID}}); !errors.Is(err, ErrReleaseConflict) {
			t.Fatal("existing cover history not protected", err)
		}
	}
	attempt()
	view, err := s.Cover(ctx, "release", release.ID)
	check(t, err)
	if view.Current.ID != selected.Current.ID {
		t.Fatal(view)
	}
	cleared, err := s.SetCover(ctx, "release", release.ID, CoverRequest{Mode: "cleared"})
	check(t, err)
	attempt()
	view, err = s.Cover(ctx, "release", release.ID)
	check(t, err)
	if view.Current.ID != cleared.Current.ID || view.Effective.Image != nil {
		t.Fatal(view)
	}
}

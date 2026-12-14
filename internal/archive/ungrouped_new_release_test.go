package archive

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestUngroupedNewReleaseAtomicImport(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	data := tagFixture(t, []string{"ALBUM=Original", "TITLE=Track", "DISCNUMBER=1", "TRACKNUMBER=1"})
	check(t, os.WriteFile(filepath.Join(root, "a.flac"), data, 0600))
	check(t, os.WriteFile(filepath.Join(root, "b.flac"), data, 0600))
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
	a := UngroupedSource{LocationID: files[0].ID, OriginalFileID: files[0].OriginalFileID, VersionID: files[0].VersionID}
	b := UngroupedSource{LocationID: files[1].ID, OriginalFileID: files[1].OriginalFileID, VersionID: files[1].VersionID}
	one, two, title := int64(1), int64(2), "Reviewed title"
	draft := ReviewedUngroupedRelease{
		Release: Release{Title: "Reviewed album"},
		Discs: []ReviewedUngroupedNewDisc{{Disc: Disc{Number: &one}, Tracks: []ReviewedUngroupedNewTrack{
			{Track: ReleaseTrack{Number: &one, Title: &title}, Source: a},
			{Track: ReleaseTrack{Number: &two}, Source: b},
		}}},
		Coverage: "partial", FixedSources: []UngroupedSource{a},
	}
	draft.Credits = []ArtistCredit{{CreditedName: "Artist alias", JoinPhrase: " & "}, {CreditedName: "Same name second identity"}}
	draft.NewArtistCredits = []UngroupedArtistCredit{{Position: 1, Key: 1, Name: "New artist"}, {Position: 2, Key: 2, Name: "New artist"}}
	input := ReviewedArchive{RequestKey: "new-edition-atomic-1", Name: "new archive", Sources: []UngroupedSource{a, b}, Holding: "held", NewRelease: &draft}
	assertEmpty := func() {
		t.Helper()
		groups, err := s.Groups(ctx, 0, 10)
		check(t, err)
		releases, err := s.Releases(ctx, 0, 10)
		check(t, err)
		artists, err := s.Artists(ctx, 0, 10)
		check(t, err)
		if len(groups) != 0 || len(releases) != 0 || len(artists) != 0 {
			t.Fatal("失败后残留档案或发行", groups, releases)
		}
	}
	draft.Discs[0].Tracks[1].Credits = []ArtistCredit{{ArtistID: 999999, CreditedName: "invalid"}}
	if _, err := s.ConfirmUngroupedArchive(ctx, input); err == nil {
		t.Fatal("无效署名未拒绝")
	}
	assertEmpty()
	// ID 1 would be allocated by the first new artist, but it was not an
	// existing identity at the start of this request.
	draft.Discs[0].Tracks[1].Credits = []ArtistCredit{{ArtistID: 1, CreditedName: "Guessed ID"}}
	if _, err := s.ConfirmUngroupedArchive(ctx, input); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("不存在的已有身份被新建身份冒充", err)
	}
	assertEmpty()
	draft.Discs[0].Tracks[1].Credits = []ArtistCredit{{CreditedName: "Track alias"}}
	draft.Discs[0].Tracks[1].NewArtistCredits = []UngroupedArtistCredit{{Position: 1, Key: 1, Name: "Conflicting name"}}
	if _, err := s.ConfirmUngroupedArchive(ctx, input); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("冲突草案未拒绝", err)
	}
	assertEmpty()
	draft.Discs[0].Tracks[1].NewArtistCredits[0].Name = "New artist"
	for _, bad := range [][]UngroupedArtistCredit{nil, {{Position: 2, Key: 1, Name: "New artist"}}, {{Position: 1, Key: 1, Name: "New artist"}, {Position: 1, Key: 2, Name: "New artist"}}} {
		draft.Discs[0].Tracks[1].NewArtistCredits = bad
		if _, err := s.ConfirmUngroupedArchive(ctx, input); !errors.Is(err, ErrInvalidReleaseData) {
			t.Fatal("无效草案位置未拒绝", bad, err)
		}
		assertEmpty()
	}
	draft.Discs[0].Tracks[1].NewArtistCredits = []UngroupedArtistCredit{{Position: 1, Key: 1, Name: "New artist"}}
	draft.Discs[0].Tracks[1].Source.VersionID++
	if _, err := s.ConfirmUngroupedArchive(ctx, input); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("错误版本未拒绝", err)
	}
	assertEmpty()
	draft.Discs[0].Tracks[1].Source = b
	draft.Discs[0].Tracks[1].Track.Number = &one
	if _, err := s.ConfirmUngroupedArchive(ctx, input); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("重复规范轨位未拒绝", err)
	}
	assertEmpty()
	draft.Discs[0].Tracks[1].Track.Number = &two
	receipt, err := s.ConfirmUngroupedArchive(ctx, input)
	check(t, err)
	if receipt.NewRelease == nil || receipt.LocalMatch == nil || receipt.NewRelease.ReleaseID != receipt.LocalMatch.ReleaseID ||
		len(receipt.NewRelease.Sources) != 2 || len(receipt.LocalMatch.Mappings) != 1 || receipt.Archive.CollectionState != "held" ||
		receipt.LocalMatch.Coverage != "partial" || receipt.LocalMatch.Mappings[0].TrackID != receipt.NewRelease.Sources[0].TrackID {
		t.Fatal(receipt)
	}
	artists, err := s.Artists(ctx, 0, 10)
	check(t, err)
	if len(artists) != 2 || len(receipt.NewArtists) != 2 || receipt.NewArtists[0].ArtistID == receipt.NewArtists[1].ArtistID || artists[0].Name != artists[1].Name {
		t.Fatal("同名身份必须独立，显式共享草案必须复用", artists, receipt.NewArtists)
	}
	actualCredits, err := s.ReleaseCredits(ctx, receipt.NewRelease.ReleaseID)
	check(t, err)
	if len(actualCredits) != 2 || actualCredits[0].ArtistID != receipt.NewArtists[0].ArtistID || actualCredits[0].CreditedName != "Artist alias" || actualCredits[0].JoinPhrase != " & " || actualCredits[1].ArtistID != receipt.NewArtists[1].ArtistID || actualCredits[1].CreditedName != "Same name second identity" {
		t.Fatal("署名顺序、文字和身份不一致", actualCredits)
	}
	var gotID int64
	check(t, s.db.QueryRowContext(ctx, "SELECT artist_id FROM track_artist_credit WHERE track_id=? AND ended_at IS NULL", receipt.NewRelease.Sources[1].TrackID).Scan(&gotID))
	if gotID != receipt.NewArtists[0].ArtistID {
		t.Fatal("曲目共享身份不一致", gotID, receipt.NewArtists)
	}
	tag, err := s.TagImportReceipt(ctx, receipt.NewRelease.ReleaseID)
	check(t, err)
	if len(tag.Sources) != 2 || tag.Sources[0].MemberID != receipt.Sources[0].MemberID {
		t.Fatal(tag)
	}
	replay, err := s.ConfirmUngroupedArchive(ctx, input)
	check(t, err)
	want, _ := json.Marshal(receipt)
	got, _ := json.Marshal(replay)
	if !bytes.Equal(want, got) {
		t.Fatal("同键重放不一致")
	}
	draft.NewArtistCredits[0].Name = "changed"
	if _, err := s.ConfirmUngroupedArchive(ctx, input); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("同键不同内容未拒绝", err)
	}
	groups, err := s.Groups(ctx, 0, 10)
	check(t, err)
	releases, err := s.Releases(ctx, 0, 10)
	check(t, err)
	if len(groups) != 1 || len(releases) != 1 || releases[0].Title != "Reviewed album" {
		t.Fatal(groups, releases)
	}
	for _, name := range []string{"a.flac", "b.flac"} {
		got, err := os.ReadFile(filepath.Join(root, name))
		check(t, err)
		if !bytes.Equal(data, got) {
			t.Fatal("原件被修改", name)
		}
	}
	t.Log("V070_ATOMIC_NEW_EDITION_PASS rollback=true stale_rejected=true duplicate_rejected=true explicit_fixed_subset=true provenance=true replay=true original_unchanged=true")
}

// 三碟 60 首采用真实登记来源，验证完整事务，而不是只扩大 UI 上限。
func TestUngroupedNewReleaseSixtyTracks(t *testing.T) {
	for _, count := range []int{60, 100} {
		t.Run(fmt.Sprint(count), func(t *testing.T) { testUngroupedNewReleaseCapacity(t, count) })
	}
}

func testUngroupedNewReleaseCapacity(t *testing.T, count int) {
	ctx := t.Context()
	root := t.TempDir()
	for i := 0; i < count+1; i++ {
		data := tagFixture(t, []string{"ALBUM=Large new edition", fmt.Sprintf("TITLE=Track %d", i+1), fmt.Sprintf("DISCNUMBER=%d", i/20+1), fmt.Sprintf("TRACKNUMBER=%d", i%20+1)})
		check(t, os.WriteFile(filepath.Join(root, fmt.Sprintf("%03d.flac", i)), data, 0600))
	}
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	_, err = s.Scan(ctx, root, false)
	check(t, err)
	files, err := s.ListUngrouped(ctx, 0, "", 0, 200)
	check(t, err)
	if len(files) != count+1 {
		t.Fatal(len(files))
	}
	draft := ReviewedUngroupedRelease{Release: Release{Title: "Large new edition"}, Coverage: "whole"}
	var sources []UngroupedSource
	for i, f := range files[:count] {
		source := UngroupedSource{LocationID: f.ID, OriginalFileID: f.OriginalFileID, VersionID: f.VersionID}
		sources = append(sources, source)
		draft.FixedSources = append(draft.FixedSources, source)
		if i%20 == 0 {
			n := int64(i/20 + 1)
			draft.Discs = append(draft.Discs, ReviewedUngroupedNewDisc{Disc: Disc{Number: &n}})
		}
		n := int64(i%20 + 1)
		draft.Discs[i/20].Tracks = append(draft.Discs[i/20].Tracks, ReviewedUngroupedNewTrack{Track: ReleaseTrack{Number: &n}, Source: source})
	}
	input := ReviewedArchive{RequestKey: "large-new-edition-60", Name: "Large new archive", Sources: sources, Holding: "held", NewRelease: &draft}
	if count == 100 {
		f := files[count]
		extra := UngroupedSource{LocationID: f.ID, OriginalFileID: f.OriginalFileID, VersionID: f.VersionID}
		over := input
		over.Sources = append(append([]UngroupedSource(nil), sources...), extra)
		if _, err := s.ConfirmUngroupedArchive(ctx, over); !errors.Is(err, ErrInvalidReleaseData) {
			t.Fatal("101 首未被拒绝", err)
		}
		groups, err := s.Groups(ctx, 0, 10)
		check(t, err)
		if len(groups) != 0 {
			t.Fatal("超限残留档案", groups)
		}
	}
	receipt, err := s.ConfirmUngroupedArchive(ctx, input)
	check(t, err)
	if receipt.NewRelease == nil || receipt.LocalMatch == nil || len(receipt.NewRelease.Sources) != count || len(receipt.LocalMatch.Mappings) != count {
		t.Fatal(receipt)
	}
	replay, err := s.ConfirmUngroupedArchive(ctx, input)
	check(t, err)
	want, _ := json.Marshal(receipt)
	got, _ := json.Marshal(replay)
	if !bytes.Equal(want, got) {
		t.Fatal("同键重放不一致")
	}
	t.Logf("V070_LARGE_NEW_EDITION_PASS tracks=%d discs=%d atomic=true replay=true", count, count/20)
}

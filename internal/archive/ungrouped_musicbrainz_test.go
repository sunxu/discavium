package archive

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/sunxu/discavium/internal/musicbrainz"
)

func TestUngroupedMusicBrainzAtomicImport(t *testing.T) {
	ctx := context.Background()
	root, dir := t.TempDir(), t.TempDir()
	data := tagFixture(t, []string{"ALBUM=External album", "TITLE=Track", "DISCNUMBER=1", "TRACKNUMBER=1"})
	check(t, os.WriteFile(filepath.Join(root, "a.flac"), data, 0600))
	check(t, os.WriteFile(filepath.Join(root, "b.flac"), data, 0600))
	s, err := Open(ctx, dir)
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
	rec := musicbrainz.Recording{ID: "22222222-2222-4222-8222-222222222222", Title: "Recording"}
	snapshot := musicbrainz.SourceResult[musicbrainz.Release]{FetchedAt: "2026-01-01T00:00:00Z", Value: musicbrainz.Release{
		ID: "33333333-3333-4333-8333-333333333333", Title: "External album",
		Media: []musicbrainz.Medium{{Position: mbTestPtr(1), TrackCount: mbTestPtr(2), Tracks: []musicbrainz.Track{
			{ID: "55555555-5555-4555-8555-555555555555", Position: mbTestPtr(1), Number: mbTestPtr("1"), Title: mbTestPtr("Track"), Recording: &rec},
			{ID: "66666666-6666-4666-8666-666666666666", Position: mbTestPtr(2), Number: mbTestPtr("2"), Title: mbTestPtr("Other"), Recording: &rec},
		}}},
	}}
	preview, err := s.PreviewUngroupedMusicBrainz(ctx, []UngroupedSource{a}, snapshot)
	check(t, err)
	if len(preview.Sources) != 1 || preview.Sources[0].Source != a || len(preview.ReviewKey) != 64 || preview.ExistingReleaseID != nil {
		t.Fatal(preview)
	}
	input := ReviewedArchive{RequestKey: "atomic-musicbrainz-1", Name: "external archive", Sources: []UngroupedSource{a}, Holding: "held", MusicBrainz: &ReviewedUngroupedMusicBrainz{
		ReleaseMBID: snapshot.Value.ID, EvidenceKey: preview.Import.EvidenceKey, ReviewKey: preview.ReviewKey, Coverage: "partial",
		Mappings: []ReviewedUngroupedMusicBrainzTrack{{UngroupedSource: a, TrackMBID: snapshot.Value.Media[0].Tracks[0].ID}},
	}}
	assertEmpty := func() {
		t.Helper()
		for _, table := range []string{"archive", "release", "external_confirmation", "external_identity", "archive_creation", "track_asset_link"} {
			var n int
			check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&n))
			if n != 0 {
				t.Fatal("只读或失败操作产生业务写入", table, n)
			}
		}
	}
	assertEmpty()
	if _, err := s.ConfirmUngroupedArchive(ctx, input); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("未提供可信缓存却完成导入", err)
	}
	stale := snapshot
	stale.FetchedAt = "2026-01-02T00:00:00Z"
	if _, err := s.ConfirmUngroupedArchiveWithMusicBrainz(ctx, input, &stale); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("陈旧缓存证据未拒绝", err)
	}
	assertEmpty()
	input.MusicBrainz.Mappings[0].TrackMBID = rec.ID
	if _, err := s.ConfirmUngroupedArchiveWithMusicBrainz(ctx, input, &snapshot); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("Recording MBID 作为 Track 未拒绝", err)
	}
	input.MusicBrainz.Mappings[0].TrackMBID = snapshot.Value.Media[0].Tracks[0].ID
	input.MusicBrainz.Mappings[0].UngroupedSource = b
	if _, err := s.ConfirmUngroupedArchiveWithMusicBrainz(ctx, input, &snapshot); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("范围外来源未拒绝", err)
	}
	assertEmpty()
	input.MusicBrainz.Mappings[0].UngroupedSource = a
	receipt, err := s.ConfirmUngroupedArchiveWithMusicBrainz(ctx, input, &snapshot)
	check(t, err)
	if receipt.MusicBrainz == nil || receipt.LocalMatch == nil || receipt.MusicBrainz.Release.ID != receipt.LocalMatch.ReleaseID || len(receipt.LocalMatch.Mappings) != 1 || receipt.LocalMatch.Mappings[0].TrackID != receipt.MusicBrainz.Discs[0].Tracks[0].ID || receipt.Archive.CollectionState != "held" {
		t.Fatal(receipt)
	}
	stored, err := s.MusicBrainzImportReceipt(ctx, receipt.MusicBrainz.Release.ID)
	check(t, err)
	if !reflect.DeepEqual(stored, *receipt.MusicBrainz) {
		t.Fatal("来源凭据不一致", stored)
	}
	check(t, s.Close())
	s, err = Open(ctx, dir)
	check(t, err)
	defer s.Close()
	replay, err := s.ConfirmUngroupedArchiveWithMusicBrainz(ctx, input, nil)
	check(t, err)
	if !reflect.DeepEqual(replay, receipt) {
		t.Fatal("重启后无缓存重放不一致", replay)
	}
	second, err := s.PreviewUngroupedMusicBrainz(ctx, []UngroupedSource{b}, snapshot)
	check(t, err)
	if second.ExistingReleaseID == nil || *second.ExistingReleaseID != receipt.MusicBrainz.Release.ID || second.ReviewKey != "" {
		t.Fatal("已有外部身份未阻止重复新建", second)
	}
	input.RequestKey = "atomic-musicbrainz-2"
	input.Sources = []UngroupedSource{b}
	input.MusicBrainz.Mappings[0].UngroupedSource = b
	if _, err := s.ConfirmUngroupedArchiveWithMusicBrainz(ctx, input, &snapshot); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("重复外部身份创建未拒绝", err)
	}
	groups, err := s.Groups(ctx, 0, 10)
	check(t, err)
	releases, err := s.Releases(ctx, 0, 10)
	check(t, err)
	if len(groups) != 1 || len(releases) != 1 {
		t.Fatal(groups, releases)
	}
	for _, name := range []string{"a.flac", "b.flac"} {
		got, err := os.ReadFile(filepath.Join(root, name))
		check(t, err)
		if !bytes.Equal(data, got) {
			t.Fatal("原件被修改", name)
		}
	}
	t.Log("V070_ATOMIC_MB_IMPORT_PASS cached_only=true no_write_preview=true stale_rejected=true track_mbid=true scope_checked=true replay_without_cache=true duplicate_blocked=true originals_unchanged=true")
}

func TestUngroupedMusicBrainzSixtyTracks(t *testing.T) {
	for _, count := range []int{60, 100} {
		t.Run(fmt.Sprint(count), func(t *testing.T) { testUngroupedMusicBrainzCapacity(t, count) })
	}
}

func testUngroupedMusicBrainzCapacity(t *testing.T, count int) {
	ctx := t.Context()
	root := t.TempDir()
	for i := 0; i < count+1; i++ {
		data := tagFixture(t, []string{"ALBUM=Large external edition", fmt.Sprintf("TITLE=Track %d", i+1), fmt.Sprintf("DISCNUMBER=%d", i/20+1), fmt.Sprintf("TRACKNUMBER=%d", i%20+1)})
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
	snapshot := musicbrainz.SourceResult[musicbrainz.Release]{FetchedAt: "2026-01-01T00:00:00Z", Value: musicbrainz.Release{ID: "33333333-3333-4333-8333-333333333333", Title: "Large external edition"}}
	var sources []UngroupedSource
	var mappings []ReviewedUngroupedMusicBrainzTrack
	for i, f := range files[:count] {
		source := UngroupedSource{LocationID: f.ID, OriginalFileID: f.OriginalFileID, VersionID: f.VersionID}
		sources = append(sources, source)
		if i%20 == 0 {
			snapshot.Value.Media = append(snapshot.Value.Media, musicbrainz.Medium{Position: mbTestPtr(i/20 + 1), TrackCount: mbTestPtr(20)})
		}
		id := fmt.Sprintf("55555555-5555-4555-8555-%012d", i+1)
		rec := musicbrainz.Recording{ID: fmt.Sprintf("22222222-2222-4222-8222-%012d", i+1), Title: fmt.Sprintf("Track %d", i+1)}
		snapshot.Value.Media[i/20].Tracks = append(snapshot.Value.Media[i/20].Tracks, musicbrainz.Track{ID: id, Position: mbTestPtr(i%20 + 1), Number: mbTestPtr(fmt.Sprint(i%20 + 1)), Title: mbTestPtr(rec.Title), Recording: &rec})
		mappings = append(mappings, ReviewedUngroupedMusicBrainzTrack{UngroupedSource: source, TrackMBID: id})
	}
	if count == 100 {
		f := files[count]
		extra := UngroupedSource{LocationID: f.ID, OriginalFileID: f.OriginalFileID, VersionID: f.VersionID}
		over := append(append([]UngroupedSource(nil), sources...), extra)
		if _, err := s.PreviewUngroupedMusicBrainz(ctx, over, snapshot); !errors.Is(err, ErrInvalidReleaseData) {
			t.Fatal("101 首未被拒绝", err)
		}
	}
	preview, err := s.PreviewUngroupedMusicBrainz(ctx, sources, snapshot)
	check(t, err)
	if len(preview.Sources) != count {
		t.Fatal(len(preview.Sources))
	}
	input := ReviewedArchive{RequestKey: "large-external-edition-60", Name: "Large external archive", Sources: sources, Holding: "held", MusicBrainz: &ReviewedUngroupedMusicBrainz{ReleaseMBID: snapshot.Value.ID, ReviewKey: preview.ReviewKey, EvidenceKey: preview.Import.EvidenceKey, Coverage: "whole", Mappings: mappings}}
	receipt, err := s.ConfirmUngroupedArchiveWithMusicBrainz(ctx, input, &snapshot)
	check(t, err)
	if receipt.MusicBrainz == nil || receipt.LocalMatch == nil || len(receipt.MusicBrainz.Discs) != count/20 || len(receipt.LocalMatch.Mappings) != count {
		t.Fatal(receipt)
	}
	replay, err := s.ConfirmUngroupedArchiveWithMusicBrainz(ctx, input, nil)
	check(t, err)
	if !reflect.DeepEqual(receipt, replay) {
		t.Fatal("无缓存重放不一致")
	}
	t.Logf("V070_LARGE_EXTERNAL_EDITION_PASS tracks=%d discs=%d atomic=true replay=true", count, count/20)
}

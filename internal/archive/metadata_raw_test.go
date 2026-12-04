package archive

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestMetadataRawScope(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	tags := []string{"ALBUM=original", "genre=Folk", "GENRE=Folk", "CUSTOM=001", "TITLE=track"}
	original := tagFixture(t, tags)
	file := filepath.Join(root, "track.flac")
	check(t, os.WriteFile(file, original, 0600))
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	scan, err := s.Scan(ctx, root, false)
	check(t, err)
	files, err := s.List(ctx, 0, 100)
	check(t, err)
	g, err := s.CreateGroup(ctx, "archive")
	check(t, err)
	check(t, s.AddMember(ctx, g.ID, files[0].OriginalFileID))
	members, err := s.Members(ctx, g.ID, 0, 100)
	check(t, err)
	source := TagSource{MemberID: members[0].ID, VersionID: files[0].VersionID}
	id, err := s.ConfirmTagRelease(ctx, g.ID, ReviewedTagRelease{RequestKey: "metadata-raw-scope-test", Release: Release{Title: "reviewed"}, Discs: []ReviewedTagDisc{{Tracks: []ReviewedTagTrack{{Source: source}}}}})
	check(t, err)
	receipt, err := s.TagImportReceipt(ctx, id)
	check(t, err)
	trackID := receipt.Sources[0].TrackID
	track, err := s.ReleaseTrack(ctx, trackID)
	check(t, err)
	rawSource := MetadataRawSource{TrackID: trackID, TagSource: source}
	for _, target := range []struct {
		kind string
		id   int64
	}{{"release", id}, {"disc", track.DiscID}, {"track", trackID}} {
		got, err := s.MetadataRawTags(ctx, target.kind, target.id, rawSource)
		check(t, err)
		if !reflect.DeepEqual(got.Comments, tags) || got.Observation != "observed_unverified" {
			t.Fatal("原始标签或观察状态改变", got)
		}
	}
	other, err := s.CreateRelease(ctx, Release{Title: "reviewed"})
	check(t, err)
	if _, err = s.MetadataRawTags(ctx, "release", other.ID, rawSource); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("跨发行版借用凭据", err)
	}
	// 独立发行只有明确关联后才可读取同一版本，不继承其他发行的来源凭据。
	otherDisc, err := s.CreateDisc(ctx, Disc{ReleaseID: other.ID})
	check(t, err)
	otherTrack, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: otherDisc.ID})
	check(t, err)
	otherSource := MetadataRawSource{TrackID: otherTrack.ID, TagSource: source}
	if _, err = s.MetadataRawTags(ctx, "release", other.ID, otherSource); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("无确认来源仍可读取", err)
	}
	link, err := s.ConfirmArchiveRelease(ctx, g.ID, other.ID, "partial")
	check(t, err)
	_, err = s.ConfirmTrackAsset(ctx, otherTrack.ID, link, source.MemberID, source.VersionID)
	check(t, err)
	linked, err := s.MetadataRawTags(ctx, "release", other.ID, otherSource)
	check(t, err)
	if !reflect.DeepEqual(linked.Comments, tags) {
		t.Fatal("有效人工关系未提供原始候选", linked)
	}
	check(t, s.EndArchiveRelease(ctx, link))
	if _, err = s.MetadataRawTags(ctx, "release", other.ID, otherSource); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("已解除归属仍作为新候选来源", err)
	}
	bad := rawSource
	bad.MemberID++
	if _, err = s.MetadataRawTags(ctx, "track", trackID, bad); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("接受错误成员", err)
	}
	body, err := os.ReadFile(file)
	check(t, err)
	if !bytes.Equal(original, body) {
		t.Fatal("原件改变")
	}
	check(t, os.WriteFile(file, append(append([]byte(nil), original...), 1), 0600))
	_, err = s.ScanRegistered(ctx, scan.StorageID, false)
	check(t, err)
	got, err := s.MetadataRawTags(ctx, "track", trackID, rawSource)
	check(t, err)
	if got.Observation == "observed_unverified" || !reflect.DeepEqual(got.Comments, tags) {
		t.Fatal("历史观察或原始标签改变", got)
	}
}

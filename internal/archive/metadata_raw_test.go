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
	adopt := MetadataAdoption{Field: "genres", Source: MetadataAdoptionSource{MetadataRawSource: rawSource, Selections: []MetadataRawSelection{{Position: 2, Comment: tags[2]}, {Position: 1, Comment: tags[1]}}}}
	check(t, s.AdoptMetadata(ctx, "release", id, adopt))
	check(t, s.AdoptMetadata(ctx, "release", id, adopt))
	fields, err := s.MetadataFields(ctx, "release", id)
	check(t, err)
	if !reflect.DeepEqual(fields.Genres, []string{"Folk", "Folk"}) {
		t.Fatal("多值采用未保留顺序及重复", fields)
	}
	history, err := s.MetadataChanges(ctx, "release", id, 0, 100)
	check(t, err)
	if len(history) != 1 || !reflect.DeepEqual(history[0].Source, &adopt.Source) {
		t.Fatal("来源记录或重试错误", history)
	}
	adopt.Source.Selections[0], adopt.Source.Selections[1] = adopt.Source.Selections[1], adopt.Source.Selections[0]
	check(t, s.AdoptMetadata(ctx, "release", id, adopt))
	check(t, s.AdoptMetadata(ctx, "release", id, adopt))
	history, err = s.MetadataChanges(ctx, "release", id, 0, 100)
	check(t, err)
	if len(history) != 2 || string(history[1].Previous) != string(history[1].Value) || !reflect.DeepEqual(history[1].Source, &adopt.Source) {
		t.Fatal("相同值的来源变更未记录", history)
	}
	check(t, s.SetMetadataFields(ctx, "release", id, fields))
	current, err := s.MetadataCurrentChanges(ctx, "release", id)
	check(t, err)
	if len(current) != 1 || current[0].Source == nil {
		t.Fatal("未改变的普通编辑丢失来源", current)
	}
	fields.Genres = []string{"Manual"}
	check(t, s.SetMetadataFields(ctx, "release", id, fields))
	current, err = s.MetadataCurrentChanges(ctx, "release", id)
	check(t, err)
	if len(current) != 1 || current[0].Source != nil {
		t.Fatal("人工覆盖仍标记旧来源", current)
	}
	adopt.Source.Selections = []MetadataRawSelection{{Position: 1, Comment: "GENRE=wrong"}}
	if err = s.AdoptMetadata(ctx, "release", id, adopt); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("接受错误原始内容", err)
	}
	adopt.Source.Selections = []MetadataRawSelection{{Position: 3, Comment: tags[3]}}
	if err = s.AdoptMetadata(ctx, "release", id, adopt); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("采用非白名单标签", err)
	}
	adopt.Field = "title"
	adopt.Source.Selections = []MetadataRawSelection{{Position: 0, Comment: tags[0]}}
	check(t, s.AdoptMetadata(ctx, "release", id, adopt))
	check(t, s.AdoptMetadata(ctx, "release", id, adopt))
	release, err := s.Release(ctx, id)
	check(t, err)
	if release.Title != "original" {
		t.Fatal("未采用核心字段", release)
	}
	other, err := s.CreateRelease(ctx, Release{Title: "reviewed"})
	check(t, err)
	if _, err = s.MetadataRawTags(ctx, "release", other.ID, rawSource); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("跨发行版借用凭据", err)
	}
	if err = s.AdoptMetadata(ctx, "release", other.ID, adopt); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("跨发行采用来源", err)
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
	if err = s.AdoptMetadata(ctx, "release", id, adopt); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("历史版本仍可新采用", err)
	}
	release, err = s.Release(ctx, id)
	check(t, err)
	if release.Title != "original" {
		t.Fatal("扫描改变已采用值", release)
	}
	if got.Observation == "observed_unverified" || !reflect.DeepEqual(got.Comments, tags) {
		t.Fatal("历史观察或原始标签改变", got)
	}
}

func TestMetadataAdoptNumber(t *testing.T) {
	tags := []string{"DISCNUMBER=02/3", "TRACKNUMBER=08/12", "TOTALTRACKS=12", "TRACKNUMBER=A1", "GENRE=Folk", "GENRE=Rock"}
	for _, tc := range []struct {
		kind, field string
		pos         int
		want        any
	}{
		{"release", "declared_total", 0, int64(3)},
		{"disc", "number", 0, int64(2)},
		{"disc", "raw_number", 0, "02/3"},
		{"disc", "declared_total", 1, int64(12)},
		{"disc", "declared_total", 2, int64(12)},
		{"track", "number", 1, int64(8)},
		{"track", "raw_number", 3, "A1"},
	} {
		got, err := adoptedValue(tc.kind, tc.field, tags, []MetadataRawSelection{{Position: tc.pos, Comment: tags[tc.pos]}})
		check(t, err)
		if !reflect.DeepEqual(got, tc.want) {
			t.Fatal(tc, got)
		}
	}
	if _, err := adoptedValue("track", "number", tags, []MetadataRawSelection{{Position: 3, Comment: tags[3]}}); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("无规范编号仍采用", err)
	}
	got, err := adoptedValue("release", "genres", tags, []MetadataRawSelection{{Position: 5, Comment: tags[5]}, {Position: 4, Comment: tags[4]}})
	check(t, err)
	if !reflect.DeepEqual(got, []string{"Rock", "Folk"}) {
		t.Fatal("选择顺序丢失", got)
	}
}

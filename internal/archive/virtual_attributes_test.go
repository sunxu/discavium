package archive

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestVirtualAttributeCache(t *testing.T) {
	ctx := context.Background()
	root, data := t.TempDir(), t.TempDir()
	path := filepath.Join(root, "track.flac")
	original := tagFixture(t, []string{"TITLE=old", "ALBUM=raw"})
	check(t, os.WriteFile(path, original, 0600))
	s, err := Open(ctx, data)
	check(t, err)
	defer func() { s.Close() }()
	scan, err := s.Scan(ctx, root, false)
	check(t, err)
	files, err := s.List(ctx, 0, 100)
	check(t, err)
	g, err := s.CreateGroup(ctx, "archive")
	check(t, err)
	check(t, s.AddMember(ctx, g.ID, files[0].OriginalFileID))
	members, err := s.Members(ctx, g.ID, 0, 100)
	check(t, err)
	r, err := s.CreateRelease(ctx, Release{Title: "album"})
	check(t, err)
	d, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID})
	check(t, err)
	a, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID})
	check(t, err)
	b, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID})
	check(t, err)
	ar, err := s.ConfirmArchiveRelease(ctx, g.ID, r.ID, "partial")
	check(t, err)
	for _, id := range []int64{a.ID, b.ID} {
		_, err = s.ConfirmTrackAsset(ctx, id, ar, members[0].ID, files[0].VersionID)
		check(t, err)
	}
	check(t, s.SetMetadataFields(ctx, "release", r.ID, MetadataFields{Genres: []string{"Folk"}}))
	check(t, s.SetMetadataFields(ctx, "track", b.ID, MetadataFields{Genres: []string{"Rock"}}))
	_, err = s.UploadCover(ctx, "release", r.ID, coverFixture(t, "png"))
	check(t, err)
	attr := func(id int64, reused bool) VirtualAttributes {
		t.Helper()
		v, err := s.VirtualTrackAttributes(ctx, id)
		check(t, err)
		if v.Reused != reused || len(v.Dependency) != 64 {
			t.Fatal("派生属性复用状态不符", v)
		}
		f, err := s.OpenVirtualTrack(ctx, id)
		check(t, err)
		defer f.Close()
		if v.Layout.Size != f.Size() || v.Layout.HeaderSize != f.HeaderSize() || v.Source != f.Source() {
			t.Fatal("持久属性与实际合成不符", v)
		}
		return v
	}
	first, second := attr(a.ID, false), attr(b.ID, false)
	if attr(a.ID, true).Dependency != first.Dependency || attr(b.ID, true).Dependency != second.Dependency {
		t.Fatal("未变化依赖未复用")
	}
	// 重复扫描只更新观察时间/扫描号，内容与实际依赖未变。
	_, err = s.ScanRegistered(ctx, scan.StorageID, false)
	check(t, err)
	if attr(a.ID, true).Dependency != first.Dependency || attr(b.ID, true).Dependency != second.Dependency {
		t.Fatal("重复扫描导致无关失效")
	}
	check(t, s.SetMetadataFields(ctx, "release", r.ID, MetadataFields{Genres: []string{"Jazz"}}))
	changed := attr(a.ID, false)
	if changed.Dependency == first.Dependency || attr(b.ID, true).Dependency != second.Dependency {
		t.Fatal("父级变化未精准失效")
	}
	_, err = s.SetCover(ctx, "track", b.ID, CoverRequest{Mode: "cleared"})
	check(t, err)
	coverChanged := attr(b.ID, false)
	if coverChanged.Dependency == second.Dependency || coverChanged.Layout.Size >= second.Layout.Size || attr(a.ID, true).Dependency != changed.Dependency {
		t.Fatal("独立封面变化影响其他曲目或大小不符")
	}
	check(t, s.Close())
	s, err = Open(ctx, data)
	check(t, err)
	if attr(a.ID, true).Dependency != changed.Dependency || attr(b.ID, true).Dependency != coverChanged.Dependency {
		t.Fatal("重启后未复用精确持久属性")
	}
	_, err = s.db.ExecContext(ctx, "DELETE FROM virtual_track_attribute WHERE track_id=?", a.ID)
	check(t, err)
	if attr(a.ID, false).Dependency != changed.Dependency {
		t.Fatal("属性丢失不能重建")
	}
	check(t, os.WriteFile(path, append(original, 7), 0600))
	if _, err = s.VirtualTrackAttributes(ctx, a.ID); !errors.Is(err, ErrVirtualSourceUnavailable) && !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("缓存命中时接受实际源变化", err)
	}
}

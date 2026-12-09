package archive

import (
	"errors"
	"reflect"
	"testing"
)

func TestCollectionAlbumRegistrationQuery(t *testing.T) {
	ctx := t.Context()
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	empty, err := s.CollectionSummary(ctx)
	check(t, err)
	if empty.RegisteredArtists != 0 || empty.RegisteredAlbums != 0 || empty.RegisteredReleases != 0 || empty.RegisteredArchives != 0 {
		t.Fatal("空库登记统计错误", empty)
	}
	emptyAlbums, err := s.CollectionAlbums(ctx, "", "", 0, 10)
	check(t, err)
	if emptyAlbums == nil || len(emptyAlbums) != 0 {
		t.Fatal("空库专辑结果错误", emptyAlbums)
	}
	a, err := s.CreateArtist(ctx, Artist{Name: "Same"})
	check(t, err)
	b, err := s.CreateArtist(ctx, Artist{Name: "Same"})
	check(t, err)
	if a.ID == b.ID {
		t.Fatal("同名艺术家被合并")
	}
	group, err := s.CreateReleaseGroup(ctx, ReleaseGroup{Title: "Café"})
	check(t, err)
	other, err := s.CreateReleaseGroup(ctx, ReleaseGroup{Title: "Café"})
	check(t, err)
	for _, title := range []string{"Café", "Different edition"} {
		_, err = s.CreateRelease(ctx, Release{Title: title, GroupID: &group.ID})
		check(t, err)
	}
	r1, err := s.CreateRelease(ctx, Release{Title: "Café"})
	check(t, err)
	r2, err := s.CreateRelease(ctx, Release{Title: "Café"})
	check(t, err)
	for range 2 {
		_, err = s.CreateGroup(ctx, "Same archive")
		check(t, err)
	}
	want := []CollectionAlbum{{Kind: "group", ID: group.ID, Title: "Café", RegisteredReleases: 2}, {Kind: "group", ID: other.ID, Title: "Café"}, {Kind: "release", ID: r1.ID, Title: "Café", RegisteredReleases: 1}, {Kind: "release", ID: r2.ID, Title: "Café", RegisteredReleases: 1}}
	var all []CollectionAlbum
	kind := ""
	var after int64
	for {
		page, err := s.CollectionAlbums(ctx, "ＣＡＦＥ\u0301", kind, after, 1)
		check(t, err)
		if len(page) == 0 {
			break
		}
		all = append(all, page...)
		kind, after = page[0].Kind, page[0].ID
		if len(all) > len(want) {
			t.Fatal("分页重复", all)
		}
	}
	if !reflect.DeepEqual(all, want) {
		t.Fatal("身份、分页或 Unicode 查询错误", all)
	}
	found, err := s.CollectionAlbums(ctx, "Different edition", "", 0, 10)
	check(t, err)
	if len(found) != 1 || found[0] != want[0] {
		t.Fatal("明确组成员查询错误", found)
	}
	for _, bad := range []struct {
		kind  string
		after int64
	}{{"", 1}, {"group", 0}, {"unknown", 1}} {
		if _, err := s.CollectionAlbums(ctx, "", bad.kind, bad.after, 10); !errors.Is(err, ErrInvalidReleaseData) {
			t.Fatal("无效游标未拒绝", bad, err)
		}
	}
	summary, err := s.CollectionSummary(ctx)
	check(t, err)
	if summary.RegisteredArtists != 2 || summary.RegisteredAlbums != 4 || summary.RegisteredReleases != 4 || summary.RegisteredArchives != 2 || summary.HeldAssociatedReleases != 0 {
		t.Fatal("登记与持有、组身份统计错误", summary)
	}
	r2.GroupID = &group.ID
	check(t, s.UpdateRelease(ctx, r2))
	summary, err = s.CollectionSummary(ctx)
	check(t, err)
	if summary.RegisteredAlbums != 3 || summary.RegisteredReleases != 4 || summary.HeldAssociatedReleases != 0 {
		t.Fatal("明确归组未更新独立专辑统计", summary)
	}
	t.Log("V070_COLLECTION_ALBUM_QUERY_PASS identity=true unicode=true pagination=true explicit_group=true global_stats=true held_separate=true")
}

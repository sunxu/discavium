package archive

import (
	"errors"
	"testing"
)

func TestReleaseQueryTruth(t *testing.T) {
	ctx := t.Context()
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	group, err := s.CreateReleaseGroup(ctx, ReleaseGroup{Title: "Group"})
	check(t, err)
	artist, err := s.CreateArtist(ctx, Artist{Name: "Édith"})
	check(t, err)
	other, err := s.CreateArtist(ctx, Artist{Name: "Édith"})
	check(t, err)
	catalog := "Ｃ-001"
	var target Release
	for i := 0; i < 51; i++ {
		v := Release{Title: "Ｃafé 福禄寿"}
		if i == 50 {
			v.GroupID = &group.ID
			v.CatalogNumber = &catalog
		}
		target, err = s.CreateRelease(ctx, v)
		check(t, err)
	}
	check(t, s.SetReleaseCredits(ctx, 1, []ArtistCredit{{ArtistID: other.ID, CreditedName: "另一署名"}}))
	check(t, s.SetReleaseCredits(ctx, target.ID, []ArtistCredit{{ArtistID: artist.ID, CreditedName: "別名 ｶﾀｶﾅ"}}))
	epoch := readProjectionTestEpoch(t, s.db, target.ID)
	expect := func(q ReleaseQuery, after int64, limit int, want ...int64) {
		t.Helper()
		got, e := s.QueryReleases(ctx, q, after, limit)
		check(t, e)
		if len(got) != len(want) {
			t.Fatalf("查询 %+v: got %d want %d", q, len(got), len(want))
		}
		for i, id := range want {
			if got[i].ID != id {
				t.Fatal(got, want)
			}
		}
	}
	expect(ReleaseQuery{Title: "cafe\u0301 福", Artist: "édith", ArtistID: artist.ID}, 0, 51, target.ID)
	expect(ReleaseQuery{Title: "Café", Artist: "カタカナ"}, 0, 51, target.ID)
	expect(ReleaseQuery{Title: "禄寿", GroupID: group.ID}, 0, 51, target.ID)
	expect(ReleaseQuery{Title: "福", Ungrouped: true}, 0, 2, 1, 2)
	expect(ReleaseQuery{Title: "福", Ungrouped: true}, 2, 2, 3, 4)
	expect(ReleaseQuery{Title: "cafe", ArtistID: artist.ID}, 0, 51)
	expect(ReleaseQuery{ArtistID: artist.ID, Artist: "另一署名"}, 0, 51)
	expect(ReleaseQuery{CatalogNumber: catalog}, 0, 51, target.ID)
	expect(ReleaseQuery{CatalogNumber: "C-001"}, 0, 51)
	expect(ReleaseQuery{ID: target.ID}, target.ID, 51)
	if _, err := s.QueryReleases(ctx, ReleaseQuery{GroupID: group.ID, Ungrouped: true}, 0, 50); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("矛盾条件未拒绝", err)
	}
	legacy, err := s.SearchReleases(ctx, "Café", 0, 51)
	check(t, err)
	mount, err := s.MountReleaseSelection(ctx, "Café")
	check(t, err)
	if len(legacy) != 0 || len(mount) != 0 {
		t.Fatal("旧搜索或挂载语义改变", legacy, mount)
	}
	got, err := s.Release(ctx, target.ID)
	check(t, err)
	if got.Title != target.Title || got.CatalogNumber == nil || *got.CatalogNumber != catalog || epoch != readProjectionTestEpoch(t, s.db, target.ID) {
		t.Fatal("查询改变原值或代际", got)
	}
	t.Log("V040_RELEASE_QUERY_PASS unicode=true short_words=true exact_id=true exact_catalog=true same_name_independent=true active_credit=true pagination=true legacy_mount=true original_values=true query_neutral=true")
}

func TestReleaseCollectionQuery(t *testing.T) {
	ctx := t.Context()
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	var releases []Release
	for i := 0; i < 5; i++ {
		r, e := s.CreateRelease(ctx, Release{Title: "同名发行"})
		check(t, e)
		releases = append(releases, r)
	}
	associate := func(index int, holding string) int64 {
		t.Helper()
		g, e := s.CreateGroup(ctx, "独立档案")
		check(t, e)
		if holding != "unknown" {
			zero := int64(0)
			_, e = s.SetArchiveCollection(ctx, g.ID, CollectionUpdate{SourceKind: "unknown", CollectionState: holding, ExpectedRevision: &zero})
			check(t, e)
		}
		link, e := s.ConfirmArchiveRelease(ctx, g.ID, releases[index].ID, "partial")
		check(t, e)
		return link
	}
	associate(1, "held")
	associate(1, "held")
	associate(1, "unknown")
	associate(2, "unknown")
	associate(3, "former")
	associate(3, "lost")
	check(t, s.EndArchiveRelease(ctx, associate(4, "held")))
	epoch := readProjectionTestEpoch(t, s.db, releases[1].ID)
	expect := func(state string, after int64, limit int, indices ...int) {
		t.Helper()
		rows, e := s.QueryReleases(ctx, ReleaseQuery{Title: "同名", Holding: state}, after, limit)
		check(t, e)
		if len(rows) != len(indices) {
			t.Fatal(state, rows, indices)
		}
		for i, index := range indices {
			if rows[i].ID != releases[index].ID {
				t.Fatal(state, rows, indices)
			}
		}
	}
	expect("unassociated", 0, 10, 0, 4)
	expect("held", 0, 10, 1)
	expect("unknown", 0, 10, 1, 2)
	expect("unknown", releases[1].ID, 1, 2)
	expect("former", 0, 10, 3)
	expect("lost", 0, 10, 3)
	expect("held", releases[1].ID, 10)
	if _, e := s.QueryReleases(ctx, ReleaseQuery{Holding: "playable"}, 0, 10); !errors.Is(e, ErrInvalidReleaseData) {
		t.Fatal("未知状态筛选未拒绝", e)
	}
	rows, err := s.QueryReleases(ctx, ReleaseQuery{ID: releases[0].ID, Holding: "held"}, 0, 10)
	check(t, err)
	if len(rows) != 0 || epoch != readProjectionTestEpoch(t, s.db, releases[1].ID) {
		t.Fatal("AND 条件或只读代际错误", rows)
	}
	v, err := s.ReleaseCollection(ctx, releases[1].ID)
	check(t, err)
	if v.HeldArchives != 2 || v.KnownTracks != 0 || v.VerifiedCompleteRips != nil {
		t.Fatal("筛选改变收藏统计或推断完整性", v)
	}
	t.Log("V040_COLLECTION_QUERY_PASS held=true unassociated=true unknown_overlap=true former_lost=true ended_excluded=true distinct=true and=true pagination=true query_neutral=true")
}

// CI45 隔离探针：验证现有 L1 NONE 路径，不进入 main。

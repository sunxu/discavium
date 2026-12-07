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

// 仅 CI 策略隔离验收：实际空库组合查询。
func TestCIDevFixtureQuery(t *testing.T) {
	ctx := t.Context()
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	rows, err := s.QueryReleases(ctx, ReleaseQuery{Title: "不存在"}, 0, 10)
	check(t, err)
	if len(rows) != 0 {
		t.Fatal("空库查询出现记录", rows)
	}
	if _, err := s.QueryReleases(ctx, ReleaseQuery{GroupID: 1, Ungrouped: true}, 0, 10); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("矛盾条件未拒绝", err)
	}
}

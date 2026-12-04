package archive

import (
	"context"
	"errors"
	"testing"
)

func TestReleaseRelations(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s, err := Open(ctx, dir)
	check(t, err)
	defer s.Close()
	g1, err := s.CreateReleaseGroup(ctx, ReleaseGroup{Title: "first"})
	check(t, err)
	g2, err := s.CreateReleaseGroup(ctx, ReleaseGroup{Title: "second"})
	check(t, err)
	r, err := s.CreateRelease(ctx, Release{Title: "album", GroupID: &g1.ID})
	check(t, err)
	check(t, s.ChangeReleaseGroup(ctx, r.ID, &g1.ID, &g2.ID))
	if err = s.ChangeReleaseGroup(ctx, r.ID, &g1.ID, nil); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("接受过时归组", err)
	}
	missing := int64(999999)
	if err = s.ChangeReleaseGroup(ctx, r.ID, &g2.ID, &missing); err == nil {
		t.Fatal("接受无效归组")
	}
	check(t, s.ChangeReleaseGroup(ctx, r.ID, &g2.ID, nil))
	check(t, s.ChangeReleaseGroup(ctx, r.ID, nil, nil))
	history, err := s.ReleaseGroupChanges(ctx, r.ID, 0, 100)
	check(t, err)
	if len(history) != 2 || !sameOptionalID(history[0].PreviousGroupID, &g1.ID) || !sameOptionalID(history[0].NewGroupID, &g2.ID) || history[1].NewGroupID != nil {
		t.Fatal("归组历史错误", history)
	}
	got, err := s.Release(ctx, r.ID)
	check(t, err)
	if got.ID != r.ID || got.GroupID != nil {
		t.Fatal("归组纠错改变发行身份", got)
	}
	a, err := s.CreateArtist(ctx, Artist{Name: "artist"})
	check(t, err)
	b, err := s.CreateArtist(ctx, Artist{Name: "artist"})
	check(t, err)
	role := "guest"
	credits := []ArtistCredit{{ArtistID: b.ID, CreditedName: "B", JoinPhrase: " & "}, {ArtistID: a.ID, CreditedName: "A", Role: &role}}
	check(t, s.SetReleaseCredits(ctx, r.ID, credits))
	check(t, s.SetReleaseCredits(ctx, r.ID, credits))
	var n int
	check(t, s.db.QueryRow("SELECT count(*) FROM release_artist_credit").Scan(&n))
	if n != 2 {
		t.Fatal("重复提交产生历史", n)
	}
	bad := []ArtistCredit{{ArtistID: a.ID, CreditedName: "A"}, {ArtistID: missing, CreditedName: "invalid"}}
	if err = s.SetReleaseCredits(ctx, r.ID, bad); err == nil {
		t.Fatal("接受无效艺术家")
	}
	current, err := s.ReleaseCredits(ctx, r.ID)
	check(t, err)
	if !equalCredits(current, credits) {
		t.Fatal("失败编辑污染署名", current)
	}
	d, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID})
	check(t, err)
	track, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID})
	check(t, err)
	check(t, s.SetTrackCredits(ctx, track.ID, credits[:1]))
	check(t, s.SetReleaseCredits(ctx, r.ID, []ArtistCredit{}))
	check(t, s.db.QueryRow("SELECT count(*) FROM release_artist_credit WHERE ended_at IS NOT NULL").Scan(&n))
	if n != 2 {
		t.Fatal("解除丢失历史", n)
	}
	check(t, s.Close())
	s, err = Open(ctx, dir)
	check(t, err)
	defer s.Close()
	current, err = s.TrackCredits(ctx, track.ID)
	check(t, err)
	if !equalCredits(current, credits[:1]) {
		t.Fatal("曲目署名丢失", current)
	}
	current, err = s.ReleaseCredits(ctx, r.ID)
	check(t, err)
	if len(current) != 0 {
		t.Fatal("解除后仍存在当前署名", current)
	}
}

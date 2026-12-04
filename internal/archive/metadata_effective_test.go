package archive

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"testing"
)

func effectiveByField(t *testing.T, v EffectiveMetadata, name string) EffectiveField {
	t.Helper()
	for _, field := range v.Fields {
		if field.Field == name {
			return field
		}
	}
	t.Fatal("缺少生效字段", name)
	return EffectiveField{}
}

func TestEffectiveMetadata(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s, err := Open(ctx, dir)
	check(t, err)
	defer func() { s.Close() }()
	group, err := s.CreateReleaseGroup(ctx, ReleaseGroup{Title: "group title"})
	check(t, err)
	date, catalog, rawDisc, rawTrack := "2021-03", "0001", "02", "A1"
	r, err := s.CreateRelease(ctx, Release{Title: "album", GroupID: &group.ID, Date: &date, CatalogNumber: &catalog})
	check(t, err)
	other, err := s.CreateRelease(ctx, Release{Title: "album", GroupID: &group.ID})
	check(t, err)
	two := int64(2)
	d, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID, Number: &two, RawNumber: &rawDisc})
	check(t, err)
	tr, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID, RawNumber: &rawTrack})
	check(t, err)
	otherDisc, err := s.CreateDisc(ctx, Disc{ReleaseID: other.ID})
	check(t, err)
	otherTrack, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: otherDisc.ID})
	check(t, err)
	artist, err := s.CreateArtist(ctx, Artist{Name: "canonical"})
	check(t, err)
	credits := []ArtistCredit{{ArtistID: artist.ID, CreditedName: "credited"}}
	check(t, s.SetReleaseCredits(ctx, r.ID, credits))
	comment := "album note"
	check(t, s.SetMetadataFields(ctx, "release", r.ID, MetadataFields{Genres: []string{"Folk", "Rock"}, Composers: []string{"composer"}, Comment: &comment}))
	get := func(id int64) EffectiveMetadata {
		t.Helper()
		v, err := s.EffectiveMetadata(ctx, "track", id)
		check(t, err)
		return v
	}
	expect := func(v EffectiveMetadata, name, value, kind string, ownerID int64, inherited bool) EffectiveField {
		t.Helper()
		field := effectiveByField(t, v, name)
		if string(field.Value) != value || field.OwnerKind != kind || field.OwnerID != ownerID || field.Inherited != inherited {
			t.Fatal(name, field)
		}
		return field
	}
	v := get(tr.ID)
	expect(v, "album_title", "\"album\"", "release", r.ID, true)
	expect(v, "release_date", "\"2021-03\"", "release", r.ID, true)
	expect(v, "catalog_number", "\"0001\"", "release", r.ID, true)
	expect(v, "disc_number", "2", "disc", d.ID, true)
	expect(v, "disc_raw_number", "\"02\"", "disc", d.ID, true)
	expect(v, "track_raw_number", "\"A1\"", "track", tr.ID, false)
	expect(v, "disc_total", "null", "release", r.ID, true)
	expect(v, "track_total", "null", "disc", d.ID, true)
	expect(v, "track_number", "null", "track", tr.ID, false)
	expect(v, "composers", "null", "track", tr.ID, false)
	expect(v, "comment", "null", "track", tr.ID, false)
	expect(v, "track_credits", "null", "track", tr.ID, false)
	genre := expect(v, "genres", "[\"Folk\",\"Rock\"]", "release", r.ID, true)
	if genre.State != "unset" || string(genre.Managed) != "null" || genre.Origin != "manual" || genre.ChangeID <= 0 {
		t.Fatal("继承来源错误", genre)
	}
	albumCredit := effectiveByField(t, v, "album_credits")
	if !albumCredit.Inherited || len(albumCredit.CreditEvidence) != 1 || albumCredit.CreditEvidence[0].ArtistID != artist.ID {
		t.Fatal("专辑署名投影错误", albumCredit)
	}
	expect(get(otherTrack.ID), "genres", "null", "release", other.ID, true)
	// 父级变化立即反映；显式空列表和子级值都不自动回退。
	check(t, s.SetMetadataFields(ctx, "release", r.ID, MetadataFields{DeclaredTotal: &two, Genres: []string{"Jazz"}}))
	expect(get(tr.ID), "genres", "[\"Jazz\"]", "release", r.ID, true)
	check(t, s.SetMetadataFields(ctx, "track", tr.ID, MetadataFields{Genres: []string{}}))
	expect(get(tr.ID), "genres", "[]", "track", tr.ID, false)
	check(t, s.SetMetadataFields(ctx, "track", tr.ID, MetadataFields{Genres: []string{"Local"}}))
	check(t, s.SetMetadataFields(ctx, "release", r.ID, MetadataFields{DeclaredTotal: &two, Genres: []string{"New Parent"}}))
	expect(get(tr.ID), "genres", "[\"Local\"]", "track", tr.ID, false)
	check(t, s.SetMetadataFields(ctx, "track", tr.ID, MetadataFields{}))
	expect(get(tr.ID), "genres", "[\"New Parent\"]", "release", r.ID, true)
	check(t, s.SetTrackCredits(ctx, tr.ID, credits))
	v = get(tr.ID)
	if len(effectiveByField(t, v, "track_credits").CreditEvidence) != 1 {
		t.Fatal("独立曲目署名缺失")
	}
	r.Title = "new title"
	check(t, s.UpdateRelease(ctx, r))
	expect(get(tr.ID), "album_title", "\"new title\"", "release", r.ID, true)
	expect(get(otherTrack.ID), "album_title", "\"album\"", "release", other.ID, true)
	discView, err := s.EffectiveMetadata(ctx, "disc", d.ID)
	check(t, err)
	expect(discView, "disc_number", "2", "disc", d.ID, false)
	releaseView, err := s.EffectiveMetadata(ctx, "release", r.ID)
	check(t, err)
	expect(releaseView, "disc_total", "2", "release", r.ID, false)
	if _, err = s.EffectiveMetadata(ctx, "invalid", r.ID); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("接受任意实体", err)
	}
	if _, err = s.EffectiveMetadata(ctx, "track", 999999); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("接受不存在对象", err)
	}
	before := get(tr.ID)
	check(t, s.Close())
	s, err = Open(ctx, dir)
	check(t, err)
	if !reflect.DeepEqual(before, get(tr.ID)) {
		t.Fatal("重启改变生效值或来源")
	}
}

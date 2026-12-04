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

func TestMetadataModes(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s, err := Open(ctx, dir)
	check(t, err)
	defer func() { s.Close() }()
	r, err := s.CreateRelease(ctx, Release{Title: "album"})
	check(t, err)
	d, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID})
	check(t, err)
	tr, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID})
	check(t, err)
	sibling, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID})
	check(t, err)
	artist, err := s.CreateArtist(ctx, Artist{Name: "artist"})
	check(t, err)
	check(t, s.SetReleaseCredits(ctx, r.ID, []ArtistCredit{{ArtistID: artist.ID, CreditedName: "parent"}}))
	check(t, s.SetTrackCredits(ctx, tr.ID, []ArtistCredit{{ArtistID: artist.ID, CreditedName: "child"}}))
	check(t, s.SetMetadataFields(ctx, "release", r.ID, MetadataFields{Genres: []string{"Folk"}, Composers: []string{"parent composer"}}))
	check(t, s.SetMetadataFields(ctx, "track", tr.ID, MetadataFields{Genres: []string{"Rock"}, Composers: []string{"child composer"}}))
	mode := func(kind string, id int64, field, value string) {
		t.Helper()
		check(t, s.SetMetadataMode(ctx, kind, id, MetadataModeRequest{Field: field, Mode: value}))
	}
	get := func(id int64, field string) EffectiveField {
		t.Helper()
		v, err := s.EffectiveMetadata(ctx, "track", id)
		check(t, err)
		return effectiveByField(t, v, field)
	}
	mode("track", tr.ID, "genres", "cleared")
	mode("track", tr.ID, "genres", "cleared")
	v := get(tr.ID, "genres")
	if v.State != "cleared" || v.Mode != "cleared" || string(v.Value) != "null" || string(v.Managed) != "[\"Rock\"]" || v.Inherited {
		t.Fatal("清除破坏管理值或回退", v)
	}
	if string(get(sibling.ID, "genres").Value) != "[\"Folk\"]" {
		t.Fatal("曲目清除影响其他曲目")
	}
	check(t, s.SetMetadataFields(ctx, "release", r.ID, MetadataFields{Genres: []string{"Jazz"}, Composers: []string{"parent composer"}}))
	check(t, s.SetMetadataFields(ctx, "track", tr.ID, MetadataFields{Genres: []string{"Rock"}, Composers: []string{"child composer"}}))
	if get(tr.ID, "genres").Mode != "cleared" {
		t.Fatal("未改变的普通 PUT 丢失状态")
	}
	mode("track", tr.ID, "genres", "inherit")
	v = get(tr.ID, "genres")
	if v.Mode != "inherit" || !v.Inherited || v.OwnerID != r.ID || string(v.Value) != "[\"Jazz\"]" || string(v.Managed) != "[\"Rock\"]" {
		t.Fatal("显式继承错误", v)
	}
	mode("release", r.ID, "genres", "cleared")
	v = get(tr.ID, "genres")
	if v.Mode != "inherit" || v.OwnerMode != "cleared" || string(v.Value) != "null" {
		t.Fatal("上级清除未阻断继承", v)
	}
	mode("release", r.ID, "genres", "default")
	mode("track", tr.ID, "genres", "default")
	if string(get(tr.ID, "genres").Value) != "[\"Rock\"]" {
		t.Fatal("默认规则未恢复本对象登记值")
	}
	mode("track", tr.ID, "composers", "inherit")
	mode("track", tr.ID, "credits", "inherit")
	if v = get(tr.ID, "composers"); !v.Inherited || string(v.Value) != "[\"parent composer\"]" || string(v.Managed) != "[\"child composer\"]" {
		t.Fatal("作曲家继承错误", v)
	}
	if v = get(tr.ID, "track_credits"); !v.Inherited || len(v.CreditEvidence) != 1 || v.CreditEvidence[0].CreditedName != "parent" {
		t.Fatal("署名继承错误", v)
	}
	mode("release", r.ID, "title", "cleared")
	if string(get(tr.ID, "album_title").Value) != "null" {
		t.Fatal("专辑标题清除未投影")
	}
	actual, err := s.Release(ctx, r.ID)
	check(t, err)
	if actual.Title != "album" {
		t.Fatal("必填实体标题被删除")
	}
	check(t, s.UpdateRelease(ctx, actual))
	if get(tr.ID, "album_title").OwnerMode != "cleared" {
		t.Fatal("未改变的旧核心 PUT 丢失清除")
	}
	actual.Title = "corrected"
	check(t, s.UpdateRelease(ctx, actual))
	if v = get(tr.ID, "album_title"); v.OwnerMode != "default" || string(v.Value) != "\"corrected\"" {
		t.Fatal("实际改值未退出清除", v)
	}
	check(t, s.SetTrackCredits(ctx, tr.ID, []ArtistCredit{{ArtistID: artist.ID, CreditedName: "new child"}}))
	if v = get(tr.ID, "track_credits"); v.Mode != "default" || v.Inherited || v.CreditEvidence[0].CreditedName != "new child" {
		t.Fatal("实际署名修改未退出继承", v)
	}
	if err = s.SetMetadataMode(ctx, "release", r.ID, MetadataModeRequest{Field: "genres", Mode: "inherit"}); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("接受非法继承路径", err)
	}
	if err = s.SetMetadataMode(ctx, "track", tr.ID, MetadataModeRequest{Field: "comment", Mode: "inherit"}); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("备注错误继承", err)
	}
	history, err := s.MetadataModeHistory(ctx, "track", tr.ID, 0, 100)
	check(t, err)
	if len(history) != 6 || history[0].Mode != "cleared" || history[1].PreviousMode != "cleared" || history[1].Mode != "inherit" || history[2].Mode != "default" {
		t.Fatal("状态历史或幂等错误", history)
	}
	before := get(tr.ID, "composers")
	check(t, s.Close())
	s, err = Open(ctx, dir)
	check(t, err)
	if !reflect.DeepEqual(before, get(tr.ID, "composers")) {
		t.Fatal("重启丢失投影状态")
	}
}

func TestMetadataRestore(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s, err := Open(ctx, dir)
	check(t, err)
	defer func() { s.Close() }()
	r, err := s.CreateRelease(ctx, Release{Title: "baseline"})
	check(t, err)
	other, err := s.CreateRelease(ctx, Release{Title: "other"})
	check(t, err)
	r.Title = "edited"
	check(t, s.UpdateRelease(ctx, r))
	history, err := s.MetadataChanges(ctx, "release", r.ID, 0, 100)
	check(t, err)
	first := history[0].ID
	input := MetadataRestoreRequest{HistoryID: first, Side: "baseline"}
	if err = s.RestoreMetadata(ctx, "release", other.ID, input); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("跨发行恢复", err)
	}
	check(t, s.SetMetadataMode(ctx, "release", r.ID, MetadataModeRequest{Field: "title", Mode: "cleared"}))
	check(t, s.RestoreMetadata(ctx, "release", r.ID, input))
	check(t, s.RestoreMetadata(ctx, "release", r.ID, input))
	actual, err := s.Release(ctx, r.ID)
	check(t, err)
	if actual.Title != "baseline" {
		t.Fatal(actual)
	}
	v, err := s.EffectiveMetadata(ctx, "release", r.ID)
	check(t, err)
	if field := effectiveByField(t, v, "album_title"); field.Mode != "default" || string(field.Value) != "\"baseline\"" {
		t.Fatal("恢复未退出清除", field)
	}
	history, err = s.MetadataChanges(ctx, "release", r.ID, 0, 100)
	check(t, err)
	if len(history) != 2 || history[1].RestoredFromID == nil || *history[1].RestoredFromID != first || history[1].RestoreSide == nil || *history[1].RestoreSide != "baseline" || history[1].Source != nil {
		t.Fatal("恢复审计或幂等错误", history)
	}
	input.Side = "value"
	check(t, s.RestoreMetadata(ctx, "release", r.ID, input))
	actual, err = s.Release(ctx, r.ID)
	check(t, err)
	if actual.Title != "edited" {
		t.Fatal(actual)
	}
	one, two := int64(1), int64(2)
	d, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID})
	check(t, err)
	check(t, s.SetMetadataFields(ctx, "disc", d.ID, MetadataFields{DeclaredTotal: &one}))
	check(t, s.SetMetadataFields(ctx, "disc", d.ID, MetadataFields{DeclaredTotal: &two}))
	tr, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID, Number: &two})
	check(t, err)
	dh, err := s.MetadataChanges(ctx, "disc", d.ID, 0, 100)
	check(t, err)
	check(t, s.SetMetadataMode(ctx, "disc", d.ID, MetadataModeRequest{Field: "declared_total", Mode: "cleared"}))
	if err = s.RestoreMetadata(ctx, "disc", d.ID, MetadataRestoreRequest{HistoryID: dh[0].ID, Side: "value"}); err == nil {
		t.Fatal("恢复冲突总数")
	}
	after, err := s.MetadataChanges(ctx, "disc", d.ID, 0, 100)
	check(t, err)
	dv, err := s.EffectiveMetadata(ctx, "disc", d.ID)
	check(t, err)
	if !reflect.DeepEqual(dh, after) || effectiveByField(t, dv, "track_total").Mode != "cleared" {
		t.Fatal("冲突恢复污染历史或状态", after)
	}
	check(t, s.RestoreMetadata(ctx, "disc", d.ID, MetadataRestoreRequest{HistoryID: dh[1].ID, Side: "baseline"}))
	df, err := s.MetadataFields(ctx, "disc", d.ID)
	check(t, err)
	if df.DeclaredTotal != nil {
		t.Fatal("基线未知值丢失", df)
	}
	check(t, s.SetMetadataFields(ctx, "track", tr.ID, MetadataFields{Genres: []string{}}))
	th, err := s.MetadataChanges(ctx, "track", tr.ID, 0, 100)
	check(t, err)
	check(t, s.RestoreMetadata(ctx, "track", tr.ID, MetadataRestoreRequest{HistoryID: th[0].ID, Side: "baseline"}))
	tf, err := s.MetadataFields(ctx, "track", tr.ID)
	check(t, err)
	if tf.Genres != nil {
		t.Fatal("未知与空列表混淆", tf)
	}
	check(t, s.RestoreMetadata(ctx, "track", tr.ID, MetadataRestoreRequest{HistoryID: th[0].ID, Side: "value"}))
	tf, err = s.MetadataFields(ctx, "track", tr.ID)
	check(t, err)
	if tf.Genres == nil || len(tf.Genres) != 0 {
		t.Fatal("空列表恢复错误", tf)
	}
	check(t, s.Close())
	s, err = Open(ctx, dir)
	check(t, err)
	history, err = s.MetadataChanges(ctx, "release", r.ID, 0, 100)
	check(t, err)
	if len(history) != 3 || history[2].RestoredFromID == nil || *history[2].RestoredFromID != first || string(history[2].Value) != "\"edited\"" {
		t.Fatal("重启丢失恢复审计", history)
	}
}

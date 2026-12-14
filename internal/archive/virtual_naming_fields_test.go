package archive

import (
	"database/sql"
	"errors"
	"testing"

	"github.com/sunxu/discavium/internal/virtualname"
)

func TestVirtualNamingManagedFields(t *testing.T) {
	ctx := t.Context()
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	group, err := s.CreateReleaseGroup(ctx, ReleaseGroup{Title: "专辑组"})
	check(t, err)
	date, edition, barcode, medium := "2021-04", "CD版", "00123", "CD"
	release, err := s.CreateRelease(ctx, Release{GroupID: &group.ID, Title: "发行标题", Date: &date, Edition: &edition})
	check(t, err)
	other, err := s.CreateRelease(ctx, Release{Title: "发行标题"})
	check(t, err)
	artist, err := s.CreateArtist(ctx, Artist{Name: "登记名"})
	check(t, err)
	guest, err := s.CreateArtist(ctx, Artist{Name: "另一个人"})
	check(t, err)
	check(t, s.SetReleaseCredits(ctx, release.ID, []ArtistCredit{{ArtistID: artist.ID, CreditedName: "实际署名", JoinPhrase: " & "}, {ArtistID: guest.ID, CreditedName: "客席"}}))
	check(t, s.SetReleaseEditionDetails(ctx, release.ID, ReleaseEditionDetails{Barcode: &barcode, Medium: &medium}))
	one, two, three, raw, title := int64(1), int64(2), int64(3), "A1", "曲目/标题"
	d, err := s.CreateDisc(ctx, Disc{ReleaseID: release.ID, Number: &one, RawNumber: &raw})
	check(t, err)
	track, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID, Number: &one, Title: &title})
	check(t, err)
	check(t, s.SetMetadataFields(ctx, "release", release.ID, MetadataFields{Genres: []string{"Folk", "Rock"}}))
	check(t, s.SetMetadataFields(ctx, "disc", d.ID, MetadataFields{DeclaredTotal: &three}))
	check(t, s.SetMetadataFields(ctx, "track", track.ID, MetadataFields{Composers: []string{"甲", "乙"}}))
	read := func() virtualname.Values {
		t.Helper()
		tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
		check(t, err)
		defer tx.Rollback()
		parents := &effectiveParents{}
		r, err := readVirtualNamingRelease(ctx, tx, release.ID, parents)
		check(t, err)
		id, v, err := readVirtualNamingTrack(ctx, tx, track.ID, r, parents)
		check(t, err)
		if id.ReleaseID != release.ID || id.DiscID != d.ID || id.TrackID != track.ID {
			t.Fatal("真实命名身份不符", id)
		}
		unknown, err := readVirtualNamingRelease(ctx, tx, other.ID, parents)
		check(t, err)
		if unknown.values["album.title"] != other.Title || unknown.values["release.year"] != nil {
			t.Fatal("独立同名发行借用了组资料", unknown)
		}
		if _, _, err = readVirtualNamingTrack(ctx, tx, track.ID, unknown, parents); !errors.Is(err, ErrReleaseConflict) {
			t.Fatal("跨发行曲目未拒绝", err)
		}
		check(t, tx.Commit())
		return v
	}
	v := read()
	for k, want := range map[string]any{
		"album.title": group.Title, "release.title": release.Title, "release.date": date, "release.year": int64(2021),
		"album_artist.name": "实际署名 & 客席", "release.genre": "Folk; Rock", "track.genre": "Folk; Rock",
		"disc.raw_number": raw, "disc.track_total": three, "track.composer": "甲; 乙",
		"track.is_hidden": false, "release.medium": medium, "release.barcode": barcode,
	} {
		if v[k] != want {
			t.Fatalf("%s: got %v want %v", k, v[k], want)
		}
	}
	if v["disc.is_multi"] != nil || v["release.track_total"] != nil {
		t.Fatal("未知结构被推断为单碟或完整总曲数", v)
	}
	check(t, s.SetMetadataFields(ctx, "release", release.ID, MetadataFields{DeclaredTotal: &one, Genres: []string{"Folk", "Rock"}}))
	v = read()
	if v["disc.is_multi"] != false || v["release.track_total"] != three {
		t.Fatal("明确单碟声明没有生效", v)
	}
	// 保留既有声明边界：单碟声明下不能登记第二碟。
	if _, err = s.CreateDisc(ctx, Disc{ReleaseID: release.ID, Number: &two}); err == nil {
		t.Fatal("登记碟号超过已声明总数")
	}
	check(t, s.SetMetadataFields(ctx, "release", release.ID, MetadataFields{DeclaredTotal: &two, Genres: []string{"Folk", "Rock"}}))
	v = read()
	if v["disc.is_multi"] != true || v["release.track_total"] != nil {
		t.Fatal("声明与登记不符时伪造总曲数", v)
	}
	d2, err := s.CreateDisc(ctx, Disc{ReleaseID: release.ID, Number: &two})
	check(t, err)
	v = read()
	if v["release.track_total"] != nil {
		t.Fatal("未知第二碟曲数却伪造总数", v)
	}
	check(t, s.SetMetadataFields(ctx, "disc", d2.ID, MetadataFields{DeclaredTotal: &two}))
	check(t, s.SetMetadataMode(ctx, "track", track.ID, MetadataModeRequest{Field: "genres", Mode: "cleared"}))
	v = read()
	if v["release.track_total"] != int64(5) || v["track.genre"] != nil || v["release.genre"] != "Folk; Rock" {
		t.Fatal("声明总数或生效字段不符", v)
	}
	rules, err := virtualname.Preset("year")
	check(t, err)
	compiled, err := virtualname.CompileRules(rules)
	check(t, err)
	path, err := compiled.ReleasePath(v)
	check(t, err)
	file, err := compiled.TrackComponent(v)
	check(t, err)
	if path != "实际署名 & 客席/2021 - 发行标题 [CD版]" || file != "01 - 曲目_标题.flac" {
		t.Fatal("生产字段展开路径不符", path, file)
	}
}

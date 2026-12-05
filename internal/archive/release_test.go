package archive

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"path/filepath"
	"slices"
	"testing"
)

func TestReleaseCoreMigration(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	// 创建真正的 004 数据库，使用原迁移校验值和既有业务身份。
	db, err := sql.Open("sqlite", filepath.Join(dir, "discavium.db"))
	check(t, err)
	defer db.Close()
	_, err = db.Exec("CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, checksum TEXT NOT NULL)")
	check(t, err)
	for i, script := range []string{migration, migration2, migration3, migration4} {
		_, err = db.Exec(script)
		check(t, err)
		sum := sha256.Sum256([]byte(script))
		_, err = db.Exec("INSERT INTO schema_migrations VALUES(?,?)", i+1, hex.EncodeToString(sum[:]))
		check(t, err)
	}
	_, err = db.Exec("INSERT INTO archive(id,name,created_at) VALUES(42,'existing','test')")
	check(t, err)
	check(t, db.Close())
	s, err := Open(ctx, dir)
	check(t, err)
	defer s.Close()
	groups, err := s.Groups(ctx, 0, 100)
	check(t, err)
	if len(groups) != 1 || groups[0].ID != 42 {
		t.Fatal("升级丢失档案", groups)
	}
	var version int
	check(t, s.db.QueryRow("SELECT max(version) FROM schema_migrations").Scan(&version))
	if version != len(schemaMigrations()) {
		t.Fatal("迁移版本错误", version)
	}
}

func TestMetadataMigrationFromV8(t *testing.T) {
	testMetadataMigration(t, false)
}

func TestMetadataMigrationFromV9(t *testing.T) {
	testMetadataMigration(t, true)
}

func testMetadataMigration(t *testing.T, withHistory bool) {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(dir, "discavium.db"))
	check(t, err)
	defer db.Close()
	// 旧版夹具一次提交；正式 Open 的升级、校验和持久化路径保持原样。
	tx, err := db.BeginTx(ctx, nil)
	check(t, err)
	defer tx.Rollback()
	_, err = tx.Exec("CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, checksum TEXT NOT NULL)")
	check(t, err)
	scripts := []string{migration, migration2, migration3, migration4, migration5, migration6, migration7, migration8}
	if withHistory {
		scripts = append(scripts, migration9)
	}
	for i, script := range scripts {
		_, err = tx.Exec(script)
		check(t, err)
		sum := sha256.Sum256([]byte(script))
		_, err = tx.Exec("INSERT INTO schema_migrations VALUES(?,?)", i+1, hex.EncodeToString(sum[:]))
		check(t, err)
	}
	_, err = tx.Exec("INSERT INTO release(id,title,release_date,catalog_number) VALUES(42,'album','2021-03','0001'); INSERT INTO disc(id,release_id,number,raw_number) VALUES(43,42,2,'02'); INSERT INTO release_track(id,disc_id,number,raw_number,title) VALUES(44,43,3,'03','track')")
	check(t, err)
	if withHistory {
		_, err = tx.Exec("UPDATE release SET genres_json='[\"Folk\"]' WHERE id=42; INSERT INTO metadata_change(id,release_id,field,previous_json,value_json,changed_at) VALUES(73,42,'genres','null','[\"Folk\"]','fixture')")
		check(t, err)
	}
	check(t, tx.Commit())
	check(t, db.Close())
	s, err := Open(ctx, dir)
	check(t, err)
	defer s.Close()
	r, err := s.Release(ctx, 42)
	check(t, err)
	if r.Title != "album" || r.Date == nil || *r.Date != "2021-03" || r.CatalogNumber == nil || *r.CatalogNumber != "0001" {
		t.Fatal("迁移改变已有发行资料", r)
	}
	track, err := s.ReleaseTrack(ctx, 44)
	check(t, err)
	if track.DiscID != 43 || track.RawNumber == nil || *track.RawNumber != "03" {
		t.Fatal("迁移改变已有曲目身份", track)
	}
	fields, err := s.MetadataFields(ctx, "release", 42)
	check(t, err)
	if fields.DeclaredTotal != nil || fields.Composers != nil || fields.Comment != nil || !withHistory && fields.Genres != nil {
		t.Fatal("迁移虚构声明资料", fields)
	}
	history, err := s.MetadataChanges(ctx, "release", 42, 0, 100)
	check(t, err)
	if !withHistory {
		if len(history) != 0 {
			t.Fatal("迁移虚构编辑历史", history)
		}
		return
	}
	if len(fields.Genres) != 1 || fields.Genres[0] != "Folk" || len(history) != 1 || history[0].ID != 73 || history[0].Field != "genres" || string(history[0].Previous) != "null" || string(history[0].Value) != "[\"Folk\"]" || history[0].ChangedAt != "fixture" {
		t.Fatal("009 资料或历史丢失", fields, history)
	}
	r.Title = "changed"
	check(t, s.UpdateRelease(ctx, r))
	history, err = s.MetadataChanges(ctx, "release", 42, 73, 100)
	check(t, err)
	if len(history) != 1 || history[0].ID <= 73 || history[0].Field != "title" {
		t.Fatal("迁移后历史分页或新增记录错误", history)
	}
}

func TestIndependentReleaseCore(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s, err := Open(ctx, dir)
	check(t, err)
	defer s.Close()
	a, err := s.CreateArtist(ctx, Artist{Name: "artist"})
	check(t, err)
	a.Name = "artist corrected"
	check(t, s.UpdateArtist(ctx, a))
	g, err := s.CreateReleaseGroup(ctx, ReleaseGroup{Title: "group"})
	check(t, err)
	r, err := s.CreateRelease(ctx, Release{Title: "album", GroupID: &g.ID})
	check(t, err)
	r2, err := s.CreateRelease(ctx, Release{Title: "album"})
	check(t, err)
	if r.ID == r2.ID || r2.GroupID != nil {
		t.Fatal("同名发行版被合并或未知组丢失", r, r2)
	}
	one, two, zero := int64(1), int64(2), int64(0)
	d1, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID, Number: &one})
	check(t, err)
	d2, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID, Number: &two})
	check(t, err)
	if _, err = s.CreateDisc(ctx, Disc{ReleaseID: r.ID, Number: &one}); err == nil {
		t.Fatal("接受重复规范碟号")
	}
	if _, err = s.CreateDisc(ctx, Disc{ReleaseID: r.ID, Number: &zero}); err == nil {
		t.Fatal("接受虚构零碟号")
	}
	if _, err = s.CreateDisc(ctx, Disc{ReleaseID: 999999}); err == nil {
		t.Fatal("接受不存在的发行版")
	}
	for i := 0; i < 2; i++ {
		_, err = s.CreateDisc(ctx, Disc{ReleaseID: r2.ID})
		check(t, err)
	}
	raw, title := "01/12", "track"
	track, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d1.ID, Number: &one, RawNumber: &raw, Title: &title})
	check(t, err)
	_, err = s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d2.ID, Number: &one})
	check(t, err)
	if _, err = s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d1.ID, Number: &one}); err == nil {
		t.Fatal("接受重复规范轨号")
	}
	for i := 0; i < 2; i++ {
		_, err = s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d1.ID})
		check(t, err)
	}
	track.Number = &two
	check(t, s.UpdateReleaseTrack(ctx, track))
	track.DiscID = d2.ID
	if err = s.UpdateReleaseTrack(ctx, track); err == nil {
		t.Fatal("基础编辑静默迁移曲目归属")
	}
	rc, err := s.CreateRecording(ctx, Recording{Title: "track"})
	check(t, err)
	rc2, err := s.CreateRecording(ctx, Recording{Title: "track"})
	check(t, err)
	if rc.ID == rc2.ID {
		t.Fatal("同名录音被合并")
	}
	page, err := s.Releases(ctx, r.ID, 1)
	check(t, err)
	if len(page) != 1 || page[0].ID != r2.ID {
		t.Fatal("分页错误", page)
	}
	groups, err := s.Groups(ctx, 0, 100)
	check(t, err)
	if len(groups) != 0 {
		t.Fatal("发行版创建了原始档案")
	}
	check(t, s.Close())
	s, err = Open(ctx, dir)
	check(t, err)
	defer s.Close()
	got, err := s.ReleaseTrack(ctx, track.ID)
	check(t, err)
	if got.DiscID != d1.ID || got.Number == nil || *got.Number != two || got.RawNumber == nil || *got.RawNumber != raw {
		t.Fatal("重开后曲目身份或原始编号变化", got)
	}
}

func TestMountReleaseSelection(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	edition, label, catalog := "needle edition", "needle label", "needle catalog"
	for _, v := range []Release{
		{Title: "needle title"}, {Title: "other", Edition: &edition},
		{Title: "other", Label: &label}, {Title: "other", CatalogNumber: &catalog},
		{Title: "unmatched"},
	} {
		_, err := s.CreateRelease(ctx, v)
		check(t, err)
	}
	releases, err := s.SearchReleases(ctx, " NEEDLE ", 0, 500)
	check(t, err)
	ids, err := s.mountReleaseSelection(ctx, " NEEDLE ", 4)
	check(t, err)
	want := make([]int64, 0, len(releases))
	for _, v := range releases {
		want = append(want, v.ID)
	}
	if len(want) != 4 || !slices.Equal(ids, want) {
		t.Fatal("批量选择与列表搜索语义不一致", ids, want)
	}
	if ids, err := s.mountReleaseSelection(ctx, "needle", 3); !errors.Is(err, ErrInvalidReleaseData) || ids != nil {
		t.Fatal("超限选择未整体拒绝", ids, err)
	}
	ids, err = s.MountReleaseSelection(ctx, "no match")
	check(t, err)
	if ids == nil || len(ids) != 0 {
		t.Fatal("无匹配应返回空数组", ids)
	}
}

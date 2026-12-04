package archive

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"path/filepath"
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
	if version != 9 {
		t.Fatal("迁移版本错误", version)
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

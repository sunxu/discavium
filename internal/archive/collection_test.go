package archive

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestCollectionFacts(t *testing.T) {
	ctx := context.Background()
	parent := t.TempDir()
	root := filepath.Join(parent, "music")
	check(t, os.Mkdir(root, 0700))
	for _, name := range []string{"one.flac", "two.flac"} {
		check(t, os.WriteFile(filepath.Join(root, name), tagFixture(t, []string{"TITLE=" + name}), 0600))
	}
	before, size, err := sampleSnapshot(root)
	check(t, err)
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	scan, err := s.Scan(ctx, root, true)
	check(t, err)
	files, err := s.List(ctx, 0, 100)
	check(t, err)
	r, err := s.CreateRelease(ctx, Release{Title: "album"})
	check(t, err)
	d, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID})
	check(t, err)
	ids := make([]int64, 0, 2)
	for _, f := range files {
		g, err := s.CreateGroup(ctx, "independent archive")
		check(t, err)
		ids = append(ids, g.ID)
		check(t, s.AddMember(ctx, g.ID, f.OriginalFileID))
		members, err := s.Members(ctx, g.ID, 0, 100)
		check(t, err)
		a, err := s.ConfirmArchiveRelease(ctx, g.ID, r.ID, "partial")
		check(t, err)
		track, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID})
		check(t, err)
		_, err = s.ConfirmTrackAsset(ctx, track.ID, a, members[0].ID, f.VersionID)
		check(t, err)
	}
	v, err := s.ReleaseCollection(ctx, r.ID)
	check(t, err)
	if v.HeldArchives != 0 || v.KnownTracks != 2 || v.CoveredKnownTracks != 0 {
		t.Fatal("归属或音频关联自动增加收藏", v)
	}
	zero := int64(0)
	var last ArchiveCollection
	for _, id := range ids {
		input := CollectionUpdate{SourceKind: "rip", CollectionState: "held", ExpectedRevision: &zero}
		last, err = s.SetArchiveCollection(ctx, id, input)
		check(t, err)
		again, err := s.SetArchiveCollection(ctx, id, input)
		check(t, err)
		if again != last {
			t.Fatal("重复确认产生历史")
		}
		history, err := s.CollectionChanges(ctx, id, 0, 100)
		check(t, err)
		if len(history) != 1 || history[0].PreviousState != "unknown" || history[0].PreviousSourceKind != "unknown" {
			t.Fatal("首次人工来源历史错误")
		}
	}
	v, err = s.ReleaseCollection(ctx, r.ID)
	check(t, err)
	if v.HeldRipArchives != 2 || v.CoveredKnownTracks != 2 || v.DeclaredWholeRips != 0 || v.VerifiedCompleteRips != nil {
		t.Fatal("两份部分档案被误认完整原抓", v)
	}
	summary, err := s.CollectionSummary(ctx)
	check(t, err)
	if summary.HeldAssociatedReleases != 1 || len(summary.ArchiveCounts) != 1 || summary.ArchiveCounts[0].Archives != 2 {
		t.Fatal("发行或档案去重口径错误", summary)
	}
	// 离线不取消收藏及已确认固定来源；不把已确认覆盖解释为可播放。
	offline := filepath.Join(parent, "offline")
	check(t, os.Rename(root, offline))
	if _, err = s.ScanRegistered(ctx, scan.StorageID, false); err == nil {
		t.Fatal("离线扫描成功")
	}
	off, err := s.ReleaseCollection(ctx, r.ID)
	check(t, err)
	if off != v {
		t.Fatal("离线改变收藏事实", off)
	}
	check(t, os.Rename(offline, root))
	_, err = s.ScanRegistered(ctx, scan.StorageID, false)
	check(t, err)
	if _, err = s.SetArchiveCollection(ctx, last.ArchiveID, CollectionUpdate{SourceKind: "digital", CollectionState: "held", ExpectedRevision: &zero}); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("陈旧修正被接受", err)
	}
	changed, err := s.SetArchiveCollection(ctx, last.ArchiveID, CollectionUpdate{SourceKind: "digital", CollectionState: "former", ExpectedRevision: &last.Revision})
	check(t, err)
	if changed.Revision <= last.Revision {
		t.Fatal("修正未留历史")
	}
	v, err = s.ReleaseCollection(ctx, r.ID)
	check(t, err)
	if v.HeldArchives != 1 || v.CoveredKnownTracks != 1 {
		t.Fatal("历史持有被计入当前收藏", v)
	}
	after, afterSize, err := sampleSnapshot(root)
	check(t, err)
	if afterSize != size || len(after) != len(before) {
		t.Fatal("原件变化")
	}
	for path, h := range before {
		if after[path] != h {
			t.Fatal("原件变化")
		}
	}
}

func TestBackupV24CompatibleRestore(t *testing.T) {
	ctx := context.Background()
	data := t.TempDir()
	path := filepath.Join(data, "discavium.db")
	db, err := sql.Open("sqlite", path)
	check(t, err)
	// 只合并旧版测试夹具写入，真实备份/恢复、源库哈希及版本断言保持不变。
	tx, err := db.BeginTx(ctx, nil)
	check(t, err)
	defer tx.Rollback()
	_, err = tx.Exec("CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, checksum TEXT NOT NULL)")
	check(t, err)
	for i, script := range schemaMigrations()[:24] {
		_, err = tx.Exec(script)
		check(t, err)
		sum := sha256.Sum256([]byte(script))
		_, err = tx.Exec("INSERT INTO schema_migrations VALUES(?,?)", i+1, hex.EncodeToString(sum[:]))
		check(t, err)
	}
	_, err = tx.Exec("INSERT INTO archive(id,name,created_at) VALUES(42,'previous archive','fixture')")
	check(t, err)
	check(t, tx.Commit())
	check(t, db.Close())
	before, err := os.ReadFile(path)
	check(t, err)
	dir, m, err := BackupDirectory(ctx, data)
	check(t, err)
	if m.SchemaVersion != 24 {
		t.Fatal("备份源库被升级")
	}
	target, err := RestoreBackup(ctx, dir, t.TempDir())
	check(t, err)
	s, err := Open(ctx, target)
	check(t, err)
	defer s.Close()
	a, err := s.ArchiveCollection(ctx, 42)
	check(t, err)
	if a.SourceKind != "unknown" || a.CollectionState != "unknown" || a.Revision != 0 {
		t.Fatal("旧登记被擅自认定为收藏", a)
	}
	var version int
	check(t, s.db.QueryRow("SELECT max(version) FROM schema_migrations").Scan(&version))
	if version != len(schemaMigrations()) {
		t.Fatal("恢复副本未升级")
	}
	after, err := os.ReadFile(path)
	check(t, err)
	if sha256.Sum256(before) != sha256.Sum256(after) {
		t.Fatal("旧源库被修改")
	}
	verified, err := VerifyBackup(ctx, dir)
	check(t, err)
	if verified != m {
		t.Fatal("旧备份被修改")
	}
}

package archive

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// 一次性跨版本隔离实验：同一测试源在已发布提交和新提交各自编译。
// 不使用生产数据，不直接升级旧库，不将合成虚拟字节验收冒充独立PCM或现场实挂。
type stage5UpgradeTable struct {
	Columns []string
	Count   int
	Digest  [32]byte
}

type stage5UpgradeEvidence struct {
	Backup       string
	Manifest     BackupManifest
	ReleaseID    int64
	OldDB        [32]byte
	Original     map[string][32]byte
	OriginalSize int64
	Tables       map[string]stage5UpgradeTable
	Virtual      map[string][32]byte
}

func stage5Identifier(s string) string {
	return "\"" + strings.ReplaceAll(s, "\"", "\"\"") + "\""
}

func stage5DatabaseHash(t *testing.T, path string) [32]byte {
	t.Helper()
	b, err := os.ReadFile(path)
	check(t, err)
	return sha256.Sum256(b)
}

// 仅在这个小型确定性验收库比较旧表业务列，新增列允许存在。
// 派生属性应重建；迁移历史单独核查。不需要生产级导出或新的持久结构。
func stage5TableColumns(t *testing.T, ctx context.Context, db *sql.DB, name string) []string {
	t.Helper()
	rows, err := db.QueryContext(ctx, "PRAGMA table_info("+stage5Identifier(name)+")")
	check(t, err)
	defer rows.Close()
	var columns []string
	for rows.Next() {
		var cid, notnull, pk int
		var col, typ string
		var defaultValue any
		check(t, rows.Scan(&cid, &col, &typ, &notnull, &defaultValue, &pk))
		columns = append(columns, col)
	}
	check(t, rows.Err())
	if len(columns) == 0 {
		t.Fatal("旧业务表不存在", name)
	}
	return columns
}

func stage5TableDigest(t *testing.T, ctx context.Context, db *sql.DB, name string, columns []string) stage5UpgradeTable {
	t.Helper()
	quoted := make([]string, len(columns))
	for i, col := range columns {
		quoted[i] = stage5Identifier(col)
	}
	rows, err := db.QueryContext(ctx, "SELECT "+strings.Join(quoted, ",")+" FROM "+stage5Identifier(name))
	check(t, err)
	defer rows.Close()
	var encoded []string
	for rows.Next() {
		values := make([]any, len(columns))
		dest := make([]any, len(columns))
		for i := range values {
			dest[i] = &values[i]
		}
		check(t, rows.Scan(dest...))
		raw, err := json.Marshal(values)
		check(t, err)
		encoded = append(encoded, string(raw))
	}
	check(t, rows.Err())
	sort.Strings(encoded)
	raw, err := json.Marshal(encoded)
	check(t, err)
	return stage5UpgradeTable{Columns: columns, Count: len(encoded), Digest: sha256.Sum256(raw)}
}

func stage5LegacyTables(t *testing.T, ctx context.Context, s *Store) map[string]stage5UpgradeTable {
	t.Helper()
	rows, err := s.db.QueryContext(ctx, "SELECT name FROM sqlite_schema WHERE type='table' AND name NOT LIKE 'sqlite_%' AND name NOT IN ('schema_migrations','virtual_track_attribute') ORDER BY name")
	check(t, err)
	var names []string
	for rows.Next() {
		var name string
		check(t, rows.Scan(&name))
		names = append(names, name)
	}
	check(t, rows.Err())
	check(t, rows.Close())
	out := make(map[string]stage5UpgradeTable)
	for _, name := range names {
		out[name] = stage5TableDigest(t, ctx, s.db, name, stage5TableColumns(t, ctx, s.db, name))
	}
	return out
}

func stage5VirtualDigests(t *testing.T, ctx context.Context, snap *VirtualSnapshot) map[string][32]byte {
	t.Helper()
	out := make(map[string][32]byte)
	for _, file := range snap.Files() {
		v, err := snap.Open(ctx, file.Path)
		check(t, err)
		h := sha256.New()
		n, err := io.Copy(h, io.NewSectionReader(v, 0, v.Size()))
		closeErr := v.Close()
		check(t, err)
		check(t, closeErr)
		if n != file.Size {
			t.Fatal("虚拟文件长度变化")
		}
		var digest [32]byte
		copy(digest[:], h.Sum(nil))
		out[file.Path] = digest
	}
	if len(out) == 0 || snap.ResourceStats().ActiveHandles != 0 {
		t.Fatal("虚拟样本为空或存在未关闭句柄")
	}
	return out
}

func TestStage5CrossVersionRestore(t *testing.T) {
	mode := os.Getenv("DISCAVIUM_STAGE5_UPGRADE_MODE")
	if mode == "" {
		t.Skip("仅在隔离跨版本验收执行")
	}
	stage, err := CanonicalDir(os.Getenv("DISCAVIUM_STAGE5_UPGRADE_ROOT"))
	check(t, err)
	ctx := context.Background()
	root, data := filepath.Join(stage, "music"), filepath.Join(stage, "legacy-data")
	evidencePath := filepath.Join(stage, "evidence.json")
	if mode == "old" {
		if len(schemaMigrations()) != 25 {
			t.Fatal("旧夹具必须由发布版 Schema 25 生成")
		}
		entries, err := os.ReadDir(stage)
		check(t, err)
		if len(entries) != 0 {
			t.Fatal("旧夹具必须使用空隔离目录")
		}
		check(t, os.Mkdir(root, 0700))
		check(t, os.Mkdir(data, 0700))
		check(t, os.WriteFile(filepath.Join(root, "track.flac"), tagFixture(t, []string{"TITLE=fixture", "ALBUM=fixture album", "TRACKNUMBER=1", "DISCNUMBER=1"}), 0600))
		check(t, os.WriteFile(filepath.Join(root, "cover.png"), coverFixture(t, "png"), 0600))
		original, size, err := sampleSnapshot(root)
		check(t, err)
		s, err := Open(ctx, data)
		check(t, err)
		defer s.Close()
		_, err = s.Scan(ctx, root, true)
		check(t, err)
		files, err := s.List(ctx, 0, 500)
		check(t, err)
		group, err := s.CreateGroup(ctx, "fixture archive")
		check(t, err)
		for _, f := range files {
			check(t, s.AddMember(ctx, group.ID, f.OriginalFileID))
		}
		members, err := s.Members(ctx, group.ID, 0, 500)
		check(t, err)
		release := acceptSampleRelease(t, ctx, s, group.ID, files, members)
		metadata := acceptSampleMetadata(t, ctx, s, root, release.receipt, files, members)
		ar, err := s.ConfirmArchiveRelease(ctx, group.ID, release.receipt.ReleaseID, "partial")
		check(t, err)
		for _, source := range release.receipt.Sources {
			_, err = s.ConfirmTrackAsset(ctx, source.TrackID, ar, source.MemberID, source.VersionID)
			check(t, err)
		}
		old, err := s.ArchiveCollection(ctx, group.ID)
		check(t, err)
		_, err = s.SetArchiveCollection(ctx, group.ID, CollectionUpdate{SourceKind: "unknown", CollectionState: "held", ExpectedRevision: &old.Revision})
		check(t, err)
		metadata.verify(t, ctx, s)
		snap, err := s.PrepareVirtualSnapshot(ctx, []int64{release.receipt.ReleaseID})
		check(t, err)
		if snap.Stats().Ready != len(release.receipt.Sources) || len(snap.Issues()) != 0 {
			t.Fatal("旧夹具固定来源不完整")
		}
		e := stage5UpgradeEvidence{
			ReleaseID:    release.receipt.ReleaseID,
			Original:     original,
			OriginalSize: size,
			Tables:       stage5LegacyTables(t, ctx, s),
			Virtual:      stage5VirtualDigests(t, ctx, snap),
		}
		e.Backup, e.Manifest, err = s.CreateBackup(ctx)
		check(t, err)
		if e.Manifest.SchemaVersion != 25 {
			t.Fatal("旧备份 Schema 不符")
		}
		check(t, s.Close())
		e.OldDB = stage5DatabaseHash(t, filepath.Join(data, "discavium.db"))
		after, afterSize, err := sampleSnapshot(root)
		check(t, err)
		if size != afterSize || !reflect.DeepEqual(original, after) {
			t.Fatal("生成夹具修改原件")
		}
		raw, err := json.Marshal(e)
		check(t, err)
		check(t, os.WriteFile(evidencePath, raw, 0600))
		t.Logf("N09_V25_FIXTURE_PASS schema=25 tables=%d virtual=%d source_unchanged=true", len(e.Tables), len(e.Virtual))
		return
	}
	if mode != "upgrade" && mode != "rollback" {
		t.Fatal("未知验收模式")
	}
	wantVersion := 31
	if mode == "rollback" {
		wantVersion = 25
	}
	if len(schemaMigrations()) != wantVersion {
		t.Fatal("验收程序 Schema 不符")
	}
	raw, err := os.ReadFile(evidencePath)
	check(t, err)
	var e stage5UpgradeEvidence
	check(t, json.Unmarshal(raw, &e))
	if e.Manifest.SchemaVersion != 25 || len(e.Tables) < 20 || len(e.Virtual) == 0 {
		t.Fatal("旧夹具证据不足")
	}
	verifyUnchanged := func() {
		t.Helper()
		m, err := VerifyBackup(ctx, e.Backup)
		check(t, err)
		if m != e.Manifest || stage5DatabaseHash(t, filepath.Join(data, "discavium.db")) != e.OldDB {
			t.Fatal("旧备份或旧管理库变化")
		}
		after, size, err := sampleSnapshot(root)
		check(t, err)
		if size != e.OriginalSize || !reflect.DeepEqual(e.Original, after) {
			t.Fatal("原件变化")
		}
	}
	verifyUnchanged()
	parent, err := os.MkdirTemp(stage, mode+"-")
	check(t, err)
	target, err := RestoreBackup(ctx, e.Backup, parent)
	check(t, err)
	s, err := Open(ctx, target)
	check(t, err)
	defer s.Close()
	var version int
	check(t, s.db.QueryRowContext(ctx, "SELECT max(version) FROM schema_migrations").Scan(&version))
	if version != wantVersion {
		t.Fatal("恢复版本错误", version)
	}
	for name, before := range e.Tables {
		got := stage5TableDigest(t, ctx, s.db, name, before.Columns)
		if !reflect.DeepEqual(before, got) {
			t.Fatal("旧业务表内容变化", name)
		}
	}
	if mode == "upgrade" {
		for _, name := range []string{"archive_creation", "local_match_confirmation", "musicbrainz_import", "musicbrainz_created_identity", "musicbrainz_field_adoption", "musicbrainz_release_binding", "metadata_release_batch", "metadata_release_batch_member"} {
			var count int
			check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM "+stage5Identifier(name)).Scan(&count))
			if count != 0 {
				t.Fatal("升级伪造新业务凭据", name)
			}
		}
	}
	snap, err := s.PrepareVirtualSnapshot(ctx, []int64{e.ReleaseID})
	check(t, err)
	if snap.Stats().Recomputed == 0 || len(snap.Issues()) != 0 || !reflect.DeepEqual(stage5VirtualDigests(t, ctx, snap), e.Virtual) {
		t.Fatal("恢复后虚拟重建与旧版不一致")
	}
	check(t, s.Close())
	verifyUnchanged()
	t.Logf("N09_CROSS_VERSION_RESTORE_PASS mode=%s from=25 to=%d tables=%d virtual=%d legacy_db_unchanged=true backup_unchanged=true source_unchanged=true derived_rebuilt=true", mode, wantVersion, len(e.Tables), len(e.Virtual))
}

package archive

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sunxu/discavium/internal/cue"
)

type projectionTestEpoch struct {
	global, release int64
}

func readProjectionTestEpoch(t *testing.T, db metadataReader, id int64) (out projectionTestEpoch) {
	t.Helper()
	check(t, db.QueryRowContext(t.Context(), "SELECT generation,coalesce((SELECT generation FROM virtual_projection_release WHERE release_id=?),0) FROM virtual_projection_epoch WHERE singleton=1", id).Scan(&out.global, &out.release))
	return
}

func TestProjectionGenerationCoverage(t *testing.T) {
	ctx := t.Context()
	s, req, _, data, _, _ := cueAuthorizedFixture(t, cue.EncodingUTF8)
	var recursive int
	check(t, s.db.QueryRowContext(ctx, "PRAGMA recursive_triggers").Scan(&recursive))
	if recursive != 1 {
		t.Fatal("连接未启用REPLACE删除触发器")
	}
	tables := map[string]string{}
	for _, name := range strings.Fields("storage_location original_file content_version file_location scan_run location_binding archive archive_member file_verification file_move storage_rebind artist release_group recording archive_release_link audio_asset track_asset_link track_recording_link cover_image archive_collection_change archive_creation local_match_confirmation musicbrainz_created_identity cue_confirmation cue_confirmation_track") {
		tables[name] = "global"
	}
	for _, name := range strings.Fields("release disc release_track release_group_change release_artist_credit track_artist_credit metadata_change metadata_mode_change cover_change metadata_batch metadata_batch_item metadata_batch_parent tag_import tag_import_source musicbrainz_import musicbrainz_field_adoption musicbrainz_release_binding metadata_release_batch_member") {
		tables[name] = "release"
	}
	for _, name := range strings.Fields("schema_migrations virtual_track_attribute virtual_mount_reservation metadata_release_batch virtual_projection_epoch virtual_projection_release virtual_projection_manifest virtual_projection_record") {
		tables[name] = "excluded"
	}
	rows, err := s.db.QueryContext(ctx, "SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%'")
	check(t, err)
	count := 0
	for rows.Next() {
		var name string
		check(t, rows.Scan(&name))
		if tables[name] == "" {
			t.Fatal("未分类表", name)
		}
		count++
	}
	check(t, rows.Err())
	check(t, rows.Close())
	if count != len(tables) {
		t.Fatal("分类与实际Schema不一致", count, len(tables))
	}
	for name, kind := range tables {
		var n int
		check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master WHERE type='trigger' AND tbl_name=? AND name LIKE 'virtual_projection_%'", name).Scan(&n))
		if kind == "excluded" && n != 0 || kind != "excluded" && n != 3 {
			t.Fatal("触发器覆盖缺口", name, kind, n)
		}
	}
	exec := func(q string, args ...any) int64 {
		t.Helper()
		r, e := s.db.ExecContext(ctx, q, args...)
		check(t, e)
		id, e := r.LastInsertId()
		check(t, e)
		return id
	}
	a := exec("INSERT INTO release(title) VALUES('A')")
	b := exec("INSERT INTO release(title) VALUES('B')")
	c := exec("INSERT INTO release(title) VALUES('C')")
	da := exec("INSERT INTO disc(release_id,number) VALUES(?,1)", a)
	db := exec("INSERT INTO disc(release_id,number) VALUES(?,1)", b)
	ta := exec("INSERT INTO release_track(disc_id,number,title) VALUES(?,1,'track')", da)
	ea, eb, ec := readProjectionTestEpoch(t, s.db, a), readProjectionTestEpoch(t, s.db, b), readProjectionTestEpoch(t, s.db, c)
	check(t, s.SetMetadataFields(ctx, "release", a, MetadataFields{Genres: []string{"Folk"}}))
	na := readProjectionTestEpoch(t, s.db, a)
	if na.global != ea.global || na.release <= ea.release || readProjectionTestEpoch(t, s.db, b) != eb || readProjectionTestEpoch(t, s.db, c) != ec {
		t.Fatal("真实元数据编辑失效范围错误")
	}
	ea = na
	tx, err := s.db.BeginTx(ctx, nil)
	check(t, err)
	_, err = tx.ExecContext(ctx, "UPDATE release_track SET disc_id=? WHERE id=?", db, ta)
	check(t, err)
	if readProjectionTestEpoch(t, tx, a).release <= ea.release || readProjectionTestEpoch(t, tx, b).release <= eb.release {
		t.Fatal("跨发行归属未失效")
	}
	check(t, tx.Rollback())
	if readProjectionTestEpoch(t, s.db, a) != ea || readProjectionTestEpoch(t, s.db, b) != eb {
		t.Fatal("回滚泄漏失效")
	}
	exec("UPDATE release_track SET disc_id=? WHERE id=?", db, ta)
	if readProjectionTestEpoch(t, s.db, a).release <= ea.release || readProjectionTestEpoch(t, s.db, b).release <= eb.release || readProjectionTestEpoch(t, s.db, c) != ec {
		t.Fatal("跨发行失效错误")
	}
	// 批次头、项目、跨发行编组不应使无关发行失效。
	eb = readProjectionTestEpoch(t, s.db, b)
	hash := strings.Repeat("a", 64)
	batch := exec("INSERT INTO metadata_batch(release_id,request_key,request_hash,preview_token,request_json,confirmed_at) VALUES(?,'generation-batch-0001',?,?,'{}','now')", b, hash, hash)
	exec("INSERT INTO metadata_batch_item(batch_id,track_id) VALUES(?,?)", batch, ta)
	group := exec("INSERT INTO metadata_release_batch(request_key,request_hash,preview_token,request_json,confirmed_at) VALUES('generation-group-0001',?,?,'{}','now')", hash, hash)
	exec("INSERT INTO metadata_release_batch_member(release_batch_id,batch_id) VALUES(?,?)", group, batch)
	exec("UPDATE metadata_release_batch SET restored_at='now' WHERE id=?", group)
	if nb := readProjectionTestEpoch(t, s.db, b); nb.global != eb.global || nb.release <= eb.release || readProjectionTestEpoch(t, s.db, c) != ec {
		t.Fatal("批次记录错误扩大失效范围")
	}
	eb = readProjectionTestEpoch(t, s.db, b)
	check(t, s.SetMetadataMode(ctx, "track", ta, MetadataModeRequest{Field: "title", Mode: "cleared"}))
	_, err = s.SetCover(ctx, "track", ta, CoverRequest{Mode: "cleared"})
	check(t, err)
	if readProjectionTestEpoch(t, s.db, b).release <= eb.release || readProjectionTestEpoch(t, s.db, c) != ec {
		t.Fatal("真实模式或封面失效错误")
	}
	artist := exec("INSERT INTO artist(name) VALUES('artist')")
	ec = readProjectionTestEpoch(t, s.db, c)
	eb = readProjectionTestEpoch(t, s.db, b)
	exec("INSERT INTO track_artist_credit(track_id,artist_id,position,credited_name,join_phrase,confirmed_at) VALUES(?,?,1,'artist','','now')", ta, artist)
	if readProjectionTestEpoch(t, s.db, b).release <= eb.release || readProjectionTestEpoch(t, s.db, c) != ec {
		t.Fatal("署名失效错误")
	}
	exec("INSERT OR REPLACE INTO release_track(id,disc_id,number,title) VALUES(1000000,?,2,'replacement')", da)
	ea, eb, ec = readProjectionTestEpoch(t, s.db, a), readProjectionTestEpoch(t, s.db, b), readProjectionTestEpoch(t, s.db, c)
	exec("INSERT OR REPLACE INTO release_track(id,disc_id,number,title) VALUES(1000000,?,2,'replacement moved')", db)
	if readProjectionTestEpoch(t, s.db, a).release <= ea.release || readProjectionTestEpoch(t, s.db, b).release <= eb.release || readProjectionTestEpoch(t, s.db, c) != ec {
		t.Fatal("REPLACE失效错误")
	}
	ea, eb = readProjectionTestEpoch(t, s.db, a), readProjectionTestEpoch(t, s.db, b)
	exec("INSERT INTO virtual_mount_reservation(singleton,path,token,base_key,absent) VALUES(1,'test','token','key',1)")
	exec("DELETE FROM virtual_mount_reservation")
	exec("INSERT INTO virtual_track_attribute(track_id,content_version_id,dependency_hash,header_size,virtual_size,frame_offset,frame_bytes) VALUES(?,?,?,42,43,42,1)", ta, req.Audio.VersionID, hash)
	exec("DELETE FROM virtual_track_attribute WHERE track_id=?", ta)
	if readProjectionTestEpoch(t, s.db, a) != ea || readProjectionTestEpoch(t, s.db, b) != eb {
		t.Fatal("派生写或挂载预留改变业务代际")
	}
	check(t, s.EndMember(ctx, req.ArchiveID, req.Audio.MemberID))
	if readProjectionTestEpoch(t, s.db, a).global <= ea.global || readProjectionTestEpoch(t, s.db, b).global <= eb.global {
		t.Fatal("撤销来源未全局失效")
	}
	ea = readProjectionTestEpoch(t, s.db, a)
	check(t, s.Close())
	reopened, err := Open(ctx, data)
	check(t, err)
	defer reopened.Close()
	check(t, reopened.db.QueryRowContext(ctx, "PRAGMA recursive_triggers").Scan(&recursive))
	if recursive != 1 || readProjectionTestEpoch(t, reopened.db, a) != ea {
		t.Fatal("重启后配置或代际丢失")
	}
	t.Logf("PROJECTION_GENERATION_PASS tables=%d scoped=%d global=%d excluded=%d rollback=true old_new_release=true replace=true batch_local=true revoked=true derived_write_neutral=true restart=true", count, 18, 25, 8)
}

func TestProjectionGenerationUpgrade33(t *testing.T) {
	ctx := t.Context()
	data := t.TempDir()
	// 使用已冻结的前33项迁移生成旧库，不修改旧迁移文本。
	db, err := sql.Open("sqlite", backupURI(filepath.Join(data, "discavium.db"), "rwc"))
	check(t, err)
	defer db.Close()
	_, err = db.ExecContext(ctx, "CREATE TABLE schema_migrations(version INTEGER PRIMARY KEY, checksum TEXT NOT NULL)")
	check(t, err)
	for i, script := range schemaMigrations()[:33] {
		_, err = db.ExecContext(ctx, script)
		check(t, err)
		sum := sha256.Sum256([]byte(script))
		_, err = db.ExecContext(ctx, "INSERT INTO schema_migrations VALUES(?,?)", i+1, hex.EncodeToString(sum[:]))
		check(t, err)
	}
	_, err = db.ExecContext(ctx, "INSERT INTO release(id,title) VALUES(1,'old')")
	check(t, err)
	check(t, db.Close())
	s, err := Open(ctx, data)
	check(t, err)
	defer s.Close()
	var title string
	var version int
	check(t, s.db.QueryRowContext(ctx, "SELECT title FROM release WHERE id=1").Scan(&title))
	check(t, s.db.QueryRowContext(ctx, "SELECT max(version) FROM schema_migrations").Scan(&version))
	if title != "old" || version != len(schemaMigrations()) || readProjectionTestEpoch(t, s.db, 1) != (projectionTestEpoch{1, 0}) {
		t.Fatal("Schema33升级或原业务状态错误", title, version)
	}
	t.Logf("PROJECTION_GENERATION_UPGRADE_PASS old_schema=33 new_schema=%d old_business=true", version)
}

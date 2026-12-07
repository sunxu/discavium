package archive

import (
	"errors"
	"strings"
	"testing"
)

func TestExternalConfirmationContract(t *testing.T) {
	ctx := t.Context()
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	r, err := s.CreateRelease(ctx, Release{Title: "Synthetic"})
	check(t, err)
	other, err := s.CreateRelease(ctx, Release{Title: "Other"})
	check(t, err)
	artist, err := s.CreateArtist(ctx, Artist{Name: "Same"})
	check(t, err)
	var legacy int
	check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master WHERE type='table' AND name IN ('musicbrainz_import','musicbrainz_field_adoption','musicbrainz_release_binding','musicbrainz_created_identity')").Scan(&legacy))
	if legacy != 0 {
		t.Fatal("仍存在来源专用表", legacy)
	}
	before := readProjectionTestEpoch(t, s.db, r.ID)
	otherBefore := readProjectionTestEpoch(t, s.db, other.ID)
	tx, err := s.db.BeginTx(ctx, nil)
	check(t, err)
	defer tx.Rollback()
	hash := strings.Repeat("a", 64)
	mbid := "11111111-1111-4111-8111-111111111111"
	_, err = insertExternalConfirmation(ctx, tx, "musicbrainz", "bind", "synthetic-mb-binding", hash, mbid, r.ID, "{}", "fixture")
	check(t, err)
	if _, err = insertExternalConfirmation(ctx, tx, "discogs", "bind", "synthetic-discogs-denied", hash, "42", r.ID, "{}", "fixture"); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("未授权来源可通过正式写入口", err)
	}
	if _, _, _, err = readExternalConfirmation(ctx, tx, "musicbrainz", "adopt", "synthetic-mb-binding"); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("跨操作请求键未拒绝", err)
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO external_identity(namespace,object_type,external_id,release_id,request_key,operation) VALUES('musicbrainz','release',?,?,?,'bind')", mbid, r.ID, "synthetic-mb-binding")
	check(t, err)
	if got := readProjectionTestEpoch(t, tx, r.ID); got.global != before.global || got.release <= before.release || readProjectionTestEpoch(t, tx, other.ID) != otherBefore {
		t.Fatal("精确绑定未保持发行级失效", got, before)
	}
	// 仅隔离事务中的合成 DDL 约束实验，不产生真实 Discogs 管理资料。
	_, err = tx.ExecContext(ctx, "INSERT INTO external_confirmation(request_key,request_hash,namespace,operation,external_release_id,release_id,license,receipt_json,confirmed_at) VALUES(?,?,'discogs','import','42',?,'CC0-1.0','{}','fixture')", "synthetic-discogs", hash, r.ID)
	check(t, err)
	_, err = tx.ExecContext(ctx, "INSERT INTO external_identity(namespace,object_type,external_id,release_id,request_key,operation) VALUES('discogs','release','42',?,'synthetic-discogs','import')", r.ID)
	check(t, err)
	_, err = tx.ExecContext(ctx, "INSERT INTO external_identity(namespace,object_type,external_id,artist_id,request_key,operation) VALUES('discogs','artist','42',?,'synthetic-discogs','import')", artist.ID)
	check(t, err)
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{"INSERT INTO external_identity(namespace,object_type,external_id,release_id,request_key,operation) VALUES('discogs','release','42',?,'synthetic-discogs','import')", []any{other.ID}},
		{"INSERT INTO external_identity(namespace,object_type,external_id,artist_id,request_key,operation) VALUES('discogs','artist','042',?,'synthetic-discogs','import')", []any{artist.ID}},
		{"INSERT INTO external_identity(namespace,object_type,external_id,artist_id,request_key,operation) VALUES('discogs','artist','43',?,'synthetic-mb-binding','import')", []any{artist.ID}},
		{"UPDATE external_identity SET ended_at='fixture' WHERE namespace='discogs' AND object_type='release'", nil},
	} {
		if _, err = tx.ExecContext(ctx, q.sql, q.args...); err == nil {
			t.Fatal("错误类型、来源、目标或活动关系通过", q.sql)
		}
	}
	if got := readProjectionTestEpoch(t, tx, r.ID); got.global <= before.global || got.release <= before.release {
		t.Fatal("统一表未保护投影代际", got, before)
	}
	check(t, tx.Rollback())
	if got := readProjectionTestEpoch(t, s.db, r.ID); got != before {
		t.Fatal("回滚泄漏投影代际", got, before)
	}
	for _, table := range []string{"external_confirmation", "external_identity"} {
		var count int
		check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&count))
		if count != 0 {
			t.Fatal("隔离实验留下事实", table, count)
		}
	}
	t.Log("V050_EXTERNAL_PERSISTENCE_PASS unified=true namespace_scope=true operation_conflict=true discogs_write_denied=true projection_rollback=true")
}

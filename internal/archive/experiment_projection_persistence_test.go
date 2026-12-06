package archive

import (
	"database/sql"
	"reflect"
	"testing"
	"time"
)

// 隔离试验：完整发行版标记与文件投影同事务提交。
// 这里只验证全部可用的夹具；正式实现必须将不可用单元排除出复用快路径。
func experimentProjectionPersistence(t *testing.T, s *Store, releases []int64, snapshot *VirtualSnapshot) {
	t.Helper()
	ctx := t.Context()
	_, err := s.db.ExecContext(ctx, `CREATE TABLE experiment_projection_ready (
 release_id INTEGER PRIMARY KEY, global_generation INTEGER NOT NULL, release_generation INTEGER NOT NULL,
 naming TEXT NOT NULL, output_rule INTEGER NOT NULL, file_count INTEGER NOT NULL);
 CREATE TABLE experiment_projection_file (
 release_id INTEGER NOT NULL, track_id INTEGER NOT NULL, confirmation_id INTEGER NOT NULL,
 payload BLOB NOT NULL, digest BLOB NOT NULL, PRIMARY KEY(track_id,confirmation_id));
 CREATE INDEX experiment_projection_file_release ON experiment_projection_file(release_id,track_id,confirmation_id);`)
	check(t, err)
	epochs := make(map[int64]projectionTestEpoch)
	for _, id := range releases {
		epochs[id] = readProjectionTestEpoch(t, s.db, id)
	}
	check(t, snapshot.Validate(ctx))
	groups := make(map[int64][]frozenVirtualTrack)
	for _, entry := range snapshot.entries {
		var id int64
		check(t, s.db.QueryRowContext(ctx, "SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=?", entry.file.TrackID).Scan(&id))
		groups[id] = append(groups[id], entry)
	}
	save := func(id int64, epoch projectionTestEpoch, entries []frozenVirtualTrack) bool {
		t.Helper()
		tx, err := s.db.BeginTx(ctx, nil)
		check(t, err)
		defer tx.Rollback()
		if readProjectionTestEpoch(t, tx, id) != epoch {
			return false
		}
		_, err = tx.ExecContext(ctx, "DELETE FROM experiment_projection_file WHERE release_id=?", id)
		check(t, err)
		for _, entry := range entries {
			// 00轨游标是最终快照局部属性，不能进入持久记录。
			entry.file.CursorID = 0
			raw, digest, err := experimentEncodeFrozen(entry, s.virtualConfig.Naming)
			check(t, err)
			_, err = tx.ExecContext(ctx, "INSERT INTO experiment_projection_file VALUES(?,?,?,?,?)", id, entry.file.TrackID, entry.file.HTOAConfirmationID, raw, digest[:])
			check(t, err)
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO experiment_projection_ready VALUES(?,?,?,?,?,?) ON CONFLICT(release_id) DO UPDATE SET global_generation=excluded.global_generation,release_generation=excluded.release_generation,naming=excluded.naming,output_rule=excluded.output_rule,file_count=excluded.file_count", id, epoch.global, epoch.release, s.virtualConfig.Naming, VirtualOutputVersion, len(entries))
		check(t, err)
		check(t, tx.Commit())
		return true
	}
	start := time.Now()
	for _, id := range releases {
		if len(groups[id]) == 0 || !save(id, epochs[id], groups[id]) {
			t.Fatal("初始投影未提交", id)
		}
	}
	saveMS := time.Since(start).Milliseconds()
	load := func(db *sql.DB) map[int64][]frozenVirtualTrack {
		t.Helper()
		tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
		check(t, err)
		defer tx.Rollback()
		rows, err := tx.QueryContext(ctx, `SELECT r.release_id,r.file_count,f.track_id,f.confirmation_id,f.payload,f.digest
 FROM experiment_projection_ready r JOIN experiment_projection_file f ON f.release_id=r.release_id
 JOIN virtual_projection_epoch g ON g.singleton=1
 LEFT JOIN virtual_projection_release e ON e.release_id=r.release_id
 WHERE r.global_generation=g.generation AND r.release_generation=coalesce(e.generation,0)
 AND r.naming=? AND r.output_rule=? ORDER BY r.release_id,f.track_id,f.confirmation_id`, s.virtualConfig.Naming, VirtualOutputVersion)
		check(t, err)
		out := make(map[int64][]frozenVirtualTrack)
		counts := make(map[int64]int)
		for rows.Next() {
			var id, track, confirmation int64
			var count int
			var raw, hash []byte
			check(t, rows.Scan(&id, &count, &track, &confirmation, &raw, &hash))
			if len(hash) != 32 {
				t.Fatal("损坏摘要")
			}
			var digest [32]byte
			copy(digest[:], hash)
			entry, err := experimentDecodeFrozen(raw, digest, s.virtualConfig.Naming)
			check(t, err)
			if entry.file.TrackID != track || entry.file.HTOAConfirmationID != confirmation || entry.file.CursorID != 0 {
				t.Fatal("持久键不一致")
			}
			out[id] = append(out[id], entry)
			counts[id] = count
		}
		check(t, rows.Err())
		check(t, rows.Close())
		check(t, tx.Commit())
		for id, entries := range out {
			if len(entries) != counts[id] {
				t.Fatal("不完整发行投影")
			}
		}
		return out
	}
	reopened, err := OpenConfigured(ctx, s.dataDir, s.virtualConfig)
	check(t, err)
	defer reopened.Close()
	start = time.Now()
	all := load(reopened.db)
	loadMS := time.Since(start).Milliseconds()
	if len(all) != len(releases) {
		t.Fatal("重开数据库后投影未全部命中")
	}
	for _, entries := range all {
		for _, e := range entries {
			want := snapshot.entries[e.file.Path]
			want.file.CursorID = 0
			if !reflect.DeepEqual(e, want) {
				t.Fatal("冻结投影不同", e.file.Path)
			}
		}
	}
	id := releases[0]
	r, err := s.Release(ctx, id)
	check(t, err)
	r.Title += " changed"
	check(t, s.UpdateRelease(ctx, r))
	if save(id, epochs[id], groups[id]) {
		t.Fatal("陈旧计算覆盖新业务")
	}
	partial := load(reopened.db)
	if len(partial) != len(releases)-1 || partial[id] != nil {
		t.Fatal("增量范围错误", len(partial), len(releases))
	}
	epoch := readProjectionTestEpoch(t, s.db, id)
	next, err := s.PrepareVirtualSnapshot(ctx, []int64{id})
	check(t, err)
	var changed []frozenVirtualTrack
	for _, e := range next.entries {
		changed = append(changed, e)
	}
	if !save(id, epoch, changed) || len(load(reopened.db)) != len(releases) {
		t.Fatal("变更发行未重新准备")
	}
	// 恢复测试夹具的原始业务标题，让后续原有资源和快照验收继续进行。
	r.Title = r.Title[:len(r.Title)-len(" changed")]
	check(t, s.UpdateRelease(ctx, r))
	// 来源等全局代际变化必须拒绝所有旧投影。
	_, err = s.db.ExecContext(ctx, "UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1")
	check(t, err)
	if len(load(reopened.db)) != 0 {
		t.Fatal("全局代际失效未生效")
	}
	t.Logf("PROJECTION_PERSISTENCE_EXPERIMENT_PASS releases=%d tracks=%d save_ms=%d batch_load_ms=%d unchanged_releases=%d stale_rejected=true restart_read=true exact_frozen=true global_invalidated=true", len(releases), len(snapshot.entries), saveMS, loadMS, len(releases)-1)
}

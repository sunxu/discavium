package archive

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"
)

// 仅验证批量读取、完整集合与代际在同一读事务中的行为。
// 不进行现场源检查，不替代 PrepareVirtualSnapshot 或 Validate。
type projectionBatchProbe struct {
	generation projectionGeneration
	count      int
	hit        bool
	reusable   bool
	records    []projectionRecord
}

func readProjectionBatchProbe(ctx context.Context, s *Store, releaseIDs []int64) (map[int64]*projectionBatchProbe, error) {
	ids, err := normalizeVirtualReleases(releaseIDs, MaxVirtualSnapshotReleases)
	if err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	out := make(map[int64]*projectionBatchProbe, len(ids))
	total := 0
	const batchSize = 256
	for start := 0; start < len(ids); start += batchSize {
		batch := ids[start:min(start+batchSize, len(ids))]
		raw, err := json.Marshal(batch)
		if err != nil {
			return nil, err
		}
		rows, err := tx.QueryContext(ctx, `WITH selected AS (SELECT value AS id FROM json_each(?))
 SELECT r.id,e.generation,coalesce(g.generation,0),m.track_count,
 CASE WHEN m.release_id IS NOT NULL THEN (SELECT count(*) FROM virtual_projection_record p WHERE p.release_id=r.id) END
 FROM selected x JOIN release r ON r.id=x.id CROSS JOIN virtual_projection_epoch e
 LEFT JOIN virtual_projection_release g ON g.release_id=r.id
 LEFT JOIN virtual_projection_manifest m ON m.release_id=r.id AND m.global_generation=e.generation
 AND m.release_generation=coalesce(g.generation,0) AND m.format_version=? AND m.output_version=? AND m.naming=?
 WHERE e.singleton=1 ORDER BY r.id`, string(raw), frozenProjectionVersion, VirtualOutputVersion, s.virtualConfig.Naming)
		if err != nil {
			return nil, err
		}
		var valid []int64
		n := 0
		for rows.Next() {
			var id int64
			var item projectionBatchProbe
			var count, actual sql.NullInt64
			if err := rows.Scan(&id, &item.generation.global, &item.generation.release, &count, &actual); err != nil {
				rows.Close()
				return nil, err
			}
			if n >= len(batch) || id != batch[n] {
				rows.Close()
				return nil, sql.ErrNoRows
			}
			n++
			if count.Valid {
				if !actual.Valid || count.Int64 != actual.Int64 || count.Int64 < 0 || count.Int64 > int64(MaxVirtualSnapshotTracks-total) {
					rows.Close()
					return nil, ErrReleaseConflict
				}
				item.count = int(count.Int64)
				item.hit, item.reusable = true, true
				valid = append(valid, id)
				total += item.count
			}
			out[id] = &item
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
		if n != len(batch) {
			return nil, sql.ErrNoRows
		}
		if len(valid) == 0 {
			continue
		}
		raw, err = json.Marshal(valid)
		if err != nil {
			return nil, err
		}
		rows, err = tx.QueryContext(ctx, `WITH selected AS (SELECT value AS id FROM json_each(?))
 SELECT d.release_id,t.id,CASE WHEN length(p.payload) BETWEEN 1 AND ? THEN p.payload END,p.digest
 FROM selected x JOIN disc d ON d.release_id=x.id JOIN release_track t ON t.disc_id=d.id
 LEFT JOIN virtual_projection_record p ON p.release_id=d.release_id AND p.track_id=t.id
 ORDER BY d.release_id,t.id`, string(raw), maxProjectionRecordBytes)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var releaseID, trackID int64
			var payload, hash []byte
			if err := rows.Scan(&releaseID, &trackID, &payload, &hash); err != nil {
				rows.Close()
				return nil, err
			}
			item := out[releaseID]
			if item == nil || !item.hit || len(item.records) >= item.count || len(hash) != 32 {
				rows.Close()
				return nil, ErrReleaseConflict
			}
			var digest [32]byte
			copy(digest[:], hash)
			r, err := decodeProjectionRecord(payload, digest, s.virtualConfig.Naming)
			if err != nil || r.state.TrackID != trackID {
				rows.Close()
				return nil, ErrReleaseConflict
			}
			if r.issue != "" {
				item.reusable = false
			}
			item.records = append(item.records, r)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
		for _, id := range valid {
			if len(out[id].records) != out[id].count {
				return nil, ErrReleaseConflict
			}
		}
	}
	// 同一快照总输出容量包括 HTOA，不按每个发行版分别放宽。
	files := 0
	for _, item := range out {
		for _, r := range item.records {
			files++
			if r.hidden != nil {
				files++
			}
			if files > MaxVirtualSnapshotTracks {
				return nil, ErrInvalidReleaseData
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return out, nil
}

func checkProjectionBatchProbe(t *testing.T, s *Store, releaseIDs []int64) {
	t.Helper()
	ctx := t.Context()
	start := time.Now()
	expected := make(map[int64][]projectionRecord, len(releaseIDs))
	for _, id := range releaseIDs {
		records, hit, err := s.loadReleaseProjection(ctx, id)
		check(t, err)
		if !hit {
			t.Fatal("缺失已写入投影")
		}
		expected[id] = records
	}
	single := time.Since(start)
	start = time.Now()
	batch, err := readProjectionBatchProbe(ctx, s, releaseIDs)
	check(t, err)
	batched := time.Since(start)
	tracks := 0
	for id, want := range expected {
		if item := batch[id]; item == nil || !item.hit || !item.reusable || !reflect.DeepEqual(want, item.records) {
			t.Fatal("批量读取不等价", id)
		}
		tracks += len(want)
	}
	// 仅在隔离夹具执行；模拟一个发行版的代际变化后，其余仍命中。
	id := releaseIDs[0]
	_, err = s.db.ExecContext(ctx, "UPDATE release SET title=title||' changed' WHERE id=?", id)
	check(t, err)
	batch, err = readProjectionBatchProbe(ctx, s, releaseIDs)
	check(t, err)
	for _, other := range releaseIDs {
		if batch[other].hit != (other != id) {
			t.Fatal("增量失效范围错误", other)
		}
	}
	// 恢复原标题仍是新代际：不得命中旧投影。
	_, err = s.db.ExecContext(ctx, "UPDATE release SET title=substr(title,1,length(title)-8) WHERE id=?", id)
	check(t, err)
	if len(releaseIDs) > 1 {
		_, err = s.db.ExecContext(ctx, "UPDATE virtual_projection_record SET digest=zeroblob(32) WHERE release_id=?", releaseIDs[1])
		check(t, err)
		if _, err := readProjectionBatchProbe(ctx, s, releaseIDs); !errors.Is(err, ErrReleaseConflict) {
			t.Fatal("损坏未拒绝", err)
		}
	}
	t.Logf("PROJECTION_BATCH_PROBE_PASS releases=%d tracks=%d single_ms=%.3f batch_ms=%.3f local_invalidation=true corrupt_rejected=true exact_records=true", len(releaseIDs), tracks, float64(single.Microseconds())/1000, float64(batched.Microseconds())/1000)
}

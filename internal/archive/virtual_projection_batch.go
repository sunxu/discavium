package archive

import (
	"context"
	"database/sql"
	"encoding/json"
)

// 批量加载同一读事务中的当前代际、完整曲目集合和冻结记录。
// hit 仅表示存储命中；reusable=false 的临时不可用记录必须重新准备。
// 不能证明外部原件未变化，不替代现场检查及发布前校验。
type releaseProjectionBatch struct {
	generation projectionGeneration
	count      int
	hit        bool
	reusable   bool
	records    []projectionRecord
}

func (s *Store) loadReleaseProjections(ctx context.Context, releaseIDs []int64) (map[int64]*releaseProjectionBatch, error) {
	ids, err := normalizeVirtualReleases(releaseIDs, MaxVirtualSnapshotReleases)
	if err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	out := make(map[int64]*releaseProjectionBatch, len(ids))
	total := 0
	const batchSize = 256
	for start := 0; start < len(ids); start += batchSize {
		batch := ids[start:min(start+batchSize, len(ids))]
		valid, err := s.readProjectionHeaderBatch(ctx, tx, batch, out, &total)
		if err != nil {
			return nil, err
		}
		if len(valid) == 0 {
			continue
		}
		for _, id := range valid {
			out[id].records = make([]projectionRecord, 0, out[id].count)
		}
		raw, err := json.Marshal(valid)
		if err != nil {
			return nil, err
		}
		rows, err := tx.QueryContext(ctx, `WITH selected AS (SELECT value AS id FROM json_each(?))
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
	files := total
	for _, item := range out {
		for _, r := range item.records {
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

// 进度只读取清单头与行数，不解码或保存冻结正文；完整发布仍走原有加载校验。
func (s *Store) readProjectionHeaderBatch(ctx context.Context, tx *sql.Tx, batch []int64, out map[int64]*releaseProjectionBatch, total *int) ([]int64, error) {
	raw, err := json.Marshal(batch)
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `WITH selected AS (SELECT value AS id FROM json_each(?))
 SELECT r.id,e.generation,coalesce(g.generation,0),m.track_count,
 (SELECT count(*) FROM disc d JOIN release_track t ON t.disc_id=d.id WHERE d.release_id=r.id),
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
		var item releaseProjectionBatch
		var count, actual sql.NullInt64
		var current int64
		if err := rows.Scan(&id, &item.generation.global, &item.generation.release, &count, &current, &actual); err != nil {
			rows.Close()
			return nil, err
		}
		if n >= len(batch) || id != batch[n] {
			rows.Close()
			return nil, sql.ErrNoRows
		}
		n++
		remaining := MaxVirtualSnapshotTracks - *total
		if current < 0 || current > int64(remaining) {
			rows.Close()
			return nil, ErrInvalidReleaseData
		}
		*total += int(current)
		item.count = int(current)
		if count.Valid {
			if !actual.Valid || count.Int64 != actual.Int64 || count.Int64 != current {
				rows.Close()
				return nil, ErrReleaseConflict
			}
			item.hit, item.reusable = true, true
			valid = append(valid, id)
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
	return valid, nil
}

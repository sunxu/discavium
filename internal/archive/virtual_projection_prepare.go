package archive

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/sunxu/discavium/internal/flac"
)

// 冻结命中只核查当前源，不重新生成标签、布局或完整业务计划。
// 仍保留完整CUE/帧证据及既有资源限制；不能替代发布前管理一致性核查。
func (s *Store) verifyProjectionSite(ctx context.Context, resources *virtualResources, entry frozenVirtualTrack) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if entry.composite != nil {
		l, err := s.acquireComposite(ctx, resources, entry)
		if err != nil {
			return err
		}
		defer l.close()
		if !l.stable() {
			return ErrReleaseConflict
		}
		return s.checkCompositeCUE(entry.composite)
	}
	obs, err := s.openFixedObservation(entry.observation)
	if err != nil {
		return errVirtualSiteUnavailable
	}
	defer obs.close()
	if entry.cue != nil {
		m, err := flac.Parse(obs.file, obs.source.size)
		if err != nil {
			return ErrReleaseConflict
		}
		hash, err := metadataHash(m)
		if err != nil || hash != entry.metadataHash {
			return ErrReleaseConflict
		}
		if err := s.checkVirtualCUE(entry.cue); err != nil {
			return err
		}
		idx, drop, err := resources.acquireFrameIndex(ctx, obs)
		if err != nil {
			return err
		}
		defer drop()
		if !entry.cue.matchesIndex(idx) {
			return ErrReleaseConflict
		}
	}
	if !virtualObservationStable(obs) {
		return ErrReleaseConflict
	}
	return nil
}

type projectionPreparationStats struct {
	ReusedReleases  int
	RebuiltReleases int
}

// prepareProjectedSnapshot 是正式增量准备的内部实现。
// 同一准备槽覆盖加载、现场核查、冷准备、原子写入、组装和最后代际检查。
func (s *Store) prepareProjectedSnapshot(ctx context.Context, releaseIDs []int64) (*VirtualSnapshot, projectionPreparationStats, error) {
	var stats projectionPreparationStats
	started := time.Now()
	var loadTime, siteTime, coldTime, persistTime, assemblyTime, guardTime time.Duration
	if err := ctx.Err(); err != nil {
		return nil, stats, err
	}
	select {
	case s.prepareSlot <- struct{}{}:
		defer func() { <-s.prepareSlot }()
	default:
		return nil, stats, ErrVirtualPreparationBusy
	}
	releases, err := normalizeVirtualReleases(releaseIDs, MaxVirtualSnapshotReleases)
	if err != nil {
		return nil, stats, err
	}
	phase := time.Now()
	batch, err := s.loadReleaseProjections(ctx, releases)
	loadTime = time.Since(phase)
	phase = time.Now()
	if err != nil {
		return nil, stats, err
	}
	records := make(map[int64][]projectionRecord, len(releases))
	resources := newVirtualResources(s.virtualConfig)
	var misses []int64
	for _, id := range releases {
		if err := ctx.Err(); err != nil {
			return nil, stats, err
		}
		item := batch[id]
		usable := item.hit && item.reusable
		if usable {
			for _, r := range item.records {
				for _, f := range []*frozenVirtualTrack{r.normal, r.hidden} {
					if f != nil {
						if err := s.verifyProjectionSite(ctx, resources, *f); err != nil {
							if virtualReason(err) == "" {
								return nil, stats, err
							}
							usable = false
							break
						}
					}
				}
				if !usable {
					break
				}
			}
		}
		if usable {
			records[id] = item.records
			stats.ReusedReleases++
		} else {
			misses = append(misses, id)
			// 不保留已确认不可复用的冻结记录。
			item.records = nil
		}
	}
	if r := resources.stats(); r.ActiveHandles != 0 || r.HeaderBytes != 0 || r.IndexReservedBytes != 0 {
		return nil, stats, ErrReleaseConflict
	}
	siteTime = time.Since(phase)
	// 共享一次旧批量准备，不为每个冷发行版重新建立资源及父级读取流程。
	var coldStats VirtualSnapshotStats
	if len(misses) != 0 {
		phase = time.Now()
		cold, err := s.prepareVirtualSnapshotLocked(ctx, misses, MaxVirtualSnapshotReleases, MaxVirtualSnapshotTracks)
		if err != nil {
			return nil, stats, err
		}
		coldStats = cold.stats
		rr, err := projectionRecordsForSnapshot(cold)
		if err != nil {
			return nil, stats, err
		}
		coldTime = time.Since(phase)
		phase = time.Now()
		offset := 0
		for _, id := range misses {
			item := batch[id]
			if item.count > len(rr)-offset {
				return nil, stats, ErrReleaseConflict
			}
			records[id] = rr[offset : offset+item.count]
			offset += item.count
		}
		if offset != len(rr) {
			return nil, stats, ErrReleaseConflict
		}
		if os.Getenv("DISCAVIUM_PROBE_BATCH_COMMIT") == "1" {
			for start := 0; start < len(misses); {
				end, tracks := start, 0
				for end < len(misses) && end-start < 128 {
					n := len(records[misses[end]])
					if end > start && tracks+n > 1024 {
						break
					}
					tracks += n
					end++
				}
				if err := s.replaceProjectionBatchProbe(ctx, misses[start:end], batch, records); err != nil {
					return nil, stats, err
				}
				stats.RebuiltReleases += end - start
				start = end
			}
		} else {
			for _, id := range misses {
				if err := s.replaceReleaseProjection(ctx, id, batch[id].generation, records[id]); err != nil {
					return nil, stats, err
				}
				stats.RebuiltReleases++
			}
		}
		persistTime = time.Since(phase)
	}
	phase = time.Now()
	v, err := s.assembleReleaseProjections(releases, records, MaxVirtualSnapshotTracks)
	if err != nil {
		return nil, stats, err
	}
	// 保留既有属性统计含义；发行版级重建单独计数。
	v.stats.Recomputed = coldStats.Recomputed
	v.stats.Reused = v.stats.Ready - coldStats.Ready + coldStats.Reused
	// 只冻结轻量代际，不持有批量记录、旧布局或源句柄。
	v.projection = &projectionPublication{naming: s.virtualConfig.Naming, rule: VirtualOutputVersion, stamps: projectionStamps(batch)}
	assemblyTime = time.Since(phase)
	phase = time.Now()
	if err := v.Validate(ctx); err != nil {
		return nil, stats, err
	}
	guardTime = time.Since(phase)
	fmt.Printf("PROJECTION_PHASE_PROFILE releases=%d rebuilt=%d batch=%s load_ms=%d site_ms=%d cold_ms=%d persist_ms=%d assembly_ms=%d guard_ms=%d total_ms=%d\\n", len(releases), stats.RebuiltReleases, os.Getenv("DISCAVIUM_PROBE_BATCH_COMMIT"), loadTime.Milliseconds(), siteTime.Milliseconds(), coldTime.Milliseconds(), persistTime.Milliseconds(), assemblyTime.Milliseconds(), guardTime.Milliseconds(), time.Since(started).Milliseconds())
	return v, stats, nil
}

// 单一短读事务核对所有初始代际和完整曲目数量，不再次读取投影正文。
// 完整Validate仍保留为非投影快照门槛及等价验收真值。
func (s *Store) validatePreparedProjectionGenerations(ctx context.Context, releases []int64, expected map[int64]projectionStamp) error {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	const batchSize = 256
	for start := 0; start < len(releases); start += batchSize {
		ids := releases[start:min(start+batchSize, len(releases))]
		raw, err := json.Marshal(ids)
		if err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `WITH selected AS (SELECT value AS id FROM json_each(?))
 SELECT r.id,e.generation,coalesce(g.generation,0),
 (SELECT count(*) FROM disc d JOIN release_track t ON t.disc_id=d.id WHERE d.release_id=r.id)
 FROM selected x JOIN release r ON r.id=x.id CROSS JOIN virtual_projection_epoch e
 LEFT JOIN virtual_projection_release g ON g.release_id=r.id
 WHERE e.singleton=1 ORDER BY r.id`, string(raw))
		if err != nil {
			return err
		}
		n := 0
		for rows.Next() {
			var id int64
			var generation projectionGeneration
			var count int
			if err := rows.Scan(&id, &generation.global, &generation.release, &count); err != nil {
				rows.Close()
				return err
			}
			item, ok := expected[id]
			if n >= len(ids) || id != ids[n] || !ok || item.generation != generation || item.count != count {
				rows.Close()
				return ErrReleaseConflict
			}
			n++
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		if n != len(ids) {
			return ErrReleaseConflict
		}
	}
	return tx.Commit()
}

// 仅保存发布核查需要的冻结标记。外部原件仍由准备现场及 Open/ReadAt 独立保护。
type projectionStamp struct {
	generation projectionGeneration
	count      int
}

type projectionPublication struct {
	naming string
	rule   int
	stamps map[int64]projectionStamp
}

func projectionStamps(batch map[int64]*releaseProjectionBatch) map[int64]projectionStamp {
	stamps := make(map[int64]projectionStamp, len(batch))
	for id, item := range batch {
		stamps[id] = projectionStamp{generation: item.generation, count: item.count}
	}
	return stamps
}

// PrepareMountSnapshot 统一预览、挂载、刷新及待刷新检查的准备入口。
func (s *Store) PrepareMountSnapshot(ctx context.Context, releaseIDs []int64) (*VirtualSnapshot, error) {
	v, _, err := s.prepareProjectedSnapshot(ctx, releaseIDs)
	return v, err
}

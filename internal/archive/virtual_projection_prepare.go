package archive

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/sunxu/discavium/internal/flac"
)

// 冻结命中只核查当前源，不重新生成标签、布局或完整业务计划。
// 仍保留完整CUE/帧证据及既有资源限制；不能替代发布前管理一致性核查。
func (s *Store) verifyProjectionSite(ctx context.Context, resources *virtualResources, entry frozenVirtualTrack) error {
	resources.mu.Lock()
	resources.work.FrozenSiteChecks++
	resources.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if entry.file.isPCM() {
		return s.verifyPCMProjectionSite(ctx, resources, entry)
	}
	if len(entry.frameChanges) > 0 {
		// 对已验证源复用帧证据；仍检查根、固定身份、头部、CUE 正文及变化观察。
		// 完整索引及逐帧内容校验继续保留在实际读取路径。
		unchanged, err := s.verifyFrameChangeWitness(ctx, resources, entry)
		if err != nil {
			return err
		}
		if unchanged {
			return nil
		}
		// 已有观察变化不能沿用旧记录；完整冷准备重新验证并保存新证据。
		return ErrReleaseConflict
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
	if entry.file.isRaw() {
		return verifyRawSite(obs, entry)
	}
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
	Work            VirtualPreparationWork
}

// prepareProjectedSnapshot 是正式增量准备的内部实现。
// 同一准备槽覆盖加载、现场核查、冷准备、原子写入、组装和最后代际检查。
func (s *Store) prepareProjectedSnapshot(ctx context.Context, releaseIDs []int64) (*VirtualSnapshot, projectionPreparationStats, error) {
	var stats projectionPreparationStats
	if err := ctx.Err(); err != nil {
		return nil, stats, err
	}
	select {
	case s.prepareSlot <- struct{}{}:
		defer func() { <-s.prepareSlot }()
	default:
		return nil, stats, ErrVirtualPreparationBusy
	}
	return s.prepareProjectedSnapshotLocked(ctx, releaseIDs)
}

// 调用方持有唯一准备槽；保存配置的正式准备可在同一槽内完成选版、音频和命名。
func (s *Store) prepareProjectedSnapshotLocked(ctx context.Context, releaseIDs []int64) (*VirtualSnapshot, projectionPreparationStats, error) {
	var stats projectionPreparationStats
	releases, err := normalizeVirtualReleases(releaseIDs, MaxVirtualSnapshotReleases)
	if err != nil {
		return nil, stats, err
	}
	batch, err := s.loadReleaseProjections(ctx, releases)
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
	stats.Work.add(resources.preparationWork())
	if r := resources.stats(); r.ActiveHandles != 0 || r.HeaderBytes != 0 || r.IndexReservedBytes != 0 {
		return nil, stats, ErrReleaseConflict
	}
	// 冷准备按完整发行版分批；不再等全部失效发行准备完毕才提交。
	// 每批仍走旧完整准备和完整Validate，不降低原件或业务校验。
	var coldStats VirtualSnapshotStats
	for start := 0; start < len(misses); {
		if err := ctx.Err(); err != nil {
			return nil, stats, err
		}
		end := projectionColdBatchEnd(misses, start, batch)
		chunk := misses[start:end]
		cs, err := s.prepareAndStoreProjectionChunk(ctx, chunk, batch, records, &stats.Work)
		if err != nil {
			return nil, stats, err
		}
		coldStats.Ready += cs.Ready
		coldStats.Reused += cs.Reused
		coldStats.Recomputed += cs.Recomputed
		stats.RebuiltReleases += len(chunk)
		start = end
	}
	v, err := s.assembleReleaseProjections(releases, records, MaxVirtualSnapshotTracks)
	if err != nil {
		return nil, stats, err
	}
	// 保留既有属性统计含义；发行版级重建单独计数。
	v.stats.Recomputed = coldStats.Recomputed
	v.stats.Reused = v.stats.Ready - coldStats.Ready + coldStats.Reused
	// 只冻结轻量代际，不持有批量记录、旧布局或源句柄。
	v.projection = &projectionPublication{naming: s.virtualConfig.Naming, rule: VirtualOutputVersion, stamps: projectionStamps(batch)}
	if err := v.Validate(ctx); err != nil {
		return nil, stats, err
	}
	return v, stats, nil
}

// 上限仅约束准备批次，不拆分单个发行版，也不提高全局轨数限制。
const projectionColdBatchReleases = 128
const projectionColdBatchTracks = 1024

func projectionColdBatchEnd(ids []int64, start int, batch map[int64]*releaseProjectionBatch) int {
	end, tracks := start, 0
	for end < len(ids) && end-start < projectionColdBatchReleases {
		n := batch[ids[end]].count
		if end > start && tracks+n > projectionColdBatchTracks {
			break
		}
		tracks += n
		end++
	}
	return end
}

// 单一短读事务核对所有初始代际和完整曲目数量，不再次读取投影正文。
// 完整Validate仍保留为非投影快照门槛及等价验收真值。
func (s *Store) validatePreparedProjectionGenerations(ctx context.Context, releases []int64, expected map[int64]projectionStamp) error {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = validatePreparedProjectionGenerationsTx(ctx, tx, releases, expected); err != nil {
		return err
	}
	return tx.Commit()
}

func validatePreparedProjectionGenerationsTx(ctx context.Context, tx *sql.Tx, releases []int64, expected map[int64]projectionStamp) error {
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
	return nil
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

// 预先准备和挂载共用完整冷路径、拆分、代际事务及记录编码。
func (s *Store) prepareAndStoreProjectionChunk(ctx context.Context, chunk []int64, batch map[int64]*releaseProjectionBatch, records map[int64][]projectionRecord, work ...*VirtualPreparationWork) (VirtualSnapshotStats, error) {
	cold, err := s.prepareVirtualSnapshotLocked(ctx, chunk, MaxVirtualSnapshotReleases, MaxVirtualSnapshotTracks)
	if err != nil {
		return VirtualSnapshotStats{}, err
	}
	for _, count := range work {
		count.add(cold.resources.preparationWork())
	}
	rr, err := projectionRecordsForSnapshot(cold)
	if err != nil {
		return VirtualSnapshotStats{}, err
	}
	offset := 0
	for _, id := range chunk {
		item := batch[id]
		if item.count > len(rr)-offset {
			return VirtualSnapshotStats{}, ErrReleaseConflict
		}
		records[id] = rr[offset : offset+item.count]
		offset += item.count
	}
	if offset != len(rr) {
		return VirtualSnapshotStats{}, ErrReleaseConflict
	}
	if err := s.replaceProjectionBatch(ctx, chunk, batch, records); err != nil {
		return VirtualSnapshotStats{}, err
	}
	return cold.stats, nil
}

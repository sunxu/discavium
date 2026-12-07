package archive

import (
	"context"
	"database/sql"
	"time"
)

// 清单进度只表示当前数据库代际已生成的投影（包含不可用原因）。
// 不代表现场可用或完整快照已发布；挂载仍完整核查正文、现场与代际。
type ProjectionPreparationProgress struct {
	Releases         int `json:"releases"`
	Tracks           int `json:"tracks"`
	CurrentReleases  int `json:"current_releases"`
	CurrentTracks    int `json:"current_tracks"`
	PreparedThisStep int `json:"prepared_this_step"`
}

func (s *Store) projectionPreparationHeaders(ctx context.Context, ids []int64) (map[int64]*releaseProjectionBatch, ProjectionPreparationProgress, error) {
	var progress ProjectionPreparationProgress
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, progress, err
	}
	defer tx.Rollback()
	headers := make(map[int64]*releaseProjectionBatch, len(ids))
	progress.Releases = len(ids)
	for start := 0; start < len(ids); start += 256 {
		valid, err := s.readProjectionHeaderBatch(ctx, tx, ids[start:min(start+256, len(ids))], headers, &progress.Tracks)
		if err != nil {
			return nil, progress, err
		}
		progress.CurrentReleases += len(valid)
		for _, id := range valid {
			progress.CurrentTracks += headers[id].count
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, progress, err
	}
	return headers, progress, nil
}

func (s *Store) ProjectionPreparationStatus(ctx context.Context, releaseIDs []int64) (ProjectionPreparationProgress, error) {
	ids, err := normalizeVirtualReleases(releaseIDs, MaxVirtualSnapshotReleases)
	if err != nil {
		return ProjectionPreparationProgress{}, err
	}
	_, progress, err := s.projectionPreparationHeaders(ctx, ids)
	return progress, err
}

// 无后台任务、无任务表。每次显式请求只推进有限批次；断开或重启后
// 由当前代际清单重新读取进度。软预算只在批次之间检查，硬预算仍由HTTP控制。
func (s *Store) PrepareProjectionStep(ctx context.Context, releaseIDs []int64) (ProjectionPreparationProgress, error) {
	return s.prepareProjectionStep(ctx, releaseIDs, 4096, 30*time.Second)
}

func (s *Store) prepareProjectionStep(ctx context.Context, releaseIDs []int64, maxReleases int, softBudget time.Duration) (ProjectionPreparationProgress, error) {
	var progress ProjectionPreparationProgress
	if err := ctx.Err(); err != nil {
		return progress, err
	}
	select {
	case s.prepareSlot <- struct{}{}:
		defer func() { <-s.prepareSlot }()
	default:
		return progress, ErrVirtualPreparationBusy
	}
	started := time.Now()
	ids, err := normalizeVirtualReleases(releaseIDs, MaxVirtualSnapshotReleases)
	if err != nil {
		return progress, err
	}
	headers, progress, err := s.projectionPreparationHeaders(ctx, ids)
	if err != nil {
		return progress, err
	}
	var misses []int64
	for _, id := range ids {
		if !headers[id].hit {
			misses = append(misses, id)
		}
	}
	misses = misses[:min(len(misses), maxReleases)]
	prepared := 0
	for start := 0; start < len(misses); {
		if err := ctx.Err(); err != nil {
			return progress, err
		}
		if start > 0 && time.Since(started) >= softBudget {
			break
		}
		end := projectionColdBatchEnd(misses, start, headers)
		chunk := misses[start:end]
		// 不持有已经提交的冻结正文，也不组装完整快照。
		if _, err := s.prepareAndStoreProjectionChunk(ctx, chunk, headers, make(map[int64][]projectionRecord, len(chunk))); err != nil {
			return progress, err
		}
		prepared += len(chunk)
		start = end
	}
	_, progress, err = s.projectionPreparationHeaders(ctx, ids)
	progress.PreparedThisStep = prepared
	return progress, err
}

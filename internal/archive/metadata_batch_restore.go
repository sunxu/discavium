package archive

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"reflect"
)

func batchValueHistory(ctx context.Context, tx *sql.Tx, trackID int64, field string, id *int64) (MetadataChange, error) {
	if id == nil {
		return MetadataChange{}, ErrReleaseConflict
	}
	v, err := scanMetadataChange(tx.QueryRowContext(ctx, "SELECT "+metadataChangeColumns+" FROM metadata_change WHERE track_id=? AND field=? AND id=?", trackID, field, *id))
	if errors.Is(err, sql.ErrNoRows) {
		return v, ErrReleaseConflict
	}
	return v, err
}

func batchPreviousMode(ctx context.Context, tx *sql.Tx, trackID int64, field string, id *int64) (string, error) {
	if id == nil {
		return "default", nil
	}
	var mode string
	err := tx.QueryRowContext(ctx, "SELECT mode FROM metadata_mode_change WHERE track_id=? AND field=? AND id=?", trackID, field, *id).Scan(&mode)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrReleaseConflict
	}
	return mode, err
}

// 恢复只修改原批次实际改变的本地字段和模式；继承按当前父级重新计算。
// 先检查所有目标，再写入历史及一次性恢复凭据；不覆盖后续独立编辑。
func (s *Store) RestoreMetadataBatch(ctx context.Context, releaseID, batchID int64) (MetadataBatchReceipt, error) {
	var out MetadataBatchReceipt
	if releaseID <= 0 || batchID <= 0 {
		return out, ErrInvalidReleaseData
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	out, err = readMetadataBatchReceipt(ctx, tx, releaseID, batchID)
	if err != nil {
		return out, err
	}
	if out.RestoredAt != nil {
		return out, tx.Commit()
	}
	field := out.Request.Field
	for _, item := range out.Items {
		if !item.Changed {
			continue
		}
		var owner int64
		err = tx.QueryRowContext(ctx, "SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=?", item.TrackID).Scan(&owner)
		if errors.Is(err, sql.ErrNoRows) || err == nil && owner != releaseID {
			return out, ErrReleaseConflict
		}
		if err != nil {
			return out, err
		}
		if field == "cover" {
			current, err := currentCover(ctx, tx, "track_id", item.TrackID)
			if err != nil {
				return out, err
			}
			if current.ID != batchHistoryID(item.AfterCoverID) {
				return out, ErrReleaseConflict
			}
			continue
		}
		if field == "credits" {
			state, _, err := readBatchCreditState(ctx, tx, "track", item.TrackID)
			if err != nil {
				return out, err
			}
			if !reflect.DeepEqual(state, item.AfterCredits) || item.BeforeCredits == nil {
				return out, ErrReleaseConflict
			}
		}
		valueID, modeID, err := latestBatchHistory(ctx, tx, item.TrackID, field)
		if err != nil {
			return out, err
		}
		if batchHistoryID(valueID) != batchHistoryID(item.AfterValueID) || batchHistoryID(modeID) != batchHistoryID(item.AfterModeID) {
			return out, ErrReleaseConflict
		}
	}
	scope, err := metadataTarget("track")
	if err != nil {
		return out, err
	}
	for _, item := range out.Items {
		if !item.Changed {
			continue
		}
		if field == "cover" {
			if err = restoreBatchCover(ctx, tx, batchID, item); err != nil {
				return out, err
			}
			continue
		}
		if field == "credits" && !reflect.DeepEqual(item.BeforeCredits, item.AfterCredits) {
			if err = restoreCreditsTx(ctx, tx, "track", item.TrackID, CreditRestoreRequest{HistoryIDs: item.BeforeCredits.ActiveIDs}); err != nil {
				return out, err
			}
		}
		if batchHistoryID(item.BeforeValueID) != batchHistoryID(item.AfterValueID) {
			after, err := batchValueHistory(ctx, tx, item.TrackID, field, item.AfterValueID)
			if err != nil {
				return out, err
			}
			value, source, restoredFrom, side := after.Previous, (*MetadataAdoptionSource)(nil), item.AfterValueID, "baseline"
			if item.BeforeValueID != nil {
				before, err := batchValueHistory(ctx, tx, item.TrackID, field, item.BeforeValueID)
				if err != nil {
					return out, err
				}
				if !bytes.Equal(before.Value, after.Previous) {
					return out, ErrReleaseConflict
				}
				value, source, restoredFrom, side = before.Value, before.Source, item.BeforeValueID, "value"
			}
			if err = applyMetadataEvidenceTx(ctx, tx, "track", scope, item.TrackID, field, value, source, restoredFrom, &side); err != nil {
				return out, err
			}
		}
		mode, err := batchPreviousMode(ctx, tx, item.TrackID, field, item.BeforeModeID)
		if err != nil {
			return out, err
		}
		if err = setMetadataModeTx(ctx, tx, "track_id", item.TrackID, field, mode); err != nil {
			return out, err
		}
		valueID, modeID, err := latestBatchHistory(ctx, tx, item.TrackID, field)
		if err != nil {
			return out, err
		}
		if batchHistoryID(valueID) == batchHistoryID(item.AfterValueID) {
			valueID = nil
		}
		if batchHistoryID(modeID) == batchHistoryID(item.AfterModeID) {
			modeID = nil
		}
		var restoredCredits any
		if field == "credits" {
			state, _, err := readBatchCreditState(ctx, tx, "track", item.TrackID)
			if err != nil {
				return out, err
			}
			restoredCredits, err = encodeBatchCreditState(state)
			if err != nil {
				return out, err
			}
		}
		if _, err = tx.ExecContext(ctx, "UPDATE metadata_batch_item SET restore_value_id=?,restore_mode_id=?,restore_credits_json=? WHERE batch_id=? AND track_id=?", valueID, modeID, restoredCredits, batchID, item.TrackID); err != nil {
			return out, err
		}
	}
	if _, err = tx.ExecContext(ctx, "UPDATE metadata_batch SET restored_at=? WHERE id=? AND release_id=? AND restored_at IS NULL", associationStamp(), batchID, releaseID); err != nil {
		return out, err
	}
	out, err = readMetadataBatchReceipt(ctx, tx, releaseID, batchID)
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}

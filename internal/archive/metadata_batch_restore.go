package archive

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"reflect"
)

func batchValueHistory(ctx context.Context, tx *sql.Tx, key string, targetID int64, field string, id *int64) (MetadataChange, error) {
	if id == nil {
		return MetadataChange{}, ErrReleaseConflict
	}
	v, err := scanMetadataChange(tx.QueryRowContext(ctx, "SELECT "+metadataChangeColumns+" FROM metadata_change WHERE "+key+"=? AND field=? AND id=?", targetID, field, *id))
	if errors.Is(err, sql.ErrNoRows) {
		return v, ErrReleaseConflict
	}
	return v, err
}

func batchPreviousMode(ctx context.Context, tx *sql.Tx, key string, targetID int64, field string, id *int64) (string, error) {
	if id == nil {
		return "default", nil
	}
	var mode string
	err := tx.QueryRowContext(ctx, "SELECT mode FROM metadata_mode_change WHERE "+key+"=? AND field=? AND id=?", targetID, field, *id).Scan(&mode)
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
	if out.ReleaseBatchID != nil {
		return out, ErrReleaseConflict
	}
	if out.Parent != nil {
		if err = restoreParentBatchTx(ctx, tx, out); err != nil {
			return out, err
		}
	} else if err = restoreTrackBatchTx(ctx, tx, out); err != nil {
		return out, err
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

func restoreTrackBatchTx(ctx context.Context, tx *sql.Tx, out MetadataBatchReceipt) error {
	field, releaseID, batchID := out.Request.Field, out.ReleaseID, out.ID
	var err error
	for _, item := range out.Items {
		if !item.Changed {
			continue
		}
		var owner int64
		err = tx.QueryRowContext(ctx, "SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=?", item.TrackID).Scan(&owner)
		if errors.Is(err, sql.ErrNoRows) || err == nil && owner != releaseID {
			return ErrReleaseConflict
		}
		if err != nil {
			return err
		}
		if err = verifyBatchTarget(ctx, tx, "track", item.TrackID, field, item.BatchHistoryRefs); err != nil {
			return err
		}
	}
	for _, item := range out.Items {
		if !item.Changed {
			continue
		}
		refs, err := restoreBatchTarget(ctx, tx, "track", item.TrackID, field, item.BatchHistoryRefs)
		if err != nil {
			return err
		}
		credits, err := encodeBatchCreditState(refs.RestoredCredits)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "UPDATE metadata_batch_item SET restore_value_id=?,restore_mode_id=?,restore_credits_json=?,restore_cover_id=? WHERE batch_id=? AND track_id=?", refs.RestoreValueID, refs.RestoreModeID, credits, refs.RestoreCoverID, batchID, item.TrackID); err != nil {
			return err
		}
	}
	return nil
}

func verifyBatchTarget(ctx context.Context, tx *sql.Tx, kind string, id int64, field string, refs BatchHistoryRefs) error {
	if field == "cover" {
		key, err := coverTarget(kind)
		if err != nil {
			return err
		}
		current, err := currentCover(ctx, tx, key, id)
		if err != nil {
			return err
		}
		if current.ID != batchHistoryID(refs.AfterCoverID) {
			return ErrReleaseConflict
		}
		return nil
	}
	scope, err := metadataTarget(kind)
	if err != nil {
		return err
	}
	if field == "credits" {
		state, _, err := readBatchCreditState(ctx, tx, kind, id)
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(state, refs.AfterCredits) || refs.BeforeCredits == nil {
			return ErrReleaseConflict
		}
	}
	value, mode, err := latestBatchHistoryFor(ctx, tx, scope.key, id, field)
	if err != nil {
		return err
	}
	if batchHistoryID(value) != batchHistoryID(refs.AfterValueID) || batchHistoryID(mode) != batchHistoryID(refs.AfterModeID) {
		return ErrReleaseConflict
	}
	return nil
}

func restoreBatchTarget(ctx context.Context, tx *sql.Tx, kind string, id int64, field string, refs BatchHistoryRefs) (BatchHistoryRefs, error) {
	if field == "cover" {
		key, err := coverTarget(kind)
		if err != nil {
			return refs, err
		}
		refs.RestoreCoverID, err = restoreCoverHistoryTx(ctx, tx, key, id, refs.BeforeCoverID)
		return refs, err
	}
	scope, err := metadataTarget(kind)
	if err != nil {
		return refs, err
	}
	if field == "credits" && !reflect.DeepEqual(refs.BeforeCredits, refs.AfterCredits) {
		if err = restoreCreditsTx(ctx, tx, kind, id, CreditRestoreRequest{HistoryIDs: refs.BeforeCredits.ActiveIDs}); err != nil {
			return refs, err
		}
	}
	if batchHistoryID(refs.BeforeValueID) != batchHistoryID(refs.AfterValueID) {
		after, err := batchValueHistory(ctx, tx, scope.key, id, field, refs.AfterValueID)
		if err != nil {
			return refs, err
		}
		value, source, restoredFrom, side := after.Previous, (*MetadataAdoptionSource)(nil), refs.AfterValueID, "baseline"
		var externalKey *string
		if refs.BeforeValueID != nil {
			before, err := batchValueHistory(ctx, tx, scope.key, id, field, refs.BeforeValueID)
			if err != nil {
				return refs, err
			}
			if !bytes.Equal(before.Value, after.Previous) {
				return refs, ErrReleaseConflict
			}
			value, source, restoredFrom, side = before.Value, before.Source, refs.BeforeValueID, "value"
			externalKey = before.MusicBrainzRequestKey
		}
		if err = applyMetadataEvidenceWithExternalTx(ctx, tx, kind, scope, id, field, value, source, restoredFrom, &side, externalKey); err != nil {
			return refs, err
		}
	}
	mode, err := batchPreviousMode(ctx, tx, scope.key, id, field, refs.BeforeModeID)
	if err != nil {
		return refs, err
	}
	if err = setMetadataModeTx(ctx, tx, scope.key, id, field, mode); err != nil {
		return refs, err
	}
	valueID, modeID, err := latestBatchHistoryFor(ctx, tx, scope.key, id, field)
	if err != nil {
		return refs, err
	}
	if batchHistoryID(valueID) != batchHistoryID(refs.AfterValueID) {
		refs.RestoreValueID = valueID
	}
	if batchHistoryID(modeID) != batchHistoryID(refs.AfterModeID) {
		refs.RestoreModeID = modeID
	}
	if field == "credits" {
		refs.RestoredCredits, _, err = readBatchCreditState(ctx, tx, kind, id)
	}
	return refs, err
}

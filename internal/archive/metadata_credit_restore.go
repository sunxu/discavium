package archive

import (
	"context"
	"database/sql"
	"encoding/json"
	"reflect"
)

type CreditRestoreRequest struct {
	HistoryIDs []int64 `json:"history_ids"`
}

// 用户明确选择完整有序列表，不根据时间戳推断历史快照。
// 同一对象既有历史可在原件离线后恢复；不重新确认原始来源的现场可用性。
func (s *Store) RestoreCredits(ctx context.Context, kind string, id int64, input CreditRestoreRequest) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = restoreCreditsTx(ctx, tx, kind, id, input); err != nil {
		return err
	}
	return tx.Commit()
}

func restoreCreditsTx(ctx context.Context, tx *sql.Tx, kind string, id int64, input CreditRestoreRequest) error {
	parent, table, key, err := creditTarget(kind)
	if err != nil || id <= 0 || input.HistoryIDs == nil || len(input.HistoryIDs) > 100 {
		return ErrInvalidReleaseData
	}
	// 校验父对象存在，读取原始活动行，保留未变化位置。
	if _, err = readCredits(ctx, tx, id, parent, table, key); err != nil {
		return err
	}
	current, err := queryCreditHistory(ctx, tx, table, key, " AND ended_at IS NULL ORDER BY position", id)
	if err != nil {
		return err
	}
	selected := make([]CreditHistory, 0, len(input.HistoryIDs))
	values := make([]ArtistCredit, 0, len(input.HistoryIDs))
	seen := make(map[int64]bool)
	for _, historyID := range input.HistoryIDs {
		if historyID <= 0 || seen[historyID] {
			return ErrInvalidReleaseData
		}
		seen[historyID] = true
		rows, err := queryCreditHistory(ctx, tx, table, key, " AND id=?", id, historyID)
		if err != nil {
			return err
		}
		if len(rows) != 1 {
			return ErrReleaseConflict
		}
		selected = append(selected, rows[0])
		values = append(values, rows[0].ArtistCredit)
	}
	if err = setCreditsTx(ctx, tx, id, values, parent, table, key); err != nil {
		return err
	}
	if err = setMetadataModeTx(ctx, tx, key, id, "credits", "default"); err != nil {
		return err
	}
	for i, row := range selected {
		if i < len(current) && equalCredits([]ArtistCredit{current[i].ArtistCredit}, []ArtistCredit{row.ArtistCredit}) {
			if reflect.DeepEqual(current[i].Source, row.Source) && reflect.DeepEqual(current[i].CUEInitial, row.CUEInitial) && reflect.DeepEqual(current[i].ExternalRequestKey, row.ExternalRequestKey) {
				continue
			}
			// 值相同、来源不同：仅结束原活动行，新增历史，不覆写。
			stamp := associationStamp()
			if _, err = tx.ExecContext(ctx, "UPDATE "+table+" SET ended_at=? WHERE "+key+"=? AND position=? AND ended_at IS NULL", stamp, id, i+1); err != nil {
				return err
			}
			if err = insertCreditTx(ctx, tx, table, key, id, i+1, row.ArtistCredit, stamp); err != nil {
				return err
			}
		}
		var track, member, version, selections any
		if row.Source != nil {
			encoded, err := json.Marshal(row.Source.Selections)
			if err != nil {
				return err
			}
			track, member, version, selections = row.Source.TrackID, row.Source.MemberID, row.Source.VersionID, string(encoded)
		}
		var cueKey, cueJSON any
		if row.CUEInitial != nil {
			raw, err := json.Marshal(row.CUEInitial)
			if err != nil {
				return err
			}
			cueKey, cueJSON = row.CUEInitial.RequestKey, string(raw)
		}
		query := "UPDATE " + table + " SET source_track_id=?,source_member_id=?,source_version_id=?,source_selections_json=?,restored_from_id=?,cue_request_key=?,cue_source_json=?"
		args := []any{track, member, version, selections, row.ID, cueKey, cueJSON}
		if kind == "release" {
			query += ",external_request_key=?"
			args = append(args, row.ExternalRequestKey)
		}
		query += " WHERE " + key + "=? AND position=? AND ended_at IS NULL"
		args = append(args, id, i+1)
		result, err := tx.ExecContext(ctx, query, args...)
		if err != nil {
			return err
		}
		if err = releaseUpdateResult(result); err != nil {
			return err
		}
	}
	return nil
}

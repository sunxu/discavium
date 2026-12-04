package archive

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

type BatchCreditState struct {
	ActiveIDs []int64 `json:"active_ids"`
	Revision  int64   `json:"revision"`
}

func decodeBatchCredits(raw json.RawMessage) ([]ArtistCredit, error) {
	var values []ArtistCredit
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&values); err != nil || !json.Valid(raw) || !validCreditList(values) {
		return nil, ErrInvalidReleaseData
	}
	return values, nil
}

func validateBatchArtists(ctx context.Context, tx *sql.Tx, values []ArtistCredit) error {
	seen := make(map[int64]bool)
	for _, v := range values {
		if seen[v.ArtistID] {
			continue
		}
		var id int64
		err := tx.QueryRowContext(ctx, "SELECT id FROM artist WHERE id=?", v.ArtistID).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrReleaseConflict
		}
		if err != nil {
			return err
		}
		seen[id] = true
	}
	return nil
}

// 活动历史 ID 顺序与最大历史 ID 同时绑定；空列表往返编辑也会失效。
func readBatchCreditState(ctx context.Context, tx *sql.Tx, kind string, id int64) (*BatchCreditState, []CreditHistory, error) {
	_, table, key, err := creditTarget(kind)
	if err != nil {
		return nil, nil, err
	}
	rows, err := queryCreditHistory(ctx, tx, table, key, " AND ended_at IS NULL ORDER BY position", id)
	if err != nil {
		return nil, nil, err
	}
	state := &BatchCreditState{ActiveIDs: make([]int64, 0, len(rows))}
	for _, row := range rows {
		state.ActiveIDs = append(state.ActiveIDs, row.ID)
	}
	err = tx.QueryRowContext(ctx, "SELECT coalesce(max(id),0) FROM "+table+" WHERE "+key+"=?", id).Scan(&state.Revision)
	return state, rows, err
}

func previewBatchCredits(ctx context.Context, tx *sql.Tx, track ReleaseTrack, owner, parent effectiveOwner, parentRows []CreditHistory, operation string, values []ArtistCredit) (MetadataBatchItem, error) {
	item := MetadataBatchItem{TrackID: track.ID, DiscID: track.DiscID}
	state, rows, err := readBatchCreditState(ctx, tx, "track", track.ID)
	if err != nil {
		return item, err
	}
	item.CreditState = state
	item.ModeRevision, err = metadataModeRevision(ctx, tx, "track_id", track.ID, "credits")
	if err != nil {
		return item, err
	}
	item.Before, err = projectTrackCredits(owner, parent, rows, parentRows)
	if err != nil {
		return item, err
	}
	if operation == "set" {
		if !equalCredits(creditValues(rows), values) {
			owner.modes["credits"] = "default"
			rows = proposedCreditRows(rows, values)
		}
	} else {
		owner.modes["credits"] = operation
	}
	item.After, err = projectTrackCredits(owner, parent, rows, parentRows)
	return item, err
}

func encodeBatchCreditState(v *BatchCreditState) (any, error) {
	if v == nil {
		return nil, nil
	}
	raw, err := json.Marshal(v)
	return string(raw), err
}

func decodeBatchCreditState(raw *string) (*BatchCreditState, error) {
	if raw == nil {
		return nil, nil
	}
	var v BatchCreditState
	if err := json.Unmarshal([]byte(*raw), &v); err != nil {
		return nil, err
	}
	if v.ActiveIDs == nil {
		return nil, ErrInvalidReleaseData
	}
	return &v, nil
}

func proposedCreditRows(rows []CreditHistory, values []ArtistCredit) []CreditHistory {
	proposed := make([]CreditHistory, 0, len(values))
	for i, v := range values {
		if i < len(rows) && equalCredits([]ArtistCredit{rows[i].ArtistCredit}, []ArtistCredit{v}) {
			proposed = append(proposed, rows[i])
		} else {
			proposed = append(proposed, CreditHistory{ArtistCredit: v, Position: i + 1})
		}
	}
	return proposed
}

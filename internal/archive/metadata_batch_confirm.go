package archive

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
)

type MetadataBatchConfirm struct {
	RequestKey string               `json:"request_key"`
	Token      string               `json:"token"`
	Request    MetadataBatchRequest `json:"request"`
}

type MetadataBatchResultItem struct {
	TrackID int64 `json:"track_id"`
	BatchHistoryRefs
}

type BatchHistoryRefs struct {
	BeforeValueID   *int64            `json:"before_value_id"`
	AfterValueID    *int64            `json:"after_value_id"`
	BeforeModeID    *int64            `json:"before_mode_id"`
	AfterModeID     *int64            `json:"after_mode_id"`
	Changed         bool              `json:"changed"`
	RestoreValueID  *int64            `json:"restore_value_id"`
	RestoreModeID   *int64            `json:"restore_mode_id"`
	BeforeCredits   *BatchCreditState `json:"before_credits,omitempty"`
	AfterCredits    *BatchCreditState `json:"after_credits,omitempty"`
	RestoredCredits *BatchCreditState `json:"restored_credits,omitempty"`
	BeforeCoverID   *int64            `json:"before_cover_id,omitempty"`
	AfterCoverID    *int64            `json:"after_cover_id,omitempty"`
	RestoreCoverID  *int64            `json:"restore_cover_id,omitempty"`
}

type MetadataBatchReceipt struct {
	ID             int64                     `json:"id"`
	ReleaseID      int64                     `json:"release_id"`
	RequestKey     string                    `json:"request_key"`
	Token          string                    `json:"token"`
	Request        MetadataBatchRequest      `json:"request"`
	ConfirmedAt    string                    `json:"confirmed_at"`
	RestoredAt     *string                   `json:"restored_at"`
	Items          []MetadataBatchResultItem `json:"items"`
	Parent         *ParentBatchReceipt       `json:"parent,omitempty"`
	ReleaseBatchID *int64                    `json:"release_batch_id,omitempty"`
}

func validBatchKey(key string) bool {
	return len(key) >= 16 && len(key) <= 128 && strings.TrimSpace(key) == key
}

func latestBatchHistory(ctx context.Context, tx *sql.Tx, trackID int64, field string) (*int64, *int64, error) {
	return latestBatchHistoryFor(ctx, tx, "track_id", trackID, field)
}

func latestBatchHistoryFor(ctx context.Context, tx *sql.Tx, key string, id int64, field string) (*int64, *int64, error) {
	var value, mode *int64
	err := tx.QueryRowContext(ctx, "SELECT (SELECT max(id) FROM metadata_change WHERE "+key+"=? AND field=?),(SELECT max(id) FROM metadata_mode_change WHERE "+key+"=? AND field=?)", id, field, id, field).Scan(&value, &mode)
	return value, mode, err
}

func batchHistoryID(id *int64) int64 {
	if id == nil {
		return 0
	}
	return *id
}

func readMetadataBatchReceipt(ctx context.Context, tx *sql.Tx, releaseID, batchID int64) (MetadataBatchReceipt, error) {
	var out MetadataBatchReceipt
	var raw, kind string
	err := tx.QueryRowContext(ctx, "SELECT id,release_id,request_key,preview_token,request_json,confirmed_at,restored_at,batch_kind,(SELECT release_batch_id FROM metadata_release_batch_member WHERE batch_id=metadata_batch.id) FROM metadata_batch WHERE id=? AND release_id=?", batchID, releaseID).Scan(&out.ID, &out.ReleaseID, &out.RequestKey, &out.Token, &raw, &out.ConfirmedAt, &out.RestoredAt, &kind, &out.ReleaseBatchID)
	if err != nil {
		return out, err
	}
	if kind == "parent" {
		out.Items = make([]MetadataBatchResultItem, 0)
		out.Parent, err = readParentBatchReceipt(ctx, tx, batchID, raw)
		return out, err
	}
	if err = json.Unmarshal([]byte(raw), &out.Request); err != nil {
		return out, err
	}
	rows, err := tx.QueryContext(ctx, "SELECT track_id,"+batchRefColumns+" FROM metadata_batch_item WHERE batch_id=? ORDER BY track_id", batchID)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	out.Items = make([]MetadataBatchResultItem, 0)
	for rows.Next() {
		var item MetadataBatchResultItem
		if err = scanBatchHistoryRefs(rows, &item.BatchHistoryRefs, &item.TrackID); err != nil {
			return out, err
		}
		out.Items = append(out.Items, item)
	}
	return out, rows.Err()
}

// 确认与凭据在同一事务；重复同一请求返回原凭据，不重新应用旧修改。
func (s *Store) ConfirmMetadataBatch(ctx context.Context, releaseID int64, input MetadataBatchConfirm) (MetadataBatchReceipt, error) {
	var out MetadataBatchReceipt
	if releaseID <= 0 || !validBatchKey(input.RequestKey) || len(input.Token) != 64 {
		return out, ErrInvalidReleaseData
	}
	if _, err := hex.DecodeString(input.Token); err != nil {
		return out, ErrInvalidReleaseData
	}
	request, err := normalizeMetadataBatch(input.Request)
	if err != nil {
		return out, err
	}
	raw, err := json.Marshal(request)
	if err != nil {
		return out, err
	}
	sum := sha256.Sum256(raw)
	hash := hex.EncodeToString(sum[:])
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	out, replay, err := lookupBatchReplay(ctx, tx, releaseID, input.RequestKey, hash, input.Token, "track")
	if err != nil {
		return out, err
	}
	if replay {
		return out, tx.Commit()
	}
	preview, err := readMetadataBatchPreview(ctx, tx, releaseID, request)
	if err != nil {
		return out, err
	}
	if preview.Token != input.Token {
		return out, ErrReleaseConflict
	}
	for _, item := range preview.Items {
		if item.NumberCheck != nil && len(item.NumberCheck.Conflicts) != 0 {
			return out, ErrReleaseConflict
		}
	}
	batchID, err := insertBatchHeader(ctx, tx, releaseID, input.RequestKey, hash, input.Token, string(raw), "track")
	if err != nil {
		return out, err
	}
	for _, item := range preview.Items {
		if request.Field == "cover" {
			if err = confirmBatchCover(ctx, tx, batchID, item); err != nil {
				return out, err
			}
			continue
		}
		beforeValue, beforeMode, err := latestBatchHistory(ctx, tx, item.TrackID, request.Field)
		if err != nil {
			return out, err
		}
		if batchHistoryID(beforeValue) != item.LocalHistory || batchHistoryID(beforeMode) != item.ModeRevision {
			return out, ErrReleaseConflict
		}
		if request.Field == "credits" && request.Operation == "set" {
			values, err := decodeBatchCredits(request.Value)
			if err != nil {
				return out, err
			}
			if err = setCreditsTx(ctx, tx, item.TrackID, values, "release_track", "track_artist_credit", "track_id"); err != nil {
				return out, err
			}
		} else if request.Operation == "set" {
			err = applyMetadataValue(ctx, tx, "track", item.TrackID, request.Field, request.Value)
		} else {
			err = setMetadataModeTx(ctx, tx, "track_id", item.TrackID, request.Field, request.Operation)
		}
		if err != nil {
			return out, err
		}
		afterValue, afterMode, err := latestBatchHistory(ctx, tx, item.TrackID, request.Field)
		if err != nil {
			return out, err
		}
		var beforeCredits, afterCredits any
		if request.Field == "credits" {
			state, _, err := readBatchCreditState(ctx, tx, "track", item.TrackID)
			if err != nil {
				return out, err
			}
			beforeCredits, err = encodeBatchCreditState(item.CreditState)
			if err != nil {
				return out, err
			}
			afterCredits, err = encodeBatchCreditState(state)
			if err != nil {
				return out, err
			}
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO metadata_batch_item(batch_id,track_id,before_value_id,after_value_id,before_mode_id,after_mode_id,before_credits_json,after_credits_json) VALUES(?,?,?,?,?,?,?,?)", batchID, item.TrackID, beforeValue, afterValue, beforeMode, afterMode, beforeCredits, afterCredits); err != nil {
			return out, err
		}
	}
	out, err = readMetadataBatchReceipt(ctx, tx, releaseID, batchID)
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}

func (s *Store) MetadataBatchReceipt(ctx context.Context, releaseID, batchID int64) (MetadataBatchReceipt, error) {
	if releaseID <= 0 || batchID <= 0 {
		return MetadataBatchReceipt{}, ErrInvalidReleaseData
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return MetadataBatchReceipt{}, err
	}
	defer tx.Rollback()
	out, err := readMetadataBatchReceipt(ctx, tx, releaseID, batchID)
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}

const batchRefColumns = "before_value_id,after_value_id,before_mode_id,after_mode_id,restore_value_id,restore_mode_id,before_credits_json,after_credits_json,restore_credits_json,before_cover_id,after_cover_id,restore_cover_id"

func scanBatchHistoryRefs(row interface{ Scan(...any) error }, item *BatchHistoryRefs, prefix ...any) error {
	var beforeCredits, afterCredits, restoredCredits *string
	args := append(prefix, &item.BeforeValueID, &item.AfterValueID, &item.BeforeModeID, &item.AfterModeID, &item.RestoreValueID, &item.RestoreModeID, &beforeCredits, &afterCredits, &restoredCredits, &item.BeforeCoverID, &item.AfterCoverID, &item.RestoreCoverID)
	if err := row.Scan(args...); err != nil {
		return err
	}
	for _, pair := range []struct {
		raw *string
		out **BatchCreditState
	}{{beforeCredits, &item.BeforeCredits}, {afterCredits, &item.AfterCredits}, {restoredCredits, &item.RestoredCredits}} {
		v, err := decodeBatchCreditState(pair.raw)
		if err != nil {
			return err
		}
		*pair.out = v
	}
	item.Changed = batchHistoryID(item.BeforeCoverID) != batchHistoryID(item.AfterCoverID) || !reflect.DeepEqual(item.BeforeCredits, item.AfterCredits) || batchHistoryID(item.BeforeValueID) != batchHistoryID(item.AfterValueID) || batchHistoryID(item.BeforeModeID) != batchHistoryID(item.AfterModeID)
	return nil
}

// 两种批次共享请求键和原有 receipt，禁止同键跨类型重放。
func lookupBatchReplay(ctx context.Context, tx *sql.Tx, releaseID int64, key, hash, token, kind string) (MetadataBatchReceipt, bool, error) {
	var id, oldRelease int64
	var oldHash, oldToken, oldKind string
	err := tx.QueryRowContext(ctx, "SELECT id,release_id,request_hash,preview_token,batch_kind FROM metadata_batch WHERE request_key=?", key).Scan(&id, &oldRelease, &oldHash, &oldToken, &oldKind)
	if errors.Is(err, sql.ErrNoRows) {
		return MetadataBatchReceipt{}, false, nil
	}
	if err != nil {
		return MetadataBatchReceipt{}, false, err
	}
	if oldRelease != releaseID || oldHash != hash || oldToken != token || oldKind != kind {
		return MetadataBatchReceipt{}, false, ErrReleaseConflict
	}
	out, err := readMetadataBatchReceipt(ctx, tx, releaseID, id)
	return out, true, err
}

func insertBatchHeader(ctx context.Context, tx *sql.Tx, releaseID int64, key, hash, token, raw, kind string) (int64, error) {
	res, err := tx.ExecContext(ctx, "INSERT INTO metadata_batch(release_id,request_key,request_hash,preview_token,request_json,confirmed_at,batch_kind) VALUES(?,?,?,?,?,?,?)", releaseID, key, hash, token, raw, associationStamp(), kind)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

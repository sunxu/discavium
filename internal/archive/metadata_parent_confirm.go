package archive

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
)

type ParentImpactConfirm struct {
	RequestKey string              `json:"request_key"`
	Token      string              `json:"token"`
	Request    ParentImpactRequest `json:"request"`
}

type ParentImpactRef struct {
	Kind    string `json:"kind"`
	ID      int64  `json:"id"`
	Changed bool   `json:"changed"`
}

type ParentBatchReceipt struct {
	Request ParentImpactRequest `json:"request"`
	Impact  []ParentImpactRef   `json:"impact"`
	BatchHistoryRefs
}

func readParentBatchReceipt(ctx context.Context, tx *sql.Tx, batchID int64, raw string) (*ParentBatchReceipt, error) {
	var p ParentBatchReceipt
	if err := json.Unmarshal([]byte(raw), &p.Request); err != nil {
		return nil, err
	}
	var discID *int64
	var impact string
	err := scanBatchHistoryRefs(tx.QueryRowContext(ctx, "SELECT disc_id,impact_json,"+batchRefColumns+" FROM metadata_batch_parent WHERE batch_id=?", batchID), &p.BatchHistoryRefs, &discID, &impact)
	if err != nil {
		return nil, err
	}
	if (discID == nil && p.Request.Kind != "release") || (discID != nil && (p.Request.Kind != "disc" || *discID != p.Request.ParentID)) {
		return nil, ErrReleaseConflict
	}
	if err = json.Unmarshal([]byte(impact), &p.Impact); err != nil {
		return nil, err
	}
	return &p, nil
}

func applyParentBatch(ctx context.Context, tx *sql.Tx, batchID int64, p ParentImpactPreview) error {
	input := p.Request
	first := p.Items[0]
	scope, err := metadataTarget(input.Kind)
	if err != nil {
		return err
	}
	var refs BatchHistoryRefs
	if input.Field == "cover" {
		refs.BeforeCoverID = coverHistoryRef(first.CoverBefore.Current.ID)
		if err = appendCoverChange(ctx, tx, scope.key, input.ParentID, first.CoverAfter.Current); err != nil {
			return err
		}
		v, err := currentCover(ctx, tx, scope.key, input.ParentID)
		if err != nil {
			return err
		}
		refs.AfterCoverID = coverHistoryRef(v.ID)
	} else {
		refs.BeforeValueID, refs.BeforeModeID, err = latestBatchHistoryFor(ctx, tx, scope.key, input.ParentID, input.Field)
		if err != nil {
			return err
		}
		if input.Field == "credits" {
			refs.BeforeCredits = first.CreditState
		}
		if input.Operation != "set" {
			err = setMetadataModeTx(ctx, tx, scope.key, input.ParentID, input.Field, input.Operation)
		} else if input.Field == "credits" {
			values, err := decodeBatchCredits(input.Value)
			if err != nil {
				return err
			}
			parent, table, key, err := creditTarget(input.Kind)
			if err != nil {
				return err
			}
			if err = setCreditsTx(ctx, tx, input.ParentID, values, parent, table, key); err != nil {
				return err
			}
		} else {
			err = applyMetadataValue(ctx, tx, input.Kind, input.ParentID, input.Field, input.Value)
		}
		if err != nil {
			return err
		}
		refs.AfterValueID, refs.AfterModeID, err = latestBatchHistoryFor(ctx, tx, scope.key, input.ParentID, input.Field)
		if err != nil {
			return err
		}
		if input.Field == "credits" {
			refs.AfterCredits, _, err = readBatchCreditState(ctx, tx, input.Kind, input.ParentID)
			if err != nil {
				return err
			}
		}
	}
	beforeCredits, err := encodeBatchCreditState(refs.BeforeCredits)
	if err != nil {
		return err
	}
	afterCredits, err := encodeBatchCreditState(refs.AfterCredits)
	if err != nil {
		return err
	}
	impact := make([]ParentImpactRef, 0, len(p.Items))
	for _, item := range p.Items {
		impact = append(impact, ParentImpactRef{Kind: item.Kind, ID: item.ID, Changed: item.Changed})
	}
	raw, err := json.Marshal(impact)
	if err != nil {
		return err
	}
	var discID *int64
	if input.Kind == "disc" {
		discID = &input.ParentID
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO metadata_batch_parent(batch_id,disc_id,before_value_id,after_value_id,before_mode_id,after_mode_id,before_credits_json,after_credits_json,before_cover_id,after_cover_id,impact_json) VALUES(?,?,?,?,?,?,?,?,?,?,?)", batchID, discID, refs.BeforeValueID, refs.AfterValueID, refs.BeforeModeID, refs.AfterModeID, beforeCredits, afterCredits, refs.BeforeCoverID, refs.AfterCoverID, string(raw))
	return err
}

// 在同一事务重新枚举并验证完整影响；仅修改父实体，不逐条复制继承值。
func (s *Store) ConfirmParentImpact(ctx context.Context, releaseID int64, input ParentImpactConfirm) (MetadataBatchReceipt, error) {
	var out MetadataBatchReceipt
	if releaseID <= 0 || !validBatchKey(input.RequestKey) || len(input.Token) != 64 {
		return out, ErrInvalidReleaseData
	}
	if _, err := hex.DecodeString(input.Token); err != nil {
		return out, ErrInvalidReleaseData
	}
	request, err := normalizeParentImpact(input.Request)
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
	out, replay, err := lookupBatchReplay(ctx, tx, releaseID, input.RequestKey, hash, input.Token, "parent")
	if err != nil {
		return out, err
	}
	if replay {
		return out, tx.Commit()
	}
	p, err := readParentImpactPreview(ctx, tx, releaseID, request)
	if err != nil {
		return out, err
	}
	if p.Token != input.Token || len(p.Conflicts) != 0 {
		return out, ErrReleaseConflict
	}
	id, err := insertBatchHeader(ctx, tx, releaseID, input.RequestKey, hash, input.Token, string(raw), "parent")
	if err != nil {
		return out, err
	}
	if err = applyParentBatch(ctx, tx, id, p); err != nil {
		return out, err
	}
	out, err = readMetadataBatchReceipt(ctx, tx, releaseID, id)
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}

func restoreParentBatchTx(ctx context.Context, tx *sql.Tx, out MetadataBatchReceipt) error {
	p := out.Parent
	if p == nil || !p.Changed {
		return nil
	}
	input := p.Request
	// 新增/独立修改的子级不被覆写；恢复父字段仍须满足当前范围上限和数据库约束。
	if _, err := parentImpactObjects(ctx, tx, out.ReleaseID, input); err != nil {
		return err
	}
	if err := verifyBatchTarget(ctx, tx, input.Kind, input.ParentID, input.Field, p.BatchHistoryRefs); err != nil {
		return err
	}
	refs, err := restoreBatchTarget(ctx, tx, input.Kind, input.ParentID, input.Field, p.BatchHistoryRefs)
	if err != nil {
		return err
	}
	credits, err := encodeBatchCreditState(refs.RestoredCredits)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "UPDATE metadata_batch_parent SET restore_value_id=?,restore_mode_id=?,restore_credits_json=?,restore_cover_id=? WHERE batch_id=?", refs.RestoreValueID, refs.RestoreModeID, credits, refs.RestoreCoverID, out.ID)
	return err
}

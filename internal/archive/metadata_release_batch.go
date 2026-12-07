package archive

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"strconv"
)

const (
	MaxReleaseBatchReleases = 20
	MaxReleaseBatchObjects  = 500
	maxReleaseBatchBytes    = 8 << 20
)

type ReleaseBatchRequest struct {
	ReleaseIDs []int64         `json:"release_ids"`
	Field      string          `json:"field"`
	Operation  string          `json:"operation"`
	Value      json.RawMessage `json:"value,omitempty"`
}

type ReleaseBatchItem struct {
	Release Release             `json:"release"`
	Impact  ParentImpactPreview `json:"impact"`
}

type ReleaseBatchPreview struct {
	Request      ReleaseBatchRequest `json:"request"`
	Items        []ReleaseBatchItem  `json:"items"`
	ObjectCount  int                 `json:"object_count"`
	ChangedCount int                 `json:"changed_count"`
	Token        string              `json:"token"`
}

type ReleaseBatchConfirm struct {
	RequestKey string              `json:"request_key"`
	Token      string              `json:"token"`
	Request    ReleaseBatchRequest `json:"request"`
}

type ReleaseBatchReceipt struct {
	ID          int64                  `json:"id"`
	RequestKey  string                 `json:"request_key"`
	Token       string                 `json:"token"`
	Request     ReleaseBatchRequest    `json:"request"`
	ConfirmedAt string                 `json:"confirmed_at"`
	RestoredAt  *string                `json:"restored_at"`
	Members     []MetadataBatchReceipt `json:"members"`
}

func normalizeReleaseBatch(input ReleaseBatchRequest) (ReleaseBatchRequest, error) {
	if len(input.ReleaseIDs) == 0 || len(input.ReleaseIDs) > MaxReleaseBatchReleases {
		return input, ErrInvalidReleaseData
	}
	switch input.Field {
	case "release_date", "label", "catalog_number":
	default:
		return input, ErrInvalidReleaseData
	}
	input.ReleaseIDs = append([]int64(nil), input.ReleaseIDs...)
	sort.Slice(input.ReleaseIDs, func(i, j int) bool { return input.ReleaseIDs[i] < input.ReleaseIDs[j] })
	for i, id := range input.ReleaseIDs {
		if id <= 0 || i > 0 && id == input.ReleaseIDs[i-1] {
			return input, ErrInvalidReleaseData
		}
	}
	p, err := normalizeParentImpact(input.parent(input.ReleaseIDs[0]))
	if err != nil {
		return input, err
	}
	input.Value = p.Value
	return input, nil
}

func (r ReleaseBatchRequest) parent(id int64) ParentImpactRequest {
	return ParentImpactRequest{Kind: "release", ParentID: id, Field: r.Field, Operation: r.Operation, Value: r.Value}
}

// 每个发行复用完整父级影响预览；总上限超出即拒绝，不截断或自动扩大选择。
func readReleaseBatchPreview(ctx context.Context, tx *sql.Tx, input ReleaseBatchRequest) (ReleaseBatchPreview, error) {
	out := ReleaseBatchPreview{Request: input, Items: []ReleaseBatchItem{}}
	for _, id := range input.ReleaseIDs {
		r, err := readRelease(ctx, tx, id)
		if err != nil {
			return ReleaseBatchPreview{}, err
		}
		p, err := readParentImpactPreview(ctx, tx, id, input.parent(id))
		if err != nil {
			return ReleaseBatchPreview{}, err
		}
		if err := annotateReleaseBatchInitialSource(ctx, tx, id, &p); err != nil {
			return ReleaseBatchPreview{}, err
		}
		out.ObjectCount += len(p.Items)
		if out.ObjectCount > MaxReleaseBatchObjects {
			return ReleaseBatchPreview{}, ErrInvalidReleaseData
		}
		for _, item := range p.Items {
			if item.Changed {
				out.ChangedCount++
			}
		}
		out.Items = append(out.Items, ReleaseBatchItem{Release: r, Impact: p})
	}
	raw, err := json.Marshal(out)
	if err != nil || len(raw) > maxReleaseBatchBytes {
		return ReleaseBatchPreview{}, ErrInvalidReleaseData
	}
	sum := sha256.Sum256(raw)
	out.Token = hex.EncodeToString(sum[:])
	return out, nil
}

// 只装饰跨发行审核预览，复用 N03 原始凭据；一次解析发行证据，
// 不对每首继承曲目重新查库。实际修改为同文字时不能冒充原始来源。
func annotateReleaseBatchInitialSource(ctx context.Context, tx *sql.Tx, id int64, p *ParentImpactPreview) error {
	if err := annotateReleaseBatchMusicBrainzInitialSource(ctx, tx, id, p); err != nil {
		return err
	}
	return annotateReleaseBatchCUEInitialSource(ctx, tx, id, p)
}

func annotateReleaseBatchMusicBrainzInitialSource(ctx context.Context, tx *sql.Tx, id int64, p *ParentImpactPreview) error {
	if len(p.Items) == 0 || len(p.Items[0].Before) != 1 || len(p.Items[0].After) != 1 {
		return ErrReleaseConflict
	}
	receipt, err := readMusicBrainzInitialReceipt(ctx, tx, "release", id)
	if err != nil || receipt == nil {
		return err
	}
	root := &p.Items[0]
	resolve := func(v EffectiveField) (*MusicBrainzInitialSource, error) {
		if v.Origin != "registered" && v.Origin != "manual" {
			return nil, nil
		}
		return initialMusicBrainzReference(ctx, tx, receipt, v.OwnerKind, v.OwnerID, v.OwnerField, v.Value, v.ChangeID)
	}
	before, err := resolve(root.Before[0])
	if err != nil {
		return err
	}
	var after *MusicBrainzInitialSource
	if p.Request.Operation != "set" || bytes.Equal(root.Before[0].Managed, root.After[0].Managed) {
		after, err = resolve(root.After[0])
		if err != nil {
			return err
		}
	}
	apply := func(fields []EffectiveField, source *MusicBrainzInitialSource) {
		if source == nil {
			return
		}
		for i := range fields {
			v := &fields[i]
			if v.OwnerKind == "release" && v.OwnerID == id && v.OwnerField == p.Request.Field && (v.Origin == "registered" || v.Origin == "manual") {
				v.Origin, v.MusicBrainzInitial = "musicbrainz_import", source
			}
		}
	}
	for i := range p.Items {
		apply(p.Items[i].Before, before)
		apply(p.Items[i].After, after)
	}
	return nil
}

func (s *Store) PreviewReleaseBatch(ctx context.Context, input ReleaseBatchRequest) (ReleaseBatchPreview, error) {
	request, err := normalizeReleaseBatch(input)
	if err != nil {
		return ReleaseBatchPreview{}, err
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return ReleaseBatchPreview{}, err
	}
	defer tx.Rollback()
	out, err := readReleaseBatchPreview(ctx, tx, request)
	if err != nil {
		return ReleaseBatchPreview{}, err
	}
	return out, tx.Commit()
}

func readReleaseBatchReceipt(ctx context.Context, tx *sql.Tx, id int64) (ReleaseBatchReceipt, error) {
	var out ReleaseBatchReceipt
	var raw string
	err := tx.QueryRowContext(ctx, "SELECT id,request_key,preview_token,request_json,confirmed_at,restored_at FROM metadata_release_batch WHERE id=?", id).Scan(&out.ID, &out.RequestKey, &out.Token, &raw, &out.ConfirmedAt, &out.RestoredAt)
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal([]byte(raw), &out.Request); err != nil {
		return out, err
	}
	rows, err := tx.QueryContext(ctx, "SELECT b.release_id,b.id FROM metadata_release_batch_member m JOIN metadata_batch b ON b.id=m.batch_id WHERE m.release_batch_id=? ORDER BY b.release_id", id)
	if err != nil {
		return out, err
	}
	var pairs [][2]int64
	for rows.Next() {
		var pair [2]int64
		if err := rows.Scan(&pair[0], &pair[1]); err != nil {
			rows.Close()
			return out, err
		}
		pairs = append(pairs, pair)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return out, err
	}
	if len(pairs) != len(out.Request.ReleaseIDs) {
		return out, ErrReleaseConflict
	}
	out.Members = make([]MetadataBatchReceipt, 0, len(pairs))
	for i, pair := range pairs {
		if pair[0] != out.Request.ReleaseIDs[i] {
			return out, ErrReleaseConflict
		}
		member, err := readMetadataBatchReceipt(ctx, tx, pair[0], pair[1])
		if err != nil {
			return out, err
		}
		if member.Parent == nil || member.ReleaseBatchID == nil || *member.ReleaseBatchID != out.ID {
			return out, ErrReleaseConflict
		}
		out.Members = append(out.Members, member)
	}
	return out, nil
}

// 所有确认及子批次凭据在一个事务；任一对象失效不提交任何子批次。
func (s *Store) ConfirmReleaseBatch(ctx context.Context, input ReleaseBatchConfirm) (ReleaseBatchReceipt, error) {
	var out ReleaseBatchReceipt
	if !validBatchKey(input.RequestKey) || len(input.Token) != 64 {
		return out, ErrInvalidReleaseData
	}
	if _, err := hex.DecodeString(input.Token); err != nil {
		return out, ErrInvalidReleaseData
	}
	request, err := normalizeReleaseBatch(input.Request)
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
	var id int64
	var oldHash, oldToken string
	err = tx.QueryRowContext(ctx, "SELECT id,request_hash,preview_token FROM metadata_release_batch WHERE request_key=?", input.RequestKey).Scan(&id, &oldHash, &oldToken)
	if err == nil {
		if oldHash != hash || oldToken != input.Token {
			return out, ErrReleaseConflict
		}
		out, err = readReleaseBatchReceipt(ctx, tx, id)
		if err != nil {
			return out, err
		}
		return out, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	p, err := readReleaseBatchPreview(ctx, tx, request)
	if err != nil {
		return out, err
	}
	if p.Token != input.Token {
		return out, ErrReleaseConflict
	}
	for _, item := range p.Items {
		if len(item.Impact.Conflicts) != 0 {
			return out, ErrReleaseConflict
		}
	}
	result, err := tx.ExecContext(ctx, "INSERT INTO metadata_release_batch(request_key,request_hash,preview_token,request_json,confirmed_at) VALUES(?,?,?,?,?)", input.RequestKey, hash, input.Token, string(raw), associationStamp())
	if err != nil {
		return out, err
	}
	id, err = result.LastInsertId()
	if err != nil {
		return out, err
	}
	for _, item := range p.Items {
		memberRaw, err := json.Marshal(item.Impact.Request)
		if err != nil {
			return out, err
		}
		memberHash := sha256.Sum256(memberRaw)
		// 子凭据使用单独派生键；不占用调用方原始请求键，也不复用既有批次。
		keyHash := sha256.Sum256([]byte(input.RequestKey + ":" + strconv.FormatInt(item.Release.ID, 10)))
		key := "release-batch:" + hex.EncodeToString(keyHash[:])
		batchID, err := insertBatchHeader(ctx, tx, item.Release.ID, key, hex.EncodeToString(memberHash[:]), item.Impact.Token, string(memberRaw), "parent")
		if err != nil {
			return out, err
		}
		if err = applyParentBatch(ctx, tx, batchID, item.Impact); err != nil {
			return out, err
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO metadata_release_batch_member(release_batch_id,batch_id) VALUES(?,?)", id, batchID); err != nil {
			return out, err
		}
	}
	out, err = readReleaseBatchReceipt(ctx, tx, id)
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}

func (s *Store) ReleaseBatchReceipt(ctx context.Context, id int64) (ReleaseBatchReceipt, error) {
	if id <= 0 {
		return ReleaseBatchReceipt{}, ErrInvalidReleaseData
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return ReleaseBatchReceipt{}, err
	}
	defer tx.Rollback()
	out, err := readReleaseBatchReceipt(ctx, tx, id)
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}

// 仅暴露安全的内部发行ID；不将SQL、路径或原始数据泄漏到HTTP。
type ReleaseBatchRestoreConflict struct {
	ReleaseID int64
}

func (e *ReleaseBatchRestoreConflict) Error() string { return "跨发行批次恢复冲突" }
func (e *ReleaseBatchRestoreConflict) Unwrap() error { return ErrReleaseConflict }

// 复用已有父级恢复事务；任一成员后改均使整个恢复回滚。
// 子批次只能通过外层集合恢复，不允许部分恢复破坏确认范围。
func (s *Store) RestoreReleaseBatch(ctx context.Context, id int64) (ReleaseBatchReceipt, error) {
	var out ReleaseBatchReceipt
	if id <= 0 {
		return out, ErrInvalidReleaseData
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	out, err = readReleaseBatchReceipt(ctx, tx, id)
	if err != nil {
		return out, err
	}
	if out.RestoredAt != nil {
		return out, tx.Commit()
	}
	stamp := associationStamp()
	for _, member := range out.Members {
		if member.RestoredAt != nil {
			return out, ErrReleaseConflict
		}
		if err := restoreParentBatchTx(ctx, tx, member); err != nil {
			if errors.Is(err, ErrReleaseConflict) || errors.Is(err, ErrInvalidReleaseData) || errors.Is(err, sql.ErrNoRows) {
				return out, &ReleaseBatchRestoreConflict{ReleaseID: member.ReleaseID}
			}
			return out, err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE metadata_batch SET restored_at=? WHERE id=? AND release_id=? AND restored_at IS NULL", stamp, member.ID, member.ReleaseID); err != nil {
			return out, err
		}
	}
	if _, err = tx.ExecContext(ctx, "UPDATE metadata_release_batch SET restored_at=? WHERE id=? AND restored_at IS NULL", stamp, id); err != nil {
		return out, err
	}
	out, err = readReleaseBatchReceipt(ctx, tx, id)
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}

type ReleaseBatchSummary struct {
	ID           int64   `json:"id"`
	Field        string  `json:"field"`
	Operation    string  `json:"operation"`
	ReleaseCount int     `json:"release_count"`
	ConfirmedAt  string  `json:"confirmed_at"`
	RestoredAt   *string `json:"restored_at"`
}

func (s *Store) ReleaseBatches(ctx context.Context, after int64, limit int) ([]ReleaseBatchSummary, error) {
	if !validReleasePage(after, limit) {
		return nil, ErrInvalidReleaseData
	}
	rows, err := s.db.QueryContext(ctx, "SELECT id,request_json,confirmed_at,restored_at FROM metadata_release_batch WHERE id>? ORDER BY id LIMIT ?", after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ReleaseBatchSummary{}
	for rows.Next() {
		var v ReleaseBatchSummary
		var raw string
		if err := rows.Scan(&v.ID, &raw, &v.ConfirmedAt, &v.RestoredAt); err != nil {
			return nil, err
		}
		var req ReleaseBatchRequest
		if err := json.Unmarshal([]byte(raw), &req); err != nil {
			return nil, err
		}
		v.Field, v.Operation, v.ReleaseCount = req.Field, req.Operation, len(req.ReleaseIDs)
		out = append(out, v)
	}
	return out, rows.Err()
}

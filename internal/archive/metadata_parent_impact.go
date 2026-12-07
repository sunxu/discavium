package archive

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"reflect"
)

type ParentImpactRequest struct {
	Kind      string          `json:"kind"`
	ParentID  int64           `json:"parent_id"`
	Field     string          `json:"field"`
	Operation string          `json:"operation"`
	Value     json.RawMessage `json:"value,omitempty"`
}

type ParentImpactItem struct {
	Kind         string            `json:"kind"`
	ID           int64             `json:"id"`
	Before       []EffectiveField  `json:"before"`
	After        []EffectiveField  `json:"after"`
	CoverBefore  *CoverView        `json:"cover_before,omitempty"`
	CoverAfter   *CoverView        `json:"cover_after,omitempty"`
	LocalHistory int64             `json:"local_history_id"`
	ModeRevision int64             `json:"mode_revision"`
	CreditState  *BatchCreditState `json:"credit_state,omitempty"`
	Changed      bool              `json:"changed"`
}

type ParentImpactPreview struct {
	ReleaseID int64               `json:"release_id"`
	Request   ParentImpactRequest `json:"request"`
	Items     []ParentImpactItem  `json:"items"`
	Conflicts []string            `json:"conflicts"`
	Token     string              `json:"token"`
}

func normalizeParentImpact(input ParentImpactRequest) (ParentImpactRequest, error) {
	if input.ParentID <= 0 || (input.Kind != "release" && input.Kind != "disc") {
		return input, ErrInvalidReleaseData
	}
	if input.Field == "cover" {
		if input.Kind != "release" {
			return input, ErrInvalidReleaseData
		}
	} else if !validMetadataMode(input.Kind, input.Field, "default") {
		return input, ErrInvalidReleaseData
	}
	switch input.Operation {
	case "default", "cleared":
		if len(input.Value) != 0 {
			return input, ErrInvalidReleaseData
		}
	case "set":
		field := input.Field
		switch field {
		case "declared_total":
			field = "number"
		case "edition", "release_date", "label", "catalog_number":
			field = "title"
		}
		v, err := normalizeMetadataBatch(MetadataBatchRequest{TrackIDs: []int64{1}, Field: field, Operation: "set", Value: input.Value})
		if err != nil {
			return input, err
		}
		input.Value = v.Value
		if input.Kind == "release" && input.Field == "title" {
			var title string
			if json.Unmarshal(input.Value, &title) != nil || !validReleaseText(title) {
				return input, ErrInvalidReleaseData
			}
		}
		if input.Field == "release_date" {
			var date *string
			if json.Unmarshal(input.Value, &date) != nil || !validReleaseDate(date) {
				return input, ErrInvalidReleaseData
			}
		}
	default:
		return input, ErrInvalidReleaseData
	}
	return input, nil
}

// 查询全部后代，拒绝超限而不是截断共享字段影响。碟片也有独立上限。
func parentImpactIDs(ctx context.Context, tx *sql.Tx, query string, id int64) ([]int64, error) {
	rows, err := tx.QueryContext(ctx, query, id, MaxMetadataBatchTracks+1)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := make([]int64, 0)
	for rows.Next() {
		var v int64
		if err = rows.Scan(&v); err != nil {
			return nil, err
		}
		ids = append(ids, v)
		if len(ids) > MaxMetadataBatchTracks {
			return nil, ErrInvalidReleaseData
		}
	}
	return ids, rows.Err()
}

func parentImpactObjects(ctx context.Context, tx *sql.Tx, releaseID int64, input ParentImpactRequest) ([]ParentImpactItem, error) {
	if releaseID <= 0 {
		return nil, ErrInvalidReleaseData
	}
	if input.Kind == "release" {
		if input.ParentID != releaseID {
			return nil, ErrReleaseConflict
		}
	} else {
		d, err := readDisc(ctx, tx, input.ParentID)
		if err != nil {
			return nil, err
		}
		if d.ReleaseID != releaseID {
			return nil, ErrReleaseConflict
		}
	}
	items := []ParentImpactItem{{Kind: input.Kind, ID: input.ParentID}}
	if input.Kind == "release" {
		discs, err := parentImpactIDs(ctx, tx, "SELECT id FROM disc WHERE release_id=? ORDER BY id LIMIT ?", releaseID)
		if err != nil {
			return nil, err
		}
		for _, id := range discs {
			items = append(items, ParentImpactItem{Kind: "disc", ID: id})
		}
	}
	query := "SELECT t.id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE d.release_id=? ORDER BY t.id LIMIT ?"
	if input.Kind == "disc" {
		query = "SELECT id FROM release_track WHERE disc_id=? ORDER BY id LIMIT ?"
	}
	tracks, err := parentImpactIDs(ctx, tx, query, input.ParentID)
	if err != nil {
		return nil, err
	}
	for _, id := range tracks {
		items = append(items, ParentImpactItem{Kind: "track", ID: id})
	}
	return items, nil
}

type parentImpactProjection struct {
	owner   effectiveOwner
	value   json.RawMessage
	name    string
	credits []CreditHistory
	cover   CoverChange
}

func parentImpactField(ctx context.Context, tx *sql.Tx, input ParentImpactRequest) (parentImpactProjection, error) {
	var p parentImpactProjection
	owner, _, err := readEffectiveOwner(ctx, tx, input.Kind, input.ParentID)
	if err != nil {
		return p, err
	}
	p.owner = owner
	if input.Field == "cover" {
		p.cover, err = currentCover(ctx, tx, "release_id", input.ParentID)
		return p, err
	}
	v, err := readEffectiveMetadata(ctx, tx, input.Kind, input.ParentID)
	if err != nil {
		return p, err
	}
	for _, field := range v.Fields {
		if field.OwnerKind == input.Kind && field.OwnerID == input.ParentID && field.OwnerField == input.Field {
			p.value, p.name = field.Managed, field.Field
			if input.Field == "credits" {
				_, p.credits, err = readBatchCreditState(ctx, tx, input.Kind, input.ParentID)
			}
			return p, err
		}
	}
	return p, ErrInvalidReleaseData
}

func proposeParentImpact(ctx context.Context, tx *sql.Tx, input ParentImpactRequest, before parentImpactProjection) (parentImpactProjection, error) {
	after := before
	after.owner.modes = make(map[string]string, len(before.owner.modes)+1)
	for k, v := range before.owner.modes {
		after.owner.modes[k] = v
	}
	after.owner.changes = make(map[string]MetadataChange, len(before.owner.changes)+1)
	for k, v := range before.owner.changes {
		after.owner.changes[k] = v
	}
	if input.Field == "cover" {
		v, err := batchCoverSelection(ctx, tx, input.ParentID, MetadataBatchRequest{Field: "cover", Operation: input.Operation, Value: input.Value})
		if err != nil {
			return after, err
		}
		// 发行版恢复自己的历史，不产生曲目跨层选择引用。
		v.RestoredFromID, v.SelectedFromID = v.SelectedFromID, nil
		if !sameCover(before.cover, v) {
			after.cover = v
		}
		return after, nil
	}
	if input.Operation != "set" {
		after.owner.modes[input.Field] = input.Operation
		return after, nil
	}
	if input.Field == "credits" {
		values, err := decodeBatchCredits(input.Value)
		if err != nil {
			return after, err
		}
		if err = validateBatchArtists(ctx, tx, values); err != nil {
			return after, err
		}
		if !equalCredits(creditValues(before.credits), values) {
			after.credits = proposedCreditRows(before.credits, values)
			after.owner.modes[input.Field] = "default"
		}
		return after, nil
	}
	if !bytes.Equal(before.value, input.Value) {
		after.value = input.Value
		after.owner.modes[input.Field] = "default"
		after.owner.changes[input.Field] = MetadataChange{}
	}
	return after, nil
}

// 复用 C02/C03 的固定投影函数；不试写数据库，也不另建继承规则。
func projectParentImpactItem(ctx context.Context, tx *sql.Tx, input ParentImpactRequest, p parentImpactProjection, item ParentImpactItem) ([]EffectiveField, *CoverView, error) {
	fields := make([]EffectiveField, 0)
	self := item.Kind == input.Kind && item.ID == input.ParentID
	if input.Field == "cover" {
		if self {
			v := projectCover("release", item.ID, input.ParentID, p.cover, CoverChange{})
			return fields, &v, nil
		}
		if item.Kind != "track" {
			return fields, nil, nil
		}
		local, err := currentCover(ctx, tx, "track_id", item.ID)
		if err != nil {
			return nil, nil, err
		}
		v := projectCover("track", item.ID, input.ParentID, local, p.cover)
		return fields, &v, nil
	}
	if input.Field == "credits" {
		v, err := effectiveCreditField(p.owner, "album_credits", p.credits, !self)
		if err != nil {
			return nil, nil, err
		}
		fields = append(fields, v)
		if item.Kind == "track" {
			owner, _, err := readEffectiveOwner(ctx, tx, "track", item.ID)
			if err != nil {
				return nil, nil, err
			}
			_, rows, err := readBatchCreditState(ctx, tx, "track", item.ID)
			if err != nil {
				return nil, nil, err
			}
			v, err = projectTrackCredits(owner, p.owner, rows, p.credits)
			if err != nil {
				return nil, nil, err
			}
			fields = append(fields, v)
		}
		return fields, nil, nil
	}
	if !self && (input.Field == "genres" || input.Field == "composers") {
		if item.Kind != "track" {
			return fields, nil, nil
		}
		owner, local, err := readEffectiveOwner(ctx, tx, "track", item.ID)
		if err != nil {
			return nil, nil, err
		}
		values := local.Genres
		if input.Field == "composers" {
			values = local.Composers
		}
		var parent []string
		if err = json.Unmarshal(p.value, &parent); err != nil {
			return nil, nil, err
		}
		v, err := projectTrackList(owner, p.owner, input.Field, values, parent)
		return append(fields, v), nil, err
	}
	if !self && input.Field == "comment" {
		return fields, nil, nil
	}
	v, err := p.owner.field(p.name, input.Field, p.value, !self)
	return append(fields, v), nil, err
}

type parentNumberEvidence struct {
	Maximum       *int64
	DeclaredTotal *int64
	TotalRevision int64
	Occupant      *int64
}

func checkParentNumbers(ctx context.Context, tx *sql.Tx, releaseID int64, input ParentImpactRequest, out *ParentImpactPreview) (parentNumberEvidence, error) {
	var v parentNumberEvidence
	if input.Operation != "set" || (input.Field != "number" && input.Field != "declared_total") {
		return v, nil
	}
	var value *int64
	if err := json.Unmarshal(input.Value, &value); err != nil {
		return v, err
	}
	if value == nil {
		return v, nil
	}
	if input.Field == "declared_total" {
		query := "SELECT max(number) FROM disc WHERE release_id=?"
		if input.Kind == "disc" {
			query = "SELECT max(number) FROM release_track WHERE disc_id=?"
		}
		if err := tx.QueryRowContext(ctx, query, input.ParentID).Scan(&v.Maximum); err != nil {
			return v, err
		}
		if v.Maximum != nil && *v.Maximum > *value {
			out.Conflicts = append(out.Conflicts, "below_existing_number")
		}
	} else {
		err := tx.QueryRowContext(ctx, "SELECT disc_total,(SELECT coalesce(max(id),0) FROM metadata_change WHERE release_id=r.id AND field='declared_total'),(SELECT id FROM disc WHERE release_id=r.id AND number=? AND id<>?) FROM release r WHERE r.id=?", *value, input.ParentID, releaseID).Scan(&v.DeclaredTotal, &v.TotalRevision, &v.Occupant)
		if err != nil {
			return v, err
		}
		if v.Occupant != nil {
			out.Conflicts = append(out.Conflicts, "number_occupied")
		}
		if v.DeclaredTotal != nil && *value > *v.DeclaredTotal {
			out.Conflicts = append(out.Conflicts, "exceeds_declared_total")
		}
	}
	return v, nil
}

func readParentImpactPreview(ctx context.Context, tx *sql.Tx, releaseID int64, input ParentImpactRequest) (ParentImpactPreview, error) {
	out := ParentImpactPreview{ReleaseID: releaseID, Request: input, Conflicts: make([]string, 0)}
	items, err := parentImpactObjects(ctx, tx, releaseID, input)
	if err != nil {
		return out, err
	}
	before, err := parentImpactField(ctx, tx, input)
	if err != nil {
		return out, err
	}
	after, err := proposeParentImpact(ctx, tx, input, before)
	if err != nil {
		return out, err
	}
	for i := range items {
		item := &items[i]
		item.Before, item.CoverBefore, err = projectParentImpactItem(ctx, tx, input, before, *item)
		if err != nil {
			return out, err
		}
		item.After, item.CoverAfter, err = projectParentImpactItem(ctx, tx, input, after, *item)
		if err != nil {
			return out, err
		}
		// 绑定可能被覆盖/清除隐藏的本地来源和状态修订号。
		if input.Field != "cover" && (i == 0 || item.Kind == "track" && (input.Field == "genres" || input.Field == "composers" || input.Field == "credits")) {
			scope, err := metadataTarget(item.Kind)
			if err != nil {
				return out, err
			}
			err = tx.QueryRowContext(ctx, "SELECT coalesce(max(id),0) FROM metadata_change WHERE "+scope.key+"=? AND field=?", item.ID, input.Field).Scan(&item.LocalHistory)
			if err != nil {
				return out, err
			}
			item.ModeRevision, err = metadataModeRevision(ctx, tx, scope.key, item.ID, input.Field)
			if err != nil {
				return out, err
			}
			if input.Field == "credits" {
				item.CreditState, _, err = readBatchCreditState(ctx, tx, item.Kind, item.ID)
				if err != nil {
					return out, err
				}
			}
		}
		item.Changed = !reflect.DeepEqual(item.Before, item.After) || !reflect.DeepEqual(item.CoverBefore, item.CoverAfter)
	}
	out.Items = items
	if err := annotateCUEParentImpactSupplemental(ctx, tx, &out); err != nil {
		return out, err
	}
	numbers, err := checkParentNumbers(ctx, tx, releaseID, input, &out)
	if err != nil {
		return out, err
	}
	body, err := json.Marshal(struct {
		Preview ParentImpactPreview
		Numbers parentNumberEvidence
	}{out, numbers})
	if err != nil {
		return out, err
	}
	sum := sha256.Sum256(body)
	out.Token = hex.EncodeToString(sum[:])
	return out, nil
}

func (s *Store) PreviewParentImpact(ctx context.Context, releaseID int64, input ParentImpactRequest) (ParentImpactPreview, error) {
	input, err := normalizeParentImpact(input)
	if err != nil {
		return ParentImpactPreview{}, err
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return ParentImpactPreview{}, err
	}
	defer tx.Rollback()
	out, err := readParentImpactPreview(ctx, tx, releaseID, input)
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}

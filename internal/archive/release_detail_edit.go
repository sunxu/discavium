package archive

import (
	"context"
	"database/sql"
	"reflect"
)

// ReleaseDetailEdit 是发行详情九类资料的单一编辑快照；不编辑归组、署名或音源身份。
type ReleaseDetailEdit struct {
	Release Release               `json:"release"`
	Genres  []string              `json:"genres"`
	Details ReleaseEditionDetails `json:"details"`
}

type ReleaseDetailEditRequest struct {
	Expected *ReleaseDetailEdit `json:"expected"`
	Value    *ReleaseDetailEdit `json:"value"`
}

func readReleaseDetailEdit(ctx context.Context, tx *sql.Tx, id int64) (ReleaseDetailEdit, MetadataFields, error) {
	var out ReleaseDetailEdit
	if id <= 0 {
		return out, MetadataFields{}, ErrInvalidReleaseData
	}
	r, err := readRelease(ctx, tx, id)
	if err != nil {
		return out, MetadataFields{}, err
	}
	scope, err := metadataTarget("release")
	if err != nil {
		return out, MetadataFields{}, err
	}
	fields, err := readMetadataFields(ctx, tx, scope, id)
	if err != nil {
		return out, fields, err
	}
	details, err := readReleaseEditionDetails(ctx, tx, id)
	return ReleaseDetailEdit{Release: r, Genres: fields.Genres, Details: details}, fields, err
}

func (s *Store) ReleaseDetailEdit(ctx context.Context, id int64) (ReleaseDetailEdit, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return ReleaseDetailEdit{}, err
	}
	defer tx.Rollback()
	out, _, err := readReleaseDetailEdit(ctx, tx, id)
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}

// 单事务复用现有类型化写入和历史；未编辑字段取事务内当前值，不由旧表单覆盖。
// 发现已变化的编辑快照，拒绝整次提交；不会部分保存。
func (s *Store) SetReleaseDetailEdit(ctx context.Context, id int64, input ReleaseDetailEditRequest) error {
	if id <= 0 || input.Expected == nil || input.Value == nil || input.Expected.Release.ID != id || input.Value.Release.ID != id {
		return ErrInvalidReleaseData
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	current, fields, err := readReleaseDetailEdit(ctx, tx, id)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(current, *input.Expected) || !reflect.DeepEqual(current.Release.GroupID, input.Value.Release.GroupID) {
		return ErrReleaseConflict
	}
	next := *input.Value
	if !reflect.DeepEqual(current.Release, next.Release) {
		if err = updateReleaseTx(ctx, tx, next.Release); err != nil {
			return err
		}
	}
	fields.Genres = next.Genres
	if err = setMetadataFieldsTx(ctx, tx, "release", id, fields); err != nil {
		return err
	}
	if err = setReleaseEditionDetailsTx(ctx, tx, id, next.Details); err != nil {
		return err
	}
	return tx.Commit()
}

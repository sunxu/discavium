package archive

import (
	"context"
	"database/sql"
	"errors"
)

type MetadataRestoreRequest struct {
	HistoryID int64  `json:"history_id"`
	Side      string `json:"side"`
}

// 恢复既有确认值，不重新采用源文件。基线仅为首条历史的原值，不伪造来源。
// 历史必须属于目标对象；所有编号、日期、必填、总数校验仍走原有写入。
func (s *Store) RestoreMetadata(ctx context.Context, kind string, id int64, input MetadataRestoreRequest) error {
	scope, err := metadataTarget(kind)
	if err != nil || id <= 0 || input.HistoryID <= 0 || (input.Side != "value" && input.Side != "baseline") {
		return ErrInvalidReleaseData
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	record, err := scanMetadataChange(tx.QueryRowContext(ctx, "SELECT "+metadataChangeColumns+" FROM metadata_change WHERE "+scope.key+"=? AND id=?", id, input.HistoryID))
	if errors.Is(err, sql.ErrNoRows) {
		return ErrReleaseConflict
	}
	if err != nil {
		return err
	}
	value, source, externalKey := record.Value, record.Source, record.MusicBrainzRequestKey
	if input.Side == "baseline" {
		record, err = scanMetadataChange(tx.QueryRowContext(ctx, "SELECT "+metadataChangeColumns+" FROM metadata_change WHERE "+scope.key+"=? AND field=? ORDER BY id LIMIT 1", id, record.Field))
		if err != nil {
			return err
		}
		value, source, externalKey = record.Previous, nil, nil
	}
	if err = applyMetadataEvidenceWithExternalTx(ctx, tx, kind, scope, id, record.Field, value, source, &record.ID, &input.Side, externalKey); err != nil {
		return err
	}
	return tx.Commit()
}

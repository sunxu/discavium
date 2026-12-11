package archive

import (
	"context"
	"database/sql"
)

// ReleaseEditionDetails 仅属于发行版；未知为 nil，条码按文字保存以保留前导零。
type ReleaseEditionDetails struct {
	Region  *string `json:"region"`
	Barcode *string `json:"barcode"`
	Medium  *string `json:"medium"`
}

func readReleaseEditionDetails(ctx context.Context, db metadataReader, id int64) (ReleaseEditionDetails, error) {
	var out ReleaseEditionDetails
	if id <= 0 {
		return out, ErrInvalidReleaseData
	}
	err := db.QueryRowContext(ctx, "SELECT region,barcode,medium FROM release WHERE id=?", id).Scan(&out.Region, &out.Barcode, &out.Medium)
	return out, err
}

func (s *Store) ReleaseEditionDetails(ctx context.Context, id int64) (ReleaseEditionDetails, error) {
	return readReleaseEditionDetails(ctx, s.db, id)
}

func (s *Store) SetReleaseEditionDetails(ctx context.Context, id int64, v ReleaseEditionDetails) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = setReleaseEditionDetailsTx(ctx, tx, id, v); err != nil {
		return err
	}
	return tx.Commit()
}

// 复用原字段历史和模式合同。单独写入版本资料，既有基础元数据及建档写入不覆盖这些列。
func setReleaseEditionDetailsTx(ctx context.Context, tx *sql.Tx, id int64, v ReleaseEditionDetails) error {
	if id <= 0 || !validOptionalReleaseText(v.Region) || !validOptionalReleaseText(v.Barcode) || !validOptionalReleaseText(v.Medium) {
		return ErrInvalidReleaseData
	}
	old, err := readReleaseEditionDetails(ctx, tx, id)
	if err != nil {
		return err
	}
	changed, err := appendMetadataChanges(ctx, tx, "release_id", id, []fieldChange{
		{"region", old.Region, v.Region},
		{"barcode", old.Barcode, v.Barcode},
		{"medium", old.Medium, v.Medium},
	})
	if err != nil || !changed {
		return err
	}
	res, err := tx.ExecContext(ctx, "UPDATE release SET region=?,barcode=?,medium=? WHERE id=?", v.Region, v.Barcode, v.Medium, id)
	if err != nil {
		return err
	}
	return releaseUpdateResult(res)
}

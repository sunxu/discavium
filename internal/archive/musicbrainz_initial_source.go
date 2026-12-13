package archive

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// 初始标量来源引用已有不可变导入凭据，不创建或补造字段修改事件。
type MusicBrainzInitialSource struct {
	ReleaseID  int64  `json:"release_id"`
	RequestKey string `json:"request_key"`
}

func readMusicBrainzInitialReceipt(ctx context.Context, tx *sql.Tx, kind string, id int64) (*MusicBrainzImportReceipt, error) {
	query := "SELECT receipt_json FROM external_confirmation WHERE namespace='musicbrainz' AND operation='import' AND release_id=?"
	switch kind {
	case "release":
	case "disc":
		query = "SELECT i.receipt_json FROM external_confirmation i JOIN disc d ON d.release_id=i.release_id WHERE i.namespace='musicbrainz' AND i.operation='import' AND d.id=?"
	case "track":
		query = "SELECT i.receipt_json FROM external_confirmation i JOIN disc d ON d.release_id=i.release_id JOIN release_track t ON t.disc_id=d.id WHERE i.namespace='musicbrainz' AND i.operation='import' AND t.id=?"
	default:
		return nil, ErrInvalidReleaseData
	}
	var raw string
	err := tx.QueryRowContext(ctx, query, id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out MusicBrainzImportReceipt
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// 仅实际创建的内部对象和导入投影中非空标量可标注来源；
// 不能按同名或当前值相等推断后来新增的对象有相同来源。
func initialMusicBrainzScalar(receipt *MusicBrainzImportReceipt, kind string, id int64, field string) (json.RawMessage, error) {
	var value any
	if receipt == nil {
		return nil, nil
	}
	if kind == "release" && id == receipt.Release.ID {
		switch field {
		case "title":
			value = receipt.Release.Title
		case "release_date":
			value = receipt.Release.Date
		case "label":
			value = receipt.Release.Label
		case "catalog_number":
			value = receipt.Release.CatalogNumber
		case "region", "barcode", "medium":
			if d := receipt.EditionDetails; d != nil {
				switch field {
				case "region":
					value = d.Region
				case "barcode":
					value = d.Barcode
				case "medium":
					value = d.Medium
				}
			}
		}
	} else {
		for _, disc := range receipt.Discs {
			if kind == "disc" && disc.Disc.ID == id && field == "number" {
				value = disc.Disc.Number
				break
			}
			if kind != "track" {
				continue
			}
			for _, track := range disc.Tracks {
				if track.ID != id {
					continue
				}
				switch field {
				case "title":
					value = track.Title
				case "number":
					value = track.Number
				case "raw_number":
					value = track.RawNumber
				}
				break
			}
		}
	}
	raw, err := json.Marshal(value)
	if err != nil || string(raw) == "null" {
		return nil, err
	}
	return raw, nil
}

// 恢复链只跟随同对象、同字段、严格较早的历史ID；直接人工同值写入
// 及已有原始标签/外部采用来源均不能被重新归类为初始导入。
func initialMusicBrainzReference(ctx context.Context, tx *sql.Tx, receipt *MusicBrainzImportReceipt, kind string, id int64, field string, value json.RawMessage, changeID int64) (*MusicBrainzInitialSource, error) {
	initial, err := initialMusicBrainzScalar(receipt, kind, id, field)
	if err != nil || initial == nil || !bytes.Equal(value, initial) {
		return nil, err
	}
	allowed, err := initialScalarHistoryAllowsSource(ctx, tx, kind, id, field, initial, changeID)
	if err != nil || !allowed {
		return nil, err
	}
	return &MusicBrainzInitialSource{ReleaseID: receipt.Release.ID, RequestKey: receipt.RequestKey}, nil
}

// 同一对象/字段的原始登记恢复链，可复用于 CUE 及 MusicBrainz。
func initialScalarHistoryAllowsSource(ctx context.Context, tx *sql.Tx, kind string, id int64, field string, initial json.RawMessage, changeID int64) (bool, error) {
	if changeID > 0 {
		scope, err := metadataTarget(kind)
		if err != nil {
			return false, err
		}
		// 只使用固定 scope.key；递归边严格递减，不依赖当前缓存或外部服务。
		q := "WITH RECURSIVE ancestry(id,restored_from_id,restore_side,value_json) AS (" +
			"SELECT id,restored_from_id,restore_side,value_json FROM metadata_change WHERE id=? AND " + scope.key + "=? AND field=? AND source_track_id IS NULL AND external_request_key IS NULL " +
			"UNION ALL SELECT m.id,m.restored_from_id,m.restore_side,m.value_json FROM metadata_change m JOIN ancestry a ON m.id=a.restored_from_id AND m.id<a.id " +
			"WHERE a.restore_side='value' AND m." + scope.key + "=? AND m.field=? AND m.source_track_id IS NULL AND m.external_request_key IS NULL) " +
			"SELECT EXISTS(SELECT 1 FROM ancestry WHERE restore_side='baseline' AND value_json=?)"
		var restored bool
		if err := tx.QueryRowContext(ctx, q, changeID, id, field, id, field, string(initial)).Scan(&restored); err != nil {
			return false, err
		}
		if !restored {
			return false, nil
		}
	}
	return true, nil
}

// 只装饰管理预览/历史；虚拟文件投影热路径、底层字段及历史存储不变。
func annotateMusicBrainzInitialEffective(ctx context.Context, tx *sql.Tx, out *EffectiveMetadata) error {
	receipt, err := readMusicBrainzInitialReceipt(ctx, tx, out.Kind, out.ID)
	if err != nil || receipt == nil {
		return err
	}
	for i := range out.Fields {
		field := &out.Fields[i]
		if field.Origin != "registered" && field.Origin != "manual" {
			continue
		}
		ref, err := initialMusicBrainzReference(ctx, tx, receipt, field.OwnerKind, field.OwnerID, field.OwnerField, field.Value, field.ChangeID)
		if err != nil {
			return err
		}
		if ref != nil {
			field.Origin, field.MusicBrainzInitial = "musicbrainz_import", ref
		}
	}
	return nil
}

func annotateMusicBrainzInitialHistory(ctx context.Context, tx *sql.Tx, kind string, id int64, rows []MetadataChange) error {
	receipt, err := readMusicBrainzInitialReceipt(ctx, tx, kind, id)
	if err != nil || receipt == nil {
		return err
	}
	for i := range rows {
		row := &rows[i]
		if row.RestoreSide == nil || row.Source != nil || row.ExternalRequestKey != nil {
			continue
		}
		row.MusicBrainzInitial, err = initialMusicBrainzReference(ctx, tx, receipt, kind, id, row.Field, row.Value, row.ID)
		if err != nil {
			return err
		}
	}
	return nil
}

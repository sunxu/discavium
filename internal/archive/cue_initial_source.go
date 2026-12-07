package archive

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/sunxu/discavium/internal/cue"
)

// 来源取自不可变确认收据，包含实际固定版本与原始声明行；不依赖当前文件在线。
type CUEInitialSource struct {
	RequestKey   string              `json:"request_key"`
	CUEVersionID int64               `json:"cue_version_id"`
	CUESHA256    string              `json:"cue_sha256"`
	CUEPath      string              `json:"cue_path"`
	TrackNumber  int                 `json:"track_number"`
	Fields       []cue.DocumentField `json:"fields"`
}

func readCUEInitialReceipt(ctx context.Context, tx *sql.Tx, kind string, id int64) (*CUEConfirmationReceipt, error) {
	var query string
	var args []any
	switch kind {
	case "release":
		query = `SELECT c.receipt_json FROM cue_confirmation c JOIN archive_release_link a ON a.id=c.archive_release_link_id
 WHERE a.release_id=? AND json_extract(c.receipt_json,'$.registration.created_release')=1
 AND json_array_length(c.receipt_json,'$.registration.initial_adoptions')>0
 ORDER BY c.id LIMIT 2`
		args = []any{id}
	case "track":
		query = `SELECT c.receipt_json FROM cue_confirmation c WHERE c.id IN
 (SELECT m.confirmation_id FROM cue_confirmation_track m JOIN track_asset_link l ON l.id=m.track_asset_link_id WHERE l.track_id=?)
 AND EXISTS(SELECT 1 FROM json_each(c.receipt_json,'$.registration.added_track_ids') WHERE value=?)
 AND json_array_length(c.receipt_json,'$.registration.initial_adoptions')>0
 ORDER BY c.id LIMIT 2`
		args = []any{id, id}
	default:
		return nil, nil
	}
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, rows.Err()
	}
	var raw string
	if err := rows.Scan(&raw); err != nil {
		return nil, err
	}
	var receipt CUEConfirmationReceipt
	if err := json.Unmarshal([]byte(raw), &receipt); err != nil {
		return nil, err
	}
	if rows.Next() {
		return nil, errors.New("同一新建对象存在多个 CUE 初始凭据")
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if receipt.Registration == nil || receipt.Preview.Request.CUE.VersionID <= 0 || len(receipt.Preview.CUESHA256) != 64 {
		return nil, ErrReleaseConflict
	}
	return &receipt, nil
}

func initialCUEReference(ctx context.Context, tx *sql.Tx, receipt *CUEConfirmationReceipt, kind string, id int64, field string, value json.RawMessage, changeID int64) (*CUEInitialSource, error) {
	if receipt == nil {
		return nil, nil
	}
	for _, adopted := range receipt.Registration.InitialAdoptions {
		if adopted.TargetID != id || adopted.Field != field ||
			kind == "release" && adopted.TrackNumber != 0 ||
			kind == "track" && adopted.TrackNumber <= 0 {
			continue
		}
		initial, err := cueInitialExtraValue(adopted.CUEInitialField)
		if err != nil || !bytes.Equal(value, initial) {
			return nil, err
		}
		allowed, err := initialScalarHistoryAllowsSource(ctx, tx, kind, id, field, initial, changeID)
		if err != nil || !allowed {
			return nil, err
		}
		source := receipt.Registration.Document.Fields
		if adopted.TrackNumber != 0 {
			source = nil
			for _, track := range receipt.Registration.Document.Tracks {
				if track.Number == adopted.TrackNumber {
					source = track.Fields
					break
				}
			}
		}
		out := &CUEInitialSource{RequestKey: receipt.RequestKey, CUEVersionID: receipt.Preview.Request.CUE.VersionID, CUESHA256: receipt.Preview.CUESHA256, CUEPath: receipt.Preview.CUEPath, TrackNumber: adopted.TrackNumber}
		for i, line := range adopted.Lines {
			value := adopted.Value
			if adopted.Field == "genres" {
				if len(adopted.Values) != len(adopted.Lines) {
					return nil, ErrReleaseConflict
				}
				value = adopted.Values[i]
			}
			for _, f := range source {
				if f.Line == line && f.Value == value {
					out.Fields = append(out.Fields, f)
					break
				}
			}
		}
		if len(out.Fields) == 0 || len(out.Fields) != len(adopted.Lines) {
			return nil, ErrReleaseConflict
		}
		return out, nil
	}
	return nil, nil
}

func annotateCUEInitialEffective(ctx context.Context, tx *sql.Tx, out *EffectiveMetadata) error {
	type target struct {
		kind string
		id   int64
	}
	cache := map[target]*CUEConfirmationReceipt{}
	for i := range out.Fields {
		v := &out.Fields[i]
		if v.Origin != "registered" && v.Origin != "manual" {
			continue
		}
		if v.OwnerField != "title" && v.OwnerField != "release_date" && v.OwnerField != "comment" && v.OwnerField != "genres" {
			continue
		}
		k := target{v.OwnerKind, v.OwnerID}
		receipt, ok := cache[k]
		if !ok {
			var err error
			receipt, err = readCUEInitialReceipt(ctx, tx, k.kind, k.id)
			if err != nil {
				return err
			}
			cache[k] = receipt
		}
		ref, err := initialCUEReference(ctx, tx, receipt, k.kind, k.id, v.OwnerField, v.Value, v.ChangeID)
		if err != nil {
			return err
		}
		if ref != nil {
			v.Origin, v.CUEInitial = "cue_initial", ref
		}
	}
	return nil
}

func annotateCUEInitialHistory(ctx context.Context, tx *sql.Tx, kind string, id int64, rows []MetadataChange) error {
	receipt, err := readCUEInitialReceipt(ctx, tx, kind, id)
	if err != nil || receipt == nil {
		return err
	}
	for i := range rows {
		row := &rows[i]
		if row.RestoreSide == nil || row.Source != nil || row.ExternalRequestKey != nil || row.MusicBrainzInitial != nil {
			continue
		}
		row.CUEInitial, err = initialCUEReference(ctx, tx, receipt, kind, id, row.Field, row.Value, row.ID)
		if err != nil {
			return err
		}
	}
	return nil
}

func annotateReleaseBatchCUEInitialSource(ctx context.Context, tx *sql.Tx, id int64, p *ParentImpactPreview) error {
	if p.Request.Field != "title" && p.Request.Field != "release_date" {
		return nil
	}
	return annotateCUEParentSource(ctx, tx, id, p)
}

func annotateCUEParentSource(ctx context.Context, tx *sql.Tx, id int64, p *ParentImpactPreview) error {
	if len(p.Items) == 0 || len(p.Items[0].Before) != 1 || len(p.Items[0].After) != 1 {
		return ErrReleaseConflict
	}
	receipt, err := readCUEInitialReceipt(ctx, tx, "release", id)
	if err != nil || receipt == nil {
		return err
	}
	root := &p.Items[0]
	resolve := func(v EffectiveField) (*CUEInitialSource, error) {
		if v.Origin != "registered" && v.Origin != "manual" {
			return nil, nil
		}
		return initialCUEReference(ctx, tx, receipt, v.OwnerKind, v.OwnerID, v.OwnerField, v.Value, v.ChangeID)
	}
	before, err := resolve(root.Before[0])
	if err != nil {
		return err
	}
	var after *CUEInitialSource
	if p.Request.Operation != "set" || bytes.Equal(root.Before[0].Managed, root.After[0].Managed) {
		after, err = resolve(root.After[0])
		if err != nil {
			return err
		}
	}
	apply := func(fields []EffectiveField, source *CUEInitialSource) {
		if source == nil {
			return
		}
		for i := range fields {
			v := &fields[i]
			if v.OwnerKind == "release" && v.OwnerID == id && v.OwnerField == p.Request.Field && (v.Origin == "registered" || v.Origin == "manual") {
				v.Origin, v.CUEInitial = "cue_initial", source
			}
		}
	}
	for i := range p.Items {
		apply(p.Items[i].Before, before)
		apply(p.Items[i].After, after)
	}
	return nil
}

// 附加字段使用现有单发行父层审核；局部流派不受父层修改影响。
func annotateCUEParentExtraSource(ctx context.Context, tx *sql.Tx, p *ParentImpactPreview) error {
	if p.Request.Kind != "release" || p.Request.Field != "genres" && p.Request.Field != "comment" {
		return nil
	}
	if err := annotateCUEParentSource(ctx, tx, p.Request.ParentID, p); err != nil {
		return err
	}
	for i := range p.Items {
		item := &p.Items[i]
		if item.Kind != "track" {
			continue
		}
		for _, fields := range [][]EffectiveField{item.Before, item.After} {
			for j := range fields {
				v := &fields[j]
				if v.OwnerKind != "track" || v.OwnerID != item.ID || v.OwnerField != p.Request.Field || v.Origin != "registered" && v.Origin != "manual" {
					continue
				}
				receipt, err := readCUEInitialReceipt(ctx, tx, "track", item.ID)
				if err != nil {
					return err
				}
				ref, err := initialCUEReference(ctx, tx, receipt, "track", item.ID, v.OwnerField, v.Value, v.ChangeID)
				if err != nil {
					return err
				}
				if ref != nil {
					v.Origin, v.CUEInitial = "cue_initial", ref
				}
			}
		}
	}
	return nil
}

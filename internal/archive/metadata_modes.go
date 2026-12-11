package archive

import (
	"context"
	"database/sql"
	"errors"
)

type MetadataModeChange struct {
	ID           int64  `json:"id"`
	Field        string `json:"field"`
	PreviousMode string `json:"previous_mode"`
	Mode         string `json:"mode"`
	ChangedAt    string `json:"changed_at"`
}

type MetadataModeRequest struct {
	Field string `json:"field"`
	Mode  string `json:"mode"`
}

func validMetadataMode(kind, field, mode string) bool {
	switch mode {
	case "inherit":
		return kind == "track" && (field == "genres" || field == "composers" || field == "credits")
	case "default", "cleared":
	default:
		return false
	}
	switch kind + ":" + field {
	case "release:title", "release:edition", "release:release_date", "release:label", "release:catalog_number", "release:region", "release:barcode", "release:medium",
		"release:declared_total", "release:genres", "release:composers", "release:comment", "release:credits",
		"disc:number", "disc:raw_number", "disc:declared_total",
		"track:title", "track:number", "track:raw_number", "track:genres", "track:composers", "track:comment", "track:credits":
		return true
	}
	return false
}

func readMetadataMode(ctx context.Context, tx *sql.Tx, key string, id int64, field string) (string, error) {
	var mode string
	err := tx.QueryRowContext(ctx, "SELECT mode FROM metadata_mode_change WHERE "+key+"=? AND field=? ORDER BY id DESC LIMIT 1", id, field).Scan(&mode)
	if errors.Is(err, sql.ErrNoRows) {
		return "default", nil
	}
	return mode, err
}

// key 来自固定业务入口；仅实际状态改变时追加事件，不复制字段值。
func setMetadataModeTx(ctx context.Context, tx *sql.Tx, key string, id int64, field, mode string) error {
	previous, err := readMetadataMode(ctx, tx, key, id, field)
	if err != nil || previous == mode {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO metadata_mode_change("+key+",field,previous_mode,mode,changed_at) VALUES(?,?,?,?,?)", id, field, previous, mode, associationStamp())
	return err
}

func (s *Store) SetMetadataMode(ctx context.Context, kind string, id int64, input MetadataModeRequest) error {
	scope, err := metadataTarget(kind)
	if err != nil || id <= 0 || !validMetadataMode(kind, input.Field, input.Mode) {
		return ErrInvalidReleaseData
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = readMetadataFields(ctx, tx, scope, id); err != nil {
		return err
	}
	if err = setMetadataModeTx(ctx, tx, scope.key, id, input.Field, input.Mode); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) MetadataModeHistory(ctx context.Context, kind string, id, after int64, limit int) ([]MetadataModeChange, error) {
	scope, err := metadataTarget(kind)
	if err != nil || id <= 0 || !validReleasePage(after, limit) {
		return nil, ErrInvalidReleaseData
	}
	rows, err := s.db.QueryContext(ctx, "SELECT id,field,previous_mode,mode,changed_at FROM metadata_mode_change WHERE "+scope.key+"=? AND id>? ORDER BY id LIMIT ?", id, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]MetadataModeChange, 0)
	for rows.Next() {
		var v MetadataModeChange
		if err = rows.Scan(&v.ID, &v.Field, &v.PreviousMode, &v.Mode, &v.ChangedAt); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func readMetadataModes(ctx context.Context, tx *sql.Tx, scope metadataScope, id int64) (map[string]string, error) {
	rows, err := tx.QueryContext(ctx, "SELECT field,mode FROM metadata_mode_change WHERE id IN (SELECT max(id) FROM metadata_mode_change WHERE "+scope.key+"=? GROUP BY field)", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]string)
	for rows.Next() {
		var field, mode string
		if err = rows.Scan(&field, &mode); err != nil {
			return nil, err
		}
		out[field] = mode
	}
	return out, rows.Err()
}

package archive

import (
	"context"
	"database/sql"
	"encoding/json"
)

// 仅用于 C01 新增的基础字段；既有核心字段与署名仍通过原有业务入口管理。
// nil 表示未知，空列表保留为明确的空多值；继承及明确清除在 C02 实现。
type MetadataFields struct {
	DeclaredTotal *int64   `json:"declared_total"`
	Genres        []string `json:"genres"`
	Composers     []string `json:"composers"`
	Comment       *string  `json:"comment"`
}

type MetadataChange struct {
	ID        int64           `json:"id"`
	Field     string          `json:"field"`
	Previous  json.RawMessage `json:"previous"`
	Value     json.RawMessage `json:"value"`
	ChangedAt string          `json:"changed_at"`
}

type metadataScope struct {
	key   string
	read  string
	write string
}

func metadataTarget(kind string) (metadataScope, error) {
	switch kind {
	case "release":
		return metadataScope{"release_id", "SELECT disc_total,genres_json,composers_json,comment FROM release WHERE id=?", "UPDATE release SET disc_total=?,genres_json=?,composers_json=?,comment=? WHERE id=?"}, nil
	case "disc":
		return metadataScope{"disc_id", "SELECT track_total,NULL,NULL,NULL FROM disc WHERE id=?", "UPDATE disc SET track_total=? WHERE id=?"}, nil
	case "track":
		return metadataScope{"track_id", "SELECT NULL,genres_json,composers_json,comment FROM release_track WHERE id=?", "UPDATE release_track SET genres_json=?,composers_json=?,comment=? WHERE id=?"}, nil
	default:
		return metadataScope{}, ErrInvalidReleaseData
	}
}

func validMetadataList(values []string) bool {
	if len(values) > 32 {
		return false
	}
	for _, value := range values {
		if !validReleaseText(value) {
			return false
		}
	}
	return true
}

func validMetadataFields(kind string, v MetadataFields) bool {
	if !validReleaseNumber(v.DeclaredTotal) || !validMetadataList(v.Genres) || !validMetadataList(v.Composers) || !validOptionalReleaseText(v.Comment) {
		return false
	}
	switch kind {
	case "release":
		return true
	case "disc":
		return v.Genres == nil && v.Composers == nil && v.Comment == nil
	case "track":
		return v.DeclaredTotal == nil
	default:
		return false
	}
}

type metadataReader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func readMetadataFields(ctx context.Context, db metadataReader, scope metadataScope, id int64) (MetadataFields, error) {
	var out MetadataFields
	var genres, composers *string
	err := db.QueryRowContext(ctx, scope.read, id).Scan(&out.DeclaredTotal, &genres, &composers, &out.Comment)
	if err != nil {
		return out, err
	}
	if genres != nil {
		if err = json.Unmarshal([]byte(*genres), &out.Genres); err != nil {
			return MetadataFields{}, err
		}
	}
	if composers != nil {
		if err = json.Unmarshal([]byte(*composers), &out.Composers); err != nil {
			return MetadataFields{}, err
		}
	}
	return out, nil
}

func (s *Store) MetadataFields(ctx context.Context, kind string, id int64) (MetadataFields, error) {
	scope, err := metadataTarget(kind)
	if err != nil || id <= 0 {
		return MetadataFields{}, ErrInvalidReleaseData
	}
	return readMetadataFields(ctx, s.db, scope, id)
}

// 所有 SQL 标识符来自固定业务白名单；不允许客户端指定表名或列名。
func (s *Store) SetMetadataFields(ctx context.Context, kind string, id int64, v MetadataFields) error {
	scope, err := metadataTarget(kind)
	if err != nil || id <= 0 || !validMetadataFields(kind, v) {
		return ErrInvalidReleaseData
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	old, err := readMetadataFields(ctx, tx, scope, id)
	if err != nil {
		return err
	}
	fields := []fieldChange{
		{"declared_total", old.DeclaredTotal, v.DeclaredTotal},
		{"genres", old.Genres, v.Genres},
		{"composers", old.Composers, v.Composers},
		{"comment", old.Comment, v.Comment},
	}
	changed, err := appendMetadataChanges(ctx, tx, scope.key, id, fields)
	if err != nil {
		return err
	}
	if !changed {
		return tx.Commit()
	}
	genres, err := json.Marshal(v.Genres)
	if err != nil {
		return err
	}
	composers, err := json.Marshal(v.Composers)
	if err != nil {
		return err
	}
	var args []any
	switch kind {
	case "release":
		args = []any{v.DeclaredTotal, string(genres), string(composers), v.Comment, id}
	case "disc":
		args = []any{v.DeclaredTotal, id}
	case "track":
		args = []any{string(genres), string(composers), v.Comment, id}
	}
	res, err := tx.ExecContext(ctx, scope.write, args...)
	if err != nil {
		return err
	}
	if err = releaseUpdateResult(res); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) MetadataChanges(ctx context.Context, kind string, id, after int64, limit int) ([]MetadataChange, error) {
	scope, err := metadataTarget(kind)
	if err != nil || id <= 0 || after < 0 || limit < 1 || limit > 500 {
		return nil, ErrInvalidReleaseData
	}
	rows, err := s.db.QueryContext(ctx, "SELECT id,field,previous_json,value_json,changed_at FROM metadata_change WHERE "+scope.key+"=? AND id>? ORDER BY id LIMIT ?", id, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]MetadataChange, 0)
	for rows.Next() {
		var v MetadataChange
		var before, value string
		if err = rows.Scan(&v.ID, &v.Field, &before, &value, &v.ChangedAt); err != nil {
			return nil, err
		}
		v.Previous, v.Value = json.RawMessage(before), json.RawMessage(value)
		out = append(out, v)
	}
	return out, rows.Err()
}

type fieldChange struct {
	name   string
	before any
	after  any
}

// key 只来自固定 metadataTarget 或三个既有核心写入入口。
func appendMetadataChanges(ctx context.Context, tx *sql.Tx, key string, id int64, fields []fieldChange) (bool, error) {
	changed := false
	stamp := associationStamp()
	for _, field := range fields {
		before, err := json.Marshal(field.before)
		if err != nil {
			return false, err
		}
		after, err := json.Marshal(field.after)
		if err != nil {
			return false, err
		}
		if string(before) == string(after) {
			continue
		}
		changed = true
		if _, err = tx.ExecContext(ctx, "INSERT INTO metadata_change("+key+",field,previous_json,value_json,changed_at) VALUES(?,?,?,?,?)", id, field.name, string(before), string(after), stamp); err != nil {
			return false, err
		}
	}
	return changed, nil
}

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
	ID                 int64                     `json:"id"`
	Field              string                    `json:"field"`
	Previous           json.RawMessage           `json:"previous"`
	Value              json.RawMessage           `json:"value"`
	ChangedAt          string                    `json:"changed_at"`
	Source             *MetadataAdoptionSource   `json:"source"`
	RestoredFromID     *int64                    `json:"restored_from_id"`
	RestoreSide        *string                   `json:"restore_side"`
	ExternalRequestKey *string                   `json:"external_request_key,omitempty"`
	MusicBrainzInitial *MusicBrainzInitialSource `json:"musicbrainz_initial,omitempty"`
	CUEInitial         *CUEInitialSource         `json:"cue_initial,omitempty"`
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
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = setMetadataFieldsTx(ctx, tx, kind, id, v); err != nil {
		return err
	}
	return tx.Commit()
}

func setMetadataFieldsTx(ctx context.Context, tx *sql.Tx, kind string, id int64, v MetadataFields) error {
	scope, err := metadataTarget(kind)
	if err != nil || id <= 0 || !validMetadataFields(kind, v) {
		return ErrInvalidReleaseData
	}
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
		return nil
	}
	return writeMetadataFieldsTx(ctx, tx, kind, scope, id, v)
}

// 调用方已验证固定 scope、kind 及字段；初始登记和人工编辑共用同一写入。
func writeMetadataFieldsTx(ctx context.Context, tx *sql.Tx, kind string, scope metadataScope, id int64, v MetadataFields) error {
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
	return nil
}

func (s *Store) MetadataChanges(ctx context.Context, kind string, id, after int64, limit int) ([]MetadataChange, error) {
	scope, err := metadataTarget(kind)
	if err != nil || id <= 0 || after < 0 || limit < 1 || limit > 500 {
		return nil, ErrInvalidReleaseData
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	rows, err := queryMetadataChanges(ctx, tx, "SELECT "+metadataChangeColumns+" FROM metadata_change WHERE "+scope.key+"=? AND id>? ORDER BY id LIMIT ?", id, after, limit)
	if err != nil {
		return nil, err
	}
	if err := annotateMusicBrainzInitialHistory(ctx, tx, kind, id, rows); err != nil {
		return nil, err
	}
	if err := annotateCUEInitialHistory(ctx, tx, kind, id, rows); err != nil {
		return nil, err
	}
	return rows, tx.Commit()
}

// 每个实际修改过的字段最多返回一条最近事件；没有历史的已有管理值不伪造来源。
func (s *Store) MetadataCurrentChanges(ctx context.Context, kind string, id int64) ([]MetadataChange, error) {
	scope, err := metadataTarget(kind)
	if err != nil || id <= 0 {
		return nil, ErrInvalidReleaseData
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err = readMetadataFields(ctx, tx, scope, id); err != nil {
		return nil, err
	}
	rows, err := readCurrentMetadataChanges(ctx, tx, scope, id)
	if err != nil {
		return nil, err
	}
	if err := annotateMusicBrainzInitialHistory(ctx, tx, kind, id, rows); err != nil {
		return nil, err
	}
	if err := annotateCUEInitialHistory(ctx, tx, kind, id, rows); err != nil {
		return nil, err
	}
	return rows, tx.Commit()
}

const metadataChangeColumns = "id,field,previous_json,value_json,changed_at,source_track_id,source_member_id,source_version_id,source_selections_json,restored_from_id,restore_side,external_request_key"

func scanMetadataChange(row interface{ Scan(...any) error }) (MetadataChange, error) {
	var v MetadataChange
	var before, value string
	var track, member, version *int64
	var selections *string
	if err := row.Scan(&v.ID, &v.Field, &before, &value, &v.ChangedAt, &track, &member, &version, &selections, &v.RestoredFromID, &v.RestoreSide, &v.ExternalRequestKey); err != nil {
		return v, err
	}
	v.Previous, v.Value = json.RawMessage(before), json.RawMessage(value)
	var err error
	v.Source, err = decodeAdoptionSource(track, member, version, selections)
	return v, err
}

func decodeAdoptionSource(track, member, version *int64, selections *string) (*MetadataAdoptionSource, error) {
	if track == nil && member == nil && version == nil && selections == nil {
		return nil, nil
	}
	if track == nil || member == nil || version == nil || selections == nil {
		return nil, ErrInvalidReleaseData
	}
	v := &MetadataAdoptionSource{MetadataRawSource: MetadataRawSource{TrackID: *track, TagSource: TagSource{MemberID: *member, VersionID: *version}}}
	if err := json.Unmarshal([]byte(*selections), &v.Selections); err != nil {
		return nil, err
	}
	return v, nil
}

type metadataQuerier interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func readCurrentMetadataChanges(ctx context.Context, db metadataQuerier, scope metadataScope, id int64) ([]MetadataChange, error) {
	return queryMetadataChanges(ctx, db, "SELECT "+metadataChangeColumns+" FROM metadata_change WHERE id IN (SELECT max(id) FROM metadata_change WHERE "+scope.key+"=? GROUP BY field) ORDER BY field", id)
}

func (s *Store) queryMetadataChanges(ctx context.Context, query string, args ...any) ([]MetadataChange, error) {
	return queryMetadataChanges(ctx, s.db, query, args...)
}

func queryMetadataChanges(ctx context.Context, db metadataQuerier, query string, args ...any) ([]MetadataChange, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]MetadataChange, 0)
	for rows.Next() {
		v, err := scanMetadataChange(rows)
		if err != nil {
			return nil, err
		}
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
		if err = setMetadataModeTx(ctx, tx, key, id, field.name, "default"); err != nil {
			return false, err
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO metadata_change("+key+",field,previous_json,value_json,changed_at) VALUES(?,?,?,?,?)", id, field.name, string(before), string(after), stamp); err != nil {
			return false, err
		}
	}
	return changed, nil
}

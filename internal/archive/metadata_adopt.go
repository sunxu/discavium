package archive

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
)

type MetadataRawSelection struct {
	Position int    `json:"position"`
	Comment  string `json:"comment"`
}

type MetadataAdoptionSource struct {
	MetadataRawSource
	Selections []MetadataRawSelection `json:"selections"`
}

type MetadataAdoption struct {
	Field  string                 `json:"field"`
	Source MetadataAdoptionSource `json:"source"`
}

// 明确选择原始位置；单值不自动择一，多值顺序由选择顺序决定。
func adoptedValue(kind, field string, comments []string, selections []MetadataRawSelection) (any, error) {
	if len(selections) < 1 || len(selections) > 32 {
		return nil, ErrInvalidReleaseData
	}
	var keys string
	switch kind + ":" + field {
	case "release:title":
		keys = "ALBUM"
	case "release:release_date":
		keys = "DATE"
	case "release:label":
		keys = "LABEL|ORGANIZATION"
	case "release:catalog_number":
		keys = "CATALOGNUMBER"
	case "release:declared_total":
		keys = "DISCTOTAL|TOTALDISCS|DISCNUMBER"
	case "disc:declared_total":
		keys = "TRACKTOTAL|TOTALTRACKS|TRACKNUMBER"
	case "disc:number", "disc:raw_number":
		keys = "DISCNUMBER"
	case "track:number", "track:raw_number":
		keys = "TRACKNUMBER"
	case "track:title":
		keys = "TITLE"
	case "release:genres", "track:genres":
		keys = "GENRE"
	case "release:composers", "track:composers":
		keys = "COMPOSER"
	case "release:comment", "track:comment":
		keys = "COMMENT"
	default:
		return nil, ErrInvalidReleaseData
	}
	multi := field == "genres" || field == "composers"
	if !multi && len(selections) != 1 {
		return nil, ErrInvalidReleaseData
	}
	values := make([]string, 0, len(selections))
	seen := make(map[int]bool)
	var selectedKey string
	for _, selection := range selections {
		if selection.Position < 0 || selection.Position >= len(comments) || seen[selection.Position] || comments[selection.Position] != selection.Comment {
			return nil, ErrReleaseConflict
		}
		seen[selection.Position] = true
		key, value, ok := strings.Cut(selection.Comment, "=")
		selectedKey = strings.ToUpper(key)
		if !ok || !strings.Contains("|"+keys+"|", "|"+selectedKey+"|") || strings.Contains(selectedKey, "|") || !validReleaseText(value) {
			return nil, ErrInvalidReleaseData
		}
		values = append(values, value)
	}
	if multi {
		return values, nil
	}
	value := values[0]
	if field == "number" || field == "declared_total" {
		if selectedKey == "DISCNUMBER" || selectedKey == "TRACKNUMBER" {
			suggestion := suggestTagNumber(finishTagField(TagField{Values: []string{value}}))
			number := suggestion.Number
			if field == "declared_total" {
				number = suggestion.Total
			}
			if number == nil {
				return nil, ErrInvalidReleaseData
			}
			return *number, nil
		}
		number, ok := positiveTagInt(strings.TrimSpace(value))
		if !ok {
			return nil, ErrInvalidReleaseData
		}
		return number, nil
	}
	return value, nil
}

// 复用核心及新增字段的事务写入函数，业务值仍只存于所属实体。
func applyAdoptedValue(ctx context.Context, tx *sql.Tx, kind string, id int64, field string, value any) error {
	switch field {
	case "declared_total", "genres", "composers", "comment":
		scope, err := metadataTarget(kind)
		if err != nil {
			return err
		}
		v, err := readMetadataFields(ctx, tx, scope, id)
		if err != nil {
			return err
		}
		switch field {
		case "declared_total":
			n := value.(int64)
			v.DeclaredTotal = &n
		case "genres":
			v.Genres = value.([]string)
		case "composers":
			v.Composers = value.([]string)
		case "comment":
			text := value.(string)
			v.Comment = &text
		}
		return setMetadataFieldsTx(ctx, tx, kind, id, v)
	}
	switch kind {
	case "release":
		v, err := readRelease(ctx, tx, id)
		if err != nil {
			return err
		}
		text := value.(string)
		switch field {
		case "title":
			v.Title = text
		case "release_date":
			v.Date = &text
		case "label":
			v.Label = &text
		case "catalog_number":
			v.CatalogNumber = &text
		default:
			return ErrInvalidReleaseData
		}
		return updateReleaseTx(ctx, tx, v)
	case "disc":
		v, err := readDisc(ctx, tx, id)
		if err != nil {
			return err
		}
		switch field {
		case "number":
			n := value.(int64)
			v.Number = &n
		case "raw_number":
			text := value.(string)
			v.RawNumber = &text
		default:
			return ErrInvalidReleaseData
		}
		return updateDiscTx(ctx, tx, v)
	case "track":
		v, err := readReleaseTrack(ctx, tx, id)
		if err != nil {
			return err
		}
		switch field {
		case "number":
			n := value.(int64)
			v.Number = &n
		case "raw_number":
			text := value.(string)
			v.RawNumber = &text
		case "title":
			text := value.(string)
			v.Title = &text
		default:
			return ErrInvalidReleaseData
		}
		return updateReleaseTrackTx(ctx, tx, v)
	default:
		return ErrInvalidReleaseData
	}
}

// 新采用要求当前登记观察且成员仍有效；历史凭据仍可只读查询。
func (s *Store) AdoptMetadata(ctx context.Context, kind string, id int64, input MetadataAdoption) error {
	scope, err := metadataTarget(kind)
	if err != nil || id <= 0 {
		return ErrInvalidReleaseData
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	source := input.Source
	raw, err := readAdoptableRawTags(ctx, tx, kind, id, source.MetadataRawSource)
	if err != nil {
		return err
	}
	value, err := adoptedValue(kind, input.Field, raw.Comments, source.Selections)
	if err != nil {
		return err
	}
	query := "SELECT " + metadataChangeColumns + " FROM metadata_change WHERE " + scope.key + "=? AND field=? ORDER BY id DESC LIMIT 1"
	before, err := scanMetadataChange(tx.QueryRowContext(ctx, query, id, input.Field))
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err = applyAdoptedValue(ctx, tx, kind, id, input.Field, value); err != nil {
		return err
	}
	after, err := scanMetadataChange(tx.QueryRowContext(ctx, query, id, input.Field))
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err = setMetadataModeTx(ctx, tx, scope.key, id, input.Field, "default"); err != nil {
		return err
	}
	if after.ID == before.ID {
		// 相同业务值但不同来源仍是一次来源变更；同源重复提交不新增历史。
		if reflect.DeepEqual(before.Source, &source) {
			return tx.Commit()
		}
		encoded, err := json.Marshal(value)
		if err != nil {
			return err
		}
		result, err := tx.ExecContext(ctx, "INSERT INTO metadata_change("+scope.key+",field,previous_json,value_json,changed_at) VALUES(?,?,?,?,?)", id, input.Field, string(encoded), string(encoded), associationStamp())
		if err != nil {
			return err
		}
		after.ID, err = result.LastInsertId()
		if err != nil {
			return err
		}
	}
	selections, err := json.Marshal(source.Selections)
	if err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, "UPDATE metadata_change SET source_track_id=?,source_member_id=?,source_version_id=?,source_selections_json=? WHERE id=?", source.TrackID, source.MemberID, source.VersionID, string(selections), after.ID)
	if err != nil {
		return err
	}
	if err = releaseUpdateResult(result); err != nil {
		return err
	}
	return tx.Commit()
}

func readAdoptableRawTags(ctx context.Context, tx *sql.Tx, kind string, id int64, source MetadataRawSource) (MetadataRawTags, error) {
	raw, err := readMetadataRawTags(ctx, tx, kind, id, source)
	if err != nil {
		return raw, err
	}
	var active bool
	if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM archive_member WHERE id=? AND ended_at IS NULL)", source.MemberID).Scan(&active); err != nil {
		return raw, err
	}
	if !active || raw.Observation != "observed_unverified" {
		return raw, ErrReleaseConflict
	}
	return raw, nil
}

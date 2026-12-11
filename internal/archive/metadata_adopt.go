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
	case "release:region":
		keys = "RELEASECOUNTRY"
	case "release:barcode":
		keys = "BARCODE"
	case "release:medium":
		keys = "MEDIA"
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

// 采用与恢复共用类型化字段写入，业务值仍只存于所属实体。
func applyMetadataValue(ctx context.Context, tx *sql.Tx, kind string, id int64, field string, value json.RawMessage) error {
	if !validMetadataMode(kind, field, "default") || field == "credits" {
		return ErrInvalidReleaseData
	}
	switch field {
	case "region", "barcode", "medium":
		if kind != "release" {
			return ErrInvalidReleaseData
		}
		v, err := readReleaseEditionDetails(ctx, tx, id)
		if err != nil {
			return err
		}
		var target **string
		switch field {
		case "region":
			target = &v.Region
		case "barcode":
			target = &v.Barcode
		case "medium":
			target = &v.Medium
		}
		if err = json.Unmarshal(value, target); err != nil {
			return ErrInvalidReleaseData
		}
		return setReleaseEditionDetailsTx(ctx, tx, id, v)
	case "declared_total", "genres", "composers", "comment":
		scope, err := metadataTarget(kind)
		if err != nil {
			return err
		}
		v, err := readMetadataFields(ctx, tx, scope, id)
		if err != nil {
			return err
		}
		var target any
		switch field {
		case "declared_total":
			target = &v.DeclaredTotal
		case "genres":
			target = &v.Genres
		case "composers":
			target = &v.Composers
		case "comment":
			target = &v.Comment
		}
		if err = json.Unmarshal(value, target); err != nil {
			return ErrInvalidReleaseData
		}
		return setMetadataFieldsTx(ctx, tx, kind, id, v)
	}
	switch kind {
	case "release":
		v, err := readRelease(ctx, tx, id)
		if err != nil {
			return err
		}
		var target any
		switch field {
		case "title":
			// json null 不得被解释为保持原必填标题。
			v.Title = ""
			target = &v.Title
		case "edition":
			target = &v.Edition
		case "release_date":
			target = &v.Date
		case "label":
			target = &v.Label
		case "catalog_number":
			target = &v.CatalogNumber
		default:
			return ErrInvalidReleaseData
		}
		if err = json.Unmarshal(value, target); err != nil {
			return ErrInvalidReleaseData
		}
		return updateReleaseTx(ctx, tx, v)
	case "disc":
		v, err := readDisc(ctx, tx, id)
		if err != nil {
			return err
		}
		var target any
		switch field {
		case "number":
			target = &v.Number
		case "raw_number":
			target = &v.RawNumber
		default:
			return ErrInvalidReleaseData
		}
		if err = json.Unmarshal(value, target); err != nil {
			return ErrInvalidReleaseData
		}
		return updateDiscTx(ctx, tx, v)
	case "track":
		v, err := readReleaseTrack(ctx, tx, id)
		if err != nil {
			return err
		}
		var target any
		switch field {
		case "number":
			target = &v.Number
		case "raw_number":
			target = &v.RawNumber
		case "title":
			target = &v.Title
		default:
			return ErrInvalidReleaseData
		}
		if err = json.Unmarshal(value, target); err != nil {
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
	encoded, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if err = applyMetadataEvidenceTx(ctx, tx, kind, scope, id, input.Field, encoded, &source, nil, nil); err != nil {
		return err
	}
	return tx.Commit()
}

// 仅写入本次产生的历史行，原历史不可覆写。恢复引用与原始来源是独立证据。
func applyMetadataEvidenceTx(ctx context.Context, tx *sql.Tx, kind string, scope metadataScope, id int64, field string, value json.RawMessage, source *MetadataAdoptionSource, restoredFrom *int64, restoreSide *string) error {
	return applyMetadataEvidenceWithExternalTx(ctx, tx, kind, scope, id, field, value, source, restoredFrom, restoreSide, nil)
}

func applyMetadataEvidenceWithExternalTx(ctx context.Context, tx *sql.Tx, kind string, scope metadataScope, id int64, field string, value json.RawMessage, source *MetadataAdoptionSource, restoredFrom *int64, restoreSide, externalKey *string) error {
	if externalKey != nil && (source != nil || kind != "release" && (kind != "track" || field != "title")) {
		return ErrInvalidReleaseData
	}
	query := "SELECT " + metadataChangeColumns + " FROM metadata_change WHERE " + scope.key + "=? AND field=? ORDER BY id DESC LIMIT 1"
	before, err := scanMetadataChange(tx.QueryRowContext(ctx, query, id, field))
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	mode, err := readMetadataMode(ctx, tx, scope.key, id, field)
	if err != nil {
		return err
	}
	if err = applyMetadataValue(ctx, tx, kind, id, field, value); err != nil {
		return err
	}
	after, err := scanMetadataChange(tx.QueryRowContext(ctx, query, id, field))
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err = setMetadataModeTx(ctx, tx, scope.key, id, field, "default"); err != nil {
		return err
	}
	if after.ID == before.ID {
		// 同值同来源且无状态改变是幂等操作；不同来源须追加事件。
		if reflect.DeepEqual(before.Source, source) && reflect.DeepEqual(before.ExternalRequestKey, externalKey) && before.ID > 0 && (restoredFrom == nil || mode == "default" && reflect.DeepEqual(before.RestoredFromID, restoredFrom) && reflect.DeepEqual(before.RestoreSide, restoreSide)) {
			return nil
		}
		if before.ID == 0 && source == nil && externalKey == nil {
			return nil
		}
		result, err := tx.ExecContext(ctx, "INSERT INTO metadata_change("+scope.key+",field,previous_json,value_json,changed_at) VALUES(?,?,?,?,?)", id, field, string(value), string(value), associationStamp())
		if err != nil {
			return err
		}
		after.ID, err = result.LastInsertId()
		if err != nil {
			return err
		}
	}
	var track, member, version any
	var selections any
	if source != nil {
		encoded, err := json.Marshal(source.Selections)
		if err != nil {
			return err
		}
		track, member, version, selections = source.TrackID, source.MemberID, source.VersionID, string(encoded)
	}
	result, err := tx.ExecContext(ctx, "UPDATE metadata_change SET source_track_id=?,source_member_id=?,source_version_id=?,source_selections_json=?,restored_from_id=?,restore_side=?,external_request_key=? WHERE id=?", track, member, version, selections, restoredFrom, restoreSide, externalKey, after.ID)
	if err != nil {
		return err
	}
	return releaseUpdateResult(result)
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

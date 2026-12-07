package archive

import (
	"context"
	"database/sql"
	"encoding/json"
	"reflect"

	"github.com/sunxu/discavium/internal/cue"
)

// 只描述本次新建对象的可明确采用字段；0 是发行，正数是 CUE 原轨号。
type CUEInitialSelection struct {
	TrackNumber int      `json:"track_number"`
	Field       string   `json:"field"`
	Lines       []int    `json:"lines"`
	Values      []string `json:"values,omitempty"`
}

type CUEInitialField struct {
	CUEInitialSelection
	Value string `json:"value"`
}

type CUEInitialAdoption struct {
	CUEInitialField
	TargetID int64 `json:"target_id"`
}

// 新建附加字段复用原有 MetadataFields 语义，不补造初始编辑历史。
func cueInitialExtraValue(field CUEInitialField) (json.RawMessage, error) {
	if field.Field == "genres" {
		return json.Marshal(field.Values)
	}
	return json.Marshal(field.Value)
}

func writeCUEInitialExtraTx(ctx context.Context, tx *sql.Tx, kind string, id int64, field CUEInitialField) error {
	scope, err := metadataTarget(kind)
	if err != nil {
		return err
	}
	v, err := readMetadataFields(ctx, tx, scope, id)
	if err != nil {
		return err
	}
	switch field.Field {
	case "comment":
		v.Comment = &field.Value
	case "genres":
		v.Genres = field.Values
	default:
		return ErrInvalidReleaseData
	}
	if !validMetadataFields(kind, v) {
		return ErrInvalidReleaseData
	}
	return writeMetadataFieldsTx(ctx, tx, kind, scope, id, v)
}

func cueInitialCandidates(p CUERegistrationProposal) []CUEInitialField {
	out := []CUEInitialField{}
	add := func(number int, fields []cue.DocumentField, key, field string) {
		value := uniqueCUEField(fields, key)
		if value == nil || field == "release_date" && !validReleaseDate(value) {
			return
		}
		item := CUEInitialField{CUEInitialSelection: CUEInitialSelection{TrackNumber: number, Field: field}, Value: *value}
		for _, f := range fields {
			if f.Key == key {
				if f.Line <= 0 {
					return
				}
				item.Lines = append(item.Lines, f.Line)
				if field == "comment" {
					item.Values = append(item.Values, f.Value)
				}
			}
		}
		if len(item.Lines) > 0 {
			out = append(out, item)
		}
	}
	addGenres := func(number int, fields []cue.DocumentField) {
		item := CUEInitialField{CUEInitialSelection: CUEInitialSelection{TrackNumber: number, Field: "genres"}}
		for _, f := range fields {
			if f.Key != "REM GENRE" {
				continue
			}
			if f.Line <= 0 || !validReleaseText(f.Value) {
				return
			}
			item.Lines = append(item.Lines, f.Line)
			item.Values = append(item.Values, f.Value)
		}
		if len(item.Values) > 0 && validMetadataList(item.Values) {
			out = append(out, item)
		}
	}
	if p.DraftRelease != nil {
		add(0, p.Document.Fields, "TITLE", "title")
		add(0, p.Document.Fields, "REM DATE", "release_date")
		add(0, p.Document.Fields, "REM COMMENT", "comment")
		addGenres(0, p.Document.Fields)
	}
	for _, t := range p.Tracks {
		if t.Draft == nil {
			continue
		}
		for _, source := range p.Document.Tracks {
			if source.Number == t.Number {
				add(t.Number, source.Fields, "TITLE", "title")
				add(t.Number, source.Fields, "REM COMMENT", "comment")
				addGenres(t.Number, source.Fields)
				break
			}
		}
	}
	return out
}

// 只接受服务器重新读取的候选与全部对应行号；管理草案须确实保留所选原值。
// 人工同值登记不是采用；没有选择时不生成来源事实，也不修改既有发行/曲目。
func reviewCUEInitialFields(p CUERegistrationProposal, input CUERegistrationInput) ([]CUEInitialField, error) {
	selected := make([]CUEInitialField, 0, len(input.AdoptedFields))
	type fieldKey struct {
		track int
		field string
	}
	seen := map[fieldKey]bool{}
	for _, selection := range input.AdoptedFields {
		key := fieldKey{selection.TrackNumber, selection.Field}
		if seen[key] || len(selection.Lines) == 0 {
			return nil, ErrInvalidReleaseData
		}
		seen[key] = true
		var candidate *CUEInitialField
		for i := range p.InitialFields {
			if reflect.DeepEqual(selection, p.InitialFields[i].CUEInitialSelection) {
				candidate = &p.InitialFields[i]
				break
			}
		}
		if candidate == nil {
			return nil, ErrReleaseConflict
		}
		if selection.Field == "comment" || selection.Field == "genres" {
			// 附加字段的请求包含完整原始值及行号，只允许本次新增对象。
			if selection.TrackNumber == 0 && input.NewRelease == nil {
				return nil, ErrReleaseConflict
			}
			if selection.TrackNumber > 0 {
				found := false
				for _, t := range input.Additions {
					found = found || t.Number != nil && int64(selection.TrackNumber) == *t.Number
				}
				if !found {
					return nil, ErrReleaseConflict
				}
			}
			selected = append(selected, *candidate)
			continue
		}
		var value *string
		if selection.TrackNumber == 0 && input.NewRelease != nil {
			switch selection.Field {
			case "title":
				value = &input.NewRelease.Title
			case "release_date":
				value = input.NewRelease.Date
			}
		} else if selection.TrackNumber > 0 && selection.Field == "title" {
			for _, t := range input.Additions {
				if t.Number != nil && int64(selection.TrackNumber) == *t.Number {
					value = t.Title
					break
				}
			}
		}
		if value == nil || *value != candidate.Value {
			return nil, ErrReleaseConflict
		}
		selected = append(selected, *candidate)
	}
	return selected, nil
}

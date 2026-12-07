package archive

import (
	"context"
	"database/sql"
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

func cueInitialCandidates(p CUERegistrationProposal) []CUEInitialField {
	out := []CUEInitialField{}
	add := func(number int, fields []cue.DocumentField, key, field string) {
		value := uniqueCUEField(fields, key)
		if value == nil || field == "release_date" && !validReleaseDate(value) {
			return
		}
		item := CUEInitialField{CUEInitialSelection: CUEInitialSelection{TrackNumber: number, Field: field}, Value: *value}
		if field == "comment" {
			item.Values = []string{*value}
		}
		for _, f := range fields {
			if f.Key == key {
				if f.Line <= 0 {
					return
				}
				item.Lines = append(item.Lines, f.Line)
			}
		}
		if len(item.Lines) > 0 {
			out = append(out, item)
		}
	}
	addREM := func(number int, fields []cue.DocumentField) {
		// GENRE 为有序多值；完整保留声明及行号，不拆分、去重或截断。
		item := CUEInitialField{CUEInitialSelection: CUEInitialSelection{TrackNumber: number, Field: "genres"}}
		valid := true
		for _, f := range fields {
			if f.Key != "REM GENRE" {
				continue
			}
			if f.Line <= 0 || !validReleaseText(f.Value) || len(item.Values) >= 32 {
				valid = false
				break
			}
			item.Lines = append(item.Lines, f.Line)
			item.Values = append(item.Values, f.Value)
		}
		if valid && len(item.Values) > 0 {
			out = append(out, item)
		}
		// COMMENT 为单值；不一致声明只保留原始资料。
		add(number, fields, "REM COMMENT", "comment")
	}
	if p.DraftRelease != nil {
		add(0, p.Document.Fields, "TITLE", "title")
		add(0, p.Document.Fields, "REM DATE", "release_date")
		addREM(0, p.Document.Fields)
	}
	for _, t := range p.Tracks {
		if t.Draft == nil {
			continue
		}
		for _, source := range p.Document.Tracks {
			if source.Number == t.Number {
				add(t.Number, source.Fields, "TITLE", "title")
				addREM(t.Number, source.Fields)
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
		if selection.Field == "genres" || selection.Field == "comment" {
			// 只能采用到本次实际登记的对象；候选的行号及有序值已完整核对。
			newTarget := selection.TrackNumber == 0 && input.NewRelease != nil
			for _, t := range input.Additions {
				if selection.TrackNumber > 0 && t.Number != nil && int64(selection.TrackNumber) == *t.Number {
					newTarget = true
					break
				}
			}
			if !newTarget {
				return nil, ErrReleaseConflict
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

// 只在新建对象尚未形成历史的同一 CUE 确认事务内登记原始多值/单值。
// 复用既有字段写入；不把初始登记伪造为人工修改历史。
func applyCUEInitialMetadata(ctx context.Context, tx *sql.Tx, kind string, id int64, field CUEInitialField) error {
	if field.Field != "genres" && field.Field != "comment" {
		return nil
	}
	scope, err := metadataTarget(kind)
	if err != nil || (kind != "release" && kind != "track") || id <= 0 {
		return ErrInvalidReleaseData
	}
	v, err := readMetadataFields(ctx, tx, scope, id)
	if err != nil {
		return err
	}
	switch field.Field {
	case "genres":
		if v.Genres != nil || len(field.Values) == 0 || len(field.Values) != len(field.Lines) {
			return ErrReleaseConflict
		}
		v.Genres = field.Values
	case "comment":
		if v.Comment != nil || len(field.Values) != 1 || field.Values[0] != field.Value {
			return ErrReleaseConflict
		}
		v.Comment = &field.Value
	}
	if !validMetadataFields(kind, v) {
		return ErrInvalidReleaseData
	}
	return writeMetadataFieldsTx(ctx, tx, kind, scope, id, v)
}

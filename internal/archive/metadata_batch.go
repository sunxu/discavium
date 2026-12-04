package archive

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
)

const MaxMetadataBatchTracks = 100

type MetadataBatchRequest struct {
	TrackIDs  []int64         `json:"track_ids"`
	Field     string          `json:"field"`
	Operation string          `json:"operation"`
	Value     json.RawMessage `json:"value,omitempty"`
}

type BatchNumberCheck struct {
	DeclaredTotal *int64   `json:"declared_total"`
	TotalRevision int64    `json:"total_revision"`
	OccupantID    *int64   `json:"occupant_id"`
	Conflicts     []string `json:"conflicts"`
}

type MetadataBatchItem struct {
	TrackID      int64             `json:"track_id"`
	DiscID       int64             `json:"disc_id"`
	Before       EffectiveField    `json:"before"`
	After        EffectiveField    `json:"after"`
	LocalHistory int64             `json:"local_history_id"`
	ModeRevision int64             `json:"mode_revision"`
	NumberCheck  *BatchNumberCheck `json:"number_check,omitempty"`
	CreditState  *BatchCreditState `json:"credit_state,omitempty"`
	CoverBefore  *CoverView        `json:"cover_before,omitempty"`
	CoverAfter   *CoverView        `json:"cover_after,omitempty"`
}

type MetadataBatchPreview struct {
	ReleaseID int64                `json:"release_id"`
	Request   MetadataBatchRequest `json:"request"`
	Items     []MetadataBatchItem  `json:"items"`
	Token     string               `json:"token"`
}

// 固定曲目标量、多值与对应投影模式；编号不推断、不自动重排。
func normalizeMetadataBatch(input MetadataBatchRequest) (MetadataBatchRequest, error) {
	if len(input.TrackIDs) == 0 || len(input.TrackIDs) > MaxMetadataBatchTracks {
		return input, ErrInvalidReleaseData
	}
	switch input.Field {
	case "title", "number", "raw_number", "genres", "composers", "comment", "credits", "cover":
	default:
		return input, ErrInvalidReleaseData
	}
	input.TrackIDs = append([]int64(nil), input.TrackIDs...)
	sort.Slice(input.TrackIDs, func(i, j int) bool { return input.TrackIDs[i] < input.TrackIDs[j] })
	for i, id := range input.TrackIDs {
		if id <= 0 || i > 0 && id == input.TrackIDs[i-1] {
			return input, ErrInvalidReleaseData
		}
	}
	switch input.Operation {
	case "set":
		if len(input.Value) == 0 {
			return input, ErrInvalidReleaseData
		}
		var value any
		if input.Field == "genres" || input.Field == "composers" {
			var list []string
			if json.Unmarshal(input.Value, &list) != nil || !validMetadataList(list) {
				return input, ErrInvalidReleaseData
			}
			// JSON null 成员不能被当成文本；字符串类型由现有校验限制。
			value = list
		} else if input.Field == "credits" {
			credits, err := decodeBatchCredits(input.Value)
			if err != nil {
				return input, err
			}
			value = credits
		} else if input.Field == "cover" {
			var historyID int64
			if json.Unmarshal(input.Value, &historyID) != nil || historyID <= 0 {
				return input, ErrInvalidReleaseData
			}
			value = historyID
		} else if input.Field == "number" {
			var number *int64
			if json.Unmarshal(input.Value, &number) != nil || !validReleaseNumber(number) {
				return input, ErrInvalidReleaseData
			}
			value = number
		} else {
			var text *string
			if json.Unmarshal(input.Value, &text) != nil || !validOptionalReleaseText(text) {
				return input, ErrInvalidReleaseData
			}
			value = text
		}
		var err error
		input.Value, err = json.Marshal(value)
		if err != nil {
			return input, err
		}
	case "default", "cleared", "inherit":
		if len(input.Value) != 0 || (input.Field == "cover" && input.Operation == "inherit") || (input.Field != "cover" && !validMetadataMode("track", input.Field, input.Operation)) {
			return input, ErrInvalidReleaseData
		}
	default:
		return input, ErrInvalidReleaseData
	}
	return input, nil
}

func metadataModeRevision(ctx context.Context, tx *sql.Tx, key string, id int64, field string) (int64, error) {
	var revision int64
	err := tx.QueryRowContext(ctx, "SELECT coalesce(max(id),0) FROM metadata_mode_change WHERE "+key+"=? AND field=?", id, field).Scan(&revision)
	return revision, err
}

func trackBatchValue(track ReleaseTrack, fields MetadataFields, field string) any {
	switch field {
	case "title":
		return track.Title
	case "number":
		return track.Number
	case "raw_number":
		return track.RawNumber
	case "comment":
		return fields.Comment
	case "genres":
		return fields.Genres
	case "composers":
		return fields.Composers
	}
	return nil
}

func projectBatchTrack(track, parent effectiveOwner, field string, value any, parentFields MetadataFields) (EffectiveField, error) {
	switch field {
	case "genres":
		return projectTrackList(track, parent, field, value.([]string), parentFields.Genres)
	case "composers":
		return projectTrackList(track, parent, field, value.([]string), parentFields.Composers)
	case "title":
		return track.field("track_title", field, value, false)
	case "number":
		return track.field("track_number", field, value, false)
	case "raw_number":
		return track.field("track_raw_number", field, value, false)
	default:
		return track.field(field, field, value, false)
	}
}

// 全程只读，不试写、不创建临时历史。依赖包含本地隐藏的管理历史及父级相关字段版本，
// 因而即使当前覆盖或清除阻断继承，后续确认也能拒绝已变化的预览。
func readMetadataBatchPreview(ctx context.Context, tx *sql.Tx, releaseID int64, input MetadataBatchRequest) (MetadataBatchPreview, error) {
	out := MetadataBatchPreview{ReleaseID: releaseID, Request: input, Items: make([]MetadataBatchItem, 0, len(input.TrackIDs))}
	if releaseID <= 0 {
		return out, ErrInvalidReleaseData
	}
	parent, pf, err := readEffectiveOwner(ctx, tx, "release", releaseID)
	if err != nil {
		return out, err
	}
	var parentField *EffectiveField
	var parentRevision int64
	var parentCreditState *BatchCreditState
	var parentCredits []CreditHistory
	var requestedCredits []ArtistCredit
	var parentCover *CoverChange
	var proposedCover CoverChange
	if input.Field == "cover" {
		v, err := currentCover(ctx, tx, "release_id", releaseID)
		if err != nil {
			return out, err
		}
		parentCover = &v
		proposedCover, err = batchCoverSelection(ctx, tx, releaseID, input)
		if err != nil {
			return out, err
		}
	}
	if input.Field == "credits" {
		parentCreditState, parentCredits, err = readBatchCreditState(ctx, tx, "release", releaseID)
		if err != nil {
			return out, err
		}
		v, err := effectiveCreditField(parent, "album_credits", parentCredits, false)
		if err != nil {
			return out, err
		}
		parentField = &v
		parentRevision, err = metadataModeRevision(ctx, tx, "release_id", releaseID, "credits")
		if err != nil {
			return out, err
		}
		if input.Operation == "set" {
			requestedCredits, err = decodeBatchCredits(input.Value)
			if err != nil {
				return out, err
			}
			if err = validateBatchArtists(ctx, tx, requestedCredits); err != nil {
				return out, err
			}
		}
	}
	if input.Field == "genres" || input.Field == "composers" {
		list := pf.Genres
		if input.Field == "composers" {
			list = pf.Composers
		}
		v, err := parent.field(input.Field, input.Field, list, false)
		if err != nil {
			return out, err
		}
		parentField = &v
		parentRevision, err = metadataModeRevision(ctx, tx, "release_id", releaseID, input.Field)
		if err != nil {
			return out, err
		}
	}
	for _, id := range input.TrackIDs {
		track, err := readReleaseTrack(ctx, tx, id)
		if errors.Is(err, sql.ErrNoRows) {
			return out, ErrReleaseConflict
		}
		if err != nil {
			return out, err
		}
		disc, err := readDisc(ctx, tx, track.DiscID)
		if err != nil {
			return out, err
		}
		if disc.ReleaseID != releaseID {
			return out, ErrReleaseConflict
		}
		if input.Field == "cover" {
			item, err := previewBatchCover(ctx, tx, track, releaseID, *parentCover, proposedCover)
			if err != nil {
				return out, err
			}
			out.Items = append(out.Items, item)
			continue
		}
		owner, fields, err := readEffectiveOwner(ctx, tx, "track", id)
		if err != nil {
			return out, err
		}
		if input.Field == "credits" {
			item, err := previewBatchCredits(ctx, tx, track, owner, parent, parentCredits, input.Operation, requestedCredits)
			if err != nil {
				return out, err
			}
			out.Items = append(out.Items, item)
			continue
		}
		value := trackBatchValue(track, fields, input.Field)
		before, err := projectBatchTrack(owner, parent, input.Field, value, pf)
		if err != nil {
			return out, err
		}
		item := MetadataBatchItem{TrackID: id, DiscID: track.DiscID, Before: before, LocalHistory: owner.changes[input.Field].ID}
		item.ModeRevision, err = metadataModeRevision(ctx, tx, "track_id", id, input.Field)
		if err != nil {
			return out, err
		}
		if input.Operation == "set" {
			old, err := json.Marshal(value)
			if err != nil {
				return out, err
			}
			if !bytes.Equal(old, input.Value) {
				owner.modes[input.Field] = "default"
				// 预览人工修改不伪造未来历史 ID。
				owner.changes[input.Field] = MetadataChange{}
				if input.Field == "genres" || input.Field == "composers" {
					var list []string
					if err = json.Unmarshal(input.Value, &list); err != nil {
						return out, err
					}
					value = list
				} else if input.Field == "number" {
					var number *int64
					if err = json.Unmarshal(input.Value, &number); err != nil {
						return out, err
					}
					value = number
				} else {
					var text *string
					if err = json.Unmarshal(input.Value, &text); err != nil {
						return out, err
					}
					value = text
				}
			}
		} else {
			owner.modes[input.Field] = input.Operation
		}
		item.After, err = projectBatchTrack(owner, parent, input.Field, value, pf)
		if err != nil {
			return out, err
		}
		out.Items = append(out.Items, item)
	}
	if input.Field == "number" && input.Operation == "set" {
		if err = checkBatchNumbers(ctx, tx, &out); err != nil {
			return out, err
		}
	}
	// 请求已规范化；哈希绑定所有选中对象、前后值和实际父级依赖，不是授权凭据。
	raw, err := json.Marshal(struct {
		Preview        MetadataBatchPreview
		Parent         *EffectiveField
		ParentRevision int64
		ParentCredits  *BatchCreditState
		ParentCover    *CoverChange
	}{out, parentField, parentRevision, parentCreditState, parentCover})
	if err != nil {
		return out, err
	}
	digest := sha256.Sum256(raw)
	out.Token = hex.EncodeToString(digest[:])
	return out, nil
}

func (s *Store) PreviewMetadataBatch(ctx context.Context, releaseID int64, input MetadataBatchRequest) (MetadataBatchPreview, error) {
	input, err := normalizeMetadataBatch(input)
	if err != nil {
		return MetadataBatchPreview{}, err
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return MetadataBatchPreview{}, err
	}
	defer tx.Rollback()
	out, err := readMetadataBatchPreview(ctx, tx, releaseID, input)
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}

// 仅检查固定目标编号；NULL 不占用位置。不同碟片编号相同合法。
// 同碟多个目标同号、未选中占位及声明总数均显式列出，不试写或自动换号。
func checkBatchNumbers(ctx context.Context, tx *sql.Tx, out *MetadataBatchPreview) error {
	var number *int64
	if err := json.Unmarshal(out.Request.Value, &number); err != nil {
		return err
	}
	if number == nil {
		return nil
	}
	counts := make(map[int64]int)
	for _, item := range out.Items {
		counts[item.DiscID]++
	}
	for i := range out.Items {
		item := &out.Items[i]
		check := &BatchNumberCheck{Conflicts: make([]string, 0)}
		err := tx.QueryRowContext(ctx, "SELECT track_total,(SELECT coalesce(max(id),0) FROM metadata_change WHERE disc_id=d.id AND field='declared_total'),(SELECT id FROM release_track WHERE disc_id=d.id AND number=?) FROM disc d WHERE d.id=?", *number, item.DiscID).Scan(&check.DeclaredTotal, &check.TotalRevision, &check.OccupantID)
		if err != nil {
			return err
		}
		if counts[item.DiscID] > 1 {
			check.Conflicts = append(check.Conflicts, "duplicate_batch_number")
		}
		if check.OccupantID != nil && *check.OccupantID != item.TrackID {
			check.Conflicts = append(check.Conflicts, "number_occupied")
		}
		if check.DeclaredTotal != nil && *number > *check.DeclaredTotal {
			check.Conflicts = append(check.Conflicts, "exceeds_declared_total")
		}
		item.NumberCheck = check
	}
	return nil
}

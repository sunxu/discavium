package archive

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"strings"

	"github.com/sunxu/discavium/internal/musicbrainz"
)

type ReviewedMusicBrainzFields struct {
	RequestKey  string   `json:"request_key"`
	ReleaseMBID string   `json:"release_mbid"`
	Token       string   `json:"token"`
	Fields      []string `json:"fields"`
}

type MusicBrainzFieldAdopted struct {
	Field            string  `json:"field"`
	ValueHistoryID   int64   `json:"value_history_id"`
	CreditHistoryIDs []int64 `json:"credit_history_ids,omitempty"`
}

type MusicBrainzFieldAdoptionReceipt struct {
	ReleaseID   int64                     `json:"release_id"`
	RequestKey  string                    `json:"request_key"`
	Namespace   string                    `json:"namespace"`
	License     string                    `json:"license"`
	ConfirmedAt string                    `json:"confirmed_at"`
	Preview     MusicBrainzFieldPreview   `json:"preview"`
	Adopted     []MusicBrainzFieldAdopted `json:"adopted"`
}

func normalizeReviewedMusicBrainzFields(input ReviewedMusicBrainzFields) (ReviewedMusicBrainzFields, error) {
	if !validBatchKey(input.RequestKey) || len(input.ReleaseMBID) != 36 || len(input.Token) != 64 || len(input.Fields) < 1 || len(input.Fields) > 32 {
		return input, ErrInvalidReleaseData
	}
	if _, err := hex.DecodeString(input.Token); err != nil {
		return input, ErrInvalidReleaseData
	}
	input.Fields = append([]string(nil), input.Fields...)
	sort.Strings(input.Fields)
	for i, field := range input.Fields {
		switch field {
		case "title", "release_date", "label", "catalog_number", "release_credits":
		default:
			prefix, rawID, ok := strings.Cut(field, ":")
			id, err := strconv.ParseInt(rawID, 10, 64)
			if !ok || (prefix != "track_title" && prefix != "track_credits") || err != nil || id <= 0 || rawID != strconv.FormatInt(id, 10) {
				return input, ErrInvalidReleaseData
			}
		}
		if i > 0 && field == input.Fields[i-1] {
			return input, ErrInvalidReleaseData
		}
	}
	return input, nil
}

// ConfirmMusicBrainzFields 仅采用明确选择的字段。可信快照来自会话缓存，
// 绝不由浏览器提交或在事务内请求公网。重放不再次改写管理值。
func (s *Store) ConfirmMusicBrainzFields(ctx context.Context, releaseID int64, input ReviewedMusicBrainzFields, snapshot *musicbrainz.SourceResult[musicbrainz.Release]) (MusicBrainzFieldAdoptionReceipt, error) {
	var out MusicBrainzFieldAdoptionReceipt
	input, err := normalizeReviewedMusicBrainzFields(input)
	if err != nil || releaseID <= 0 {
		return out, ErrInvalidReleaseData
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return out, err
	}
	sum := sha256.Sum256(raw)
	hash := hex.EncodeToString(sum[:])
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	var savedRelease int64
	var savedHash, savedReceipt string
	savedRelease, savedHash, savedReceipt, err = readExternalConfirmation(ctx, tx, "musicbrainz", "adopt", input.RequestKey)
	if err == nil {
		if savedRelease != releaseID || savedHash != hash {
			return out, ErrReleaseConflict
		}
		if err = json.Unmarshal([]byte(savedReceipt), &out); err != nil {
			return MusicBrainzFieldAdoptionReceipt{}, err
		}
		return out, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	if snapshot == nil || snapshot.Value.ID != input.ReleaseMBID {
		return out, ErrReleaseConflict
	}
	preview, err := readMusicBrainzFieldPreview(ctx, tx, releaseID, *snapshot)
	if err != nil {
		return out, err
	}
	if preview.Token != input.Token {
		return out, ErrReleaseConflict
	}
	rows := make(map[string]MusicBrainzFieldDifference, len(preview.Fields))
	for _, row := range preview.Fields {
		rows[row.Field] = row
	}
	// 所有选择在首次写入前校验，禁止未知、低精度、歧义及未选择字段。
	for _, field := range input.Fields {
		row, ok := rows[field]
		if !ok || !row.Selectable || row.SourceValue == nil {
			return out, ErrReleaseConflict
		}
	}
	stamp := associationStamp()
	// 事务内先固定选中字段和对应身份，供来源范围触发器校验。
	// 占位历史ID随后替换；事务未提交时凭据对外不可见。
	out = MusicBrainzFieldAdoptionReceipt{
		ReleaseID: releaseID, RequestKey: input.RequestKey, Namespace: "musicbrainz", License: "CC0-1.0",
		ConfirmedAt: stamp, Preview: preview, Adopted: make([]MusicBrainzFieldAdopted, 0, len(input.Fields)),
	}
	for _, field := range input.Fields {
		out.Adopted = append(out.Adopted, MusicBrainzFieldAdopted{Field: field})
	}
	provisional, err := json.Marshal(out)
	if err != nil || len(provisional) > maxMusicBrainzImportBytes {
		return MusicBrainzFieldAdoptionReceipt{}, ErrInvalidReleaseData
	}
	_, err = insertExternalConfirmation(ctx, tx, "musicbrainz", "adopt", input.RequestKey, hash, input.ReleaseMBID, releaseID, string(provisional), stamp)
	if err != nil {
		return MusicBrainzFieldAdoptionReceipt{}, err
	}
	out.Adopted = out.Adopted[:0]
	for _, field := range input.Fields {
		row := rows[field]
		if row.CreditState != nil {
			kind, id := "release", releaseID
			if row.TrackID != 0 {
				kind, id = "track", row.TrackID
			}
			ids, err := adoptMusicBrainzCredits(ctx, tx, kind, id, row.SourceCredits, input.RequestKey, stamp)
			if err != nil {
				return MusicBrainzFieldAdoptionReceipt{}, err
			}
			out.Adopted = append(out.Adopted, MusicBrainzFieldAdopted{Field: field, CreditHistoryIDs: ids})
			continue
		}
		kind, id, targetField := "release", releaseID, field
		if row.TrackID != 0 {
			kind, id, targetField = "track", row.TrackID, "title"
		}
		scope, err := metadataTarget(kind)
		if err != nil {
			return MusicBrainzFieldAdoptionReceipt{}, err
		}
		value, err := json.Marshal(row.SourceValue)
		if err != nil {
			return MusicBrainzFieldAdoptionReceipt{}, err
		}
		if err = applyMetadataEvidenceWithExternalTx(ctx, tx, kind, scope, id, targetField, value, nil, nil, nil, &input.RequestKey); err != nil {
			return MusicBrainzFieldAdoptionReceipt{}, err
		}
		history, err := scanMetadataChange(tx.QueryRowContext(ctx, "SELECT "+metadataChangeColumns+" FROM metadata_change WHERE "+scope.key+"=? AND field=? ORDER BY id DESC LIMIT 1", id, targetField))
		if err != nil {
			return MusicBrainzFieldAdoptionReceipt{}, err
		}
		if history.ExternalRequestKey == nil || *history.ExternalRequestKey != input.RequestKey {
			return MusicBrainzFieldAdoptionReceipt{}, ErrReleaseConflict
		}
		out.Adopted = append(out.Adopted, MusicBrainzFieldAdopted{Field: field, ValueHistoryID: history.ID})
	}
	raw, err = json.Marshal(out)
	if err != nil || len(raw) > maxMusicBrainzImportBytes {
		return MusicBrainzFieldAdoptionReceipt{}, ErrInvalidReleaseData
	}
	res, err := tx.ExecContext(ctx, "UPDATE external_confirmation SET receipt_json=? WHERE namespace='musicbrainz' AND operation='adopt' AND request_key=?", string(raw), input.RequestKey)
	if err != nil {
		return MusicBrainzFieldAdoptionReceipt{}, err
	}
	if err = releaseUpdateResult(res); err != nil {
		return MusicBrainzFieldAdoptionReceipt{}, err
	}
	return out, tx.Commit()
}

func (s *Store) MusicBrainzFieldAdoptionReceipt(ctx context.Context, releaseID int64, key string) (MusicBrainzFieldAdoptionReceipt, error) {
	var out MusicBrainzFieldAdoptionReceipt
	if releaseID <= 0 || !validBatchKey(key) {
		return out, ErrInvalidReleaseData
	}
	var raw string
	if err := s.db.QueryRowContext(ctx, "SELECT receipt_json FROM external_confirmation WHERE namespace='musicbrainz' AND operation='adopt' AND release_id=? AND request_key=?", releaseID, key).Scan(&raw); err != nil {
		return out, err
	}
	err := json.Unmarshal([]byte(raw), &out)
	return out, err
}

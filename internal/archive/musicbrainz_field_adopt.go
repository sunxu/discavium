package archive

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"

	"github.com/sunxu/discavium/internal/musicbrainz"
)

type ReviewedMusicBrainzFields struct {
	RequestKey  string   `json:"request_key"`
	ReleaseMBID string   `json:"release_mbid"`
	Token       string   `json:"token"`
	Fields      []string `json:"fields"`
}

type MusicBrainzFieldAdopted struct {
	Field          string `json:"field"`
	ValueHistoryID int64  `json:"value_history_id"`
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
	if !validBatchKey(input.RequestKey) || len(input.ReleaseMBID) != 36 || len(input.Token) != 64 || len(input.Fields) < 1 || len(input.Fields) > 4 {
		return input, ErrInvalidReleaseData
	}
	if _, err := hex.DecodeString(input.Token); err != nil {
		return input, ErrInvalidReleaseData
	}
	input.Fields = append([]string(nil), input.Fields...)
	sort.Strings(input.Fields)
	for i, field := range input.Fields {
		switch field {
		case "title", "release_date", "label", "catalog_number":
		default:
			return input, ErrInvalidReleaseData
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
	err = tx.QueryRowContext(ctx, "SELECT release_id,request_hash,receipt_json FROM musicbrainz_field_adoption WHERE request_key=?", input.RequestKey).Scan(&savedRelease, &savedHash, &savedReceipt)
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
	// 先写外键目标；事务未提交时占位凭据对外不可见。
	_, err = tx.ExecContext(ctx, "INSERT INTO musicbrainz_field_adoption(request_key,request_hash,release_id,external_release_id,receipt_json,confirmed_at) VALUES(?,?,?,?,?,?)", input.RequestKey, hash, releaseID, input.ReleaseMBID, "{}", stamp)
	if err != nil {
		return out, err
	}
	scope, err := metadataTarget("release")
	if err != nil {
		return out, err
	}
	out = MusicBrainzFieldAdoptionReceipt{
		ReleaseID: releaseID, RequestKey: input.RequestKey, Namespace: "musicbrainz", License: "CC0-1.0",
		ConfirmedAt: stamp, Preview: preview, Adopted: make([]MusicBrainzFieldAdopted, 0, len(input.Fields)),
	}
	for _, field := range input.Fields {
		value, err := json.Marshal(rows[field].SourceValue)
		if err != nil {
			return MusicBrainzFieldAdoptionReceipt{}, err
		}
		if err = applyMetadataEvidenceWithExternalTx(ctx, tx, "release", scope, releaseID, field, value, nil, nil, nil, &input.RequestKey); err != nil {
			return MusicBrainzFieldAdoptionReceipt{}, err
		}
		history, err := scanMetadataChange(tx.QueryRowContext(ctx, "SELECT "+metadataChangeColumns+" FROM metadata_change WHERE release_id=? AND field=? ORDER BY id DESC LIMIT 1", releaseID, field))
		if err != nil {
			return MusicBrainzFieldAdoptionReceipt{}, err
		}
		if history.MusicBrainzRequestKey == nil || *history.MusicBrainzRequestKey != input.RequestKey {
			return MusicBrainzFieldAdoptionReceipt{}, ErrReleaseConflict
		}
		out.Adopted = append(out.Adopted, MusicBrainzFieldAdopted{Field: field, ValueHistoryID: history.ID})
	}
	raw, err = json.Marshal(out)
	if err != nil || len(raw) > maxMusicBrainzImportBytes {
		return MusicBrainzFieldAdoptionReceipt{}, ErrInvalidReleaseData
	}
	res, err := tx.ExecContext(ctx, "UPDATE musicbrainz_field_adoption SET receipt_json=? WHERE request_key=?", string(raw), input.RequestKey)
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
	if err := s.db.QueryRowContext(ctx, "SELECT receipt_json FROM musicbrainz_field_adoption WHERE release_id=? AND request_key=?", releaseID, key).Scan(&raw); err != nil {
		return out, err
	}
	err := json.Unmarshal([]byte(raw), &out)
	return out, err
}

package archive

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"

	"github.com/sunxu/discavium/internal/externalid"
	"github.com/sunxu/discavium/internal/musicbrainz"
)

type ReviewedMusicBrainzRecordings struct {
	RequestKey  string  `json:"request_key"`
	ReleaseMBID string  `json:"release_mbid"`
	Token       string  `json:"token"`
	TrackIDs    []int64 `json:"track_ids"`
}

type MusicBrainzRecordingApplied struct {
	TrackID       int64  `json:"track_id"`
	RecordingID   int64  `json:"recording_id"`
	RecordingMBID string `json:"recording_mbid"`
	LinkID        int64  `json:"link_id"`
	Created       bool   `json:"created"`
}

type MusicBrainzRecordingReceipt struct {
	ReleaseID   int64                         `json:"release_id"`
	RequestKey  string                        `json:"request_key"`
	Namespace   string                        `json:"namespace"`
	License     string                        `json:"license"`
	ConfirmedAt string                        `json:"confirmed_at"`
	Preview     MusicBrainzRecordingReview    `json:"preview"`
	Applied     []MusicBrainzRecordingApplied `json:"applied"`
}

func normalizeReviewedMusicBrainzRecordings(in ReviewedMusicBrainzRecordings) (ReviewedMusicBrainzRecordings, error) {
	if !validBatchKey(in.RequestKey) || len(in.Token) != 64 ||
		!(externalid.Key{Namespace: externalid.MusicBrainz, ObjectType: externalid.Release, ExternalID: in.ReleaseMBID}).Valid() ||
		len(in.TrackIDs) == 0 || len(in.TrackIDs) > 32 {
		return in, ErrInvalidReleaseData
	}
	if _, err := hex.DecodeString(in.Token); err != nil {
		return in, ErrInvalidReleaseData
	}
	in.TrackIDs = append([]int64(nil), in.TrackIDs...)
	sort.Slice(in.TrackIDs, func(i, j int) bool { return in.TrackIDs[i] < in.TrackIDs[j] })
	for i, id := range in.TrackIDs {
		if id <= 0 || (i > 0 && id == in.TrackIDs[i-1]) {
			return in, ErrInvalidReleaseData
		}
	}
	return in, nil
}

// 仅提交明确选择的独立录音关联。重复录音 MBID 在同批中复用一次；不覆盖
// 任何已有关系或录音标题，不依据同名合并，也不触及音频来源或收藏事实。
func (s *Store) ConfirmMusicBrainzRecordings(ctx context.Context, releaseID int64, in ReviewedMusicBrainzRecordings, snapshot *musicbrainz.SourceResult[musicbrainz.Release]) (MusicBrainzRecordingReceipt, error) {
	var out MusicBrainzRecordingReceipt
	in, err := normalizeReviewedMusicBrainzRecordings(in)
	if err != nil || releaseID <= 0 {
		return out, ErrInvalidReleaseData
	}
	raw, err := json.Marshal(in)
	if err != nil {
		return out, err
	}
	sum := sha256.Sum256(raw)
	hash := hex.EncodeToString(sum[: ])
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	savedID, savedHash, saved, err := readExternalConfirmation(ctx, tx, "musicbrainz", "recording", in.RequestKey)
	if err == nil {
		if savedID != releaseID || savedHash != hash {
			return out, ErrReleaseConflict
		}
		if err = json.Unmarshal([]byte(saved), &out); err != nil {
			return MusicBrainzRecordingReceipt{}, err
		}
		return out, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	if snapshot == nil || snapshot.Value.ID != in.ReleaseMBID {
		return out, ErrReleaseConflict
	}
	p, err := readMusicBrainzRecordingReview(ctx, tx, releaseID, *snapshot)
	if err != nil {
		return out, err
	}
	if p.Token != in.Token {
		return out, ErrReleaseConflict
	}
	byTrack := map[int64]MusicBrainzRecordingCandidate{}
	for _, v := range p.Candidates {
		byTrack[v.TrackID] = v
	}
	for _, id := range in.TrackIDs {
		v, ok := byTrack[id]
		if !ok || !v.Selectable || len(v.CurrentLinks) != 0 {
			return out, ErrReleaseConflict
		}
	}
	out = MusicBrainzRecordingReceipt{ReleaseID: releaseID, RequestKey: in.RequestKey, Namespace: "musicbrainz", License: "CC0-1.0", ConfirmedAt: associationStamp(), Preview: p, Applied: []MusicBrainzRecordingApplied{}}
	ids := map[string]int64{}
	for _, id := range in.TrackIDs {
		v := byTrack[id]
		item := MusicBrainzRecordingApplied{TrackID: id, RecordingMBID: v.Source.ID}
		if v.Existing != nil {
			item.RecordingID = v.Existing.ID
		} else if existing := ids[v.Source.ID]; existing != 0 {
			item.RecordingID = existing
		} else {
			r, e := createRecording(ctx, tx, Recording{Title: v.Source.Title})
			if e != nil {
				return MusicBrainzRecordingReceipt{}, e
			}
			item.RecordingID, item.Created = r.ID, true
		}
		ids[v.Source.ID] = item.RecordingID
		out.Applied = append(out.Applied, item)
	}
	// 暂存凭据固定实际选择和录音身份，所有写入在同一事务中；完成后补入关系 ID。
	raw, err = json.Marshal(out)
	if err != nil || len(raw) > maxMusicBrainzImportBytes {
		return MusicBrainzRecordingReceipt{}, ErrInvalidReleaseData
	}
	var parent any
	if p.BindingID != 0 {
		parent = p.BindingID
	}
	res, err := tx.ExecContext(ctx, "INSERT INTO external_confirmation(request_key,request_hash,namespace,operation,external_release_id,release_id,license,parent_binding_id,receipt_json,confirmed_at) VALUES(?,?,'musicbrainz','recording',?,?,'CC0-1.0',?,?,?)", in.RequestKey, hash, in.ReleaseMBID, releaseID, parent, string(raw), out.ConfirmedAt)
	if err != nil {
		return MusicBrainzRecordingReceipt{}, err
	}
	confirmationID, err := res.LastInsertId()
	if err != nil {
		return MusicBrainzRecordingReceipt{}, err
	}
	for i := range out.Applied {
		item := &out.Applied[i]
		if item.Created {
			if _, err = tx.ExecContext(ctx, "INSERT INTO external_identity(namespace,object_type,external_id,recording_id,request_key,operation) VALUES('musicbrainz','recording',?,?,?,'recording')", item.RecordingMBID, item.RecordingID, in.RequestKey); err != nil {
				return MusicBrainzRecordingReceipt{}, err
			}
		}
		item.LinkID, err = confirmTrackRecordingTx(ctx, tx, item.TrackID, item.RecordingID, 1)
		if err != nil {
			return MusicBrainzRecordingReceipt{}, err
		}
		if _, err = tx.ExecContext(ctx, "UPDATE track_recording_link SET external_request_key=? WHERE id=?", in.RequestKey, item.LinkID); err != nil {
			return MusicBrainzRecordingReceipt{}, err
		}
	}
	raw, err = json.Marshal(out)
	if err != nil || len(raw) > maxMusicBrainzImportBytes {
		return MusicBrainzRecordingReceipt{}, ErrInvalidReleaseData
	}
	if _, err = tx.ExecContext(ctx, "UPDATE external_confirmation SET receipt_json=? WHERE id=?", string(raw), confirmationID); err != nil {
		return MusicBrainzRecordingReceipt{}, err
	}
	return out, tx.Commit()
}

func (s *Store) MusicBrainzRecordingReceipt(ctx context.Context, releaseID int64, key string) (MusicBrainzRecordingReceipt, error) {
	var out MusicBrainzRecordingReceipt
	if releaseID <= 0 || !validBatchKey(key) {
		return out, ErrInvalidReleaseData
	}
	var raw string
	if err := s.db.QueryRowContext(ctx, "SELECT receipt_json FROM external_confirmation WHERE namespace='musicbrainz' AND operation='recording' AND release_id=? AND request_key=?", releaseID, key).Scan(&raw); err != nil {
		return out, err
	}
	err := json.Unmarshal([]byte(raw), &out)
	return out, err
}

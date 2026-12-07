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

const maxTrackMappingSelection = 32

type MusicBrainzTrackPair struct {
	TrackID int64  `json:"track_id"`
	MBID    string `json:"mbid"`
}

type ReviewedMusicBrainzTrackMapping struct {
	RequestKey  string                 `json:"request_key"`
	ReleaseMBID string                 `json:"release_mbid"`
	BindingID   int64                  `json:"binding_id"`
	Token       string                 `json:"token"`
	Pairs       []MusicBrainzTrackPair `json:"pairs"`
}

type MusicBrainzTrackMappingReceipt struct {
	ID          int64                     `json:"id"`
	RequestKey  string                    `json:"request_key"`
	ConfirmedAt string                    `json:"confirmed_at"`
	Preview     MusicBrainzBindingPreview `json:"preview"`
	Pairs       []MusicBrainzTrackPair    `json:"pairs"`
}

func normalizeMusicBrainzTrackMapping(in ReviewedMusicBrainzTrackMapping) (ReviewedMusicBrainzTrackMapping, error) {
	if !validBatchKey(in.RequestKey) || in.BindingID <= 0 || len(in.Token) != 64 ||
		!(externalid.Key{Namespace: externalid.MusicBrainz, ObjectType: externalid.Release, ExternalID: in.ReleaseMBID}).Valid() ||
		len(in.Pairs) == 0 || len(in.Pairs) > maxTrackMappingSelection {
		return in, ErrInvalidReleaseData
	}
	if _, err := hex.DecodeString(in.Token); err != nil {
		return in, ErrInvalidReleaseData
	}
	in.Pairs = append([]MusicBrainzTrackPair(nil), in.Pairs...)
	sort.Slice(in.Pairs, func(i, j int) bool { return in.Pairs[i].TrackID < in.Pairs[j].TrackID })
	seen := map[string]bool{}
	for i, pair := range in.Pairs {
		if pair.TrackID <= 0 || (i > 0 && in.Pairs[i-1].TrackID == pair.TrackID) || seen[pair.MBID] ||
			!(externalid.Key{Namespace: externalid.MusicBrainz, ObjectType: externalid.Track, ExternalID: pair.MBID}).Valid() {
			return in, ErrInvalidReleaseData
		}
		seen[pair.MBID] = true
	}
	return in, nil
}

// 明确确认的有限一对一对应；本切片不修改元数据、录音或音频来源。
// 只有预览中同一数字碟轨位置的候选可确认；同名或同位置本身从不触发写入。
func validateMusicBrainzTrackPairs(ctx context.Context, tx *sql.Tx, p MusicBrainzBindingPreview, pairs []MusicBrainzTrackPair) error {
	type position struct{ disc, track int64 }
	local := map[int64]position{}
	positions := map[position]int{}
	for _, d := range p.Discs {
		if d.Disc.Number == nil {
			continue
		}
		for _, t := range d.Tracks {
			if t.Number == nil {
				continue
			}
			pos := position{*d.Disc.Number, *t.Number}
			local[t.ID] = pos
			positions[pos]++
		}
	}
	remote := map[string]position{}
	for _, d := range p.Source.Media {
		if d.Position == nil {
			continue
		}
		for _, t := range d.Tracks {
			if t.Position != nil {
				remote[t.ID] = position{int64(*d.Position), int64(*t.Position)}
			}
		}
	}
	for _, pair := range pairs {
		l, lok := local[pair.TrackID]
		r, rok := remote[pair.MBID]
		if !lok || !rok || l.disc <= 0 || l.track <= 0 || l != r || positions[l] != 1 {
			return ErrReleaseConflict
		}
		var exists bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM external_identity WHERE namespace='musicbrainz' AND object_type='track' AND ended_at IS NULL AND (track_id=? OR external_id=?))", pair.TrackID, pair.MBID).Scan(&exists); err != nil {
			return err
		}
		if exists {
			return ErrReleaseConflict
		}
	}
	return nil
}

func (s *Store) ConfirmMusicBrainzTrackMapping(ctx context.Context, releaseID int64, input ReviewedMusicBrainzTrackMapping, source *musicbrainz.SourceResult[musicbrainz.Release]) (MusicBrainzTrackMappingReceipt, error) {
	var out MusicBrainzTrackMappingReceipt
	if releaseID <= 0 {
		return out, ErrInvalidReleaseData
	}
	input, err := normalizeMusicBrainzTrackMapping(input)
	if err != nil {
		return out, err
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
	savedID, savedHash, saved, err := readExternalConfirmation(ctx, tx, "musicbrainz", "map", input.RequestKey)
	if err == nil {
		if savedID != releaseID || savedHash != hash {
			return out, ErrReleaseConflict
		}
		if err = json.Unmarshal([]byte(saved), &out); err != nil {
			return MusicBrainzTrackMappingReceipt{}, err
		}
		return out, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	if source == nil || source.Value.ID != input.ReleaseMBID {
		return out, ErrReleaseConflict
	}
	p, err := readMusicBrainzBoundTrackPreview(ctx, tx, releaseID, input.BindingID, *source)
	if err != nil {
		return out, err
	}
	if p.Token != input.Token {
		return out, ErrReleaseConflict
	}
	if err = validateMusicBrainzTrackPairs(ctx, tx, p, input.Pairs); err != nil {
		return out, err
	}
	out = MusicBrainzTrackMappingReceipt{RequestKey: input.RequestKey, ConfirmedAt: associationStamp(), Preview: p, Pairs: input.Pairs}
	res, err := tx.ExecContext(ctx, "INSERT INTO external_confirmation(request_key,request_hash,namespace,operation,external_release_id,release_id,license,parent_binding_id,receipt_json,confirmed_at) VALUES(?,?,'musicbrainz','map',?,?,'CC0-1.0',?,'{}',?)", input.RequestKey, hash, input.ReleaseMBID, releaseID, input.BindingID, out.ConfirmedAt)
	if err != nil {
		return MusicBrainzTrackMappingReceipt{}, err
	}
	out.ID, err = res.LastInsertId()
	if err != nil {
		return MusicBrainzTrackMappingReceipt{}, err
	}
	for _, pair := range input.Pairs {
		if _, err = tx.ExecContext(ctx, "INSERT INTO external_identity(namespace,object_type,external_id,track_id,request_key,operation) VALUES('musicbrainz','track',?,?,?,'map')", pair.MBID, pair.TrackID, input.RequestKey); err != nil {
			return MusicBrainzTrackMappingReceipt{}, err
		}
	}
	raw, err = json.Marshal(out)
	if err != nil || len(raw) > maxMusicBrainzImportBytes {
		return MusicBrainzTrackMappingReceipt{}, ErrInvalidReleaseData
	}
	if _, err = tx.ExecContext(ctx, "UPDATE external_confirmation SET receipt_json=? WHERE id=?", string(raw), out.ID); err != nil {
		return MusicBrainzTrackMappingReceipt{}, err
	}
	return out, tx.Commit()
}

package archive

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"

	"github.com/sunxu/discavium/internal/musicbrainz"
)

type MusicBrainzRecordingCandidate struct {
	TrackID           int64                 `json:"track_id"`
	TrackMBID         string                `json:"track_mbid"`
	TrackTitle        *string               `json:"track_title"`
	MappingIdentityID int64                 `json:"mapping_identity_id,omitempty"`
	DiscNumber        *int64                `json:"disc_number"`
	TrackNumber       *int64                `json:"track_number"`
	Source            musicbrainz.Recording `json:"source"`
	Existing          *Recording            `json:"existing"`
	CurrentLinks      []TrackRecordingLink  `json:"current_links"`
	LinkRevision      int64                 `json:"link_revision"`
	State             string                `json:"state"`
	Selectable        bool                  `json:"selectable"`
}

type MusicBrainzRecordingReview struct {
	ReleaseID          int64                           `json:"release_id"`
	ReleaseMBID        string                          `json:"release_mbid"`
	FetchedAt          string                          `json:"fetched_at"`
	BindingID          int64                           `json:"binding_id,omitempty"`
	FieldEvidenceToken string                          `json:"field_evidence_token"`
	Candidates         []MusicBrainzRecordingCandidate `json:"candidates"`
	Token              string                          `json:"token"`
}

// 仅使用精确 Track 身份及当前一致的碟轨位置；Recording 身份与录音关联、
// 音频、PCM、归属及收藏事实独立。本入口只读，不创建录音或关系。
func readMusicBrainzRecordingReview(ctx context.Context, tx *sql.Tx, releaseID int64, source musicbrainz.SourceResult[musicbrainz.Release]) (MusicBrainzRecordingReview, error) {
	var out MusicBrainzRecordingReview
	if source.Value.StructureState() != "returned_positions_complete" {
		return out, ErrInvalidReleaseData
	}
	fields, err := readMusicBrainzFieldPreview(ctx, tx, releaseID, source)
	if err != nil {
		return out, err
	}
	out = MusicBrainzRecordingReview{
		ReleaseID: releaseID, ReleaseMBID: source.Value.ID, FetchedAt: source.FetchedAt,
		BindingID: fields.BindingID, FieldEvidenceToken: fields.Token,
		Candidates: []MusicBrainzRecordingCandidate{},
	}
	byTrack := map[string]musicbrainz.Recording{}
	byRecording := map[string]musicbrainz.Recording{}
	conflicts := map[string]bool{}
	for _, medium := range source.Value.Media {
		for _, track := range medium.Tracks {
			if track.Recording == nil {
				return MusicBrainzRecordingReview{}, ErrInvalidReleaseData
			}
			r := *track.Recording
			byTrack[track.ID] = r
			if old, ok := byRecording[r.ID]; ok {
				if old.Title != r.Title || old.Length != nil && r.Length != nil && *old.Length != *r.Length {
					conflicts[r.ID] = true
				}
				if old.Length != nil {
					continue
				}
			}
			byRecording[r.ID] = r
		}
	}
	for _, field := range fields.Fields {
		if !strings.HasPrefix(field.Field, "track_title:") || field.TrackID <= 0 {
			continue
		}
		r, ok := byTrack[field.ExternalTrack]
		if !ok {
			continue
		}
		row := MusicBrainzRecordingCandidate{
			TrackID: field.TrackID, TrackMBID: field.ExternalTrack, MappingIdentityID: field.MappingIdentityID, TrackTitle: field.Managed,
			DiscNumber: field.DiscNumber, TrackNumber: field.TrackNumber, Source: r,
			CurrentLinks: []TrackRecordingLink{},
		}
		var positionCount int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE d.release_id=? AND d.number=? AND t.number=?", releaseID, row.DiscNumber, row.TrackNumber).Scan(&positionCount); err != nil {
			return MusicBrainzRecordingReview{}, err
		}
		var existing Recording
		err := tx.QueryRowContext(ctx, "SELECT r.id,r.title FROM external_identity i JOIN recording r ON r.id=i.recording_id WHERE i.namespace='musicbrainz' AND i.object_type='recording' AND i.external_id=? AND i.ended_at IS NULL", r.ID).Scan(&existing.ID, &existing.Title)
		if err == nil {
			row.Existing = &existing
		} else if !errors.Is(err, sql.ErrNoRows) {
			return MusicBrainzRecordingReview{}, err
		}
		if err := tx.QueryRowContext(ctx, "SELECT coalesce(max(id),0) FROM track_recording_link WHERE track_id=?", row.TrackID).Scan(&row.LinkRevision); err != nil {
			return MusicBrainzRecordingReview{}, err
		}
		links, err := tx.QueryContext(ctx, "SELECT id,track_id,recording_id,position,confirmed_at,ended_at,external_request_key FROM track_recording_link WHERE track_id=? AND ended_at IS NULL ORDER BY position,id LIMIT 101", row.TrackID)
		if err != nil {
			return MusicBrainzRecordingReview{}, err
		}
		for links.Next() {
			var v TrackRecordingLink
			if err = links.Scan(&v.ID, &v.TrackID, &v.RecordingID, &v.Position, &v.ConfirmedAt, &v.EndedAt, &v.ExternalRequestKey); err != nil {
				links.Close()
				return MusicBrainzRecordingReview{}, err
			}
			row.CurrentLinks = append(row.CurrentLinks, v)
		}
		err = links.Err()
		closeErr := links.Close()
		if err != nil {
			return MusicBrainzRecordingReview{}, err
		}
		if closeErr != nil {
			return MusicBrainzRecordingReview{}, closeErr
		}
		if len(row.CurrentLinks) > 100 {
			return MusicBrainzRecordingReview{}, ErrInvalidReleaseData
		}
		switch {
		case field.State == "position_conflict" || positionCount != 1:
			row.State = "position_conflict"
		case conflicts[r.ID]:
			row.State = "recording_evidence_conflict"
		case len(row.CurrentLinks) == 1 && row.CurrentLinks[0].Position == 1 && row.Existing != nil && row.CurrentLinks[0].RecordingID == row.Existing.ID:
			row.State = "already_linked"
		case len(row.CurrentLinks) != 0:
			// 既有人工关系、组合录音或未确认身份不自动覆盖或合并。
			row.State = "local_recording_conflict"
		case row.Existing != nil:
			row.State, row.Selectable = "reuse_exact_recording", true
		default:
			row.State, row.Selectable = "new_recording", true
		}
		out.Candidates = append(out.Candidates, row)
	}
	raw, err := json.Marshal(out)
	if err != nil || len(raw) > maxMusicBrainzImportBytes {
		return MusicBrainzRecordingReview{}, ErrInvalidReleaseData
	}
	sum := sha256.Sum256(raw)
	out.Token = hex.EncodeToString(sum[:])
	return out, nil
}

func (s *Store) PreviewMusicBrainzRecordings(ctx context.Context, releaseID int64, source musicbrainz.SourceResult[musicbrainz.Release]) (MusicBrainzRecordingReview, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return MusicBrainzRecordingReview{}, err
	}
	defer tx.Rollback()
	out, err := readMusicBrainzRecordingReview(ctx, tx, releaseID, source)
	if err != nil {
		return MusicBrainzRecordingReview{}, err
	}
	return out, tx.Commit()
}

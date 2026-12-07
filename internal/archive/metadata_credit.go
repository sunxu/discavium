package archive

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
)

type CreditAdoption struct {
	Position int                    `json:"position"`
	Credit   ArtistCredit           `json:"credit"`
	Source   MetadataAdoptionSource `json:"source"`
}

type CreditHistory struct {
	ID       int64 `json:"id"`
	Position int   `json:"position"`
	ArtistCredit
	ConfirmedAt        string                  `json:"confirmed_at"`
	EndedAt            *string                 `json:"ended_at"`
	Source             *MetadataAdoptionSource `json:"source"`
	RestoredFromID     *int64                  `json:"restored_from_id"`
	CUEInitial         *CUEInitialSource       `json:"cue_initial,omitempty"`
	ExternalRequestKey *string                 `json:"external_request_key,omitempty"`
}

func creditTarget(kind string) (parent, table, key string, err error) {
	switch kind {
	case "release":
		return "release", "release_artist_credit", "release_id", nil
	case "track":
		return "release_track", "track_artist_credit", "track_id", nil
	default:
		return "", "", "", ErrInvalidReleaseData
	}
}

// 原始 ARTIST/ALBUMARTIST 仅证明署名文字，Artist ID、角色及连接语由用户明确确认。
func (s *Store) AdoptCredit(ctx context.Context, kind string, id int64, input CreditAdoption) error {
	parent, table, key, err := creditTarget(kind)
	if err != nil || id <= 0 || input.Position <= 0 || input.Position > 100 || len(input.Source.Selections) != 1 {
		return ErrInvalidReleaseData
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	raw, err := readAdoptableRawTags(ctx, tx, kind, id, input.Source.MetadataRawSource)
	if err != nil {
		return err
	}
	selection := input.Source.Selections[0]
	if selection.Position < 0 || selection.Position >= len(raw.Comments) || raw.Comments[selection.Position] != selection.Comment {
		return ErrReleaseConflict
	}
	tag, name, ok := strings.Cut(selection.Comment, "=")
	expected := "ARTIST"
	if kind == "release" {
		expected = "ALBUMARTIST"
	}
	if !ok || !strings.EqualFold(tag, expected) || name != input.Credit.CreditedName || !validReleaseText(name) {
		return ErrInvalidReleaseData
	}
	current, err := readCredits(ctx, tx, id, parent, table, key)
	if err != nil {
		return err
	}
	i := input.Position - 1
	if i > len(current) {
		return ErrInvalidReleaseData
	}
	same := i < len(current) && equalCredits(current[i:i+1], []ArtistCredit{input.Credit})
	if err = setMetadataModeTx(ctx, tx, key, id, "credits", "default"); err != nil {
		return err
	}
	if same {
		var track, member, version *int64
		var selections *string
		if err = tx.QueryRowContext(ctx, "SELECT source_track_id,source_member_id,source_version_id,source_selections_json FROM "+table+" WHERE "+key+"=? AND position=? AND ended_at IS NULL", id, input.Position).Scan(&track, &member, &version, &selections); err != nil {
			return err
		}
		previous, err := decodeAdoptionSource(track, member, version, selections)
		if err != nil {
			return err
		}
		if reflect.DeepEqual(previous, &input.Source) {
			return tx.Commit()
		}
		// 同值新来源不覆写旧历史行；仅为这个位置建立一次新的确认。
		stamp := associationStamp()
		if _, err = tx.ExecContext(ctx, "UPDATE "+table+" SET ended_at=? WHERE "+key+"=? AND position=? AND ended_at IS NULL", stamp, id, input.Position); err != nil {
			return err
		}
		if err = insertCreditTx(ctx, tx, table, key, id, input.Position, input.Credit, stamp); err != nil {
			return err
		}
	} else {
		if i == len(current) {
			current = append(current, input.Credit)
		} else {
			current[i] = input.Credit
		}
		if err = setCreditsTx(ctx, tx, id, current, parent, table, key); err != nil {
			return err
		}
	}
	encoded, err := json.Marshal(input.Source.Selections)
	if err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, "UPDATE "+table+" SET source_track_id=?,source_member_id=?,source_version_id=?,source_selections_json=? WHERE "+key+"=? AND position=? AND ended_at IS NULL", input.Source.TrackID, input.Source.MemberID, input.Source.VersionID, string(encoded), id, input.Position)
	if err != nil {
		return err
	}
	if err = releaseUpdateResult(result); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) CreditHistory(ctx context.Context, kind string, id, after int64, limit int) ([]CreditHistory, error) {
	_, table, key, err := creditTarget(kind)
	if err != nil || id <= 0 || !validReleasePage(after, limit) {
		return nil, ErrInvalidReleaseData
	}
	return queryCreditHistory(ctx, s.db, table, key, " AND id>? ORDER BY id LIMIT ?", id, after, limit)
}

func queryCreditHistory(ctx context.Context, db metadataQuerier, table, key, suffix string, args ...any) ([]CreditHistory, error) {
	externalColumn := "NULL"
	if table == "release_artist_credit" {
		externalColumn = "external_request_key"
	}
	rows, err := db.QueryContext(ctx, "SELECT id,position,artist_id,credited_name,role,join_phrase,confirmed_at,ended_at,source_track_id,source_member_id,source_version_id,source_selections_json,restored_from_id,cue_request_key,cue_source_json,"+externalColumn+" FROM "+table+" WHERE "+key+"=?"+suffix, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]CreditHistory, 0)
	for rows.Next() {
		var v CreditHistory
		var track, member, version *int64
		var selections, cueKey, cueJSON *string
		if err = rows.Scan(&v.ID, &v.Position, &v.ArtistID, &v.CreditedName, &v.Role, &v.JoinPhrase, &v.ConfirmedAt, &v.EndedAt, &track, &member, &version, &selections, &v.RestoredFromID, &cueKey, &cueJSON, &v.ExternalRequestKey); err != nil {
			return nil, err
		}
		v.Source, err = decodeAdoptionSource(track, member, version, selections)
		if err != nil {
			return nil, err
		}
		if cueKey != nil || cueJSON != nil {
			if cueKey == nil || cueJSON == nil || v.Source != nil {
				return nil, ErrReleaseConflict
			}
			var source CUEInitialSource
			if err := json.Unmarshal([]byte(*cueJSON), &source); err != nil {
				return nil, err
			}
			if source.RequestKey != *cueKey || len(source.Fields) == 0 {
				return nil, ErrReleaseConflict
			}
			v.CUEInitial = &source
		}
		if v.ExternalRequestKey != nil && (v.Source != nil || v.CUEInitial != nil) {
			return nil, ErrReleaseConflict
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

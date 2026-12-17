package archive

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"github.com/sunxu/discavium/internal/musicbrainz"
)

type CatalogArtistPreview struct {
	Source           musicbrainz.CatalogArtist `json:"source"`
	FetchedAt        string                    `json:"fetched_at"`
	EvidenceKey      string                    `json:"evidence_key"`
	ExistingArtistID int64                     `json:"existing_artist_id,omitempty"`
	BindArtistID     int64                     `json:"bind_artist_id,omitempty"`
}

func catalogArtistEvidence(snapshot musicbrainz.SourceResult[musicbrainz.CatalogArtist]) (CatalogArtistPreview, error) {
	if !snapshot.Value.ValidCore() {
		return CatalogArtistPreview{}, ErrInvalidReleaseData
	}
	if _, err := time.Parse(time.RFC3339Nano, snapshot.FetchedAt); err != nil {
		return CatalogArtistPreview{}, ErrInvalidReleaseData
	}
	out := CatalogArtistPreview{Source: snapshot.Value, FetchedAt: snapshot.FetchedAt}
	raw, err := json.Marshal(out)
	if err != nil || len(raw) > 4<<20 {
		return CatalogArtistPreview{}, ErrInvalidReleaseData
	}
	sum := sha256.Sum256(raw)
	out.EvidenceKey = hex.EncodeToString(sum[:])
	return out, nil
}

func existingCatalogArtist(ctx context.Context, db artistManagementReader, mbid string) (int64, error) {
	var id int64
	err := db.QueryRowContext(ctx, `SELECT artist_id FROM external_identity WHERE namespace='musicbrainz' AND object_type='artist'
 AND external_id=? AND ended_at IS NULL`, mbid).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

func (s *Store) PreviewCatalogArtist(ctx context.Context, snapshot musicbrainz.SourceResult[musicbrainz.CatalogArtist]) (CatalogArtistPreview, error) {
	return s.PreviewCatalogArtistBinding(ctx, snapshot, 0)
}

// Bind the chosen external source to this precise internal identity, never its name.
func bindCatalogArtistEvidence(p CatalogArtistPreview, artistID int64) CatalogArtistPreview {
	if artistID == 0 {
		return p
	}
	p.BindArtistID = artistID
	raw, _ := json.Marshal(struct {
		Source   string
		ArtistID int64
	}{p.EvidenceKey, artistID})
	sum := sha256.Sum256(raw)
	p.EvidenceKey = hex.EncodeToString(sum[:])
	return p
}
func (s *Store) PreviewCatalogArtistBinding(ctx context.Context, snapshot musicbrainz.SourceResult[musicbrainz.CatalogArtist], artistID int64) (CatalogArtistPreview, error) {
	out, err := catalogArtistEvidence(snapshot)
	if err != nil {
		return out, err
	}
	if artistID < 0 {
		return out, ErrInvalidReleaseData
	}
	if artistID > 0 {
		current, e := readArtistManagement(ctx, s.db, artistID)
		if e != nil {
			return out, e
		}
		var bound int
		if e = s.db.QueryRowContext(ctx, "SELECT count(*) FROM external_identity WHERE namespace='musicbrainz' AND object_type='artist' AND artist_id=? AND ended_at IS NULL", artistID).Scan(&bound); e != nil {
			return out, e
		}
		if bound > 1 || bound == 1 && current.MusicBrainzID != snapshot.Value.ID {
			return out, ErrReleaseConflict
		}
		out = bindCatalogArtistEvidence(out, artistID)
	}
	out.ExistingArtistID, err = existingCatalogArtist(ctx, s.db, snapshot.Value.ID)
	return out, err
}

type ConfirmCatalogArtistRequest struct {
	MBID           string `json:"mbid"`
	EvidenceKey    string `json:"evidence_key"`
	ProfileID      int64  `json:"profile_id"`
	DynamicEnabled bool   `json:"dynamic_enabled"`
	BindArtistID   int64  `json:"bind_artist_id,omitempty"`
}

type ConfirmCatalogArtistResult struct {
	Artist   ArtistManagement `json:"artist"`
	Existing bool             `json:"existing"`
}

// 只从服务端可信快照构造身份凭据；同一外部身份只定位，不更新已采用资料。
func (s *Store) ConfirmCatalogArtist(ctx context.Context, snapshot musicbrainz.SourceResult[musicbrainz.CatalogArtist], in ConfirmCatalogArtistRequest) (ConfirmCatalogArtistResult, error) {
	preview, err := catalogArtistEvidence(snapshot)
	if err != nil {
		return ConfirmCatalogArtistResult{}, err
	}
	if in.BindArtistID < 0 || in.BindArtistID > 0 && (in.ProfileID != 0 || in.DynamicEnabled) {
		return ConfirmCatalogArtistResult{}, ErrInvalidReleaseData
	}
	preview = bindCatalogArtistEvidence(preview, in.BindArtistID)
	if snapshot.Value.ID != in.MBID || in.EvidenceKey != preview.EvidenceKey {
		return ConfirmCatalogArtistResult{}, ErrReleaseConflict
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ConfirmCatalogArtistResult{}, err
	}
	defer tx.Rollback()
	existing, err := existingCatalogArtist(ctx, tx, in.MBID)
	if err != nil {
		return ConfirmCatalogArtistResult{}, err
	}
	if existing != 0 {
		if in.BindArtistID > 0 && existing != in.BindArtistID {
			return ConfirmCatalogArtistResult{}, ErrReleaseConflict
		}
		current, err := readArtistManagement(ctx, tx, existing)
		if err != nil {
			return ConfirmCatalogArtistResult{}, err
		}
		if in.BindArtistID > 0 && current.MusicBrainzID != in.MBID {
			return ConfirmCatalogArtistResult{}, ErrReleaseConflict
		}
		return ConfirmCatalogArtistResult{Artist: current, Existing: true}, nil
	}
	var artist Artist
	if in.BindArtistID > 0 {
		current, e := readArtistManagement(ctx, tx, in.BindArtistID)
		if e != nil {
			return ConfirmCatalogArtistResult{}, e
		}
		var bound int
		if e = tx.QueryRowContext(ctx, "SELECT count(*) FROM external_identity WHERE namespace='musicbrainz' AND object_type='artist' AND artist_id=? AND ended_at IS NULL", current.ID).Scan(&bound); e != nil {
			return ConfirmCatalogArtistResult{}, e
		}
		if bound != 0 {
			return ConfirmCatalogArtistResult{}, ErrReleaseConflict
		}
		// Preserve the current name, manual fields, credits, profile, dynamic/paused
		// settings and every actual holding/intent; only append external identity.
		artist.ID = current.ID
	} else {
		var profileID int64
		if err = tx.QueryRowContext(ctx, "SELECT id FROM collection_scope_profile WHERE id=?", in.ProfileID).Scan(&profileID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ConfirmCatalogArtistResult{}, ErrInvalidReleaseData
			}
			return ConfirmCatalogArtistResult{}, err
		}
		artist, err = createArtist(ctx, tx, Artist{Name: snapshot.Value.Name})
		if err != nil {
			return ConfirmCatalogArtistResult{}, err
		}
		if _, err = tx.ExecContext(ctx, "UPDATE artist_management SET profile_id=?,dynamic_enabled=? WHERE artist_id=?", profileID, in.DynamicEnabled, artist.ID); err != nil {
			return ConfirmCatalogArtistResult{}, err
		}
	}
	raw, err := json.Marshal(snapshot.Value)
	if err != nil {
		return ConfirmCatalogArtistResult{}, err
	}
	sourceSum := sha256.Sum256(raw)
	receipt, err := tx.ExecContext(ctx, `INSERT INTO catalog_identity_receipt(object_type,external_id,artist_id,source_json,source_hash,fetched_at,confirmed_at,license)
 VALUES('artist',?,?,?,?,?,?,'CC0-1.0')`, in.MBID, artist.ID, string(raw), hex.EncodeToString(sourceSum[:]), snapshot.FetchedAt, time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return ConfirmCatalogArtistResult{}, err
	}
	receiptID, err := receipt.LastInsertId()
	if err != nil {
		return ConfirmCatalogArtistResult{}, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO external_identity(namespace,object_type,external_id,artist_id,catalog_receipt_id,operation)
 VALUES('musicbrainz','artist',?,?,?,'catalog')`, in.MBID, artist.ID, receiptID); err != nil {
		return ConfirmCatalogArtistResult{}, err
	}
	out, err := readArtistManagement(ctx, tx, artist.ID)
	if err != nil {
		return ConfirmCatalogArtistResult{}, err
	}
	if err = tx.Commit(); err != nil {
		return ConfirmCatalogArtistResult{}, err
	}
	return ConfirmCatalogArtistResult{Artist: out}, nil
}

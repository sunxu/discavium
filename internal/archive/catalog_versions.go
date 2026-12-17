package archive

import (
	"context"
	"database/sql"

	"github.com/sunxu/discavium/internal/musicbrainz"
)

// Only one currently confirmed group identity may be used to request the external directory.
func groupCatalogMBID(ctx context.Context, db metadataReader, id int64) (string, error) {
	if id <= 0 {
		return "", ErrInvalidReleaseData
	}
	var mbid string
	var n int
	err := db.QueryRowContext(ctx, `SELECT coalesce(min(external_id),''),count(*) FROM external_identity WHERE namespace='musicbrainz' AND object_type='release_group' AND group_id=? AND ended_at IS NULL`, id).Scan(&mbid, &n)
	if err != nil {
		return "", err
	}
	if n != 1 {
		return "", ErrReleaseConflict
	}
	return mbid, nil
}

type GroupCatalogIdentity struct {
	GroupID int64  `json:"group_id"`
	MBID    string `json:"mbid,omitempty"`
	State   string `json:"state"`
}

func (s *Store) GroupCatalogIdentity(ctx context.Context, id int64) (GroupCatalogIdentity, error) {
	out := GroupCatalogIdentity{GroupID: id, State: "unknown"}
	if id <= 0 {
		return out, ErrInvalidReleaseData
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	var present int64
	if err = tx.QueryRowContext(ctx, "SELECT id FROM release_group WHERE id=?", id).Scan(&present); err != nil {
		return out, err
	}
	var n int
	if err = tx.QueryRowContext(ctx, `SELECT coalesce(min(external_id),''),count(*) FROM external_identity WHERE namespace='musicbrainz' AND object_type='release_group' AND group_id=? AND ended_at IS NULL`, id).Scan(&out.MBID, &n); err != nil {
		return out, err
	}
	if n == 1 {
		out.State = "confirmed"
	} else {
		out.MBID = ""
		if n > 1 {
			out.State = "conflict"
		}
	}
	return out, tx.Commit()
}

type CatalogVersionEntry struct {
	Source           musicbrainz.Release `json:"source"`
	LocalReleaseID   *int64              `json:"local_release_id,omitempty"`
	IdentityConflict bool                `json:"identity_conflict"`
}
type CatalogVersionPage struct {
	GroupID   int64                 `json:"group_id"`
	GroupMBID string                `json:"group_mbid"`
	FetchedAt string                `json:"fetched_at"`
	Cached    bool                  `json:"cached"`
	Count     int                   `json:"count"`
	Offset    int                   `json:"offset"`
	Items     []CatalogVersionEntry `json:"items"`
}

func (s *Store) CatalogVersions(ctx context.Context, id int64, mbid string, snapshot musicbrainz.SourceResult[musicbrainz.SearchResult]) (CatalogVersionPage, error) {
	result := snapshot.Value
	out := CatalogVersionPage{GroupID: id, GroupMBID: mbid, FetchedAt: snapshot.FetchedAt, Cached: snapshot.Cached, Items: []CatalogVersionEntry{}}
	if result.Count == nil || result.Offset == nil || result.Releases == nil || *result.Count < 0 || *result.Offset < 0 || len(result.Releases) > 20 {
		return out, ErrInvalidReleaseData
	}
	out.Count, out.Offset = *result.Count, *result.Offset
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	current, err := groupCatalogMBID(ctx, tx, id)
	if err != nil {
		return out, err
	}
	if current != mbid {
		return out, ErrReleaseConflict
	}
	for _, r := range result.Releases {
		if !r.ValidCore() || r.ReleaseGroup != nil && r.ReleaseGroup.ID != mbid {
			return out, ErrReleaseConflict
		}
		v := CatalogVersionEntry{Source: r.Release}
		var rid int64
		var g *int64
		err = tx.QueryRowContext(ctx, `SELECT r.id,r.group_id FROM external_identity i JOIN release r ON r.id=i.release_id WHERE i.namespace='musicbrainz' AND i.object_type='release' AND i.external_id=? AND i.ended_at IS NULL`, r.ID).Scan(&rid, &g)
		if err == nil {
			if g != nil && *g == id {
				v.LocalReleaseID = &rid
			} else {
				v.IdentityConflict = true
			}
		} else if err != sql.ErrNoRows {
			return out, err
		}
		out.Items = append(out.Items, v)
	}
	return out, tx.Commit()
}

type CatalogVersionImportPreview struct {
	GroupID        int64                      `json:"group_id"`
	Import         MusicBrainzImportPreview   `json:"import"`
	EditionOptions []MusicBrainzEditionOption `json:"edition_options"`
}

func (s *Store) PreviewCatalogVersion(ctx context.Context, id int64, snapshot musicbrainz.SourceResult[musicbrainz.Release]) (CatalogVersionImportPreview, error) {
	out := CatalogVersionImportPreview{GroupID: id}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	mbid, err := groupCatalogMBID(ctx, tx, id)
	if err != nil {
		return out, err
	}
	if snapshot.Value.ReleaseGroup == nil || snapshot.Value.ReleaseGroup.ID != mbid {
		return out, ErrReleaseConflict
	}
	var bound bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM external_identity WHERE namespace='musicbrainz' AND object_type='release' AND external_id=? AND ended_at IS NULL)`, snapshot.Value.ID).Scan(&bound); err != nil {
		return out, err
	}
	if bound {
		return out, ErrReleaseConflict
	}
	out.Import, err = BuildMusicBrainzImportPreview(snapshot)
	if err != nil {
		return out, err
	}
	out.EditionOptions = musicBrainzEditionOptions(out.Import)
	return out, tx.Commit()
}

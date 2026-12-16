package archive

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"unicode/utf8"
)

// CollectionScopeProfile 是共享引用而非每位艺术家的独立范围副本。
type CollectionScopeProfile struct {
	ID                int64    `json:"id"`
	Name              string   `json:"name"`
	Types             []string `json:"types"`
	ReferencedArtists int64    `json:"referenced_artists"`
}

type CollectionScopeProfiles struct {
	DefaultProfileID int64                    `json:"default_profile_id"`
	Profiles         []CollectionScopeProfile `json:"profiles"`
}

var collectionScopeTypes = [...]string{"studio", "ep", "single", "live", "compilation", "other"}

func collectionScopeMask(types []string) (int, error) {
	mask := 0
	for _, typ := range types {
		found := false
		for index, candidate := range collectionScopeTypes {
			if typ == candidate {
				bit := 1 << index
				if mask&bit != 0 {
					return 0, ErrInvalidReleaseData
				}
				mask |= bit
				found = true
				break
			}
		}
		if !found {
			return 0, ErrInvalidReleaseData
		}
	}
	return mask, nil
}

func collectionScopeNames(mask int) []string {
	out := make([]string, 0, len(collectionScopeTypes))
	for i, typ := range collectionScopeTypes {
		if mask&(1<<i) != 0 {
			out = append(out, typ)
		}
	}
	return out
}

func (s *Store) CollectionScopeProfiles(ctx context.Context) (CollectionScopeProfiles, error) {
	out := CollectionScopeProfiles{Profiles: []CollectionScopeProfile{}}
	rows, err := s.db.QueryContext(ctx, `SELECT p.id,p.name,p.type_mask,d.profile_id,(SELECT count(*) FROM artist_management a WHERE a.profile_id=p.id)
 FROM collection_scope_profile p CROSS JOIN collection_scope_default d ORDER BY p.id`)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var profile CollectionScopeProfile
		var mask int
		if err := rows.Scan(&profile.ID, &profile.Name, &mask, &out.DefaultProfileID, &profile.ReferencedArtists); err != nil {
			return out, err
		}
		profile.Types = collectionScopeNames(mask)
		out.Profiles = append(out.Profiles, profile)
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	if out.DefaultProfileID == 0 {
		return out, ErrReleaseConflict
	}
	return out, nil
}

// 新建配置并不改变现有引用或默认指针。
func (s *Store) CreateCollectionScopeProfile(ctx context.Context, name string, types []string) (CollectionScopeProfile, error) {
	name = strings.TrimSpace(name)
	if !validReleaseText(name) || !utf8.ValidString(name) || strings.ContainsRune(name, 0) {
		return CollectionScopeProfile{}, ErrInvalidReleaseData
	}
	mask, err := collectionScopeMask(types)
	if err != nil {
		return CollectionScopeProfile{}, err
	}
	res, err := s.db.ExecContext(ctx, `INSERT INTO collection_scope_profile(name,type_mask) VALUES(?,?) ON CONFLICT DO NOTHING`, name, mask)
	if err != nil {
		return CollectionScopeProfile{}, err
	}
	count, err := res.RowsAffected()
	if err != nil {
		return CollectionScopeProfile{}, err
	}
	if count != 1 {
		return CollectionScopeProfile{}, ErrInvalidReleaseData
	}
	id, err := res.LastInsertId()
	if err != nil {
		return CollectionScopeProfile{}, err
	}
	return CollectionScopeProfile{ID: id, Name: name, Types: collectionScopeNames(mask)}, nil
}

func (s *Store) SetDefaultCollectionScopeProfile(ctx context.Context, id, expected int64) error {
	if id <= 0 || expected <= 0 {
		return ErrInvalidReleaseData
	}
	res, err := s.db.ExecContext(ctx, `UPDATE collection_scope_default SET profile_id=? WHERE singleton=1 AND profile_id=?
 AND EXISTS(SELECT 1 FROM collection_scope_profile WHERE id=?)`, id, expected, id)
	if err != nil {
		return err
	}
	return releaseUpdateResult(res)
}

// 只删除未被使用且非默认的明确配置；不隐式迁移引用。
func (s *Store) DeleteCollectionScopeProfile(ctx context.Context, id int64) error {
	if id <= 0 {
		return ErrInvalidReleaseData
	}
	res, err := s.db.ExecContext(ctx, `DELETE FROM collection_scope_profile WHERE id=?
 AND NOT EXISTS(SELECT 1 FROM collection_scope_default WHERE profile_id=?)
 AND NOT EXISTS(SELECT 1 FROM artist_management WHERE profile_id=?)`, id, id, id)
	if err != nil {
		return err
	}
	return releaseUpdateResult(res)
}

type ArtistManagement struct {
	Artist
	ProfileID      int64    `json:"profile_id"`
	ProfileName    string   `json:"profile_name"`
	DynamicEnabled bool     `json:"dynamic_enabled"`
	Paused         bool     `json:"paused"`
	ProfileTypes   []string `json:"profile_types"`
	DirectoryState string   `json:"directory_state"`
	MusicBrainzID  string   `json:"musicbrainz_id,omitempty"`
}

func (s *Store) ArtistManagement(ctx context.Context, id int64) (ArtistManagement, error) {
	if id <= 0 {
		return ArtistManagement{}, ErrInvalidReleaseData
	}
	return readArtistManagement(ctx, s.db, id)
}

type artistManagementReader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func readArtistManagement(ctx context.Context, db artistManagementReader, id int64) (ArtistManagement, error) {
	var out ArtistManagement
	var known bool
	var mask int
	err := db.QueryRowContext(ctx, `SELECT a.id,a.name,m.profile_id,p.name,m.dynamic_enabled,m.paused,p.type_mask,
 coalesce((SELECT CASE WHEN count(*)=1 THEN min(external_id) ELSE '' END FROM external_identity WHERE namespace='musicbrainz' AND object_type='artist' AND artist_id=a.id AND ended_at IS NULL),''),
 EXISTS(SELECT 1 FROM artist_directory_snapshot WHERE artist_id=a.id)
 FROM artist a JOIN artist_management m ON m.artist_id=a.id
 JOIN collection_scope_profile p ON p.id=m.profile_id WHERE a.id=?`, id).
		Scan(&out.ID, &out.Name, &out.ProfileID, &out.ProfileName, &out.DynamicEnabled, &out.Paused, &mask, &out.MusicBrainzID, &known)
	out.ProfileTypes = collectionScopeNames(mask)
	// 尚未获取目录：不可将未知解释为零发行、未收藏或已完成。
	out.DirectoryState = "unknown"
	if known {
		out.DirectoryState = "known"
	}
	return out, err
}

type LocalManagedArtistRequest struct {
	Name      string `json:"name"`
	ProfileID int64  `json:"profile_id"`
}

// 本地身份必须明确选择配置；同名允许，不能通过名称推断同一身份。
func (s *Store) CreateLocalManagedArtist(ctx context.Context, in LocalManagedArtistRequest) (ArtistManagement, error) {
	in.Name = strings.TrimSpace(in.Name)
	if !validReleaseText(in.Name) || !utf8.ValidString(in.Name) || strings.ContainsRune(in.Name, 0) || in.ProfileID <= 0 {
		return ArtistManagement{}, ErrInvalidReleaseData
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ArtistManagement{}, err
	}
	defer tx.Rollback()
	var profileID int64
	if err = tx.QueryRowContext(ctx, "SELECT id FROM collection_scope_profile WHERE id=?", in.ProfileID).Scan(&profileID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ArtistManagement{}, ErrInvalidReleaseData
		}
		return ArtistManagement{}, err
	}
	artist, err := createArtist(ctx, tx, Artist{Name: in.Name})
	if err != nil {
		return ArtistManagement{}, err
	}
	res, err := tx.ExecContext(ctx, "UPDATE artist_management SET profile_id=? WHERE artist_id=?", profileID, artist.ID)
	if err != nil {
		return ArtistManagement{}, err
	}
	if err = releaseUpdateResult(res); err != nil {
		return ArtistManagement{}, err
	}
	out, err := readArtistManagement(ctx, tx, artist.ID)
	if err != nil {
		return ArtistManagement{}, err
	}
	if err = tx.Commit(); err != nil {
		return ArtistManagement{}, err
	}
	return out, nil
}

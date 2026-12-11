package archive

import (
	"context"
	"database/sql"
)

// GroupBrowse 仅展示当前登记事实；多发行归属不选择任意代表。
type GroupBrowse struct {
	Group
	MemberCount      int64   `json:"member_count"`
	ReleaseCount     int64   `json:"release_count"`
	ReleaseID        *int64  `json:"release_id"`
	ReleaseTitle     *string `json:"release_title"`
	ReleaseEdition   *string `json:"release_edition"`
	ReleaseCoverage  *string `json:"release_coverage"`
	AdditionalSource bool    `json:"additional_source"`
}

func (s *Store) GroupBrowsePage(ctx context.Context, after int64, limit int) ([]GroupBrowse, error) {
	if !validReleasePage(after, limit) {
		return nil, ErrInvalidReleaseData
	}
	query := `WITH page AS (SELECT id,name,source_kind,collection_state FROM archive WHERE id>? ORDER BY id LIMIT ?),
	 facts AS (
	   SELECT a.*,
	    (SELECT count(*) FROM archive_member m WHERE m.archive_id=a.id AND m.ended_at IS NULL) AS member_count,
	    (SELECT count(*) FROM archive_release_link ar WHERE ar.archive_id=a.id AND ar.ended_at IS NULL) AS release_count,
	    (SELECT min(ar.release_id) FROM archive_release_link ar WHERE ar.archive_id=a.id AND ar.ended_at IS NULL) AS candidate_id,
	    (` + additionalSourceCondition + `) AS additional_source
	   FROM page a
	 )
	 SELECT f.id,f.name,f.source_kind,f.collection_state,f.member_count,f.release_count,
	  CASE WHEN f.release_count=1 THEN f.candidate_id END,
	  CASE WHEN f.release_count=1 THEN r.title END,
	  CASE WHEN f.release_count=1 AND (SELECT mode FROM metadata_mode_change WHERE release_id=r.id AND field='edition' ORDER BY id DESC LIMIT 1) IS NOT 'cleared' THEN r.edition END,
	  CASE WHEN f.release_count=1 THEN (SELECT ar.coverage FROM archive_release_link ar WHERE ar.archive_id=f.id AND ar.release_id=r.id AND ar.ended_at IS NULL) END,f.additional_source
	 FROM facts f LEFT JOIN release r ON r.id=f.candidate_id ORDER BY f.id`
	rows, err := s.db.QueryContext(ctx, query, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]GroupBrowse, 0)
	for rows.Next() {
		var v GroupBrowse
		if err := rows.Scan(&v.ID, &v.Name, &v.SourceKind, &v.CollectionState, &v.MemberCount, &v.ReleaseCount, &v.ReleaseID, &v.ReleaseTitle, &v.ReleaseEdition, &v.ReleaseCoverage, &v.AdditionalSource); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *Store) GroupBrowseDetail(ctx context.Context, id int64) (GroupBrowse, error) {
	if id <= 0 {
		return GroupBrowse{}, ErrInvalidReleaseData
	}
	rows, err := s.GroupBrowsePage(ctx, id-1, 1)
	if err != nil {
		return GroupBrowse{}, err
	}
	if len(rows) != 1 || rows[0].ID != id {
		return GroupBrowse{}, sql.ErrNoRows
	}
	return rows[0], nil
}

type GroupRelatedRelease struct {
	ID       int64   `json:"id"`
	Title    string  `json:"title"`
	Edition  *string `json:"edition"`
	Coverage string  `json:"coverage"`
}

func (s *Store) GroupRelatedReleases(ctx context.Context, id, after int64, limit int) ([]GroupRelatedRelease, error) {
	if id <= 0 || !validReleasePage(after, limit) {
		return nil, ErrInvalidReleaseData
	}
	rows, err := s.db.QueryContext(ctx, `SELECT r.id,r.title,CASE WHEN (SELECT mode FROM metadata_mode_change WHERE release_id=r.id AND field='edition' ORDER BY id DESC LIMIT 1) IS NOT 'cleared' THEN r.edition END,ar.coverage
	 FROM archive_release_link ar JOIN release r ON r.id=ar.release_id
	 WHERE ar.archive_id=? AND ar.ended_at IS NULL AND r.id>? ORDER BY r.id LIMIT ?`, id, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]GroupRelatedRelease, 0)
	for rows.Next() {
		var v GroupRelatedRelease
		if err := rows.Scan(&v.ID, &v.Title, &v.Edition, &v.Coverage); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

package archive

import (
	"context"
	"database/sql"
)

// DiscTrackEvidence 仅表示登记曲目、当前人工署名和固定逻辑关系证据。
// 不读取原件、不推断现场可用性、PCM 一致性或收藏事实。
type DiscTrackEvidence struct {
	ReleaseTrack
	Credits     []ArtistCredit `json:"credits"`
	SourceState string         `json:"source_state"`
}

func (s *Store) DiscTrackEvidencePage(ctx context.Context, discID, after int64, limit int) ([]DiscTrackEvidence, error) {
	if discID <= 0 || !validReleasePage(after, limit) {
		return nil, ErrInvalidReleaseData
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var releaseID int64
	if err = tx.QueryRowContext(ctx, "SELECT release_id FROM disc WHERE id=?", discID).Scan(&releaseID); err != nil {
		return nil, err
	}
	const page = `SELECT id,disc_id,number,raw_number,title FROM release_track WHERE disc_id=? AND id>? ORDER BY id LIMIT ?`
	query := `WITH page AS (` + page + `), valid_links AS (` + registeredValidLinks() + `
 AND l.track_id IN (SELECT id FROM page)
 ), covered_links AS (` + collectionCoveredLinks + `)
 SELECT p.id,p.disc_id,p.number,p.raw_number,p.title,
 CASE WHEN EXISTS(SELECT 1 FROM covered_links c WHERE c.track_id=p.id) THEN 'registered_covered'
 WHEN EXISTS(SELECT 1 FROM track_asset_link l JOIN archive_release_link ar ON ar.id=l.archive_release_link_id
 WHERE l.track_id=p.id AND ar.release_id=? AND ar.ended_at IS NULL AND l.ended_at IS NULL) THEN 'needs_review'
 ELSE 'unassociated' END FROM page p ORDER BY p.id`
	rows, err := tx.QueryContext(ctx, query, discID, after, limit, releaseID, releaseID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]DiscTrackEvidence, 0, limit)
	index := make(map[int64]int, limit)
	for rows.Next() {
		var v DiscTrackEvidence
		if err = rows.Scan(&v.ID, &v.DiscID, &v.Number, &v.RawNumber, &v.Title, &v.SourceState); err != nil {
			return nil, err
		}
		v.Credits = make([]ArtistCredit, 0)
		index[v.ID] = len(out)
		out = append(out, v)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if err = rows.Close(); err != nil {
		return nil, err
	}
	// 本页一次批量读取有序署名，不逐曲目读取整库或元数据历史。
	rows, err = tx.QueryContext(ctx, `WITH page AS (`+page+`)
 SELECT c.track_id,c.artist_id,c.credited_name,c.role,c.join_phrase FROM page p
 JOIN track_artist_credit c ON c.track_id=p.id AND c.ended_at IS NULL ORDER BY c.track_id,c.position`, discID, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var trackID int64
		var credit ArtistCredit
		if err = rows.Scan(&trackID, &credit.ArtistID, &credit.CreditedName, &credit.Role, &credit.JoinPhrase); err != nil {
			return nil, err
		}
		i, ok := index[trackID]
		if !ok {
			return nil, ErrReleaseConflict
		}
		out[i].Credits = append(out[i].Credits, credit)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if err = rows.Close(); err != nil {
		return nil, err
	}
	return out, tx.Commit()
}

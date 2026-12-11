package archive

import (
	"context"
	"database/sql"
	"strings"
	"unicode/utf8"
)

// ReleaseDetailSummary counts registered positions independently of held coverage.
type ReleaseDetailSummary struct {
	ReleaseID          int64 `json:"release_id"`
	DiscCount          int64 `json:"disc_count"`
	TrackCount         int64 `json:"track_count"`
	UnassociatedTracks int64 `json:"unassociated_tracks"`
}

// No active audio association is not equivalent to offline or missing content.
const detailTrackUnassociated = `NOT EXISTS(SELECT 1 FROM track_asset_link l
 JOIN archive_release_link ar ON ar.id=l.archive_release_link_id
 WHERE l.track_id=t.id AND ar.release_id=(SELECT release_id FROM disc WHERE id=t.disc_id)
 AND ar.ended_at IS NULL AND l.ended_at IS NULL)`

func validDetailTrackSearch(q string) bool {
	return len(q) <= 4096 && utf8.ValidString(q) && !strings.ContainsRune(q, 0)
}

func detailTrackCondition(q string, unassociated bool) (string, []any) {
	var where string
	var args []any
	if v := strings.TrimSpace(q); v != "" {
		where += " AND (instr(discavium_release_text(t.title),?)>0 OR instr(discavium_release_text(t.raw_number),?)>0 OR CAST(t.number AS TEXT)=?)"
		folded := releaseComparisonText(v)
		args = append(args, folded, folded, folded)
	}
	if unassociated {
		where += " AND " + detailTrackUnassociated
	}
	return where, args
}

func (s *Store) ReleaseDetailSummary(ctx context.Context, releaseID int64) (ReleaseDetailSummary, error) {
	out := ReleaseDetailSummary{ReleaseID: releaseID}
	if releaseID <= 0 {
		return out, ErrInvalidReleaseData
	}
	err := s.db.QueryRowContext(ctx, `SELECT
 (SELECT count(*) FROM disc d WHERE d.release_id=r.id),
 (SELECT count(*) FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE d.release_id=r.id),
 (SELECT count(*) FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE d.release_id=r.id AND `+detailTrackUnassociated+`)
 FROM release r WHERE r.id=?`, releaseID).Scan(&out.DiscCount,&out.TrackCount,&out.UnassociatedTracks)
	return out, err
}

type ReleaseDetailDisc struct {
	Disc
	TrackCount int64 `json:"track_count"`
	MatchedTracks int64 `json:"matched_tracks"`
}

// Bounded disc page, ordered by registered number and ID; unknown numbers last.
// Search and the unassociated filter operate across the entire release.
func (s *Store) ReleaseDetailDiscPage(ctx context.Context, releaseID, after int64, limit int, search string, unassociated bool) ([]ReleaseDetailDisc, error) {
	if releaseID <= 0 || !validReleasePage(after,limit) || !validDetailTrackSearch(search) {
		return nil, ErrInvalidReleaseData
	}
	tx, err := s.db.BeginTx(ctx,&sql.TxOptions{ReadOnly:true})
	if err != nil {
		return nil,err
	}
	defer tx.Rollback()
	var found int64
	if err = tx.QueryRowContext(ctx,"SELECT id FROM release WHERE id=?",releaseID).Scan(&found); err != nil {
		return nil,err
	}
	condition, args := detailTrackCondition(search,unassociated)
	query := `WITH discs AS (SELECT d.id,d.release_id,d.number,d.raw_number,
 (SELECT count(*) FROM release_track t WHERE t.disc_id=d.id) AS track_count,
 (SELECT count(*) FROM release_track t WHERE t.disc_id=d.id`+condition+`) AS matched_tracks
 FROM disc d WHERE d.release_id=?`
	args=append(args,releaseID)
	if after != 0 {
		var number sql.NullInt64
		if err=tx.QueryRowContext(ctx,"SELECT number FROM disc WHERE release_id=? AND id=?",releaseID,after).Scan(&number);err!=nil {
			return nil,err
		}
		query+=" AND (d.number IS NULL,coalesce(d.number,0),d.id)>(?,?,?)"
		args=append(args,!number.Valid,number.Int64,after)
	}
	query += ") SELECT id,release_id,number,raw_number,track_count,matched_tracks FROM discs"
	if condition != "" {
		query += " WHERE matched_tracks>0"
	}
	query += " ORDER BY number IS NULL,number,id LIMIT ?"
	args=append(args,limit)
	rows,err:=tx.QueryContext(ctx,query,args...)
	if err!=nil { return nil,err }
	defer rows.Close()
	out:=make([]ReleaseDetailDisc,0,limit)
	for rows.Next() {
		var v ReleaseDetailDisc
		if err=rows.Scan(&v.ID,&v.ReleaseID,&v.Number,&v.RawNumber,&v.TrackCount,&v.MatchedTracks);err!=nil { return nil,err }
		out=append(out,v)
	}
	if err=rows.Err();err!=nil {return nil,err}
	if err=rows.Close();err!=nil {return nil,err}
	return out,tx.Commit()
}

package archive

import (
	"context"
	"database/sql"
)

// ExternalTrackDuration 仅保留精确对应快照的外部声明及读取时间。
type ExternalTrackDuration struct {
	Milliseconds *int64 `json:"milliseconds"`
	FetchedAt    string `json:"fetched_at"`
}

// DiscTrackEvidence 仅表示登记曲目、当前人工署名和固定逻辑关系证据。
// 不读取原件、不推断现场可用性、PCM 一致性或收藏事实。
type DiscTrackEvidence struct {
	ReleaseTrack
	Credits             []ArtistCredit         `json:"credits"`
	SourceState         string                 `json:"source_state"`
	DurationState       string                 `json:"duration_state"`
	Samples             *int64                 `json:"samples"`
	Rate                *int64                 `json:"rate"`
	MusicBrainzDuration *ExternalTrackDuration `json:"musicbrainz_duration"`
}

func (s *Store) DiscTrackEvidencePage(ctx context.Context, discID, after int64, limit int) ([]DiscTrackEvidence, error) {
	return s.discTrackEvidencePage(ctx, discID, after, limit, "", false, false, 0, 0)
}

// DetailDiscTrackEvidencePage 按登记轨号和稳定 ID 分页；旧接口保持 ID 顺序。
func (s *Store) DetailDiscTrackEvidencePage(ctx context.Context, discID, after int64, limit int, query string, unassociated bool) ([]DiscTrackEvidence, error) {
	if !validDetailTrackSearch(query) {
		return nil, ErrInvalidReleaseData
	}
	return s.discTrackEvidencePage(ctx, discID, after, limit, query, unassociated, true, 0, 0)
}

// ReleaseDetailTrackEvidence 按真实发行及曲目身份读取单项；不推算分页游标。
func (s *Store) ReleaseDetailTrackEvidence(ctx context.Context, releaseID, trackID int64) (DiscTrackEvidence, error) {
	if releaseID <= 0 || trackID <= 0 {
		return DiscTrackEvidence{}, ErrInvalidReleaseData
	}
	rows, err := s.discTrackEvidencePage(ctx, 0, 0, 1, "", false, false, releaseID, trackID)
	if err != nil {
		return DiscTrackEvidence{}, err
	}
	if len(rows) != 1 || rows[0].ID != trackID {
		return DiscTrackEvidence{}, sql.ErrNoRows
	}
	return rows[0], nil
}

func (s *Store) discTrackEvidencePage(ctx context.Context, discID, after int64, limit int, search string, unassociated, ordered bool, exactRelease, exactTrack int64) ([]DiscTrackEvidence, error) {
	if (discID <= 0 && exactTrack == 0) || !validReleasePage(after, limit) {
		return nil, ErrInvalidReleaseData
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var releaseID int64
	if exactTrack != 0 {
		// 发行、碟、曲目的归属及后续证据读取处于同一只读事务。
		err = tx.QueryRowContext(ctx, "SELECT t.disc_id,d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=? AND d.release_id=?", exactTrack, exactRelease).Scan(&discID, &releaseID)
	} else {
		err = tx.QueryRowContext(ctx, "SELECT release_id FROM disc WHERE id=?", discID).Scan(&releaseID)
	}
	if err != nil {
		return nil, err
	}
	page := `SELECT id,disc_id,number,raw_number,title FROM release_track WHERE disc_id=? AND id>? ORDER BY id LIMIT ?`
	pageArgs := []any{discID, after, limit}
	order := "p.id"
	if exactTrack != 0 {
		page = `SELECT id,disc_id,number,raw_number,title FROM release_track WHERE disc_id=? AND id=? LIMIT ?`
		pageArgs = []any{discID, exactTrack, limit}
	} else if ordered {
		condition, args := detailTrackCondition(search, unassociated)
		page = "SELECT t.id,t.disc_id,t.number,t.raw_number,t.title FROM release_track t WHERE t.disc_id=?" + condition
		pageArgs = append([]any{discID}, args...)
		if after != 0 {
			var number sql.NullInt64
			if err = tx.QueryRowContext(ctx, "SELECT number FROM release_track WHERE disc_id=? AND id=?", discID, after).Scan(&number); err != nil {
				return nil, err
			}
			page += " AND (t.number IS NULL,coalesce(t.number,0),t.id)>(?,?,?)"
			pageArgs = append(pageArgs, !number.Valid, number.Int64, after)
		}
		page += " ORDER BY t.number IS NULL,t.number,t.id LIMIT ?"
		pageArgs = append(pageArgs, limit)
		order = "p.number IS NULL,p.number,p.id"
	}
	query := `WITH page AS (` + page + `), valid_links AS (` + registeredValidLinks() + `
 AND l.track_id IN (SELECT id FROM page)
 ), covered_links AS (` + collectionCoveredLinks + `), logical_duration AS (
 SELECT c.track_id,
 CASE WHEN ct.confirmation_id IS NULL THEN a.end_frame-a.start_frame
 ELSE (SELECT json_extract(j.value,'$.samples') FROM json_each(cf.receipt_json,'$.preview.tracks') j
 WHERE json_extract(j.value,'$.number')=ct.cue_track_number AND json_extract(j.value,'$.confirmable')=1) END AS samples,
 CASE WHEN ct.confirmation_id IS NULL THEN json_extract(v.metadata_json,'$.sample_rate')
 ELSE json_extract(cf.receipt_json,'$.preview.rate') END AS rate
 FROM covered_links c JOIN track_asset_link l ON l.id=c.id
 JOIN audio_asset a ON a.id=l.asset_id JOIN content_version v ON v.id=a.content_version_id
 LEFT JOIN cue_confirmation_track ct ON ct.track_asset_link_id=l.id
 LEFT JOIN cue_confirmation cf ON cf.id=ct.confirmation_id
 WHERE ct.confirmation_id IS NULL OR ct.physical_position=0
 ), duration AS (
 SELECT track_id,count(*) AS candidates,min(samples) AS samples,min(rate) AS rate
 FROM logical_duration GROUP BY track_id
 )
 SELECT p.id,p.disc_id,p.number,p.raw_number,p.title,
 CASE WHEN EXISTS(SELECT 1 FROM covered_links c WHERE c.track_id=p.id) THEN 'registered_covered'
 WHEN EXISTS(SELECT 1 FROM track_asset_link l JOIN archive_release_link ar ON ar.id=l.archive_release_link_id
 WHERE l.track_id=p.id AND ar.release_id=? AND ar.ended_at IS NULL AND l.ended_at IS NULL) THEN 'needs_review'
 ELSE 'unassociated' END,coalesce(d.candidates,0),d.samples,d.rate FROM page p LEFT JOIN duration d ON d.track_id=p.id ORDER BY ` + order
	rows, err := tx.QueryContext(ctx, query, append(append([]any(nil), pageArgs...), releaseID, releaseID)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]DiscTrackEvidence, 0, limit)
	index := make(map[int64]int, limit)
	for rows.Next() {
		var v DiscTrackEvidence
		var candidates int64
		var samples, rate *int64
		if err = rows.Scan(&v.ID, &v.DiscID, &v.Number, &v.RawNumber, &v.Title, &v.SourceState, &candidates, &samples, &rate); err != nil {
			return nil, err
		}
		// 多个完整逻辑来源不选边，不用物理片段总数代替收据内的完整采样数。
		v.DurationState = "unknown"
		if candidates > 1 {
			v.DurationState = "ambiguous"
		} else if candidates == 1 && samples != nil && *samples > 0 && *samples < 1<<36 && rate != nil && *rate > 0 && *rate <= 655350 {
			v.DurationState, v.Samples, v.Rate = "fixed", samples, rate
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
 JOIN track_artist_credit c ON c.track_id=p.id AND c.ended_at IS NULL ORDER BY c.track_id,c.position`, pageArgs...)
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
	// 只读取活动精确 Track 身份的确认时快照。Recording 的 length 不能替代发行曲目的 length。
	rows, err = tx.QueryContext(ctx, `WITH page AS (`+page+`)
 SELECT i.track_id,json_extract(t.value,'$.length'),json_extract(c.receipt_json,'$.preview.fetched_at')
 FROM page p JOIN external_identity i ON i.track_id=p.id
 JOIN external_confirmation c ON c.request_key=i.request_key AND c.namespace=i.namespace AND c.operation=i.operation
 JOIN json_each(c.receipt_json,'$.preview.source.media') m
 JOIN json_each(m.value,'$.tracks') t ON json_extract(t.value,'$.id')=i.external_id
 WHERE i.namespace='musicbrainz' AND i.object_type='track' AND i.ended_at IS NULL
 AND c.operation IN ('import','map') AND c.release_id=?
 AND json_extract(c.receipt_json,'$.preview.source.id')=c.external_release_id`, append(append([]any(nil), pageArgs...), releaseID)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var trackID int64
		var v ExternalTrackDuration
		if err = rows.Scan(&trackID, &v.Milliseconds, &v.FetchedAt); err != nil {
			return nil, err
		}
		i, ok := index[trackID]
		if !ok || out[i].MusicBrainzDuration != nil || v.Milliseconds != nil && *v.Milliseconds < 0 {
			return nil, ErrReleaseConflict
		}
		out[i].MusicBrainzDuration = &v
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if err = rows.Close(); err != nil {
		return nil, err
	}
	return out, tx.Commit()
}

package archive

import (
	"context"
	"database/sql"
	"strings"
	"unicode/utf8"
)

// CollectionAlbum 保留显式发行组与未归组发行各自的身份；不同类型 ID 不可互换。
type CollectionAlbum struct {
	Kind               string `json:"kind"`
	ID                 int64  `json:"id"`
	Title              string `json:"title"`
	RegisteredReleases int64  `json:"registered_releases"`
	HeldReleases       int64  `json:"held_releases"`
	RelatedArchives    int64  `json:"related_archives"`
	CoverReleaseID     *int64 `json:"cover_release_id,omitempty"`
	CoverImageID       *int64 `json:"cover_image_id,omitempty"`
}

// CollectionAlbums 按类型、ID 稳定分页，显示已登记组（包括空组）及独立未归组发行。
// 查询组名或其明确所属发行标题，不按同名猜测组关系；无写入。
func (s *Store) CollectionAlbums(ctx context.Context, query, afterKind string, after int64, limit int) ([]CollectionAlbum, error) {
	if !validReleasePage(after, limit) || len(query) > 4096 || !utf8.ValidString(query) || strings.ContainsRune(query, 0) ||
		(afterKind == "" && after != 0) || (afterKind != "" && (after <= 0 || afterKind != "group" && afterKind != "release")) {
		return nil, ErrInvalidReleaseData
	}
	q := releaseComparisonText(strings.TrimSpace(query))
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	out := make([]CollectionAlbum, 0, limit)
	read := func(kind, statement string, args ...any) error {
		rows, err := tx.QueryContext(ctx, statement, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			v := CollectionAlbum{Kind: kind}
			if err = rows.Scan(&v.ID, &v.Title, &v.RegisteredReleases, &v.HeldReleases, &v.RelatedArchives, &v.CoverReleaseID, &v.CoverImageID); err != nil {
				return err
			}
			out = append(out, v)
		}
		return rows.Err()
	}
	if afterKind != "release" {
		if err = read("group", `SELECT g.id,g.title,(SELECT count(*) FROM release r WHERE r.group_id=g.id),
 (SELECT count(*) FROM release r WHERE r.group_id=g.id AND EXISTS(SELECT 1 FROM archive_release_link ar JOIN archive a ON a.id=ar.archive_id WHERE ar.release_id=r.id AND ar.ended_at IS NULL AND a.collection_state='held')),
 (SELECT count(DISTINCT ar.archive_id) FROM release r JOIN archive_release_link ar ON ar.release_id=r.id AND ar.ended_at IS NULL WHERE r.group_id=g.id),
 c.release_id,c.image_id
 FROM release_group g LEFT JOIN cover_change c ON c.id=(SELECT cc.id FROM release r
 JOIN cover_change cc ON cc.id=(SELECT max(id) FROM cover_change WHERE release_id=r.id)
 WHERE r.group_id=g.id AND cc.mode='selected' ORDER BY r.id LIMIT 1)
 WHERE g.id>? AND (?='' OR instr(discavium_release_text(g.title),?)>0
 OR EXISTS(SELECT 1 FROM release r WHERE r.group_id=g.id AND (instr(discavium_release_text(r.title),?)>0
 OR EXISTS(SELECT 1 FROM release_artist_credit ac JOIN artist a ON a.id=ac.artist_id WHERE ac.release_id=r.id AND ac.ended_at IS NULL
 AND (instr(discavium_release_text(a.name),?)>0 OR instr(discavium_release_text(ac.credited_name),?)>0)))))
 ORDER BY g.id LIMIT ?`, after, q, q, q, q, q, limit); err != nil {
			return nil, err
		}
	}
	if len(out) < limit {
		cursor := int64(0)
		if afterKind == "release" {
			cursor = after
		}
		if err = read("release", `SELECT r.id,r.title,1,
 EXISTS(SELECT 1 FROM archive_release_link ar JOIN archive a ON a.id=ar.archive_id WHERE ar.release_id=r.id AND ar.ended_at IS NULL AND a.collection_state='held'),
 (SELECT count(DISTINCT ar.archive_id) FROM archive_release_link ar WHERE ar.release_id=r.id AND ar.ended_at IS NULL),
 c.release_id,c.image_id
 FROM release r LEFT JOIN cover_change c ON c.id=(SELECT max(id) FROM cover_change WHERE release_id=r.id) AND c.mode='selected'
 WHERE r.group_id IS NULL AND r.id>? AND (?='' OR instr(discavium_release_text(r.title),?)>0
 OR EXISTS(SELECT 1 FROM release_artist_credit ac JOIN artist a ON a.id=ac.artist_id WHERE ac.release_id=r.id AND ac.ended_at IS NULL
 AND (instr(discavium_release_text(a.name),?)>0 OR instr(discavium_release_text(ac.credited_name),?)>0)))
 ORDER BY r.id LIMIT ?`, cursor, q, q, q, q, limit-len(out)); err != nil {
			return nil, err
		}
	}
	return out, tx.Commit()
}

// CollectionArtist 汇总明确的发行署名身份，不将同名或历史署名视为同一对象。
type CollectionArtist struct {
	Artist
	RegisteredReleases int64 `json:"registered_releases"`
}

func (s *Store) CollectionArtists(ctx context.Context, query, sort string, after int64, limit int) ([]CollectionArtist, error) {
	if !validReleasePage(after, limit) || len(query) > 4096 || !utf8.ValidString(query) || strings.ContainsRune(query, 0) {
		return nil, ErrInvalidReleaseData
	}
	// 排序值相同时使用明确身份作为稳定平局键；不在客户端对局部分页排序。
	var order, boundary string
	switch sort {
	case "", "id":
		order, boundary = "c.id", "c.id>k.id"
	case "name":
		order, boundary = "c.sort_name,c.id", "(c.sort_name>k.sort_name OR (c.sort_name=k.sort_name AND c.id>k.id))"
	case "count":
		order, boundary = "c.registered_releases DESC,c.sort_name,c.id", "(c.registered_releases<k.registered_releases OR (c.registered_releases=k.registered_releases AND (c.sort_name>k.sort_name OR (c.sort_name=k.sort_name AND c.id>k.id))))"
	default:
		return nil, ErrInvalidReleaseData
	}
	q := releaseComparisonText(strings.TrimSpace(query))
	rows, err := s.db.QueryContext(ctx, `WITH candidates AS (
 SELECT a.id,a.name,discavium_release_text(a.name) AS sort_name,
 (SELECT count(DISTINCT c.release_id) FROM release_artist_credit c WHERE c.artist_id=a.id AND c.ended_at IS NULL) AS registered_releases
 FROM artist a WHERE (?='' OR instr(discavium_release_text(a.name),?)>0
 OR EXISTS(SELECT 1 FROM release_artist_credit c WHERE c.artist_id=a.id AND c.ended_at IS NULL AND instr(discavium_release_text(c.credited_name),?)>0)))
 SELECT c.id,c.name,c.registered_releases FROM candidates c LEFT JOIN candidates k ON k.id=?
 WHERE (?=0 OR (k.id IS NOT NULL AND `+boundary+`)) ORDER BY `+order+` LIMIT ?`, q, q, q, after, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]CollectionArtist, 0, limit)
	for rows.Next() {
		var v CollectionArtist
		if err = rows.Scan(&v.ID, &v.Name, &v.RegisteredReleases); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

type CollectionArtistSummary struct {
	Artist
	HeldAlbums         int64 `json:"held_albums"`
	RegisteredReleases int64 `json:"registered_releases"`
	RelatedArchives    int64 `json:"related_archives"`
}

// CollectionArtistSummary 只使用当前明确署名、活动归属和人工持有事实。
func (s *Store) CollectionArtistSummary(ctx context.Context, id int64) (CollectionArtistSummary, error) {
	var out CollectionArtistSummary
	if id <= 0 {
		return out, ErrInvalidReleaseData
	}
	err := s.db.QueryRowContext(ctx, `WITH related AS (
 SELECT DISTINCT r.id,r.group_id FROM release r JOIN release_artist_credit c ON c.release_id=r.id
 WHERE c.artist_id=? AND c.ended_at IS NULL),
 held AS (SELECT r.id,r.group_id FROM related r WHERE EXISTS(
 SELECT 1 FROM archive_release_link ar JOIN archive a ON a.id=ar.archive_id
 WHERE ar.release_id=r.id AND ar.ended_at IS NULL AND a.collection_state='held'))
 SELECT a.id,a.name,
 (SELECT count(DISTINCT group_id) FROM held)+(SELECT count(*) FROM held WHERE group_id IS NULL),
 (SELECT count(*) FROM related),
 (SELECT count(DISTINCT ar.archive_id) FROM related r JOIN archive_release_link ar ON ar.release_id=r.id AND ar.ended_at IS NULL)
 FROM artist a WHERE a.id=?`, id, id).Scan(&out.ID, &out.Name, &out.HeldAlbums, &out.RegisteredReleases, &out.RelatedArchives)
	return out, err
}

// CollectionTrack 按独立发行轨位浏览，不把同名曲目、录音或音源合并。
type CollectionTrack struct {
	ReleaseTrack
	ReleaseID    int64   `json:"release_id"`
	ReleaseTitle string  `json:"release_title"`
	DiscNumber   *int64  `json:"disc_number"`
	DiscRaw      *string `json:"disc_raw_number"`
}

func (s *Store) CollectionTracks(ctx context.Context, query string, after int64, limit int) ([]CollectionTrack, error) {
	if !validReleasePage(after, limit) || len(query) > 4096 || !utf8.ValidString(query) || strings.ContainsRune(query, 0) {
		return nil, ErrInvalidReleaseData
	}
	q := releaseComparisonText(strings.TrimSpace(query))
	rows, err := s.db.QueryContext(ctx, `SELECT t.id,t.disc_id,t.number,t.raw_number,t.title,r.id,r.title,d.number,d.raw_number
 FROM release_track t JOIN disc d ON d.id=t.disc_id JOIN release r ON r.id=d.release_id
 WHERE t.id>? AND (?='' OR instr(discavium_release_text(t.title),?)>0 OR instr(discavium_release_text(r.title),?)>0
 OR EXISTS(SELECT 1 FROM track_artist_credit c JOIN artist a ON a.id=c.artist_id WHERE c.track_id=t.id AND c.ended_at IS NULL
 AND (instr(discavium_release_text(a.name),?)>0 OR instr(discavium_release_text(c.credited_name),?)>0))
 OR EXISTS(SELECT 1 FROM release_artist_credit c JOIN artist a ON a.id=c.artist_id WHERE c.release_id=r.id AND c.ended_at IS NULL
 AND (instr(discavium_release_text(a.name),?)>0 OR instr(discavium_release_text(c.credited_name),?)>0)))
 ORDER BY t.id LIMIT ?`, after, q, q, q, q, q, q, q, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]CollectionTrack, 0, limit)
	for rows.Next() {
		var v CollectionTrack
		if err = rows.Scan(&v.ID, &v.DiscID, &v.Number, &v.RawNumber, &v.Title, &v.ReleaseID, &v.ReleaseTitle, &v.DiscNumber, &v.DiscRaw); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

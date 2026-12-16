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
	CreditText         string `json:"credit_text"`
	CreditVariants     int64  `json:"credit_variants"`
	CreditedReleases   int64  `json:"credited_releases"`
	FirstYear          string `json:"first_year"`
	LastYear           string `json:"last_year"`
	DatedReleases      int64  `json:"dated_releases"`
}

// CollectionAlbums 按类型、ID 稳定分页，显示已登记组（包括空组）及独立未归组发行。
// 查询组名或其明确所属发行标题，不按同名猜测组关系；无写入。
func (s *Store) CollectionAlbums(ctx context.Context, query, afterKind string, after int64, limit int) ([]CollectionAlbum, error) {
	return s.CollectionAlbumsFiltered(ctx, query, "", afterKind, after, limit)
}

// CollectionAlbumsFiltered uses current holding declarations, never inferred audio availability.
func (s *Store) CollectionAlbumsFiltered(ctx context.Context, query, holding, afterKind string, after int64, limit int) ([]CollectionAlbum, error) {
	if (holding != "" && holding != "held" && holding != "not_held") || !validReleasePage(after, limit) || len(query) > 4096 || !utf8.ValidString(query) || strings.ContainsRune(query, 0) ||
		(afterKind == "" && after != 0) || (afterKind != "" && (after <= 0 || afterKind != "group" && afterKind != "release")) {
		return nil, ErrInvalidReleaseData
	}
	return s.readCollectionAlbums(ctx, query, holding, afterKind, after, limit, 0)
}

// CollectionAlbumsForArtist 在数据库分页前收窄已登记专辑身份。
func (s *Store) CollectionAlbumsForArtist(ctx context.Context, query, afterKind string, after int64, limit int, artistID int64) ([]CollectionAlbum, error) {
	if artistID < 0 || !validReleasePage(after, limit) || len(query) > 4096 || !utf8.ValidString(query) || strings.ContainsRune(query, 0) ||
		(afterKind == "" && after != 0) || (afterKind != "" && (after <= 0 || afterKind != "group" && afterKind != "release")) {
		return nil, ErrInvalidReleaseData
	}
	return s.readCollectionAlbums(ctx, query, "", afterKind, after, limit, artistID)
}

// CollectionAlbumDetail shares the list projection; an ungrouped release never
// becomes a group just because its numeric ID or title matches a group.
func (s *Store) CollectionAlbumDetail(ctx context.Context, kind string, id int64) (CollectionAlbum, error) {
	if id <= 0 || kind != "group" && kind != "release" {
		return CollectionAlbum{}, ErrInvalidReleaseData
	}
	page, err := s.readCollectionAlbums(ctx, "", "", kind, id-1, 1, 0)
	if err != nil {
		return CollectionAlbum{}, err
	}
	if len(page) != 1 || page[0].Kind != kind || page[0].ID != id {
		return CollectionAlbum{}, sql.ErrNoRows
	}
	return page[0], nil
}

// Internal cursor also permits the zero boundary within a specific namespace
// for exact lookup of ID 1. Public list cursors retain their existing validation.
func (s *Store) readCollectionAlbums(ctx context.Context, query, holding, afterKind string, after int64, limit int, artistID int64) ([]CollectionAlbum, error) {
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
	// Apply the holding predicate before LIMIT, independently in both namespaces.
	groupHolding, releaseHolding := "", ""
	if holding != "" {
		predicate := " AND EXISTS"
		if holding == "not_held" {
			predicate = " AND NOT EXISTS"
		}
		groupHolding = predicate + `(SELECT 1 FROM release hr JOIN archive_release_link ar ON ar.release_id=hr.id JOIN archive a ON a.id=ar.archive_id WHERE hr.group_id=g.id AND ar.ended_at IS NULL AND a.collection_state='held')`
		releaseHolding = predicate + `(SELECT 1 FROM archive_release_link ar JOIN archive a ON a.id=ar.archive_id WHERE ar.release_id=r.id AND ar.ended_at IS NULL AND a.collection_state='held')`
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
 `+groupHolding+` AND (?=0 OR EXISTS(SELECT 1 FROM release rr JOIN release_artist_credit ac ON ac.release_id=rr.id AND ac.ended_at IS NULL WHERE rr.group_id=g.id AND ac.artist_id=?)) ORDER BY g.id LIMIT ?`, after, q, q, q, q, q, artistID, artistID, limit); err != nil {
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
 `+releaseHolding+` AND (?=0 OR EXISTS(SELECT 1 FROM release_artist_credit ac WHERE ac.release_id=r.id AND ac.ended_at IS NULL AND ac.artist_id=?)) ORDER BY r.id LIMIT ?`, cursor, q, q, q, q, artistID, artistID, limit-len(out)); err != nil {
			return nil, err
		}
	}
	if err = readAlbumMusicSummary(ctx, tx, out); err != nil {
		return nil, err
	}
	return out, tx.Commit()
}

// 汇总当前分页内的所有实际版本。署名签名含明确艺术家身份及顺序，不以同名合并；
// 多种署名不任选代表。年份为已知版本的范围，未知版本由计数单独表达。
// CROSS JOIN 固定当前页身份为外层循环：按组索引或发行主键读取，避免大库扫描全部未归组发行。
func readAlbumMusicSummary(ctx context.Context, tx *sql.Tx, page []CollectionAlbum) error {
	if len(page) == 0 {
		return nil
	}
	args := make([]any, 0, len(page)*3)
	for i, v := range page {
		args = append(args, i, v.Kind, v.ID)
	}
	values := strings.TrimSuffix(strings.Repeat("(?,?,?),", len(page)), ",")
	rows, err := tx.QueryContext(ctx, `WITH selected(idx,kind,id) AS (VALUES `+values+`),
 members AS (
 SELECT p.idx,r.id,r.release_date FROM selected p CROSS JOIN release r ON r.group_id=p.id WHERE p.kind='group'
 UNION ALL
 SELECT p.idx,r.id,r.release_date FROM selected p CROSS JOIN release r ON r.id=p.id WHERE p.kind='release' AND r.group_id IS NULL
 ), facts AS (
 SELECT m.idx,
 CASE WHEN (SELECT mode FROM metadata_mode_change WHERE release_id=m.id AND field='credits' ORDER BY id DESC LIMIT 1) IS NOT 'cleared'
 THEN (SELECT group_concat(name,'') FROM (SELECT c.credited_name || c.join_phrase AS name FROM release_artist_credit c WHERE c.release_id=m.id AND c.ended_at IS NULL ORDER BY c.position)) END AS credit,
 CASE WHEN (SELECT mode FROM metadata_mode_change WHERE release_id=m.id AND field='credits' ORDER BY id DESC LIMIT 1) IS NOT 'cleared'
 THEN (SELECT group_concat(signature,',') FROM (SELECT json_array(c.artist_id,c.credited_name,c.role,c.join_phrase) AS signature FROM release_artist_credit c WHERE c.release_id=m.id AND c.ended_at IS NULL ORDER BY c.position)) END AS signature,
 CASE WHEN (SELECT mode FROM metadata_mode_change WHERE release_id=m.id AND field='release_date' ORDER BY id DESC LIMIT 1) IS NOT 'cleared' THEN substr(m.release_date,1,4) END AS year
 FROM members m)
 SELECT idx,CASE WHEN count(DISTINCT signature)=1 THEN min(credit) ELSE '' END,
 count(DISTINCT signature),count(signature),coalesce(min(year),''),coalesce(max(year),''),count(year)
 FROM facts GROUP BY idx`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var i int
		var text, first, last string
		var variants, credited, dated int64
		if err = rows.Scan(&i, &text, &variants, &credited, &first, &last, &dated); err != nil {
			return err
		}
		if i < 0 || i >= len(page) {
			return ErrReleaseConflict
		}
		v := &page[i]
		v.CreditText = text
		v.CreditVariants = variants
		v.CreditedReleases = credited
		v.FirstYear = first
		v.LastYear = last
		v.DatedReleases = dated
	}
	return rows.Err()
}

// CollectionArtist 汇总明确的发行署名身份，不将同名或历史署名视为同一对象。
type CollectionArtist struct {
	Artist
	RegisteredReleases    int64   `json:"registered_releases"`
	ProfileName           string  `json:"profile_name"`
	DirectoryGroups       *int64  `json:"directory_groups"`
	DirectoryFetchedAt    *string `json:"directory_fetched_at"`
	DynamicEnabled        bool    `json:"dynamic_enabled"`
	HeldAlbums            int64   `json:"held_albums"`
	ProfileCountry        string  `json:"profile_country"`
	ProfileType           string  `json:"profile_type"`
	ProfileDisambiguation string  `json:"profile_disambiguation"`
	SourceCountry         string  `json:"source_country"`
	SourceType            string  `json:"source_type"`
	SourceDisambiguation  string  `json:"source_disambiguation"`
}

func (s *Store) CollectionArtists(ctx context.Context, query, sort string, after int64, limit int) ([]CollectionArtist, error) {
	if !validReleasePage(after, limit) || len(query) > 4096 || !utf8.ValidString(query) || strings.ContainsRune(query, 0) {
		return nil, ErrInvalidReleaseData
	}
	return readCollectionArtists(ctx, s.db, query, sort, after, limit)
}

type collectionArtistReader interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func readCollectionArtists(ctx context.Context, db collectionArtistReader, query, sort string, after int64, limit int) ([]CollectionArtist, error) {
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
	rows, err := db.QueryContext(ctx, `WITH candidates AS (
 SELECT a.id,a.name,discavium_release_text(coalesce(nullif(json_extract(ap.result_json,'$.after.sort_name.value'),''),a.name)) AS sort_name,
 ap.result_json AS profile_json,
 (SELECT count(DISTINCT c.release_id) FROM release_artist_credit c WHERE c.artist_id=a.id AND c.ended_at IS NULL) AS registered_releases
 FROM artist a LEFT JOIN artist_profile_receipt ap ON ap.id=(SELECT max(id) FROM artist_profile_receipt WHERE artist_id=a.id) WHERE (?='' OR instr(discavium_release_text(a.name),?)>0
 OR instr(discavium_release_text(coalesce(json_extract(ap.result_json,'$.after.sort_name.value'),'')),?)>0
 OR instr(discavium_release_text(coalesce(json_extract(ap.result_json,'$.after.aliases.value'),'')),?)>0
 OR instr(discavium_release_text(coalesce(json_extract(ap.result_json,'$.after.country.value'),'')),?)>0
 OR EXISTS(SELECT 1 FROM release_artist_credit c WHERE c.artist_id=a.id AND c.ended_at IS NULL AND instr(discavium_release_text(c.credited_name),?)>0)
 OR EXISTS(SELECT 1 FROM catalog_identity_receipt r WHERE r.artist_id=a.id AND (
 instr(discavium_release_text(coalesce(json_extract(r.source_json,'$.country'),'')),?)>0
 OR instr(discavium_release_text(coalesce(json_extract(r.source_json,'$."sort-name"'),'')),?)>0
 OR EXISTS(SELECT 1 FROM json_each(r.source_json,'$.aliases') alias WHERE instr(discavium_release_text(coalesce(json_extract(alias.value,'$.name'),'')),?)>0)))))
 SELECT c.id,c.name,c.registered_releases,p.name,
 CASE WHEN EXISTS(SELECT 1 FROM artist_directory_snapshot WHERE artist_id=c.id)
 THEN (SELECT count(*) FROM artist_catalog_group WHERE artist_id=c.id) ELSE NULL END,
 (SELECT fetched_at FROM artist_directory_snapshot WHERE artist_id=c.id ORDER BY id DESC LIMIT 1),
 m.dynamic_enabled,
 (SELECT count(DISTINCT CASE WHEN r.group_id IS NOT NULL THEN 'g:'||r.group_id ELSE 'r:'||r.id END)
  FROM release r JOIN release_artist_credit ac ON ac.release_id=r.id AND ac.artist_id=c.id AND ac.ended_at IS NULL
  WHERE EXISTS(SELECT 1 FROM archive_release_link ar JOIN archive a ON a.id=ar.archive_id
    WHERE ar.release_id=r.id AND ar.ended_at IS NULL AND a.collection_state='held')),
 coalesce((SELECT json_extract(source_json,'$.country') FROM catalog_identity_receipt WHERE artist_id=c.id ORDER BY id DESC LIMIT 1),''),
 coalesce((SELECT json_extract(source_json,'$.type') FROM catalog_identity_receipt WHERE artist_id=c.id ORDER BY id DESC LIMIT 1),''),
 coalesce((SELECT json_extract(source_json,'$.disambiguation') FROM catalog_identity_receipt WHERE artist_id=c.id ORDER BY id DESC LIMIT 1),''),
 coalesce(json_extract(c.profile_json,'$.after.country.value'),''),
 coalesce(json_extract(c.profile_json,'$.after.type.value'),''),
 coalesce(json_extract(c.profile_json,'$.after.disambiguation.value'),'')
 FROM candidates c LEFT JOIN candidates k ON k.id=?
 JOIN artist_management m ON m.artist_id=c.id JOIN collection_scope_profile p ON p.id=m.profile_id
 WHERE (?=0 OR (k.id IS NOT NULL AND `+boundary+`)) ORDER BY `+order+` LIMIT ?`, q, q, q, q, q, q, q, q, q, after, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]CollectionArtist, 0, max(0, limit))
	for rows.Next() {
		var v CollectionArtist
		if err = rows.Scan(&v.ID, &v.Name, &v.RegisteredReleases, &v.ProfileName, &v.DirectoryGroups, &v.DirectoryFetchedAt, &v.DynamicEnabled, &v.HeldAlbums, &v.SourceCountry, &v.SourceType, &v.SourceDisambiguation, &v.ProfileCountry, &v.ProfileType, &v.ProfileDisambiguation); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

type CollectionArtistSummary struct {
	Artist
	RegisteredAlbums   int64 `json:"registered_albums"`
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
 (SELECT count(DISTINCT group_id) FROM related)+(SELECT count(*) FROM related WHERE group_id IS NULL),
 (SELECT count(DISTINCT group_id) FROM held)+(SELECT count(*) FROM held WHERE group_id IS NULL),
 (SELECT count(*) FROM related),
 (SELECT count(DISTINCT ar.archive_id) FROM related r JOIN archive_release_link ar ON ar.release_id=r.id AND ar.ended_at IS NULL)
 FROM artist a WHERE a.id=?`, id, id).Scan(&out.ID, &out.Name, &out.RegisteredAlbums, &out.HeldAlbums, &out.RegisteredReleases, &out.RelatedArchives)
	return out, err
}

// CollectionTrack 按独立发行轨位浏览，不把同名曲目、录音或音源合并。
type CollectionTrack struct {
	ReleaseTrack
	ReleaseID         int64   `json:"release_id"`
	ReleaseTitle      string  `json:"release_title"`
	DiscNumber        *int64  `json:"disc_number"`
	DiscRaw           *string `json:"disc_raw_number"`
	TrackCreditText   string  `json:"track_credit_text"`
	TrackCreditMode   string  `json:"track_credit_mode"`
	ReleaseCreditText string  `json:"release_credit_text"`
	ReleaseCreditMode string  `json:"release_credit_mode"`
}

func (s *Store) CollectionTracks(ctx context.Context, query string, after int64, limit int) ([]CollectionTrack, error) {
	if !validReleasePage(after, limit) || len(query) > 4096 || !utf8.ValidString(query) || strings.ContainsRune(query, 0) {
		return nil, ErrInvalidReleaseData
	}
	q := releaseComparisonText(strings.TrimSpace(query))
	rows, err := s.db.QueryContext(ctx, `SELECT t.id,t.disc_id,t.number,t.raw_number,t.title,r.id,r.title,d.number,d.raw_number,
 COALESCE((SELECT group_concat(name,'') FROM (SELECT c.credited_name || c.join_phrase AS name FROM track_artist_credit c WHERE c.track_id=t.id AND c.ended_at IS NULL ORDER BY c.position)),''),
 COALESCE((SELECT mode FROM metadata_mode_change WHERE track_id=t.id AND field='credits' ORDER BY id DESC LIMIT 1),'default'),
 COALESCE((SELECT group_concat(name,'') FROM (SELECT c.credited_name || c.join_phrase AS name FROM release_artist_credit c WHERE c.release_id=r.id AND c.ended_at IS NULL ORDER BY c.position)),''),
 COALESCE((SELECT mode FROM metadata_mode_change WHERE release_id=r.id AND field='credits' ORDER BY id DESC LIMIT 1),'default')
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
		if err = rows.Scan(&v.ID, &v.DiscID, &v.Number, &v.RawNumber, &v.Title, &v.ReleaseID, &v.ReleaseTitle, &v.DiscNumber, &v.DiscRaw, &v.TrackCreditText, &v.TrackCreditMode, &v.ReleaseCreditText, &v.ReleaseCreditMode); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// CollectionRelease 是收藏浏览的只读摘要，不改变独立发行资料及搜索合同。
// 活动音频关系只表示登记事实，不证明原件在线、健康或可播放。
type CollectionRelease struct {
	Release
	CreditText      string `json:"credit_text"`
	HeldArchives    int64  `json:"held_archives"`
	RelatedArchives int64  `json:"related_archives"`
	HasActiveAudio  bool   `json:"has_active_audio"`
	CoverImageID    *int64 `json:"cover_image_id,omitempty"`
}

func (s *Store) CollectionReleases(ctx context.Context, q ReleaseQuery, after int64, limit int) ([]CollectionRelease, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	page, err := readQueryReleases(ctx, tx, q, after, limit)
	if err != nil {
		return nil, err
	}
	out := make([]CollectionRelease, len(page))
	if len(page) == 0 {
		return out, tx.Commit()
	}
	args := make([]any, len(page))
	for i, v := range page {
		args[i] = v.ID
		out[i].Release = v
	}
	// 仅汇总已分页的发行；同一读事务中读取，不逐发行发起 HTTP 请求。
	rows, err := tx.QueryContext(ctx, `SELECT r.id,
 COALESCE((SELECT group_concat(name,'') FROM (
 SELECT c.credited_name || COALESCE(c.join_phrase,'') AS name FROM release_artist_credit c
 WHERE c.release_id=r.id AND c.ended_at IS NULL ORDER BY c.position)), ''),
 (SELECT count(DISTINCT ar.archive_id) FROM archive_release_link ar JOIN archive a ON a.id=ar.archive_id
 WHERE ar.release_id=r.id AND ar.ended_at IS NULL AND a.collection_state='held'),
 (SELECT count(DISTINCT ar.archive_id) FROM archive_release_link ar WHERE ar.release_id=r.id AND ar.ended_at IS NULL),
 EXISTS(SELECT 1 FROM archive_release_link ar JOIN track_asset_link l ON l.archive_release_link_id=ar.id
 JOIN archive_member m ON m.id=l.archive_member_id AND m.archive_id=ar.archive_id
 JOIN release_track t ON t.id=l.track_id JOIN disc d ON d.id=t.disc_id AND d.release_id=ar.release_id
 WHERE ar.release_id=r.id AND ar.ended_at IS NULL AND l.ended_at IS NULL AND m.ended_at IS NULL),
 c.image_id
 FROM release r LEFT JOIN cover_change c ON c.id=(SELECT max(id) FROM cover_change WHERE release_id=r.id) AND c.mode='selected'
 WHERE r.id IN (`+strings.TrimSuffix(strings.Repeat("?,", len(args)), ",")+`) ORDER BY r.id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	i := 0
	for rows.Next() {
		var id int64
		if i >= len(out) {
			return nil, ErrReleaseConflict
		}
		v := &out[i]
		if err = rows.Scan(&id, &v.CreditText, &v.HeldArchives, &v.RelatedArchives, &v.HasActiveAudio, &v.CoverImageID); err != nil {
			return nil, err
		}
		if id != v.ID {
			return nil, ErrReleaseConflict
		}
		i++
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if err = rows.Close(); err != nil {
		return nil, err
	}
	if i != len(out) {
		return nil, ErrReleaseConflict
	}
	return out, tx.Commit()
}

package archive

import (
	"context"
	"database/sql"
)

type ArchiveCollection struct {
	ArchiveID       int64  `json:"archive_id"`
	SourceKind      string `json:"source_kind"`
	CollectionState string `json:"collection_state"`
	Revision        int64  `json:"revision"`
}

type CollectionUpdate struct {
	SourceKind       string `json:"source_kind"`
	CollectionState  string `json:"collection_state"`
	ExpectedRevision *int64 `json:"expected_revision"`
}

type CollectionChange struct {
	ID                 int64  `json:"id"`
	PreviousSourceKind string `json:"previous_source_kind"`
	SourceKind         string `json:"source_kind"`
	PreviousState      string `json:"previous_state"`
	CollectionState    string `json:"collection_state"`
	ChangedAt          string `json:"changed_at"`
}

const collectionQuery = `SELECT a.id,a.source_kind,a.collection_state,
 coalesce((SELECT max(c.id) FROM archive_collection_change c WHERE c.archive_id=a.id),0)
 FROM archive a WHERE a.id=?`

func readArchiveCollection(row *sql.Row) (ArchiveCollection, error) {
	var v ArchiveCollection
	err := row.Scan(&v.ArchiveID, &v.SourceKind, &v.CollectionState, &v.Revision)
	return v, err
}

func (s *Store) ArchiveCollection(ctx context.Context, id int64) (ArchiveCollection, error) {
	if id <= 0 {
		return ArchiveCollection{}, ErrInvalidReleaseData
	}
	return readArchiveCollection(s.db.QueryRowContext(ctx, collectionQuery, id))
}

// 来源及持有状态由明确人工确认；不会依据文件、标签、归属或虚拟播放推断。
func (s *Store) SetArchiveCollection(ctx context.Context, id int64, v CollectionUpdate) (ArchiveCollection, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ArchiveCollection{}, err
	}
	defer tx.Rollback()
	out, err := setArchiveCollectionTx(ctx, tx, id, v)
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}

func setArchiveCollectionTx(ctx context.Context, tx *sql.Tx, id int64, v CollectionUpdate) (ArchiveCollection, error) {
	var out ArchiveCollection
	if id <= 0 || v.ExpectedRevision == nil || *v.ExpectedRevision < 0 ||
		(v.SourceKind != "unknown" && v.SourceKind != "rip" && v.SourceKind != "digital") ||
		(v.CollectionState != "unknown" && v.CollectionState != "held" && v.CollectionState != "former" && v.CollectionState != "lost") {
		return out, ErrInvalidReleaseData
	}
	out, err := readArchiveCollection(tx.QueryRowContext(ctx, collectionQuery, id))
	if err != nil {
		return out, err
	}
	if out.SourceKind == v.SourceKind && out.CollectionState == v.CollectionState {
		return out, nil
	}
	if out.Revision != *v.ExpectedRevision {
		return out, ErrReleaseConflict
	}
	res, err := tx.ExecContext(ctx, "INSERT INTO archive_collection_change(archive_id,previous_source_kind,source_kind,previous_state,collection_state,changed_at) VALUES(?,?,?,?,?,?)", id, out.SourceKind, v.SourceKind, out.CollectionState, v.CollectionState, associationStamp())
	if err != nil {
		return out, err
	}
	revision, err := res.LastInsertId()
	if err != nil {
		return out, err
	}
	res, err = tx.ExecContext(ctx, "UPDATE archive SET source_kind=?,collection_state=? WHERE id=?", v.SourceKind, v.CollectionState, id)
	if err != nil {
		return out, err
	}
	if err = exactlyOne(res); err != nil {
		return out, err
	}
	out.SourceKind, out.CollectionState, out.Revision = v.SourceKind, v.CollectionState, revision
	return out, nil
}

func (s *Store) CollectionChanges(ctx context.Context, archiveID, after int64, limit int) ([]CollectionChange, error) {
	if archiveID <= 0 || !validReleasePage(after, limit) {
		return nil, ErrInvalidReleaseData
	}
	rows, err := s.db.QueryContext(ctx, "SELECT id,previous_source_kind,source_kind,previous_state,collection_state,changed_at FROM archive_collection_change WHERE archive_id=? AND id>? ORDER BY id LIMIT ?", archiveID, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]CollectionChange, 0)
	for rows.Next() {
		var v CollectionChange
		if err = rows.Scan(&v.ID, &v.PreviousSourceKind, &v.SourceKind, &v.PreviousState, &v.CollectionState, &v.ChangedAt); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

type CollectionCount struct {
	SourceKind      string `json:"source_kind"`
	CollectionState string `json:"collection_state"`
	Archives        int64  `json:"archives"`
}

type CollectionSummary struct {
	ArchiveCounts          []CollectionCount `json:"archive_counts"`
	RegisteredArtists      int64             `json:"registered_artists"`
	RegisteredAlbums       int64             `json:"registered_albums"`
	RegisteredReleases     int64             `json:"registered_releases"`
	RegisteredArchives     int64             `json:"registered_archives"`
	HeldAssociatedReleases int64             `json:"held_associated_releases"`
}

func (s *Store) CollectionSummary(ctx context.Context) (CollectionSummary, error) {
	out := CollectionSummary{ArchiveCounts: make([]CollectionCount, 0)}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, "SELECT source_kind,collection_state,count(*) FROM archive GROUP BY source_kind,collection_state ORDER BY source_kind,collection_state")
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var v CollectionCount
		if err = rows.Scan(&v.SourceKind, &v.CollectionState, &v.Archives); err != nil {
			rows.Close()
			return out, err
		}
		out.ArchiveCounts = append(out.ArchiveCounts, v)
		out.RegisteredArchives += v.Archives
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return out, err
	}
	// 专辑以明确发行组及未归组发行的独立身份计数，与持有、筛选或同名无关。
	if err = tx.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM artist),
 (SELECT count(*) FROM release_group)+(SELECT count(*) FROM release WHERE group_id IS NULL),
 (SELECT count(*) FROM release)`).Scan(&out.RegisteredArtists, &out.RegisteredAlbums, &out.RegisteredReleases); err != nil {
		return out, err
	}
	if err = tx.QueryRowContext(ctx, `SELECT count(DISTINCT ar.release_id) FROM archive_release_link ar JOIN archive a ON a.id=ar.archive_id
 WHERE ar.ended_at IS NULL AND a.collection_state='held'`).Scan(&out.HeldAssociatedReleases); err != nil {
		return out, err
	}
	return out, tx.Commit()
}

type ReleaseCollection struct {
	ReleaseID            int64  `json:"release_id"`
	HeldArchives         int64  `json:"held_archives"`
	HeldRipArchives      int64  `json:"held_rip_archives"`
	HeldDigitalArchives  int64  `json:"held_digital_archives"`
	HeldUnknownArchives  int64  `json:"held_unknown_archives"`
	DeclaredWholeRips    int64  `json:"declared_whole_rips"`
	KnownTracks          int64  `json:"known_tracks"`
	CoveredKnownTracks   int64  `json:"covered_known_tracks"`
	VerifiedCompleteRips *int64 `json:"verified_complete_rips"`
}

// 仅统计本版已登记目标位置上的有效归属证据，不依赖在线状态，不推定清单完整。
// CUE 逻辑音轨必须由同一确认组的全部有效物理关系共同覆盖；其他独立有效关系仍可贡献覆盖。
// 独立完整原抓需要额外参考证据，首版保持未知；人工声明 whole 不替代该证据。
func (s *Store) ReleaseCollection(ctx context.Context, id int64) (ReleaseCollection, error) {
	out := ReleaseCollection{ReleaseID: id}
	if id <= 0 {
		return out, ErrInvalidReleaseData
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	var found int64
	if err = tx.QueryRowContext(ctx, "SELECT id FROM release WHERE id=?", id).Scan(&found); err != nil {
		return out, err
	}
	if err = tx.QueryRowContext(ctx, `SELECT count(*),count(CASE WHEN a.source_kind='rip' THEN 1 END),
 count(CASE WHEN a.source_kind='digital' THEN 1 END),count(CASE WHEN a.source_kind='unknown' THEN 1 END),
 count(CASE WHEN a.source_kind='rip' AND ar.coverage='whole' THEN 1 END)
 FROM archive_release_link ar JOIN archive a ON a.id=ar.archive_id
 WHERE ar.release_id=? AND ar.ended_at IS NULL AND a.collection_state='held'`, id).Scan(&out.HeldArchives, &out.HeldRipArchives, &out.HeldDigitalArchives, &out.HeldUnknownArchives, &out.DeclaredWholeRips); err != nil {
		return out, err
	}
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE d.release_id=?", id).Scan(&out.KnownTracks); err != nil {
		return out, err
	}
	query := `WITH valid_links AS (` + collectionValidLinks() + `), covered_links AS (` + collectionCoveredLinks + `) SELECT count(DISTINCT track_id) FROM covered_links`
	if err = tx.QueryRowContext(ctx, query, id).Scan(&out.CoveredKnownTracks); err != nil {
		return out, err
	}
	return out, tx.Commit()
}

// 同一覆盖事实供发行版并集和单档案分页复用；不能以跨档案并集证明独立原抓。
func collectionValidLinks() string {
	return registeredValidLinks() + " AND a.collection_state='held'"
}

// 同一固定关系和复合范围事实也供曲目资料页使用；持有只是收藏统计的额外限制。
func registeredValidLinks() string {
	return ` SELECT l.id,l.track_id,l.archive_release_link_id FROM track_asset_link l
 JOIN archive_release_link ar ON ar.id=l.archive_release_link_id
 JOIN archive a ON a.id=ar.archive_id
 JOIN archive_member m ON m.id=l.archive_member_id AND m.archive_id=a.id
 JOIN audio_asset asset ON asset.id=l.asset_id
 JOIN content_version v ON v.id=asset.content_version_id AND v.original_file_id=m.original_file_id
 JOIN release_track t ON t.id=l.track_id JOIN disc d ON d.id=t.disc_id AND d.release_id=ar.release_id
 WHERE ar.release_id=? AND ar.ended_at IS NULL AND m.ended_at IS NULL AND l.ended_at IS NULL
 AND EXISTS(SELECT 1 FROM location_binding b JOIN file_location f ON f.id=b.location_id
 WHERE b.version_id=v.id AND b.ended_at IS NULL AND f.retired_at IS NULL)
 AND NOT ` + versionConflicted("v.id")
}

const collectionCoveredLinks = `SELECT l.id,l.track_id,l.archive_release_link_id FROM valid_links l
 WHERE NOT EXISTS (
 SELECT 1 FROM cue_confirmation_track anchor
 JOIN cue_confirmation_track part ON part.confirmation_id=anchor.confirmation_id
 AND part.cue_track_number=anchor.cue_track_number
 WHERE anchor.track_asset_link_id=l.id
 AND NOT EXISTS (SELECT 1 FROM valid_links v WHERE v.id=part.track_asset_link_id
 AND v.track_id=l.track_id AND v.archive_release_link_id=l.archive_release_link_id)
 )`

type HeldArchiveCoverage struct {
	ArchiveID          int64  `json:"archive_id"`
	ArchiveName        string `json:"archive_name"`
	SourceKind         string `json:"source_kind"`
	DeclaredCoverage   string `json:"declared_coverage"`
	CoveredKnownTracks int64  `json:"covered_known_tracks"`
}

// HeldArchiveCoveragePage 按独立持有档案查询已登记目标的覆盖证据。
// 仅对本页档案计算逻辑来源，包含零覆盖，不依赖在线状态，不推断参考清单完整性。
func (s *Store) HeldArchiveCoveragePage(ctx context.Context, releaseID, after int64, limit int) ([]HeldArchiveCoverage, error) {
	if releaseID <= 0 || !validReleasePage(after, limit) {
		return nil, ErrInvalidReleaseData
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var found int64
	if err = tx.QueryRowContext(ctx, "SELECT id FROM release WHERE id=?", releaseID).Scan(&found); err != nil {
		return nil, err
	}
	query := `WITH held_page AS (
 SELECT a.id AS archive_id,a.name AS archive_name,a.source_kind,ar.id AS link_id,ar.coverage
 FROM archive_release_link ar JOIN archive a ON a.id=ar.archive_id
 WHERE ar.release_id=? AND ar.ended_at IS NULL AND a.collection_state='held' AND a.id>?
 ORDER BY a.id LIMIT ?
 ), valid_links AS (` + collectionValidLinks() + `
 AND ar.id IN (SELECT link_id FROM held_page)
 ), covered_links AS (` + collectionCoveredLinks + `)
 SELECT p.archive_id,p.archive_name,p.source_kind,p.coverage,count(DISTINCT l.track_id)
 FROM held_page p LEFT JOIN covered_links l ON l.archive_release_link_id=p.link_id
 GROUP BY p.archive_id,p.archive_name,p.source_kind,p.coverage ORDER BY p.archive_id`
	rows, err := tx.QueryContext(ctx, query, releaseID, after, limit, releaseID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]HeldArchiveCoverage, 0)
	for rows.Next() {
		var v HeldArchiveCoverage
		if err = rows.Scan(&v.ArchiveID, &v.ArchiveName, &v.SourceKind, &v.DeclaredCoverage, &v.CoveredKnownTracks); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if err = rows.Close(); err != nil {
		return nil, err
	}
	return out, tx.Commit()
}

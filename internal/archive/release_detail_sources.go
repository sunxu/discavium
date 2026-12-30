package archive

import (
	"context"
	"database/sql"
)

// ReleaseDetailSource 同时包含非持有档案；固定关系、逻辑覆盖与持有独立。
type ReleaseDetailSource struct {
	ArchiveID        int64  `json:"archive_id"`
	ArchiveName      string `json:"archive_name"`
	LinkID           int64  `json:"archive_release_link_id"`
	SourceKind       string `json:"source_kind"`
	CollectionState  string `json:"collection_state"`
	DeclaredCoverage string `json:"declared_coverage"`
	AssociatedTracks int64  `json:"associated_tracks"`
	CoveredTracks    int64  `json:"covered_tracks"`
	AdditionalSource bool   `json:"additional_source"`
	NeedsObservation bool   `json:"needs_observation"`
}

// 仅当前活动归属。每页批量读取，不逐档案请求，也不自动访问原件。
// 登记观察异常不是离线、损坏或缺失结论。
func (s *Store) ReleaseDetailSourcePage(ctx context.Context, releaseID, after int64, limit int) ([]ReleaseDetailSource, error) {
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
	query := `WITH page AS (
 SELECT a.id AS archive_id,a.name AS archive_name,a.source_kind,a.collection_state,ar.id AS link_id,ar.coverage
 FROM archive_release_link ar JOIN archive a ON a.id=ar.archive_id
 WHERE ar.release_id=? AND ar.ended_at IS NULL AND a.id>? ORDER BY a.id LIMIT ?
 ), valid_links AS (` + registeredValidLinks() + `
 AND ar.id IN (SELECT link_id FROM page)
 ), covered_links AS (` + collectionCoveredLinks + `),
 active AS (
 SELECT l.id,l.track_id,l.archive_release_link_id,l.archive_member_id,asset.content_version_id
 FROM page p JOIN track_asset_link l ON l.archive_release_link_id=p.link_id
 JOIN audio_asset asset ON asset.id=l.asset_id
 WHERE l.ended_at IS NULL
 ), facts AS (
 SELECT p.*,
 (SELECT count(DISTINCT l.track_id) FROM active l WHERE l.archive_release_link_id=p.link_id) AS associated,
 (SELECT count(DISTINCT l.track_id) FROM covered_links l WHERE l.archive_release_link_id=p.link_id) AS covered,
 EXISTS(SELECT 1 FROM archive_member m JOIN content_version v ON v.original_file_id=m.original_file_id
 WHERE m.archive_id=p.archive_id AND m.ended_at IS NULL AND v.format IN ('flac','wav','ape')) AS has_audio,
 EXISTS(SELECT 1 FROM active l JOIN location_binding b ON b.version_id=l.content_version_id AND b.ended_at IS NULL
 JOIN file_location f ON f.id=b.location_id AND f.retired_at IS NULL JOIN storage_location st ON st.id=f.storage_id
 WHERE l.archive_release_link_id=p.link_id AND (b.observation_state<>'observed_unverified' OR st.scan_state<>'complete'
 OR EXISTS(SELECT 1 FROM scan_run sr WHERE sr.storage_id=st.id AND sr.state='running'))) AS observation_attention
 FROM page p
 )
 SELECT p.archive_id,p.archive_name,p.link_id,p.source_kind,p.collection_state,p.coverage,p.associated,p.covered,
 (p.associated=0 AND p.has_audio AND EXISTS(SELECT 1 FROM archive_release_link ar
 JOIN track_asset_link l ON l.archive_release_link_id=ar.id AND l.ended_at IS NULL
 JOIN archive_member m ON m.id=l.archive_member_id AND m.archive_id=ar.archive_id AND m.ended_at IS NULL
 WHERE ar.release_id=? AND ar.ended_at IS NULL AND ar.archive_id<>p.archive_id)),
 (p.associated>p.covered OR p.observation_attention)
 FROM facts p ORDER BY p.archive_id`
	rows, err := tx.QueryContext(ctx, query, releaseID, after, limit, releaseID, releaseID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]ReleaseDetailSource, 0, limit)
	for rows.Next() {
		var v ReleaseDetailSource
		if err = rows.Scan(&v.ArchiveID, &v.ArchiveName, &v.LinkID, &v.SourceKind, &v.CollectionState, &v.DeclaredCoverage, &v.AssociatedTracks, &v.CoveredTracks, &v.AdditionalSource, &v.NeedsObservation); err != nil {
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

type ReleaseDetailSourceLocation struct {
	LocationID       int64  `json:"location_id"`
	VersionID        int64  `json:"version_id"`
	StorageID        int64  `json:"storage_id"`
	RelativePath     string `json:"relative_path"`
	ObservationState string `json:"observation_state"`
	StorageState     string `json:"storage_state"`
}

// 固定音源的当前登记位置，仅在用户展开具体档案时读取。
// 不把任意同名文件或档案内其他成员当成固定来源。
func (s *Store) ReleaseDetailSourceLocations(ctx context.Context, linkID, after int64, limit int) ([]ReleaseDetailSourceLocation, error) {
	if linkID <= 0 || !validReleasePage(after, limit) {
		return nil, ErrInvalidReleaseData
	}
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT f.id,v.id,f.storage_id,f.relative_path,b.observation_state,st.scan_state
 FROM archive_release_link ar JOIN track_asset_link l ON l.archive_release_link_id=ar.id
 JOIN audio_asset asset ON asset.id=l.asset_id
 JOIN archive_member m ON m.id=l.archive_member_id AND m.archive_id=ar.archive_id
 JOIN content_version v ON v.id=asset.content_version_id AND v.original_file_id=m.original_file_id
 JOIN location_binding b ON b.version_id=v.id AND b.ended_at IS NULL
 JOIN file_location f ON f.id=b.location_id AND f.retired_at IS NULL
 JOIN storage_location st ON st.id=f.storage_id
 WHERE ar.id=? AND ar.ended_at IS NULL AND l.ended_at IS NULL AND m.ended_at IS NULL AND f.id>?
 ORDER BY f.id LIMIT ?`, linkID, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]ReleaseDetailSourceLocation, 0, limit)
	for rows.Next() {
		var v ReleaseDetailSourceLocation
		if err = rows.Scan(&v.LocationID, &v.VersionID, &v.StorageID, &v.RelativePath, &v.ObservationState, &v.StorageState); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// ReleaseDetailArchiveLink 精确读取本版、该档案的当前归属。
// 两个对象必须实际存在；不存在活动归属时才返回 nil。
func (s *Store) ReleaseDetailArchiveLink(ctx context.Context, releaseID, archiveID int64) (*ArchiveReleaseLink, error) {
	if releaseID <= 0 || archiveID <= 0 {
		return nil, ErrInvalidReleaseData
	}
	var id sql.NullInt64
	var coverage, confirmed sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT ar.id,ar.coverage,ar.confirmed_at
 FROM release r JOIN archive a ON a.id=?
 LEFT JOIN archive_release_link ar ON ar.archive_id=a.id AND ar.release_id=r.id AND ar.ended_at IS NULL
 WHERE r.id=?`, archiveID, releaseID).Scan(&id, &coverage, &confirmed)
	if err != nil {
		return nil, err
	}
	if !id.Valid {
		return nil, nil
	}
	return &ArchiveReleaseLink{ID: id.Int64, ArchiveID: archiveID, ReleaseID: releaseID, Coverage: coverage.String, ConfirmedAt: confirmed.String}, nil
}

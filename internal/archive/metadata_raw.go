package archive

import (
	"context"
	"database/sql"
)

type MetadataRawSource struct {
	TrackID int64 `json:"track_id"`
	TagSource
}

type MetadataRawTags struct {
	Source      MetadataRawSource `json:"source"`
	Observation string            `json:"observation_state"`
	Comments    []string          `json:"comments"`
}

// 仅认可当前目标内的具体曲目及固定版本；已录入的历史凭据仍可只读查询。
// 当前人工音频关联必须同时满足其档案归属和成员范围；不以同名或共享音频推定来源。
func readMetadataRawTags(ctx context.Context, tx *sql.Tx, kind string, id int64, source MetadataRawSource) (MetadataRawTags, error) {
	out := MetadataRawTags{Source: source}
	if id <= 0 || source.TrackID <= 0 || source.MemberID <= 0 || source.VersionID <= 0 {
		return out, ErrInvalidReleaseData
	}
	var target string
	switch kind {
	case "release":
		target = "d.release_id=?"
	case "disc":
		target = "t.disc_id=?"
	case "track":
		target = "t.id=?"
	default:
		return out, ErrInvalidReleaseData
	}
	query := `SELECT EXISTS(
 SELECT 1 FROM release_track t JOIN disc d ON d.id=t.disc_id
 JOIN archive_member m ON m.id=?
 JOIN content_version v ON v.id=? AND v.original_file_id=m.original_file_id
 WHERE t.id=? AND ` + target + ` AND (
 EXISTS(SELECT 1 FROM tag_import_source i JOIN tag_import p ON p.request_key=i.request_key
 WHERE i.track_id=t.id AND i.archive_member_id=m.id AND i.content_version_id=v.id
 AND p.archive_id=m.archive_id AND p.release_id=d.release_id)
 OR EXISTS(SELECT 1 FROM track_asset_link l JOIN audio_asset a ON a.id=l.asset_id
 JOIN archive_release_link ar ON ar.id=l.archive_release_link_id
 WHERE l.track_id=t.id AND l.archive_member_id=m.id AND a.content_version_id=v.id
 AND ar.release_id=d.release_id AND ar.archive_id=m.archive_id
 AND l.ended_at IS NULL AND ar.ended_at IS NULL AND m.ended_at IS NULL))),
 CASE WHEN ` + versionConflicted("?") + ` THEN 'content_conflict' WHEN ` + versionObserved("?") + ` THEN 'observed_unverified' ELSE 'not_currently_observed' END`
	var allowed bool
	if err := tx.QueryRowContext(ctx, query, source.MemberID, source.VersionID, source.TrackID, id, source.VersionID, source.VersionID).Scan(&allowed, &out.Observation); err != nil {
		return out, err
	}
	if !allowed {
		return out, ErrReleaseConflict
	}
	v, err := readVersionDetail(ctx, tx, source.VersionID)
	if err != nil {
		return out, err
	}
	if v.Format != "flac" || v.ParseState != "metadata_parsed" || v.Metadata == nil {
		return out, ErrInvalidReleaseData
	}
	out.Comments = append([]string{}, v.Metadata.Comments...)
	return out, nil
}

// 原始 comments 顺序和字符串原样返回（数组下标即原始位置），包括未知键、大小写和重复值。
func (s *Store) MetadataRawTags(ctx context.Context, kind string, id int64, source MetadataRawSource) (MetadataRawTags, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return MetadataRawTags{}, err
	}
	defer tx.Rollback()
	out, err := readMetadataRawTags(ctx, tx, kind, id, source)
	if err != nil {
		return MetadataRawTags{}, err
	}
	return out, tx.Commit()
}

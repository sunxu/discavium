package archive

import (
	"context"
	"database/sql/driver"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
	"golang.org/x/text/width"
	"modernc.org/sqlite"
)

// 仅供人类文字查询；不用于路径、目录号、外部标识或业务身份。
// 宽窄折叠不是通用 NFKC，重音、繁简及其他兼容字符不自动合并。
var releaseTextFold = cases.Fold()

func releaseComparisonText(v string) string {
	return norm.NFC.String(releaseTextFold.String(width.Fold.String(norm.NFC.String(v))))
}

func init() {
	// 注册于所有新 SQLite 连接；仅运行时比较，不写库或变更历史迁移。
	if err := sqlite.RegisterDeterministicScalarFunction("discavium_release_text", 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		if v, ok := args[0].(string); ok {
			return releaseComparisonText(v), nil
		}
		return nil, nil
	}); err != nil {
		panic(err)
	}
}

// ReleaseQuery 是明确的 AND 条件，不改变原有普通搜索与挂载范围契约。
type ReleaseQuery struct {
	Text              string `json:"text"`
	Title             string `json:"title"`
	Artist            string `json:"artist"`
	Label             string `json:"label"`
	CatalogNumber     string `json:"catalog_number"`
	ID                int64  `json:"id"`
	ArtistID          int64  `json:"artist_id"`
	GroupID           int64  `json:"group_id"`
	Ungrouped         bool   `json:"ungrouped"`
	Holding           string `json:"holding,omitempty"`
	SourceConflict    bool   `json:"source_conflict,omitempty"`
	UnassociatedTrack bool   `json:"unassociated_track,omitempty"`
}

func (s *Store) QueryReleases(ctx context.Context, query ReleaseQuery, after int64, limit int) ([]Release, error) {
	return readQueryReleases(ctx, s.db, query, after, limit)
}

func readQueryReleases(ctx context.Context, db metadataQuerier, q ReleaseQuery, after int64, limit int) ([]Release, error) {
	if !validReleasePage(after, limit) || q.ID < 0 || q.ArtistID < 0 || q.GroupID < 0 || q.Ungrouped && q.GroupID != 0 {
		return nil, ErrInvalidReleaseData
	}
	switch q.Holding {
	case "", "held", "not_held", "unassociated", "unknown", "former", "lost":
	default:
		return nil, ErrInvalidReleaseData
	}
	for _, v := range []string{q.Text, q.Title, q.Artist, q.Label, q.CatalogNumber} {
		if len(v) > 4096 || !utf8.ValidString(v) || strings.ContainsRune(v, 0) {
			return nil, ErrInvalidReleaseData
		}
	}
	query := `SELECT r.id,r.group_id,r.title,r.edition,r.release_date,r.label,r.catalog_number FROM release r WHERE r.id>?`
	args := []any{after}
	// SQL 片段固定，所有外部值作为参数；先收窄结构条件再作文字比较。
	if q.ID > 0 {
		query += " AND r.id=?"
		args = append(args, q.ID)
	}
	if q.GroupID > 0 {
		query += " AND r.group_id=?"
		args = append(args, q.GroupID)
	} else if q.Ungrouped {
		query += " AND r.group_id IS NULL"
	}
	// 与 ReleaseCollection 使用相同的活动归属及人工持有事实；不依据在线或播放状态推断。
	if q.Holding == "unassociated" {
		query += " AND NOT EXISTS(SELECT 1 FROM archive_release_link ar WHERE ar.release_id=r.id AND ar.ended_at IS NULL)"
	} else if q.Holding == "not_held" {
		query += " AND NOT EXISTS(SELECT 1 FROM archive_release_link ar JOIN archive a ON a.id=ar.archive_id WHERE ar.release_id=r.id AND ar.ended_at IS NULL AND a.collection_state='held')"
	} else if q.Holding != "" {
		query += " AND EXISTS(SELECT 1 FROM archive_release_link ar JOIN archive a ON a.id=ar.archive_id WHERE ar.release_id=r.id AND ar.ended_at IS NULL AND a.collection_state=?)"
		args = append(args, q.Holding)
	}
	// 只查询当前明确音频关系上的已知内容版本冲突；不将离线、未检查或解除成员当成冲突。
	if q.SourceConflict {
		query += ` AND EXISTS(SELECT 1 FROM track_asset_link l
 JOIN archive_release_link ar ON ar.id=l.archive_release_link_id
 JOIN archive_member m ON m.id=l.archive_member_id AND m.archive_id=ar.archive_id
 JOIN audio_asset asset ON asset.id=l.asset_id
 JOIN content_version v ON v.id=asset.content_version_id AND v.original_file_id=m.original_file_id
 JOIN release_track t ON t.id=l.track_id JOIN disc d ON d.id=t.disc_id AND d.release_id=ar.release_id
 WHERE ar.release_id=r.id AND ar.ended_at IS NULL AND l.ended_at IS NULL AND m.ended_at IS NULL
 AND ` + versionConflicted("v.id") + ")"
	}
	// 缺活动音频关联与已登记曲目来源证据的 unassociated 一致，不判断现场缺失或完整性。
	if q.UnassociatedTrack {
		query += ` AND EXISTS(SELECT 1 FROM disc d JOIN release_track t ON t.disc_id=d.id
 WHERE d.release_id=r.id AND NOT EXISTS(SELECT 1 FROM track_asset_link l JOIN archive_release_link ar ON ar.id=l.archive_release_link_id
 WHERE l.track_id=t.id AND ar.release_id=r.id AND l.ended_at IS NULL AND ar.ended_at IS NULL))`
	}
	if q.CatalogNumber != "" {
		query += " AND r.catalog_number=?"
		args = append(args, q.CatalogNumber)
	}
	if q.ArtistID > 0 || strings.TrimSpace(q.Artist) != "" {
		query += " AND EXISTS(SELECT 1 FROM release_artist_credit c JOIN artist a ON a.id=c.artist_id WHERE c.release_id=r.id AND c.ended_at IS NULL"
		if q.ArtistID > 0 {
			query += " AND c.artist_id=?"
			args = append(args, q.ArtistID)
		}
		if v := strings.TrimSpace(q.Artist); v != "" {
			query += " AND (instr(discavium_release_text(c.credited_name),?)>0 OR instr(discavium_release_text(a.name),?)>0)"
			folded := releaseComparisonText(v)
			args = append(args, folded, folded)
		}
		query += ")"
	}
	if v := strings.TrimSpace(q.Title); v != "" {
		query += " AND instr(discavium_release_text(r.title),?)>0"
		args = append(args, releaseComparisonText(v))
	}
	if v := strings.TrimSpace(q.Label); v != "" {
		query += " AND instr(discavium_release_text(r.label),?)>0"
		args = append(args, releaseComparisonText(v))
	}
	if v := strings.TrimSpace(q.Text); v != "" {
		query += ` AND (instr(discavium_release_text(r.title),?)>0 OR instr(discavium_release_text(r.edition),?)>0
 OR instr(discavium_release_text(r.label),?)>0 OR instr(lower(r.catalog_number),lower(?))>0)`
		folded := releaseComparisonText(v)
		args = append(args, folded, folded, folded, v)
	}
	query += " ORDER BY r.id LIMIT ?"
	args = append(args, limit)
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Release, 0)
	for rows.Next() {
		var v Release
		if err := rows.Scan(&v.ID, &v.GroupID, &v.Title, &v.Edition, &v.Date, &v.Label, &v.CatalogNumber); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

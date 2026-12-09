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
			if err = rows.Scan(&v.ID, &v.Title, &v.RegisteredReleases); err != nil {
				return err
			}
			out = append(out, v)
		}
		return rows.Err()
	}
	if afterKind != "release" {
		if err = read("group", `SELECT g.id,g.title,(SELECT count(*) FROM release r WHERE r.group_id=g.id)
 FROM release_group g WHERE g.id>? AND (?='' OR instr(discavium_release_text(g.title),?)>0
 OR EXISTS(SELECT 1 FROM release r WHERE r.group_id=g.id AND instr(discavium_release_text(r.title),?)>0))
 ORDER BY g.id LIMIT ?`, after, q, q, q, limit); err != nil {
			return nil, err
		}
	}
	if len(out) < limit {
		cursor := int64(0)
		if afterKind == "release" {
			cursor = after
		}
		if err = read("release", `SELECT id,title,1 FROM release WHERE group_id IS NULL AND id>?
 AND (?='' OR instr(discavium_release_text(title),?)>0) ORDER BY id LIMIT ?`, cursor, q, q, limit-len(out)); err != nil {
			return nil, err
		}
	}
	return out, tx.Commit()
}

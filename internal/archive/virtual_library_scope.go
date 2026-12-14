package archive

import (
	"context"
	"database/sql"
)

type VirtualLibraryScope struct {
	Candidates  []VirtualReleaseCandidate
	Preferences map[int64]int64
}

// readVirtualLibraryScope 复用现有身份和持有事实查询。可用性尚未计算，
// 不得将关联数量、持有或在线标志当作音频已准备；由后续投影阶段提供。
func readVirtualLibraryScope(ctx context.Context, tx *sql.Tx, settings VirtualLibrarySettings) (VirtualLibraryScope, error) {
	out := VirtualLibraryScope{Candidates: []VirtualReleaseCandidate{}, Preferences: map[int64]int64{}}
	if err := settings.validate(); err != nil {
		return out, err
	}
	// 保存后用户可能明确重新归组；陈旧独立专辑或不相容组合产生空范围，不偷偷换对象。
	if settings.AlbumKind == "release" && settings.ReleaseID > 0 && settings.ReleaseID != settings.AlbumID {
		return out, nil
	}
	q := settings.releaseQuery()
	var after int64
	groups := map[int64]bool{}
	for {
		rows, err := readQueryReleases(ctx, tx, q, after, 500)
		if err != nil {
			return VirtualLibraryScope{}, err
		}
		for _, r := range rows {
			c := VirtualReleaseCandidate{ReleaseID: r.ID}
			if r.GroupID != nil {
				c.GroupID = *r.GroupID
				groups[c.GroupID] = true
			}
			out.Candidates = append(out.Candidates, c)
			if len(out.Candidates) > MaxVirtualSnapshotReleases {
				return VirtualLibraryScope{}, ErrInvalidReleaseData
			}
			after = r.ID
		}
		if len(rows) < 500 {
			break
		}
	}
	if settings.Strategy == "preferred" && len(groups) > 0 {
		rows, err := tx.QueryContext(ctx, `SELECT p.group_id,p.release_id FROM release_preference_change p
 WHERE p.id=(SELECT max(id) FROM release_preference_change WHERE group_id=p.group_id) AND p.release_id IS NOT NULL`)
		if err != nil {
			return VirtualLibraryScope{}, err
		}
		defer rows.Close()
		for rows.Next() {
			var group, release int64
			if err = rows.Scan(&group, &release); err != nil {
				return VirtualLibraryScope{}, err
			}
			if groups[group] {
				out.Preferences[group] = release
			}
		}
		if err = rows.Err(); err != nil {
			return VirtualLibraryScope{}, err
		}
	}
	return out, nil
}

func (s *Store) VirtualLibraryScope(ctx context.Context, settings VirtualLibrarySettings) (VirtualLibraryScope, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return VirtualLibraryScope{}, err
	}
	defer tx.Rollback()
	out, err := readVirtualLibraryScope(ctx, tx, settings)
	if err != nil {
		return VirtualLibraryScope{}, err
	}
	return out, tx.Commit()
}

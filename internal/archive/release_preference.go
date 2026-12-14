package archive

import (
	"context"
	"database/sql"
)

// ReleasePreference 的 revision 是最近一次变更的身份，未设置且从未变更为 0。
type ReleasePreference struct {
	GroupID   int64  `json:"group_id"`
	ReleaseID *int64 `json:"release_id"`
	Revision  int64  `json:"revision"`
}

type ReleasePreferenceChange struct {
	ID                int64  `json:"id"`
	PreviousReleaseID *int64 `json:"previous_release_id"`
	ReleaseID         *int64 `json:"release_id"`
	Reason            string `json:"reason"`
	ConfirmedAt       string `json:"confirmed_at"`
}

func readReleasePreference(ctx context.Context, db metadataReader, groupID int64) (ReleasePreference, error) {
	v := ReleasePreference{GroupID: groupID}
	err := db.QueryRowContext(ctx, `SELECT p.release_id,coalesce(p.id,0)
 FROM release_group g LEFT JOIN release_preference_change p ON p.id=(
 SELECT id FROM release_preference_change WHERE group_id=g.id ORDER BY id DESC LIMIT 1)
 WHERE g.id=?`, groupID).Scan(&v.ReleaseID, &v.Revision)
	return v, err
}

func (s *Store) ReleasePreference(ctx context.Context, groupID int64) (ReleasePreference, error) {
	if groupID <= 0 {
		return ReleasePreference{}, ErrInvalidReleaseData
	}
	return readReleasePreference(ctx, s.db, groupID)
}

// ChangeReleasePreference 在同一事务中比较当前修订、核对真实归组并记录历史。
// nil 明确解除偏好；不改变发行、收藏、固定音源或共享音频投影。
func (s *Store) ChangeReleasePreference(ctx context.Context, groupID, expectedRevision int64, target *int64) (ReleasePreference, error) {
	if groupID <= 0 || expectedRevision < 0 || !validReleaseNumber(target) {
		return ReleasePreference{}, ErrInvalidReleaseData
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ReleasePreference{}, err
	}
	defer tx.Rollback()
	current, err := readReleasePreference(ctx, tx, groupID)
	if err != nil {
		return ReleasePreference{}, err
	}
	if current.Revision != expectedRevision {
		return ReleasePreference{}, ErrReleaseConflict
	}
	if sameOptionalID(current.ReleaseID, target) {
		return current, tx.Commit()
	}
	if target != nil {
		var belongs bool
		if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM release WHERE id=? AND group_id=?)", *target, groupID).Scan(&belongs); err != nil {
			return ReleasePreference{}, err
		}
		if !belongs {
			return ReleasePreference{}, ErrReleaseConflict
		}
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO release_preference_change
 (group_id,previous_release_id,release_id,reason,confirmed_at) VALUES(?,?,?,'user',?)`,
		groupID, current.ReleaseID, target, associationStamp())
	if err != nil {
		return ReleasePreference{}, err
	}
	revision, err := res.LastInsertId()
	if err != nil {
		return ReleasePreference{}, err
	}
	out := ReleasePreference{GroupID: groupID, ReleaseID: target, Revision: revision}
	if err = tx.Commit(); err != nil {
		return ReleasePreference{}, err
	}
	return out, nil
}

func (s *Store) ReleasePreferenceChanges(ctx context.Context, groupID, after int64, limit int) ([]ReleasePreferenceChange, error) {
	if groupID <= 0 || !validReleasePage(after, limit) {
		return nil, ErrInvalidReleaseData
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err = readReleasePreference(ctx, tx, groupID); err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT id,previous_release_id,release_id,reason,confirmed_at
 FROM release_preference_change WHERE group_id=? AND id>? ORDER BY id LIMIT ?`, groupID, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]ReleasePreferenceChange, 0, limit)
	for rows.Next() {
		var v ReleasePreferenceChange
		if err = rows.Scan(&v.ID, &v.PreviousReleaseID, &v.ReleaseID, &v.Reason, &v.ConfirmedAt); err != nil {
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

package archive

import (
	"context"
	"database/sql"
	"time"
)

type ReleaseGroupChange struct {
	ID              int64  `json:"id"`
	ReleaseID       int64  `json:"release_id"`
	PreviousGroupID *int64 `json:"previous_group_id"`
	NewGroupID      *int64 `json:"new_group_id"`
	ConfirmedAt     string `json:"confirmed_at"`
}

func sameOptionalID(a, b *int64) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}

// ChangeReleaseGroup 仅纠正当前归组，不变更发行身份、档案或收藏事实。
// 显式比较预期旧值；同一请求不重复制造变更历史。
func (s *Store) ChangeReleaseGroup(ctx context.Context, releaseID int64, expected, target *int64) error {
	if releaseID <= 0 || !validReleaseNumber(expected) || !validReleaseNumber(target) {
		return ErrInvalidReleaseData
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var current *int64
	if err = tx.QueryRowContext(ctx, "SELECT group_id FROM release WHERE id=?", releaseID).Scan(&current); err != nil {
		return err
	}
	if !sameOptionalID(current, expected) {
		return ErrReleaseConflict
	}
	if sameOptionalID(current, target) {
		return tx.Commit()
	}
	res, err := tx.ExecContext(ctx, "UPDATE release SET group_id=? WHERE id=? AND group_id IS ?", target, releaseID, expected)
	if err != nil {
		return err
	}
	if err = releaseUpdateResult(res); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO release_group_change(release_id,previous_group_id,new_group_id,confirmed_at) VALUES(?,?,?,?)", releaseID, current, target, time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) ReleaseGroupChanges(ctx context.Context, releaseID, after int64, limit int) ([]ReleaseGroupChange, error) {
	if releaseID <= 0 || !validReleasePage(after, limit) {
		return nil, ErrInvalidReleaseData
	}
	rows, err := s.db.QueryContext(ctx, "SELECT id,release_id,previous_group_id,new_group_id,confirmed_at FROM release_group_change WHERE release_id=? AND id>? ORDER BY id LIMIT ?", releaseID, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]ReleaseGroupChange, 0)
	for rows.Next() {
		var v ReleaseGroupChange
		if err = rows.Scan(&v.ID, &v.ReleaseID, &v.PreviousGroupID, &v.NewGroupID, &v.ConfirmedAt); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

type ArtistCredit struct {
	ArtistID     int64   `json:"artist_id"`
	CreditedName string  `json:"credited_name"`
	Role         *string `json:"role"`
	JoinPhrase   string  `json:"join_phrase"`
}

func (s *Store) ReleaseCredits(ctx context.Context, id int64) ([]ArtistCredit, error) {
	return s.credits(ctx, id, "release", "release_artist_credit", "release_id")
}

func (s *Store) TrackCredits(ctx context.Context, id int64) ([]ArtistCredit, error) {
	return s.credits(ctx, id, "release_track", "track_artist_credit", "track_id")
}

func (s *Store) SetReleaseCredits(ctx context.Context, id int64, credits []ArtistCredit) error {
	return s.setCredits(ctx, id, credits, "release", "release_artist_credit", "release_id")
}

func (s *Store) SetTrackCredits(ctx context.Context, id int64, credits []ArtistCredit) error {
	return s.setCredits(ctx, id, credits, "release_track", "track_artist_credit", "track_id")
}

// 表名与列名只来自上面的固定业务方法，不接受用户指定的 SQL 标识符。
func (s *Store) credits(ctx context.Context, id int64, parent, table, key string) ([]ArtistCredit, error) {
	if id <= 0 {
		return nil, ErrInvalidReleaseData
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	out, err := readCredits(ctx, tx, id, parent, table, key)
	if err != nil {
		return nil, err
	}
	return out, tx.Commit()
}

func readCredits(ctx context.Context, tx *sql.Tx, id int64, parent, table, key string) ([]ArtistCredit, error) {
	var found int64
	if err := tx.QueryRowContext(ctx, "SELECT id FROM "+parent+" WHERE id=?", id).Scan(&found); err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, "SELECT artist_id,credited_name,role,join_phrase FROM "+table+" WHERE "+key+"=? AND ended_at IS NULL ORDER BY position", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]ArtistCredit, 0)
	for rows.Next() {
		var v ArtistCredit
		if err = rows.Scan(&v.ArtistID, &v.CreditedName, &v.Role, &v.JoinPhrase); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func equalCredits(a, b []ArtistCredit) bool {
	if len(a) != len(b) {
		return false
	}
	for i, x := range a {
		y := b[i]
		if x.ArtistID != y.ArtistID || x.CreditedName != y.CreditedName || x.JoinPhrase != y.JoinPhrase {
			return false
		}
		if (x.Role == nil) != (y.Role == nil) || x.Role != nil && *x.Role != *y.Role {
			return false
		}
	}
	return true
}

// 全量有序署名由用户明确提交；空数组解除当前署名，保留历史。
// 任意艺术家 ID 无效时事务回滚，不会留下半完成的编辑。
func (s *Store) setCredits(ctx context.Context, id int64, credits []ArtistCredit, parent, table, key string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = setCreditsTx(ctx, tx, id, credits, parent, table, key); err != nil {
		return err
	}
	return tx.Commit()
}

func setCreditsTx(ctx context.Context, tx *sql.Tx, id int64, credits []ArtistCredit, parent, table, key string) error {
	if id <= 0 || !validCreditList(credits) {
		return ErrInvalidReleaseData
	}
	current, err := readCredits(ctx, tx, id, parent, table, key)
	if err != nil {
		return err
	}
	if equalCredits(current, credits) {
		return nil
	}
	if err = setMetadataModeTx(ctx, tx, key, id, "credits", "default"); err != nil {
		return err
	}
	stamp := time.Now().UTC().Format(time.RFC3339Nano)
	// 未改变的位置保留原历史行及来源；调整位置或内容视为新的人工确认。
	for i := range current {
		if i < len(credits) && equalCredits(current[i:i+1], credits[i:i+1]) {
			continue
		}
		if _, err = tx.ExecContext(ctx, "UPDATE "+table+" SET ended_at=? WHERE "+key+"=? AND position=? AND ended_at IS NULL", stamp, id, i+1); err != nil {
			return err
		}
	}
	for i, v := range credits {
		if i < len(current) && equalCredits(current[i:i+1], credits[i:i+1]) {
			continue
		}
		if err = insertCreditTx(ctx, tx, table, key, id, i+1, v, stamp); err != nil {
			return err
		}
	}
	return nil
}

func insertCreditTx(ctx context.Context, tx *sql.Tx, table, key string, id int64, position int, v ArtistCredit, stamp string) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO "+table+"("+key+",artist_id,position,credited_name,role,join_phrase,confirmed_at) VALUES(?,?,?,?,?,?,?)", id, v.ArtistID, position, v.CreditedName, v.Role, v.JoinPhrase, stamp)
	return err
}

func validCreditList(credits []ArtistCredit) bool {
	if credits == nil || len(credits) > 100 {
		return false
	}
	for _, v := range credits {
		if v.ArtistID <= 0 || !validReleaseText(v.CreditedName) || !validOptionalReleaseText(v.Role) || len(v.JoinPhrase) > 4096 {
			return false
		}
	}
	return true
}

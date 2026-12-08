package archive

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"
)

type ReviewedCopyConfirmation struct {
	RequestKey string `json:"request_key"`
	LeftID     int64  `json:"left_id"`
	RightID    int64  `json:"right_id"`
	Token      string `json:"token"`
	Confirmed  bool   `json:"confirmed"`
	DomainNote string `json:"domain_note"`
}

// 固定确认时证据与人工声明；不保存当前健康或推导任何收藏事实。
type CopyConfirmation struct {
	ID          int64                  `json:"id"`
	RequestKey  string                 `json:"request_key"`
	Preview     VerifiedCopyComparison `json:"preview"`
	DomainNote  string                 `json:"domain_note"`
	ConfirmedAt string                 `json:"confirmed_at"`
	EndedAt     *string                `json:"ended_at"`
}

type CopyConfirmationStatus struct {
	Confirmation CopyConfirmation `json:"confirmation"`
	State        string           `json:"state"`
}

const copyConfirmationColumns = "id,request_key,preview_json,domain_note,confirmed_at,ended_at"

func scanCopyConfirmation(row interface{ Scan(...any) error }) (CopyConfirmation, error) {
	var out CopyConfirmation
	var raw string
	if err := row.Scan(&out.ID, &out.RequestKey, &raw, &out.DomainNote, &out.ConfirmedAt, &out.EndedAt); err != nil {
		return out, err
	}
	if len(raw) > 65536 {
		return CopyConfirmation{}, ErrInvalidReleaseData
	}
	err := json.Unmarshal([]byte(raw), &out.Preview)
	return out, err
}

func (s *Store) ConfirmVerifiedCopies(ctx context.Context, in ReviewedCopyConfirmation) (CopyConfirmation, error) {
	var out CopyConfirmation
	if !in.Confirmed || !validBatchKey(in.RequestKey) || len(in.Token) != 64 ||
		in.LeftID <= 0 || in.RightID <= 0 || in.LeftID == in.RightID ||
		len(in.DomainNote) > 1024 || !utf8.ValidString(in.DomainNote) || strings.ContainsRune(in.DomainNote, 0) {
		return out, ErrInvalidReleaseData
	}
	if _, err := hex.DecodeString(in.Token); err != nil {
		return out, ErrInvalidReleaseData
	}
	in.DomainNote = strings.TrimSpace(in.DomainNote)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	out, err = scanCopyConfirmation(tx.QueryRowContext(ctx, "SELECT "+copyConfirmationColumns+" FROM copy_confirmation WHERE request_key=?", in.RequestKey))
	if err == nil {
		if out.Preview.Left.ID != in.LeftID || out.Preview.Right.ID != in.RightID || out.Preview.Token != in.Token || out.DomainNote != in.DomainNote {
			return CopyConfirmation{}, ErrReleaseConflict
		}
		// 确认历史重放不能复活已撤销关系，结束状态另外读取。
		out.EndedAt = nil
		return out, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return CopyConfirmation{}, err
	}
	p, err := readVerifiedCopyComparison(ctx, tx, in.LeftID, in.RightID)
	if err != nil {
		return CopyConfirmation{}, err
	}
	if !p.Confirmable || p.Token != in.Token || (in.DomainNote != "" && !p.DomainDeclarationAllowed) {
		return CopyConfirmation{}, ErrReleaseConflict
	}
	left, right := min(in.LeftID, in.RightID), max(in.LeftID, in.RightID)
	var exists int
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM copy_confirmation WHERE left_verification_id=? AND right_verification_id=?", left, right).Scan(&exists); err != nil {
		return CopyConfirmation{}, err
	}
	if exists != 0 {
		return CopyConfirmation{}, ErrReleaseConflict
	}
	raw, err := json.Marshal(p)
	if err != nil || len(raw) > 65536 {
		return CopyConfirmation{}, ErrInvalidReleaseData
	}
	out = CopyConfirmation{RequestKey: in.RequestKey, Preview: p, DomainNote: in.DomainNote, ConfirmedAt: associationStamp()}
	res, err := tx.ExecContext(ctx, "INSERT INTO copy_confirmation(request_key,left_verification_id,right_verification_id,preview_json,domain_note,confirmed_at) VALUES(?,?,?,?,?,?)", in.RequestKey, left, right, string(raw), in.DomainNote, out.ConfirmedAt)
	if err != nil {
		return CopyConfirmation{}, err
	}
	out.ID, err = res.LastInsertId()
	if err != nil {
		return CopyConfirmation{}, err
	}
	return out, tx.Commit()
}

func (s *Store) CopyConfirmations(ctx context.Context, after int64, limit int) ([]CopyConfirmation, error) {
	if !validReleasePage(after, limit) {
		return nil, ErrInvalidReleaseData
	}
	rows, err := s.db.QueryContext(ctx, "SELECT "+copyConfirmationColumns+" FROM copy_confirmation WHERE id>? ORDER BY id LIMIT ?", after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]CopyConfirmation, 0)
	for rows.Next() {
		v, err := scanCopyConfirmation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// 只在明确查询单条时复核当前登记，不读原件；匹配也不表示当前健康。
func (s *Store) CopyConfirmationStatus(ctx context.Context, id int64) (CopyConfirmationStatus, error) {
	var out CopyConfirmationStatus
	if id <= 0 {
		return out, ErrInvalidReleaseData
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	out.Confirmation, err = scanCopyConfirmation(tx.QueryRowContext(ctx, "SELECT "+copyConfirmationColumns+" FROM copy_confirmation WHERE id=?", id))
	if err != nil {
		return out, err
	}
	out.State = "ended"
	if out.Confirmation.EndedAt == nil {
		out.State = "registration_stale"
		p := out.Confirmation.Preview
		now, err := readVerifiedCopyComparison(ctx, tx, p.Left.ID, p.Right.ID)
		if err != nil {
			return CopyConfirmationStatus{}, err
		}
		if now.Confirmable && now.Token == p.Token {
			out.State = "registration_matches"
		}
	}
	return out, tx.Commit()
}

func (s *Store) EndCopyConfirmation(ctx context.Context, id int64) error {
	if id <= 0 {
		return ErrInvalidReleaseData
	}
	res, err := s.db.ExecContext(ctx, "UPDATE copy_confirmation SET ended_at=? WHERE id=? AND ended_at IS NULL", associationStamp(), id)
	if err != nil {
		return err
	}
	return exactlyOne(res)
}

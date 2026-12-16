package archive

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

type GroupCandidateChange struct {
	GroupID     int64  `json:"group_id"`
	ArchiveID   int64  `json:"archive_id"`
	CandidateID int64  `json:"candidate_id,omitempty"`
	Action      string `json:"action"`
	LinkID      int64  `json:"link_id,omitempty"`
}
type GroupCandidateLink struct {
	ID        int64  `json:"id"`
	ReleaseID int64  `json:"release_id"`
	Title     string `json:"title"`
}
type GroupCandidateMember struct {
	MemberID         int64  `json:"member_id"`
	OriginalID       int64  `json:"original_id"`
	VersionID        int64  `json:"version_id"`
	BindingID        int64  `json:"binding_id"`
	ObservationState string `json:"observation_state"`
}
type GroupCandidate struct {
	ID          int64                `json:"id"`
	GroupID     int64                `json:"group_id"`
	ArchiveID   int64                `json:"archive_id"`
	ArchiveName string               `json:"archive_name"`
	EventID     int64                `json:"event_id"`
	Action      string               `json:"action"`
	LinkID      int64                `json:"link_id"`
	State       string               `json:"state"`
	At          string               `json:"at"`
	Links       []GroupCandidateLink `json:"links"`
}
type GroupCandidatePreview struct {
	Change      GroupCandidateChange   `json:"change"`
	GroupTitle  string                 `json:"group_title"`
	Before      GroupCandidate         `json:"before"`
	Members     []GroupCandidateMember `json:"members"`
	After       string                 `json:"after"`
	EvidenceKey string                 `json:"evidence_key"`
}

func readGroupCandidate(ctx context.Context, tx *sql.Tx, groupID, archiveID int64) (GroupCandidate, error) {
	v := GroupCandidate{GroupID: groupID, ArchiveID: archiveID, Links: []GroupCandidateLink{}}
	if err := tx.QueryRowContext(ctx, "SELECT name FROM archive WHERE id=?", archiveID).Scan(&v.ArchiveName); err != nil {
		return v, err
	}
	err := tx.QueryRowContext(ctx, `SELECT id,event_id,action,coalesce(link_id,0),state,confirmed_at FROM collection_group_candidate_current WHERE group_id=? AND archive_id=?`, groupID, archiveID).Scan(&v.ID, &v.EventID, &v.Action, &v.LinkID, &v.State, &v.At)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return v, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT ar.id,r.id,r.title FROM archive_release_link ar JOIN release r ON r.id=ar.release_id WHERE ar.archive_id=? AND ar.ended_at IS NULL AND r.group_id=? ORDER BY ar.id`, archiveID, groupID)
	if err != nil {
		return v, err
	}
	defer rows.Close()
	for rows.Next() {
		var l GroupCandidateLink
		if err = rows.Scan(&l.ID, &l.ReleaseID, &l.Title); err != nil {
			return v, err
		}
		v.Links = append(v.Links, l)
	}
	return v, rows.Err()
}
func previewGroupCandidate(ctx context.Context, tx *sql.Tx, in GroupCandidateChange) (GroupCandidatePreview, error) {
	p := GroupCandidatePreview{Change: in, Members: []GroupCandidateMember{}}
	if in.GroupID <= 0 || in.ArchiveID <= 0 || in.CandidateID < 0 || in.LinkID < 0 {
		return p, ErrInvalidReleaseData
	}
	if err := tx.QueryRowContext(ctx, "SELECT title FROM release_group WHERE id=?", in.GroupID).Scan(&p.GroupTitle); err != nil {
		return p, err
	}
	v, err := readGroupCandidate(ctx, tx, in.GroupID, in.ArchiveID)
	if err != nil {
		return p, err
	}
	p.Before = v
	rows, err := tx.QueryContext(ctx, `SELECT m.id,m.original_file_id,coalesce(b.version_id,0),coalesce(b.id,0),coalesce(b.observation_state,'') FROM archive_member m LEFT JOIN location_binding b ON b.original_file_id=m.original_file_id AND b.ended_at IS NULL WHERE m.archive_id=? AND m.ended_at IS NULL ORDER BY m.id,b.id`, in.ArchiveID)
	if err != nil {
		return p, err
	}
	for rows.Next() {
		var m GroupCandidateMember
		if err = rows.Scan(&m.MemberID, &m.OriginalID, &m.VersionID, &m.BindingID, &m.ObservationState); err != nil {
			rows.Close()
			return p, err
		}
		p.Members = append(p.Members, m)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return p, err
	}
	switch in.Action {
	case "register":
		if len(p.Members) == 0 {
			return p, ErrReleaseConflict
		}
		if v.ID != 0 || in.CandidateID != 0 || in.LinkID != 0 {
			return p, ErrReleaseConflict
		}
		var active bool
		if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM archive_release_link WHERE archive_id=? AND ended_at IS NULL)", in.ArchiveID).Scan(&active); err != nil {
			return p, err
		}
		if active {
			return p, ErrReleaseConflict
		}
		p.After = "pending"
	case "exclude":
		if v.ID == 0 || v.ID != in.CandidateID || v.State != "pending" || in.LinkID != 0 {
			return p, ErrReleaseConflict
		}
		p.After = "rejected"
	case "reopen":
		if v.ID == 0 || v.ID != in.CandidateID || v.State == "pending" || in.LinkID != 0 {
			return p, ErrReleaseConflict
		}
		p.After = "pending"
	case "resolve":
		if v.ID == 0 || v.ID != in.CandidateID || v.State != "pending" || in.LinkID == 0 {
			return p, ErrReleaseConflict
		}
		found := false
		for _, l := range v.Links {
			if l.ID == in.LinkID {
				found = true
			}
		}
		if !found {
			return p, ErrReleaseConflict
		}
		p.After = "resolved"
	default:
		return p, ErrInvalidReleaseData
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return p, err
	}
	sum := sha256.Sum256(raw)
	p.EvidenceKey = hex.EncodeToString(sum[:])
	return p, nil
}
func (s *Store) PreviewGroupCandidate(ctx context.Context, in GroupCandidateChange) (GroupCandidatePreview, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return GroupCandidatePreview{}, err
	}
	defer tx.Rollback()
	p, err := previewGroupCandidate(ctx, tx, in)
	if err != nil {
		return p, err
	}
	return p, tx.Commit()
}
func (s *Store) ConfirmGroupCandidate(ctx context.Context, in GroupCandidateChange, token, key string) (GroupCandidatePreview, error) {
	if !validBatchKey(key) || len(token) != 64 {
		return GroupCandidatePreview{}, ErrInvalidReleaseData
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return GroupCandidatePreview{}, err
	}
	defer tx.Rollback()
	var previousToken, previousPreview, previousResult string
	err = tx.QueryRowContext(ctx, "SELECT evidence_key,preview_json,result_json FROM collection_group_candidate_event WHERE request_key=?", key).Scan(&previousToken, &previousPreview, &previousResult)
	if err == nil {
		var v GroupCandidatePreview
		if err = json.Unmarshal([]byte(previousPreview), &v); err != nil {
			return v, err
		}
		if previousToken != token || v.Change != in {
			return v, ErrReleaseConflict
		}
		err = json.Unmarshal([]byte(previousResult), &v)
		return v, err
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return GroupCandidatePreview{}, err
	}
	p, err := previewGroupCandidate(ctx, tx, in)
	if err != nil {
		return p, err
	}
	if p.EvidenceKey != token {
		return p, ErrReleaseConflict
	}
	id := in.CandidateID
	if in.Action == "register" {
		res, e := tx.ExecContext(ctx, "INSERT INTO collection_group_candidate(group_id,archive_id) VALUES(?,?)", in.GroupID, in.ArchiveID)
		if e != nil {
			return p, e
		}
		id, e = res.LastInsertId()
		if e != nil {
			return p, e
		}
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return p, err
	}
	var link any
	if in.LinkID != 0 {
		link = in.LinkID
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO collection_group_candidate_event(candidate_id,action,link_id,request_key,evidence_key,preview_json,result_json,confirmed_at) VALUES(?,?,?,?,?,?,?,?)", id, in.Action, link, key, token, string(raw), string(raw), time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return p, err
	}
	if err = tx.Commit(); err != nil {
		return p, err
	}
	return p, nil
}
func (s *Store) GroupCandidates(ctx context.Context, groupID, after int64, limit int) ([]GroupCandidate, error) {
	if groupID <= 0 || !validReleasePage(after, limit) {
		return nil, ErrInvalidReleaseData
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var exists int64
	if err = tx.QueryRowContext(ctx, "SELECT id FROM release_group WHERE id=?", groupID).Scan(&exists); err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, "SELECT archive_id FROM collection_group_candidate_current WHERE group_id=? AND id>? ORDER BY id LIMIT ?", groupID, after, limit)
	if err != nil {
		return nil, err
	}
	ids := []int64{}
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	out := make([]GroupCandidate, 0, len(ids))
	for _, id := range ids {
		v, e := readGroupCandidate(ctx, tx, groupID, id)
		if e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return out, nil
}

type GroupCandidateHistoryEvent struct {
	ID      int64                 `json:"id"`
	At      string                `json:"at"`
	Preview GroupCandidatePreview `json:"preview"`
}

func (s *Store) GroupCandidateHistory(ctx context.Context, id int64) ([]GroupCandidateHistoryEvent, error) {
	if id <= 0 {
		return nil, ErrInvalidReleaseData
	}
	rows, err := s.db.QueryContext(ctx, "SELECT id,confirmed_at,result_json FROM collection_group_candidate_event WHERE candidate_id=? ORDER BY id DESC", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []GroupCandidateHistoryEvent{}
	for rows.Next() {
		var raw string
		var e GroupCandidateHistoryEvent
		if err = rows.Scan(&e.ID, &e.At, &raw); err != nil {
			return nil, err
		}
		if err = json.Unmarshal([]byte(raw), &e.Preview); err != nil {
			return nil, fmt.Errorf("candidate history: %w", err)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

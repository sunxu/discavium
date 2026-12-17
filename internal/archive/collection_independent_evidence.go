package archive

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"time"
)

// IndependentCollectionEvidence 是一份明确的音频归属证据，不是发行版或曲目的单一 pending 标志。
// 普通关系以自身 ID 标识，复合 CUE 同一确认组中的同一逻辑轨以首个物理关系 ID 标识。
type IndependentCollectionEvidence struct {
	EvidenceID           int64  `json:"evidence_id"`
	ReleaseID            int64  `json:"release_id"`
	TrackID              int64  `json:"track_id"`
	ArchiveID            int64  `json:"archive_id"`
	ArchiveName          string `json:"archive_name"`
	TrackTitle           string `json:"track_title"`
	ArchiveReleaseLinkID int64  `json:"archive_release_link_id"`
	CUEConfirmationID    *int64 `json:"cue_confirmation_id"`
	CUETrackNumber       *int64 `json:"cue_track_number"`
	CollectionState      string `json:"collection_state"`
	State                string `json:"state"`
	PhysicalLinks        int64  `json:"physical_links"`
	ActiveLinks          int64  `json:"active_links"`
	CoveredLinks         int64  `json:"covered_links"`
	CanReopen            bool   `json:"can_reopen"`
	ReviewRevision       int64  `json:"review_revision"`
	CurrentAnchorID      int64  `json:"current_anchor_id"`
	CanUndoRecheck       bool   `json:"can_undo_recheck"`
	CanUndoConfirmation  bool   `json:"can_undo_confirmation"`
}

func independentEvidenceCTE() string {
	return `WITH valid_links AS (` + registeredValidLinks() + `),
 covered_links AS (` + collectionCoveredLinks + `),
 physical_evidence AS (
 SELECT coalesce(anchor.track_asset_link_id,l.id) AS anchor_id,l.track_id,ar.archive_id,ar.id AS archive_link,a.collection_state,
 ct.confirmation_id,ct.cue_track_number,l.id AS link_id,
 CASE WHEN l.ended_at IS NULL AND ar.ended_at IS NULL THEN 1 ELSE 0 END AS active_link,
 CASE WHEN cv.id IS NOT NULL THEN 1 ELSE 0 END AS covered_link
 FROM archive_release_link ar JOIN archive a ON a.id=ar.archive_id
 JOIN track_asset_link l ON l.archive_release_link_id=ar.id
 LEFT JOIN cue_confirmation_track ct ON ct.track_asset_link_id=l.id
 LEFT JOIN cue_confirmation_track anchor ON anchor.confirmation_id=ct.confirmation_id
 AND anchor.cue_track_number=ct.cue_track_number AND anchor.physical_position=0
 LEFT JOIN covered_links cv ON cv.id=l.id
 WHERE ar.release_id=?
 ), raw_evidence AS (
 SELECT coalesce(r.evidence_id,p.anchor_id) AS evidence_id,p.* FROM physical_evidence p
 LEFT JOIN collection_evidence_recheck r ON r.new_anchor_id=p.anchor_id
 WHERE (r.event_id IS NOT NULL AND r.event_id=(SELECT max(latest.event_id) FROM collection_evidence_recheck latest WHERE latest.evidence_id=r.evidence_id))
 OR (r.event_id IS NULL AND NOT EXISTS(SELECT 1 FROM collection_evidence_recheck old WHERE old.evidence_id=p.anchor_id))
 ), grouped AS (
 SELECT evidence_id,anchor_id,track_id,archive_id,archive_link,collection_state,confirmation_id,cue_track_number,
 count(*) AS physical_links,sum(active_link) AS active_links,sum(covered_link) AS covered_links
 FROM raw_evidence WHERE evidence_id>? GROUP BY evidence_id,anchor_id,track_id,archive_id,archive_link,collection_state,confirmation_id,cue_track_number
 )
`
}

// ReleaseIndependentCollectionEvidence 对每项独立证据计算现状（含历史），不读取原件。
// 另一份证据的有效覆盖、当前离线状态或档案持有意愿不能将这份证据的未决关系抹去。
// 未归版候选属于其他作用域，不通过本查询推断或修改。
func (s *Store) ReleaseIndependentCollectionEvidence(ctx context.Context, releaseID, after int64, limit int) ([]IndependentCollectionEvidence, error) {
	return s.ReleaseIndependentCollectionEvidencePage(ctx, releaseID, after, limit, false)
}

// ReleaseIndependentCollectionEvidencePage optionally restricts the keyset page
// to unresolved evidence, rather than filtering a page of unrelated records.
func (s *Store) ReleaseIndependentCollectionEvidencePage(ctx context.Context, releaseID, after int64, limit int, pendingOnly bool) ([]IndependentCollectionEvidence, error) {
	if releaseID <= 0 || !validReleasePage(after, limit) {
		return nil, ErrInvalidReleaseData
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	out, err := readIndependentCollectionEvidencePage(ctx, tx, releaseID, after, limit, pendingOnly)
	if err != nil {
		return nil, err
	}

	return out, tx.Commit()
}

// readIndependentCollectionEvidence reads the candidate in the same transaction as a mutation.
func readIndependentCollectionEvidence(ctx context.Context, tx *sql.Tx, releaseID, after int64, limit int) ([]IndependentCollectionEvidence, error) {
	return readIndependentCollectionEvidencePage(ctx, tx, releaseID, after, limit, false)
}

const pendingIndependentEvidence = `(active_links>0 AND covered_links<physical_links) OR (active_links=0 AND coalesce((SELECT action FROM collection_evidence_review_event e WHERE e.evidence_id=grouped.evidence_id ORDER BY e.id DESC LIMIT 1),'') IN ('reopen','undo'))`

func readIndependentCollectionEvidencePage(ctx context.Context, tx *sql.Tx, releaseID, after int64, limit int, pendingOnly bool) ([]IndependentCollectionEvidence, error) {
	var found int64
	if err := tx.QueryRowContext(ctx, "SELECT id FROM release WHERE id=?", releaseID).Scan(&found); err != nil {
		return nil, err
	}
	query := independentEvidenceCTE() + ` SELECT evidence_id,track_id,archive_id,archive_link,collection_state,confirmation_id,cue_track_number,
 physical_links,active_links,covered_links,
 coalesce((SELECT title FROM release_track t WHERE t.id=grouped.track_id),''),
 coalesce((SELECT name FROM archive a WHERE a.id=grouped.archive_id),''),
 CASE WHEN active_links=0 AND coalesce((SELECT action FROM collection_evidence_review_event e WHERE e.evidence_id=grouped.evidence_id ORDER BY e.id DESC LIMIT 1),'') IN ('reopen','undo') THEN 'needs_review' WHEN active_links=0 THEN 'ended' WHEN covered_links=physical_links THEN 'confirmed' ELSE 'needs_review' END,
 EXISTS(SELECT 1 FROM collection_evidence_review_event e WHERE e.evidence_id=grouped.evidence_id AND e.action IN ('exclude','reopen','undo')),
 coalesce((SELECT max(e.id) FROM collection_evidence_review_event e WHERE e.evidence_id=grouped.evidence_id),0),anchor_id,
 active_links>0 AND covered_links=physical_links AND coalesce((SELECT action FROM collection_evidence_review_event e WHERE e.evidence_id=grouped.evidence_id ORDER BY e.id DESC LIMIT 1),'')='recheck',
 active_links>0 AND covered_links=physical_links
 FROM grouped`
	if pendingOnly {
		query += " WHERE " + pendingIndependentEvidence
	}
	query += " ORDER BY evidence_id LIMIT ?"
	rows, err := tx.QueryContext(ctx, query, releaseID, releaseID, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]IndependentCollectionEvidence, 0, limit)
	for rows.Next() {
		v := IndependentCollectionEvidence{ReleaseID: releaseID}
		if err = rows.Scan(&v.EvidenceID, &v.TrackID, &v.ArchiveID, &v.ArchiveReleaseLinkID, &v.CollectionState, &v.CUEConfirmationID, &v.CUETrackNumber, &v.PhysicalLinks, &v.ActiveLinks, &v.CoveredLinks, &v.TrackTitle, &v.ArchiveName, &v.State, &v.CanReopen, &v.ReviewRevision, &v.CurrentAnchorID, &v.CanUndoRecheck, &v.CanUndoConfirmation); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// ExcludeIndependentCollectionEvidence ends only the exact pending relationship reviewed by the user.
func (s *Store) ExcludeIndependentCollectionEvidence(ctx context.Context, releaseID int64, expected IndependentCollectionEvidence, requestKey string) (IndependentCollectionEvidence, error) {
	return s.changeIndependentCollectionEvidence(ctx, releaseID, expected, requestKey, "exclude")
}
func (s *Store) ReopenIndependentCollectionEvidence(ctx context.Context, releaseID int64, expected IndependentCollectionEvidence, requestKey string) (IndependentCollectionEvidence, error) {
	return s.changeIndependentCollectionEvidence(ctx, releaseID, expected, requestKey, "reopen")
}

// UndoIndependentEvidenceRecheck withdraws only the selected evidence's most
// recent effective recheck, returning to its previous pending state. It never
// restores any previous audio link or undoes an unrelated confirmation.
func (s *Store) UndoIndependentEvidenceRecheck(ctx context.Context, releaseID int64, expected IndependentCollectionEvidence, requestKey string) (IndependentCollectionEvidence, error) {
	if !expected.CanUndoRecheck {
		return IndependentCollectionEvidence{}, ErrInvalidReleaseData
	}
	return s.UndoIndependentEvidenceConfirmation(ctx, releaseID, expected, requestKey)
}

// UndoIndependentEvidenceConfirmation withdraws the exact current effective
// confirmation (including the original confirmation). The evidence stays pending
// under its original ID; it does not restore older sources or change holding facts.
func (s *Store) UndoIndependentEvidenceConfirmation(ctx context.Context, releaseID int64, expected IndependentCollectionEvidence, requestKey string) (IndependentCollectionEvidence, error) {
	return s.changeIndependentCollectionEvidence(ctx, releaseID, expected, requestKey, "undo")
}
func (s *Store) changeIndependentCollectionEvidence(ctx context.Context, releaseID int64, expected IndependentCollectionEvidence, requestKey, action string) (IndependentCollectionEvidence, error) {
	if releaseID <= 0 || expected.ReleaseID != releaseID || expected.EvidenceID <= 0 || (action == "exclude" && expected.State != "needs_review") || (action == "reopen" && expected.State != "ended" && !(expected.State == "needs_review" && expected.ActiveLinks > 0)) || (action == "undo" && (expected.State != "confirmed" || !expected.CanUndoConfirmation)) || (action != "exclude" && action != "reopen" && action != "undo") || !validBatchKey(requestKey) {
		return IndependentCollectionEvidence{}, ErrInvalidReleaseData
	}
	raw, err := json.Marshal(expected)
	if err != nil {
		return IndependentCollectionEvidence{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return IndependentCollectionEvidence{}, err
	}
	defer tx.Rollback()
	var previousRequest, previousResult string
	var previousRelease int64
	err = tx.QueryRowContext(ctx, "SELECT release_id,request_json,result_json FROM collection_evidence_receipt WHERE request_key=?", requestKey).Scan(&previousRelease, &previousRequest, &previousResult)
	if err == nil {
		if previousRelease != releaseID || previousRequest != string(raw) {
			return IndependentCollectionEvidence{}, ErrReleaseConflict
		}
		var result IndependentCollectionEvidence
		if err = json.Unmarshal([]byte(previousResult), &result); err != nil {
			return IndependentCollectionEvidence{}, err
		}
		return result, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return IndependentCollectionEvidence{}, err
	}
	rows, err := readIndependentCollectionEvidence(ctx, tx, releaseID, expected.EvidenceID-1, 1)
	if err != nil {
		return IndependentCollectionEvidence{}, err
	}
	if len(rows) != 1 || rows[0].EvidenceID != expected.EvidenceID {
		return IndependentCollectionEvidence{}, ErrReleaseConflict
	}
	current := rows[0]
	if !reflect.DeepEqual(current, expected) {
		return IndependentCollectionEvidence{}, ErrReleaseConflict
	}
	if action == "reopen" && current.State == "ended" {
		var explicitlyExcluded bool
		err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM collection_evidence_review_event WHERE evidence_id=? AND action IN ('exclude','reopen','undo'))", expected.EvidenceID).Scan(&explicitlyExcluded)
		if err != nil {
			return IndependentCollectionEvidence{}, err
		}
		if !explicitlyExcluded {
			return IndependentCollectionEvidence{}, ErrReleaseConflict
		}
	} else if current.ActiveLinks > 0 {
		if current.PhysicalLinks > 1 {
			err = endCUECompositeTrackTx(ctx, tx, current.CurrentAnchorID)
		} else {
			err = endTrackAssetWith(ctx, tx, current.CurrentAnchorID)
		}
		if err != nil {
			return IndependentCollectionEvidence{}, err
		}
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO collection_evidence_review_event(evidence_id,action,request_key,confirmed_at) VALUES(?,?,?,?)", expected.EvidenceID, action, requestKey, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		return IndependentCollectionEvidence{}, err
	}

	result, err := readIndependentCollectionEvidence(ctx, tx, releaseID, expected.EvidenceID-1, 1)
	if err != nil {
		return IndependentCollectionEvidence{}, err
	}
	if len(result) != 1 || (action == "exclude" && result[0].State != "ended") || ((action == "reopen" || action == "undo") && result[0].State != "needs_review") {
		return IndependentCollectionEvidence{}, ErrReleaseConflict
	}
	resultJSON, err := json.Marshal(result[0])
	if err != nil {
		return IndependentCollectionEvidence{}, err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO collection_evidence_receipt(request_key,release_id,request_json,result_json,confirmed_at) VALUES(?,?,?,?,?)", requestKey, releaseID, string(raw), string(resultJSON), time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		return IndependentCollectionEvidence{}, err
	}
	if err = tx.Commit(); err != nil {
		return IndependentCollectionEvidence{}, err
	}
	return result[0], nil
}

// EvidenceReviewHistory is immutable and does not imply the audio relation is active.
type EvidenceReviewEvent struct {
	ID     int64                         `json:"id"`
	Action string                        `json:"action"`
	At     string                        `json:"at"`
	Before IndependentCollectionEvidence `json:"before"`
	After  IndependentCollectionEvidence `json:"after"`
}

func (s *Store) EvidenceReviewHistory(ctx context.Context, releaseID, evidenceID int64) ([]EvidenceReviewEvent, error) {
	if releaseID <= 0 || evidenceID <= 0 {
		return nil, ErrInvalidReleaseData
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	rows, err := readIndependentCollectionEvidence(ctx, tx, releaseID, evidenceID-1, 1)
	if err != nil {
		return nil, err
	}
	if len(rows) != 1 || rows[0].EvidenceID != evidenceID {
		return nil, sql.ErrNoRows
	}
	records, err := tx.QueryContext(ctx, `SELECT e.id,e.action,e.confirmed_at,r.request_json,r.result_json
 FROM collection_evidence_review_event e JOIN collection_evidence_receipt r ON r.request_key=e.request_key
 WHERE e.evidence_id=? AND r.release_id=? ORDER BY e.id DESC`, evidenceID, releaseID)
	if err != nil {
		return nil, err
	}
	out := []EvidenceReviewEvent{}
	for records.Next() {
		var e EvidenceReviewEvent
		var before, after string
		if err = records.Scan(&e.ID, &e.Action, &e.At, &before, &after); err != nil {
			records.Close()
			return nil, err
		}
		if err = json.Unmarshal([]byte(before), &e.Before); err == nil {
			err = json.Unmarshal([]byte(after), &e.After)
		}
		if err != nil || e.Before.EvidenceID != evidenceID || e.After.EvidenceID != evidenceID {
			records.Close()
			return nil, ErrReleaseConflict
		}
		out = append(out, e)
	}
	err = records.Err()
	records.Close()
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return out, nil
}

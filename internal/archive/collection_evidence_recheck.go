package archive

import (
	"context"
	"database/sql"
	"encoding/json"
	"reflect"
)

// A recheck is deliberately single-evidence, single-track. The existing actual
// source-review transaction validates the new media, mapping and release identity.
// No old link is reactivated and an unrelated active source cannot be adopted.
func validateEvidenceRecheck(ctx context.Context, tx *sql.Tx, expected *IndependentCollectionEvidence, releaseID, archiveID, trackID int64) error {
	if expected == nil {
		return nil
	}
	if expected.EvidenceID <= 0 || expected.ReleaseID != releaseID || expected.ArchiveID != archiveID || expected.TrackID != trackID || expected.State != "needs_review" || expected.ActiveLinks != 0 || expected.ReviewRevision <= 0 || !expected.CanReopen {
		return ErrReleaseConflict
	}
	rows, err := readIndependentCollectionEvidence(ctx, tx, releaseID, expected.EvidenceID-1, 1)
	if err != nil {
		return err
	}
	if len(rows) != 1 || !reflect.DeepEqual(rows[0], *expected) {
		return ErrReleaseConflict
	}
	// The newly selected mapping must be created in this transaction. The normal
	// matching API may otherwise return an already-existing active link on replay.
	var active bool
	if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM track_asset_link WHERE track_id=? AND ended_at IS NULL)", trackID).Scan(&active); err != nil {
		return err
	}
	if active {
		return ErrReleaseConflict
	}
	return nil
}

func recordEvidenceRecheck(ctx context.Context, tx *sql.Tx, expected *IndependentCollectionEvidence, newAnchor int64, requestKey string) (*IndependentCollectionEvidence, error) {
	if expected == nil {
		return nil, nil
	}
	// Verify that the newly created independent source is valid for this exact
	// evidence's release, archive and target before making it the current version.
	rows, err := readIndependentCollectionEvidence(ctx, tx, expected.ReleaseID, newAnchor-1, 1)
	if err != nil {
		return nil, err
	}
	if len(rows) != 1 || rows[0].EvidenceID != newAnchor || rows[0].CurrentAnchorID != newAnchor || rows[0].State != "confirmed" || rows[0].ReviewRevision != 0 || rows[0].TrackID != expected.TrackID || rows[0].ArchiveID != expected.ArchiveID {
		return nil, ErrReleaseConflict
	}
	event, err := tx.ExecContext(ctx, "INSERT INTO collection_evidence_review_event(evidence_id,action,request_key,confirmed_at) VALUES(?,'recheck',?,?)", expected.EvidenceID, requestKey, associationStamp())
	if err != nil {
		return nil, err
	}
	id, err := event.LastInsertId()
	if err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO collection_evidence_recheck(event_id,evidence_id,new_anchor_id) VALUES(?,?,?)", id, expected.EvidenceID, newAnchor); err != nil {
		return nil, err
	}
	rows, err = readIndependentCollectionEvidence(ctx, tx, expected.ReleaseID, expected.EvidenceID-1, 1)
	if err != nil {
		return nil, err
	}
	if len(rows) != 1 || rows[0].EvidenceID != expected.EvidenceID || rows[0].CurrentAnchorID != newAnchor || rows[0].State != "confirmed" || rows[0].ReviewRevision != id {
		return nil, ErrReleaseConflict
	}
	before, err := json.Marshal(expected)
	if err != nil {
		return nil, err
	}
	after, err := json.Marshal(rows[0])
	if err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO collection_evidence_receipt(request_key,release_id,request_json,result_json,confirmed_at) VALUES(?,?,?,?,?)", requestKey, expected.ReleaseID, string(before), string(after), associationStamp()); err != nil {
		return nil, err
	}
	return &rows[0], nil
}

package archive

import (
	"context"
	"database/sql"
)

// ReleaseCollectionState 只描述具体发行版的管理库事实。
// 参考完整度与独立未决证据是两个维度；不会推断其他版本或专辑未归版候选。
type ReleaseCollectionState struct {
	ReleaseID       int64  `json:"release_id"`
	State           string `json:"state"`
	ReferenceState  string `json:"reference_state"`
	ReferenceTracks *int64 `json:"reference_tracks"`
	CoveredTracks   *int64 `json:"covered_tracks"`
	HeldArchives    int64  `json:"held_archives"`
	UnknownArchives int64  `json:"unknown_archives"`
	ReviewEvidence  int64  `json:"review_evidence"`
}

func (s *Store) ReleaseCollectionState(ctx context.Context, id int64) (ReleaseCollectionState, error) {
	out := ReleaseCollectionState{ReleaseID: id}
	if id <= 0 {
		return out, ErrInvalidReleaseData
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	out, err = readReleaseCollectionState(ctx, tx, id)
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}

func readReleaseCollectionState(ctx context.Context, tx *sql.Tx, id int64) (ReleaseCollectionState, error) {
	out := ReleaseCollectionState{ReleaseID: id}
	ref, err := readCollectionReferenceStatus(ctx, tx, id)
	if err != nil {
		return out, err
	}
	out.ReferenceState = ref.State
	if ref.State == "confirmed" && ref.Reference != nil && ref.CoveredTracks != nil {
		n := int64(len(ref.Reference.Preview.Tracks))
		out.ReferenceTracks = &n
		out.CoveredTracks = ref.CoveredTracks
	}
	if err = tx.QueryRowContext(ctx, `SELECT count(CASE WHEN a.collection_state='held' THEN 1 END),
	count(CASE WHEN a.collection_state='unknown' THEN 1 END)
	FROM archive_release_link ar JOIN archive a ON a.id=ar.archive_id
	WHERE ar.release_id=? AND ar.ended_at IS NULL`, id).Scan(&out.HeldArchives, &out.UnknownArchives); err != nil {
		return out, err
	}
	if err = tx.QueryRowContext(ctx, independentEvidenceCTE()+` SELECT count(*) FROM grouped WHERE (active_links>0 AND covered_links<physical_links) OR (active_links=0 AND coalesce((SELECT action FROM collection_evidence_review_event e WHERE e.evidence_id=grouped.evidence_id ORDER BY e.id DESC LIMIT 1),'') IN ('reopen','undo'))`, id, id, 0).Scan(&out.ReviewEvidence); err != nil {
		return out, err
	}
	switch {
	case out.HeldArchives > 0 && out.ReferenceTracks != nil && *out.ReferenceTracks > 0 && *out.ReferenceTracks == *out.CoveredTracks:
		out.State = "complete"
	case out.HeldArchives > 0 && out.ReferenceTracks == nil:
		out.State = "held_unknown"
	case out.HeldArchives > 0:
		out.State = "partial"
	case out.ReviewEvidence > 0 || out.UnknownArchives > 0:
		out.State = "needs_review"
	default:
		out.State = "not_held"
	}
	return out, nil
}

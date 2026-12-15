package archive

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"slices"
)

// FixedSourcePart 保存当前明确固定的物理关系，而不是任意可用位置。
// CUE 复合轨的全部物理关系须作为一个逻辑轨位整体结束。
type FixedSourcePart struct {
	LinkID          int64  `json:"link_id"`
	ArchiveID       int64  `json:"archive_id"`
	ArchiveName     string `json:"archive_name"`
	ArchiveLinkID   int64  `json:"archive_release_link_id"`
	MemberID        int64  `json:"archive_member_id"`
	VersionID       int64  `json:"content_version_id"`
	AssetID         int64  `json:"asset_id"`
	Start           int64  `json:"start_sample"`
	End             int64  `json:"end_sample"`
	CUEConfirmation *int64 `json:"cue_confirmation_id"`
	CUENumber       *int64 `json:"cue_track_number"`
	Position        *int64 `json:"physical_position"`
	GroupParts      int    `json:"group_parts"`
}

type FixedSourceState struct {
	Track ReleaseTrack      `json:"track"`
	Parts []FixedSourcePart `json:"parts"`
}

// 对旧来源只核对已登记关系的完整身份；不要求离线原件在线，也不创建替代来源。
// 活动关系歧义、失效归属或不完整复合组须先明确纠错，不能靠替换静默掩盖。
func readFixedSourceStates(ctx context.Context, tx *sql.Tx, releaseID int64, trackIDs []int64) ([]FixedSourceState, error) {
	if releaseID <= 0 || len(trackIDs) == 0 || len(trackIDs) > 99 {
		return nil, ErrInvalidReleaseData
	}
	ids := slices.Clone(trackIDs)
	slices.Sort(ids)
	out := make([]FixedSourceState, 0, len(ids))
	for i, id := range ids {
		if id <= 0 || i > 0 && id == ids[i-1] {
			return nil, ErrInvalidReleaseData
		}
		t, err := readReleaseTrack(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		d, err := readDisc(ctx, tx, t.DiscID)
		if err != nil {
			return nil, err
		}
		if d.ReleaseID != releaseID {
			return nil, ErrReleaseConflict
		}
		rows, err := tx.QueryContext(ctx, `SELECT l.id,ar.archive_id,g.name,ar.id,m.id,a.content_version_id,a.id,a.start_frame,a.end_frame,
 c.confirmation_id,c.cue_track_number,c.physical_position,
 (SELECT count(*) FROM cue_confirmation_track sibling WHERE sibling.confirmation_id=c.confirmation_id AND sibling.cue_track_number=c.cue_track_number),
 (ar.release_id=? AND ar.archive_id=m.archive_id AND v.original_file_id=m.original_file_id AND ar.ended_at IS NULL AND m.ended_at IS NULL
 AND (c.confirmation_id IS NULL OR cf.archive_release_link_id=ar.id))
 FROM track_asset_link l JOIN audio_asset a ON a.id=l.asset_id
 JOIN archive_release_link ar ON ar.id=l.archive_release_link_id
 JOIN archive g ON g.id=ar.archive_id JOIN archive_member m ON m.id=l.archive_member_id
 JOIN content_version v ON v.id=a.content_version_id
 LEFT JOIN cue_confirmation_track c ON c.track_asset_link_id=l.id
 LEFT JOIN cue_confirmation cf ON cf.id=c.confirmation_id
 WHERE l.track_id=? AND l.ended_at IS NULL ORDER BY coalesce(c.physical_position,0),l.id LIMIT 201`, releaseID, id)
		if err != nil {
			return nil, err
		}
		state := FixedSourceState{Track: t}
		for rows.Next() {
			var p FixedSourcePart
			var valid bool
			if err = rows.Scan(&p.LinkID, &p.ArchiveID, &p.ArchiveName, &p.ArchiveLinkID, &p.MemberID, &p.VersionID,
				&p.AssetID, &p.Start, &p.End, &p.CUEConfirmation, &p.CUENumber, &p.Position, &p.GroupParts, &valid); err != nil {
				rows.Close()
				return nil, err
			}
			if !valid {
				rows.Close()
				return nil, ErrReleaseConflict
			}
			state.Parts = append(state.Parts, p)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
		if !validFixedSourceParts(state.Parts) {
			return nil, ErrReleaseConflict
		}
		out = append(out, state)
	}
	return out, nil
}

func validFixedSourceParts(parts []FixedSourcePart) bool {
	if len(parts) == 0 || len(parts) > 200 {
		return false
	}
	first := parts[0]
	if first.CUEConfirmation == nil {
		return len(parts) == 1 && first.CUENumber == nil && first.Position == nil && first.GroupParts == 0 &&
			first.Start == 0 && first.End > 0
	}
	if first.CUENumber == nil || *first.CUEConfirmation <= 0 || *first.CUENumber <= 0 {
		return false
	}
	for i, p := range parts {
		if !sameOptionalID(p.CUEConfirmation, first.CUEConfirmation) || !sameOptionalID(p.CUENumber, first.CUENumber) ||
			p.Position == nil || *p.Position != int64(i) || p.GroupParts != len(parts) ||
			p.ArchiveLinkID != first.ArchiveLinkID || p.Start < 0 || p.End <= p.Start {
			return false
		}
	}
	return true
}

// 只允许确认事务在重验完整旧关系后调用；任何失败由外层回滚。
// 既有关系更新触发对应发行投影代次，不直接改变已发布快照。
func endFixedSourceStates(ctx context.Context, tx *sql.Tx, states []FixedSourceState) error {
	stamp := associationStamp()
	for _, state := range states {
		for _, part := range state.Parts {
			result, err := tx.ExecContext(ctx, "UPDATE track_asset_link SET ended_at=? WHERE id=? AND track_id=? AND ended_at IS NULL", stamp, part.LinkID, state.Track.ID)
			if err != nil {
				return err
			}
			n, err := result.RowsAffected()
			if err != nil {
				return err
			}
			if n != 1 {
				return ErrReleaseConflict
			}
		}
	}
	return nil
}

func fixedReplacementDigest(value any) (string, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	if len(raw) > maxLocalEvidenceBytes {
		return "", ErrInvalidReleaseData
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

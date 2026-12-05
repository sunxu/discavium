package archive

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
)

type ReviewedLocalTrack struct {
	TagSource
	TrackID int64 `json:"track_id"`
}

type ReviewedLocalMatch struct {
	RequestKey  string               `json:"request_key"`
	ReleaseID   int64                `json:"release_id"`
	EvidenceKey string               `json:"evidence_key"`
	Coverage    string               `json:"coverage"`
	Sources     []TagSource          `json:"sources"`
	Mappings    []ReviewedLocalTrack `json:"mappings"`
}

type LocalMatchTrackReceipt struct {
	ReviewedLocalTrack
	LinkID int64 `json:"track_asset_link_id"`
}

type LocalMatchReceipt struct {
	RequestKey  string                   `json:"request_key"`
	ArchiveID   int64                    `json:"archive_id"`
	ReleaseID   int64                    `json:"release_id"`
	LinkID      int64                    `json:"archive_release_link_id"`
	Coverage    string                   `json:"coverage"`
	Evidence    LocalReleaseCandidate    `json:"evidence"`
	Mappings    []LocalMatchTrackReceipt `json:"mappings"`
	ConfirmedAt string                   `json:"confirmed_at"`
}

// ConfirmLocalMatch 只接受明确审核后的归属与逐项选定映射，不自动选择音频。
// 当前证据、关系及持久凭据在同一短事务；旧请求重放不重新激活历史关系。
func (s *Store) ConfirmLocalMatch(ctx context.Context, archiveID int64, input ReviewedLocalMatch) (LocalMatchReceipt, error) {
	var out LocalMatchReceipt
	if archiveID <= 0 || input.ReleaseID <= 0 || len(input.RequestKey) < 16 || len(input.RequestKey) > 128 || strings.TrimSpace(input.RequestKey) != input.RequestKey ||
		len(input.EvidenceKey) != 64 || len(input.Sources) == 0 || len(input.Sources) > 50 || len(input.Mappings) > len(input.Sources) ||
		(input.Coverage != "unknown" && input.Coverage != "partial" && input.Coverage != "whole") {
		return out, ErrInvalidReleaseData
	}
	seenSource := make(map[int64]int64)
	for _, source := range input.Sources {
		if source.MemberID <= 0 || source.VersionID <= 0 || seenSource[source.MemberID] != 0 {
			return out, ErrInvalidReleaseData
		}
		seenSource[source.MemberID] = source.VersionID
	}
	usedMembers, usedTracks := make(map[int64]bool), make(map[int64]bool)
	for _, mapping := range input.Mappings {
		if mapping.MemberID <= 0 || mapping.VersionID <= 0 || mapping.TrackID <= 0 || seenSource[mapping.MemberID] != mapping.VersionID || usedMembers[mapping.MemberID] || usedTracks[mapping.TrackID] {
			return out, ErrInvalidReleaseData
		}
		usedMembers[mapping.MemberID], usedTracks[mapping.TrackID] = true, true
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return out, err
	}
	sum := sha256.Sum256(raw)
	digest := hex.EncodeToString(sum[:])
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	var savedHash, receipt string
	err = tx.QueryRowContext(ctx, "SELECT request_hash,receipt_json FROM local_match_confirmation WHERE request_key=?", input.RequestKey).Scan(&savedHash, &receipt)
	switch {
	case err == nil:
		if savedHash != digest {
			return out, ErrReleaseConflict
		}
		if err = json.Unmarshal([]byte(receipt), &out); err != nil {
			return LocalMatchReceipt{}, err
		}
		if out.ArchiveID != archiveID {
			return LocalMatchReceipt{}, ErrReleaseConflict
		}
		return out, tx.Commit()
	case !errors.Is(err, sql.ErrNoRows):
		return out, err
	}
	preview, err := readArchiveTagSuggestions(ctx, tx, archiveID, input.Sources)
	if err != nil {
		return out, err
	}
	for _, source := range preview.Tracks {
		if source.Observation != "observed_unverified" {
			return out, ErrReleaseConflict
		}
	}
	release, err := readRelease(ctx, tx, input.ReleaseID)
	if err != nil {
		return out, err
	}
	candidate, err := readLocalCandidate(ctx, tx, preview, release)
	if err != nil {
		return out, err
	}
	if candidate.EvidenceKey == "" || candidate.EvidenceKey != input.EvidenceKey {
		return out, ErrReleaseConflict
	}
	link, err := confirmArchiveReleaseTx(ctx, tx, archiveID, release.ID, input.Coverage)
	if err != nil {
		return out, err
	}
	out = LocalMatchReceipt{
		RequestKey: input.RequestKey, ArchiveID: archiveID, ReleaseID: release.ID, LinkID: link, Coverage: input.Coverage,
		Evidence: candidate, Mappings: []LocalMatchTrackReceipt{}, ConfirmedAt: associationStamp(),
	}
	for _, mapping := range input.Mappings {
		// 同一归属下已有不同的活动固定来源时拒绝，保留手工纠错入口及历史。
		var conflict bool
		err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM track_asset_link l JOIN audio_asset a ON a.id=l.asset_id WHERE l.archive_release_link_id=? AND l.track_id=? AND l.ended_at IS NULL AND (l.archive_member_id<>? OR a.content_version_id<>?))", link, mapping.TrackID, mapping.MemberID, mapping.VersionID).Scan(&conflict)
		if err != nil {
			return LocalMatchReceipt{}, err
		}
		if conflict {
			return LocalMatchReceipt{}, ErrReleaseConflict
		}
		id, err := confirmTrackAssetTx(ctx, tx, mapping.TrackID, link, mapping.MemberID, mapping.VersionID)
		if err != nil {
			return LocalMatchReceipt{}, err
		}
		out.Mappings = append(out.Mappings, LocalMatchTrackReceipt{ReviewedLocalTrack: mapping, LinkID: id})
	}
	raw, err = json.Marshal(out)
	if err != nil {
		return LocalMatchReceipt{}, err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO local_match_confirmation(request_key,request_hash,archive_release_link_id,receipt_json,confirmed_at) VALUES(?,?,?,?,?)", input.RequestKey, digest, link, string(raw), out.ConfirmedAt); err != nil {
		return LocalMatchReceipt{}, err
	}
	return out, tx.Commit()
}

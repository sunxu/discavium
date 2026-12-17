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
	RequestKey            string                         `json:"request_key"`
	ReleaseID             int64                          `json:"release_id"`
	EvidenceKey           string                         `json:"evidence_key"`
	Coverage              string                         `json:"coverage"`
	Sources               []TagSource                    `json:"sources"`
	Mappings              []ReviewedLocalTrack           `json:"mappings"`
	AdditionKey           string                         `json:"addition_key,omitempty"`
	Additions             []TagSource                    `json:"additions,omitempty"`
	ExpectedArchiveLinkID *int64                         `json:"expected_archive_link_id,omitempty"`
	Recheck               *IndependentCollectionEvidence `json:"recheck,omitempty"`
}

type LocalMatchTrackReceipt struct {
	ReviewedLocalTrack
	LinkID int64 `json:"track_asset_link_id"`
}

type LocalMatchReceipt struct {
	RequestKey        string                         `json:"request_key"`
	ArchiveID         int64                          `json:"archive_id"`
	ReleaseID         int64                          `json:"release_id"`
	LinkID            int64                          `json:"archive_release_link_id"`
	Coverage          string                         `json:"coverage"`
	Evidence          LocalReleaseCandidate          `json:"evidence"`
	Mappings          []LocalMatchTrackReceipt       `json:"mappings"`
	ConfirmedAt       string                         `json:"confirmed_at"`
	AddedTracks       []LocalTrackAddition           `json:"added_tracks,omitempty"`
	Replaced          []FixedSourceState             `json:"replaced,omitempty"`
	RecheckedEvidence *IndependentCollectionEvidence `json:"rechecked_evidence,omitempty"`
}

// ConfirmLocalMatch 只接受明确审核后的归属与逐项选定映射，不自动选择音频。
// 当前证据、关系及持久凭据在同一短事务；旧请求重放不重新激活历史关系。
func (s *Store) ConfirmLocalMatch(ctx context.Context, archiveID int64, input ReviewedLocalMatch) (LocalMatchReceipt, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return LocalMatchReceipt{}, err
	}
	defer tx.Rollback()
	out, err := confirmLocalMatchTx(ctx, tx, archiveID, input)
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}

func confirmLocalMatchTx(ctx context.Context, tx *sql.Tx, archiveID int64, input ReviewedLocalMatch) (LocalMatchReceipt, error) {
	return confirmLocalMatchTxBounded(ctx, tx, archiveID, input, 50)
}

func confirmLocalMatchTxBounded(ctx context.Context, tx *sql.Tx, archiveID int64, input ReviewedLocalMatch, limit int) (LocalMatchReceipt, error) {
	return confirmLocalMatchTxAuthorized(ctx, tx, archiveID, input, limit, nil)
}

func confirmLocalMatchTxAuthorized(ctx context.Context, tx *sql.Tx, archiveID int64, input ReviewedLocalMatch, limit int, replacement *localReplacementAuthorization) (LocalMatchReceipt, error) {
	var out LocalMatchReceipt
	if replacement != nil && (!replacement.Acknowledged || len(replacement.PreviewToken) != 64 || !validLocalReplacementInput(input)) {
		return out, ErrInvalidReleaseData
	}
	if archiveID <= 0 || input.ReleaseID <= 0 || len(input.RequestKey) < 16 || len(input.RequestKey) > 128 || strings.TrimSpace(input.RequestKey) != input.RequestKey ||
		len(input.EvidenceKey) != 64 || len(input.Sources) == 0 || len(input.Sources) > limit || len(input.Mappings)+len(input.Additions) > len(input.Sources) ||
		(len(input.Additions) > 0 && len(input.AdditionKey) != 64) || (len(input.Additions) == 0 && input.AdditionKey != "") ||
		(input.Coverage != "unknown" && input.Coverage != "partial" && input.Coverage != "whole") {
		return out, ErrInvalidReleaseData
	}
	// 发行详情只允许新归属或补齐空闲轨位，不在此新增登记曲目。
	if input.ExpectedArchiveLinkID != nil && (*input.ExpectedArchiveLinkID < 0 || len(input.Additions) != 0) {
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
	for _, addition := range input.Additions {
		if addition.MemberID <= 0 || addition.VersionID <= 0 || seenSource[addition.MemberID] != addition.VersionID || usedMembers[addition.MemberID] {
			return out, ErrInvalidReleaseData
		}
		usedMembers[addition.MemberID] = true
	}
	var request any = input
	if replacement != nil {
		request = struct {
			Match       ReviewedLocalMatch
			Replacement localReplacementAuthorization
		}{input, *replacement}
	}
	raw, err := json.Marshal(request)
	if err != nil {
		return out, err
	}
	sum := sha256.Sum256(raw)
	digest := hex.EncodeToString(sum[:])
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
		return out, nil
	case !errors.Is(err, sql.ErrNoRows):
		return out, err
	}
	if input.Recheck != nil {
		if replacement != nil || input.ExpectedArchiveLinkID == nil || len(input.Mappings) != 1 || len(input.Additions) != 0 {
			return out, ErrInvalidReleaseData
		}
		if err = validateEvidenceRecheck(ctx, tx, input.Recheck, input.ReleaseID, archiveID, input.Mappings[0].TrackID); err != nil {
			return out, err
		}
	}
	preview, err := readArchiveTagSuggestionsBounded(ctx, tx, archiveID, input.Sources, limit)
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
	sourceDigest, err := localSourceDigest(preview)
	if err != nil {
		return out, err
	}
	candidate, err := readLocalCandidate(ctx, tx, preview, sourceDigest, release)
	if err != nil {
		return out, err
	}
	if candidate.EvidenceKey == "" || candidate.EvidenceKey != input.EvidenceKey {
		return out, ErrReleaseConflict
	}
	// 重放在上方按持久请求摘要返回。首次严格确认才检查预览时归属身份；
	// 归属已存在时零映射不是业务操作，也不得再次固定已经活动的目标。
	if input.ExpectedArchiveLinkID != nil {
		var currentID int64
		var coverage string
		err = tx.QueryRowContext(ctx, "SELECT id,coverage FROM archive_release_link WHERE archive_id=? AND release_id=? AND ended_at IS NULL", archiveID, release.ID).Scan(&currentID, &coverage)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return out, err
		}
		if currentID != *input.ExpectedArchiveLinkID || (currentID != 0 && (coverage != input.Coverage || len(input.Mappings) == 0)) {
			return out, ErrReleaseConflict
		}
		for _, fixed := range candidate.ActiveTracks {
			if usedTracks[fixed.TrackID] && replacement == nil {
				return out, ErrReleaseConflict
			}
		}
	}
	var replaced []FixedSourceState
	if replacement != nil {
		frozen, err := readLocalFixedReplacementPreview(ctx, tx, archiveID, input, candidate)
		if err != nil {
			return out, err
		}
		if frozen.Token != replacement.PreviewToken {
			return out, ErrReleaseConflict
		}
		replaced = frozen.Previous
		// 全部校验完成后才结束明确选择的旧关系；后续确认失败则整个事务回滚。
		if err = endFixedSourceStates(ctx, tx, replaced); err != nil {
			return out, err
		}
	}
	var additions []LocalTrackAddition
	if len(input.Additions) > 0 {
		if candidate.AdditionKey == "" || candidate.AdditionKey != input.AdditionKey {
			return out, ErrReleaseConflict
		}
		for _, source := range input.Additions {
			found := false
			for _, proposal := range candidate.Additions {
				if proposal.TagSource == source {
					additions = append(additions, proposal)
					found = true
					break
				}
			}
			if !found {
				return out, ErrReleaseConflict
			}
		}
	}
	link, err := confirmArchiveReleaseTx(ctx, tx, archiveID, release.ID, input.Coverage)
	if err != nil {
		return out, err
	}
	out = LocalMatchReceipt{
		RequestKey: input.RequestKey, ArchiveID: archiveID, ReleaseID: release.ID, LinkID: link, Coverage: input.Coverage,
		Evidence: candidate, Mappings: []LocalMatchTrackReceipt{}, ConfirmedAt: associationStamp(), Replaced: replaced,
	}
	mappings := append([]ReviewedLocalTrack(nil), input.Mappings...)
	for _, addition := range additions {
		// 已有同一归属的该来源不得再创建另一曲目；保留现有人工纠错入口。
		var conflict bool
		err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM track_asset_link l JOIN audio_asset a ON a.id=l.asset_id WHERE l.archive_release_link_id=? AND l.ended_at IS NULL AND (l.archive_member_id=? OR a.content_version_id=?))", link, addition.MemberID, addition.VersionID).Scan(&conflict)
		if err != nil {
			return LocalMatchReceipt{}, err
		}
		if conflict {
			return LocalMatchReceipt{}, ErrReleaseConflict
		}
		addition.Track, err = createReleaseTrack(ctx, tx, addition.Track)
		if err != nil {
			return LocalMatchReceipt{}, err
		}
		out.AddedTracks = append(out.AddedTracks, addition)
		mappings = append(mappings, ReviewedLocalTrack{TagSource: addition.TagSource, TrackID: addition.Track.ID})
	}
	for _, mapping := range mappings {
		// 普通识别匹配不能把同一归属内的活动音源再次分配给其他目标，
		// 也不能在另一档案归属下为已有活动来源的目标新增第二来源。仅归属确认仍可独立提交。
		var conflict bool
		err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM track_asset_link l JOIN audio_asset a ON a.id=l.asset_id
 WHERE l.ended_at IS NULL AND (
 (l.track_id=? AND (l.archive_release_link_id<>? OR l.archive_member_id<>? OR a.content_version_id<>?))
 OR (l.archive_release_link_id=? AND l.track_id<>? AND (l.archive_member_id=? OR a.content_version_id=?))))`,
			mapping.TrackID, link, mapping.MemberID, mapping.VersionID, link, mapping.TrackID, mapping.MemberID, mapping.VersionID).Scan(&conflict)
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
	if input.Recheck != nil {
		out.RecheckedEvidence, err = recordEvidenceRecheck(ctx, tx, input.Recheck, out.Mappings[0].LinkID, input.RequestKey)
		if err != nil {
			return LocalMatchReceipt{}, err
		}
	}
	raw, err = json.Marshal(out)
	if err != nil {
		return LocalMatchReceipt{}, err
	}
	if len(raw) > maxLocalEvidenceBytes {
		return LocalMatchReceipt{}, ErrInvalidReleaseData
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO local_match_confirmation(request_key,request_hash,archive_release_link_id,receipt_json,confirmed_at) VALUES(?,?,?,?,?)", input.RequestKey, digest, link, string(raw), out.ConfirmedAt); err != nil {
		return LocalMatchReceipt{}, err
	}
	return out, nil
}

type LocalMatchHistoryEntry struct {
	ID          int64  `json:"id"`
	RequestKey  string `json:"request_key"`
	ConfirmedAt string `json:"confirmed_at"`
}

// 历史列表只返回轻量索引；详情按明确凭据键读取，不重放写入。
func (s *Store) LocalMatchHistory(ctx context.Context, linkID, after int64, limit int) ([]LocalMatchHistoryEntry, error) {
	if linkID <= 0 || !validReleasePage(after, limit) {
		return nil, ErrInvalidReleaseData
	}
	rows, err := s.db.QueryContext(ctx, "SELECT id,request_key,confirmed_at FROM local_match_confirmation WHERE archive_release_link_id=? AND id>? ORDER BY id LIMIT ?", linkID, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []LocalMatchHistoryEntry{}
	for rows.Next() {
		var row LocalMatchHistoryEntry
		if err = rows.Scan(&row.ID, &row.RequestKey, &row.ConfirmedAt); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func (s *Store) LocalMatchReceipt(ctx context.Context, key string) (LocalMatchReceipt, error) {
	var out LocalMatchReceipt
	if len(key) < 16 || len(key) > 128 || strings.TrimSpace(key) != key {
		return out, ErrInvalidReleaseData
	}
	var raw string
	if err := s.db.QueryRowContext(ctx, "SELECT receipt_json FROM local_match_confirmation WHERE request_key=?", key).Scan(&raw); err != nil {
		return out, err
	}
	err := json.Unmarshal([]byte(raw), &out)
	return out, err
}

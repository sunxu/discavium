package archive

import (
	"context"
	"database/sql"
	"errors"
)

// 导入审核明确使用未登记来源。正式成员仅在最终确认事务内分配。
type ReviewedUngroupedTrack struct {
	UngroupedSource
	TrackID int64 `json:"track_id"`
}

type ReviewedUngroupedMatch struct {
	ReleaseID int64                    `json:"release_id"`
	ReviewKey string                   `json:"review_key"`
	Coverage  string                   `json:"coverage"`
	Mappings  []ReviewedUngroupedTrack `json:"mappings"`
}

func validateUngroupedMatch(ctx context.Context, tx *sql.Tx, sources []UngroupedSource, choice ReviewedUngroupedMatch) (ungroupedLocalInput, error) {
	var out ungroupedLocalInput
	if choice.ReleaseID <= 0 || len(choice.ReviewKey) != 64 || len(choice.Mappings) > maxUngroupedLocalTracks ||
		(choice.Coverage != "unknown" && choice.Coverage != "partial" && choice.Coverage != "whole") {
		return out, ErrInvalidReleaseData
	}
	input, err := readUngroupedLocalInput(ctx, tx, sources)
	if err != nil {
		return out, err
	}
	release, err := readRelease(ctx, tx, choice.ReleaseID)
	if errors.Is(err, sql.ErrNoRows) {
		return out, ErrReleaseConflict
	}
	if err != nil {
		return out, err
	}
	candidate, _, err := readUngroupedLocalCandidate(ctx, tx, input, release)
	if err != nil {
		return out, err
	}
	if candidate.ReviewKey == "" || candidate.ReviewKey != choice.ReviewKey {
		return out, ErrReleaseConflict
	}
	eligible := make(map[UngroupedSource]bool)
	for _, track := range candidate.Tracks {
		if track.Observed != "observed_unverified" {
			return out, ErrReleaseConflict
		}
		eligible[track.Source] = true
	}
	targets := make(map[int64]bool)
	for _, disc := range candidate.TargetDiscs {
		for _, track := range disc.Tracks {
			targets[track.ID] = true
		}
	}
	for _, id := range candidate.ActiveTrackIDs {
		delete(targets, id)
	}
	used := make(map[UngroupedSource]bool)
	for _, mapping := range choice.Mappings {
		if !eligible[mapping.UngroupedSource] || used[mapping.UngroupedSource] || !targets[mapping.TrackID] {
			return out, ErrReleaseConflict
		}
		used[mapping.UngroupedSource] = true
		delete(targets, mapping.TrackID)
	}
	return input, nil
}

// 以真实建档回执转换成员身份；正式归属及固定音源使用已有事务合同和历史。
func confirmUngroupedMatchTx(ctx context.Context, tx *sql.Tx, created ArchiveCreationReceipt, input ungroupedLocalInput, choice ReviewedUngroupedMatch) (LocalMatchReceipt, error) {
	var out LocalMatchReceipt
	members := make(map[UngroupedSource]TagSource)
	for _, source := range created.Sources {
		members[source.UngroupedSource] = TagSource{MemberID: source.MemberID, VersionID: source.VersionID}
	}
	payload := ReviewedLocalMatch{RequestKey: created.RequestKey, ReleaseID: choice.ReleaseID, Coverage: choice.Coverage, Sources: []TagSource{}, Mappings: []ReviewedLocalTrack{}}
	for _, source := range input.compared {
		member, ok := members[source]
		if !ok {
			return out, ErrReleaseConflict
		}
		payload.Sources = append(payload.Sources, member)
	}
	for _, mapping := range choice.Mappings {
		member, ok := members[mapping.UngroupedSource]
		if !ok {
			return out, ErrReleaseConflict
		}
		payload.Mappings = append(payload.Mappings, ReviewedLocalTrack{TagSource: member, TrackID: mapping.TrackID})
	}
	preview, err := readArchiveTagSuggestionsBounded(ctx, tx, created.Archive.ID, payload.Sources, maxUngroupedLocalTracks)
	if err != nil {
		return out, err
	}
	release, err := readRelease(ctx, tx, choice.ReleaseID)
	if err != nil {
		return out, err
	}
	digest, err := localSourceDigest(preview)
	if err != nil {
		return out, err
	}
	candidate, err := readLocalCandidate(ctx, tx, preview, digest, release)
	if err != nil {
		return out, err
	}
	payload.EvidenceKey = candidate.EvidenceKey
	return confirmLocalMatchTxBounded(ctx, tx, created.Archive.ID, payload, maxUngroupedLocalTracks)
}

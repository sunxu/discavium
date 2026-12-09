package archive

import (
	"context"
	"database/sql"
)

type ReviewedUngroupedNewTrack struct {
	Track   ReleaseTrack    `json:"track"`
	Source  UngroupedSource `json:"source"`
	Credits []ArtistCredit  `json:"credits"`
}

type ReviewedUngroupedNewDisc struct {
	Disc   Disc                        `json:"disc"`
	Tracks []ReviewedUngroupedNewTrack `json:"tracks"`
}

// 新建发行资料与固定音源分别由用户明确选择；不能由查询无结果推断。
type ReviewedUngroupedRelease struct {
	Release      Release                    `json:"release"`
	Credits      []ArtistCredit             `json:"credits"`
	Discs        []ReviewedUngroupedNewDisc `json:"discs"`
	Coverage     string                     `json:"coverage"`
	FixedSources []UngroupedSource          `json:"fixed_sources"`
}

func validateUngroupedNewRelease(ctx context.Context, tx *sql.Tx, sources []UngroupedSource, draft ReviewedUngroupedRelease) (ungroupedLocalInput, error) {
	var out ungroupedLocalInput
	if draft.Release.ID != 0 || len(draft.Discs) == 0 || len(draft.Discs) > 50 || len(draft.FixedSources) > maxUngroupedLocalTracks ||
		(draft.Coverage != "unknown" && draft.Coverage != "partial" && draft.Coverage != "whole") {
		return out, ErrInvalidReleaseData
	}
	input, err := readUngroupedLocalInput(ctx, tx, sources)
	if err != nil {
		return out, err
	}
	eligible := make(map[UngroupedSource]bool)
	for i, source := range input.compared {
		if input.positions[i].Observation != "observed_unverified" {
			return out, ErrReleaseConflict
		}
		eligible[source] = true
	}
	seen := make(map[UngroupedSource]bool)
	discNumbers := make(map[int64]bool)
	for _, disc := range draft.Discs {
		if disc.Disc.ID != 0 || disc.Disc.ReleaseID != 0 || len(disc.Tracks) == 0 {
			return out, ErrInvalidReleaseData
		}
		if n := disc.Disc.Number; n != nil {
			if discNumbers[*n] {
				return out, ErrInvalidReleaseData
			}
			discNumbers[*n] = true
		}
		trackNumbers := make(map[int64]bool)
		for _, track := range disc.Tracks {
			if track.Track.ID != 0 || track.Track.DiscID != 0 || seen[track.Source] {
				return out, ErrInvalidReleaseData
			}
			if !eligible[track.Source] {
				return out, ErrReleaseConflict
			}
			if n := track.Track.Number; n != nil {
				if trackNumbers[*n] {
					return out, ErrInvalidReleaseData
				}
				trackNumbers[*n] = true
			}
			seen[track.Source] = true
		}
	}
	fixed := make(map[UngroupedSource]bool)
	for _, source := range draft.FixedSources {
		if !seen[source] || fixed[source] {
			return out, ErrInvalidReleaseData
		}
		fixed[source] = true
	}
	// 只对实际审核录入的来源计算正式匹配证据，其他成员仍保留在档案。
	input.compared = nil
	for _, disc := range draft.Discs {
		for _, track := range disc.Tracks {
			input.compared = append(input.compared, track.Source)
		}
	}
	return input, nil
}

func confirmUngroupedNewReleaseTx(ctx context.Context, tx *sql.Tx, created ArchiveCreationReceipt, input ungroupedLocalInput, draft ReviewedUngroupedRelease) (TagImportReceipt, LocalMatchReceipt, error) {
	var tag TagImportReceipt
	var local LocalMatchReceipt
	members := make(map[UngroupedSource]TagSource)
	for _, source := range created.Sources {
		members[source.UngroupedSource] = TagSource{MemberID: source.MemberID, VersionID: source.VersionID}
	}
	reviewed := ReviewedTagRelease{RequestKey: created.RequestKey, Release: draft.Release, Credits: draft.Credits}
	for _, disc := range draft.Discs {
		d := ReviewedTagDisc{Disc: disc.Disc}
		for _, track := range disc.Tracks {
			member, ok := members[track.Source]
			if !ok {
				return tag, local, ErrReleaseConflict
			}
			d.Tracks = append(d.Tracks, ReviewedTagTrack{Track: track.Track, Source: member, Credits: track.Credits})
		}
		reviewed.Discs = append(reviewed.Discs, d)
	}
	id, err := confirmTagReleaseTxBounded(ctx, tx, created.Archive.ID, reviewed, maxUngroupedLocalTracks)
	if err != nil {
		return tag, local, err
	}
	tag, err = readTagImportReceipt(ctx, tx, id)
	if err != nil {
		return tag, local, err
	}
	// 使用实际录入回执得到新曲目身份；不提前分配或推定 ID。
	tracks := make(map[TagSource]int64)
	for _, source := range tag.Sources {
		tracks[source.TagSource] = source.TrackID
	}
	choice := ReviewedUngroupedMatch{ReleaseID: id, Coverage: draft.Coverage}
	for _, source := range draft.FixedSources {
		trackID := tracks[members[source]]
		if trackID <= 0 {
			return tag, local, ErrReleaseConflict
		}
		choice.Mappings = append(choice.Mappings, ReviewedUngroupedTrack{UngroupedSource: source, TrackID: trackID})
	}
	local, err = confirmUngroupedMatchTx(ctx, tx, created, input, choice)
	return tag, local, err
}

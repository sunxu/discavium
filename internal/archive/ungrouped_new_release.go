package archive

import (
	"context"
	"database/sql"
)

// New identity references are local to one explicit archive confirmation.
type UngroupedArtistCredit struct {
	Position int    `json:"position"`
	Key      int    `json:"key"`
	Name     string `json:"name"`
}

type UngroupedArtistIdentity struct {
	Key      int    `json:"key"`
	Name     string `json:"name"`
	ArtistID int64  `json:"artist_id"`
}

type ReviewedUngroupedNewTrack struct {
	Track            ReleaseTrack            `json:"track"`
	Source           UngroupedSource         `json:"source"`
	Credits          []ArtistCredit          `json:"credits"`
	NewArtistCredits []UngroupedArtistCredit `json:"new_artist_credits,omitempty"`
}

type ReviewedUngroupedNewDisc struct {
	Disc   Disc                        `json:"disc"`
	Tracks []ReviewedUngroupedNewTrack `json:"tracks"`
}

// 新建发行资料与固定音源分别由用户明确选择；不能由查询无结果推断。
type ReviewedUngroupedRelease struct {
	Release          Release                    `json:"release"`
	Credits          []ArtistCredit             `json:"credits"`
	NewArtistCredits []UngroupedArtistCredit    `json:"new_artist_credits,omitempty"`
	Discs            []ReviewedUngroupedNewDisc `json:"discs"`
	Coverage         string                     `json:"coverage"`
	FixedSources     []UngroupedSource          `json:"fixed_sources"`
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

// Resolve only explicitly referenced new identities. A zero ID is accepted here
// only with an exact positional draft reference, never by the normal credit API.
// Creation and all later release/source writes are part of the outer transaction.
func resolveUngroupedArtistCredits(ctx context.Context, tx *sql.Tx, credits []ArtistCredit, refs []UngroupedArtistCredit, drafts map[int]Artist, receipt *[]UngroupedArtistIdentity) ([]ArtistCredit, error) {
	if len(credits) > 100 || len(refs) > len(credits) {
		return nil, ErrInvalidReleaseData
	}
	if credits == nil {
		return nil, nil
	}
	out := append([]ArtistCredit{}, credits...)
	byPosition := make(map[int]UngroupedArtistCredit)
	for _, ref := range refs {
		if ref.Position <= 0 || ref.Position > len(credits) || ref.Key <= 0 || ref.Key > 10000 || !validReleaseText(ref.Name) || credits[ref.Position-1].ArtistID != 0 || byPosition[ref.Position].Key != 0 {
			return nil, ErrInvalidReleaseData
		}
		byPosition[ref.Position] = ref
	}
	for i, c := range out {
		ref, ok := byPosition[i+1]
		if !ok {
			if c.ArtistID <= 0 {
				return nil, ErrInvalidReleaseData
			}
			continue
		}
		artist, exists := drafts[ref.Key]
		if exists && artist.Name != ref.Name {
			return nil, ErrReleaseConflict
		}
		if !exists {
			if len(drafts) >= 100 {
				return nil, ErrInvalidReleaseData
			}
			var err error
			artist, err = createArtist(ctx, tx, Artist{Name: ref.Name})
			if err != nil {
				return nil, err
			}
			drafts[ref.Key] = artist
			*receipt = append(*receipt, UngroupedArtistIdentity{Key: ref.Key, Name: ref.Name, ArtistID: artist.ID})
		}
		out[i].ArtistID = artist.ID
	}
	return out, nil
}

func confirmUngroupedNewReleaseTx(ctx context.Context, tx *sql.Tx, created *ArchiveCreationReceipt, input ungroupedLocalInput, draft ReviewedUngroupedRelease) (TagImportReceipt, LocalMatchReceipt, error) {
	var tag TagImportReceipt
	var local LocalMatchReceipt
	members := make(map[UngroupedSource]TagSource)
	for _, source := range created.Sources {
		members[source.UngroupedSource] = TagSource{MemberID: source.MemberID, VersionID: source.VersionID}
	}
	// Validate all existing IDs before creating any new artist: a missing ID
	// must never become eligible because a new row happens to receive that ID.
	existing := make([]ArtistCredit, 0)
	collect := func(values []ArtistCredit) {
		for _, v := range values {
			if v.ArtistID > 0 {
				existing = append(existing, v)
			}
		}
	}
	collect(draft.Credits)
	for _, disc := range draft.Discs {
		for _, track := range disc.Tracks {
			collect(track.Credits)
		}
	}
	if err := validateBatchArtists(ctx, tx, existing); err != nil {
		return tag, local, err
	}
	drafts := make(map[int]Artist)
	credits, err := resolveUngroupedArtistCredits(ctx, tx, draft.Credits, draft.NewArtistCredits, drafts, &created.NewArtists)
	if err != nil {
		return tag, local, err
	}
	reviewed := ReviewedTagRelease{RequestKey: created.RequestKey, Release: draft.Release, Credits: credits}
	for _, disc := range draft.Discs {
		d := ReviewedTagDisc{Disc: disc.Disc}
		for _, track := range disc.Tracks {
			member, ok := members[track.Source]
			if !ok {
				return tag, local, ErrReleaseConflict
			}
			credits, err := resolveUngroupedArtistCredits(ctx, tx, track.Credits, track.NewArtistCredits, drafts, &created.NewArtists)
			if err != nil {
				return tag, local, err
			}
			d.Tracks = append(d.Tracks, ReviewedTagTrack{Track: track.Track, Source: member, Credits: credits})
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
	local, err = confirmUngroupedMatchTx(ctx, tx, *created, input, choice)
	return tag, local, err
}

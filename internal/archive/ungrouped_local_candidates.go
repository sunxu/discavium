package archive

import (
	"context"
	"database/sql"
	"encoding/json"
	"path"
	"sort"
	"strings"
)

// 未登记来源的证据与正式成员证据严格区分，不提供可直接提交的确认摘要。
type UngroupedLocalTrackEvidence struct {
	Source      UngroupedSource `json:"source"`
	Disc        *int64          `json:"disc"`
	Track       *int64          `json:"track"`
	TrackID     *int64          `json:"track_id"`
	Title       string          `json:"title_state"`
	SourceTitle TagField        `json:"source_title"`
	TargetTitle *string         `json:"target_title"`
	State       string          `json:"state"`
	Observed    string          `json:"observation_state"`
}

type UngroupedLocalCandidate struct {
	Release        Release                       `json:"release"`
	Fields         []LocalFieldEvidence          `json:"fields"`
	Tracks         []UngroupedLocalTrackEvidence `json:"tracks"`
	KnownTracks    int                           `json:"known_tracks"`
	MatchedTracks  int                           `json:"matched_tracks"`
	StructureState string                        `json:"structure_state"`
	TargetDiscs    []localDiscEvidence           `json:"target_discs,omitempty"`
	ActiveTrackIDs []int64                       `json:"active_track_ids"`
}

type UngroupedLocalPreview struct {
	Candidates      []UngroupedLocalCandidate `json:"candidates"`
	ComparedSources int                       `json:"compared_sources"`
	IgnoredMembers  int                       `json:"ignored_members"`
}

// 只读普通分轨比较。来源、标签、目标及活动音源在同一读取事务核查。
// CUE 不可用整轨 FLAC 标签替代实际采样证据；明确转入独立 CUE 审核。
func (s *Store) UngroupedLocalCandidates(ctx context.Context, sources []UngroupedSource, conditions ReleaseQuery) (UngroupedLocalPreview, error) {
	out := UngroupedLocalPreview{Candidates: []UngroupedLocalCandidate{}}
	conditions.Text, conditions.Title, conditions.Artist, conditions.Label = strings.TrimSpace(conditions.Text), strings.TrimSpace(conditions.Title), strings.TrimSpace(conditions.Artist), strings.TrimSpace(conditions.Label)
	if conditions == (ReleaseQuery{}) {
		return out, ErrInvalidReleaseData
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	rows, err := readUngroupedSuggestions(ctx, tx, sources)
	if err != nil {
		return out, err
	}
	fields := make(map[string]TagField)
	var positions []localPositionSource
	var compared []UngroupedSource
	for i, row := range rows {
		if strings.EqualFold(path.Ext(row.File.Path), ".cue") {
			return out, ErrInvalidReleaseData
		}
		if row.TagState != "parsed" {
			out.IgnoredMembers++
			continue
		}
		for _, key := range albumTagKeys {
			for _, value := range row.Fields[key].Values {
				f, err := addTagValue(fields[key], value)
				if err != nil {
					return out, err
				}
				fields[key] = f
			}
		}
		positions = append(positions, localPositionSource{Disc: row.Disc.Number, Track: row.Track.Number, Duplicate: row.Duplicate, Title: row.Fields["TITLE"], Observation: row.File.ObservationState})
		compared = append(compared, sources[i])
	}
	if len(positions) == 0 || len(positions) > 50 {
		return out, ErrInvalidReleaseData
	}
	out.ComparedSources = len(positions)
	for _, key := range albumTagKeys {
		fields[key] = finishTagField(fields[key])
	}
	releases, err := readQueryReleases(ctx, tx, conditions, 0, 51)
	if err != nil {
		return out, err
	}
	if len(releases) > 50 {
		return out, ErrInvalidReleaseData
	}
	// 与已登记候选共用相同字段、结构和排序规则；不调用确认或缺轨补齐路径。
	type ranked struct {
		value            UngroupedLocalCandidate
		equal, different int
	}
	var ordered []ranked
	size := 0
	for _, release := range releases {
		fieldEvidence, _, err := readLocalFieldEvidence(ctx, tx, fields, release)
		if err != nil {
			return out, err
		}
		core := LocalReleaseCandidate{Release: release, Fields: fieldEvidence, Tracks: []LocalTrackEvidence{}}
		structure, err := compareLocalPositions(ctx, tx, positions, &core)
		if err != nil {
			return out, err
		}
		c := UngroupedLocalCandidate{Release: release, Fields: fieldEvidence, Tracks: []UngroupedLocalTrackEvidence{}, KnownTracks: core.KnownTracks, MatchedTracks: core.MatchedTracks, StructureState: core.StructureState, TargetDiscs: structure, ActiveTrackIDs: []int64{}}
		for i, v := range core.Tracks {
			c.Tracks = append(c.Tracks, UngroupedLocalTrackEvidence{Source: compared[i], Disc: v.Disc, Track: v.Track, TrackID: v.TrackID, Title: v.Title, SourceTitle: v.SourceTitle, TargetTitle: v.TargetTitle, State: v.State, Observed: v.Observed})
		}
		if core.StructureState != "over_limit" {
			// 未登记候选没有可复用的正式成员。只呈现活动目标，绝不建议替换。
			active, err := readLocalActiveTracks(ctx, tx, release.ID, 0)
			if err != nil {
				return out, err
			}
			for _, v := range active {
				c.ActiveTrackIDs = append(c.ActiveTrackIDs, v.TrackID)
			}
		}
		raw, err := json.Marshal(c)
		if err != nil {
			return out, err
		}
		size += len(raw)
		if size > maxLocalEvidenceBytes {
			return UngroupedLocalPreview{}, ErrInvalidReleaseData
		}
		eq, diff := localEvidenceCounts(core)
		ordered = append(ordered, ranked{c, eq, diff})
	}
	sort.SliceStable(ordered, func(i, j int) bool {
		a, b := ordered[i], ordered[j]
		if a.equal != b.equal {
			return a.equal > b.equal
		}
		if a.different != b.different {
			return a.different < b.different
		}
		return a.value.Release.ID < b.value.Release.ID
	})
	for _, v := range ordered {
		out.Candidates = append(out.Candidates, v.value)
	}
	return out, tx.Commit()
}

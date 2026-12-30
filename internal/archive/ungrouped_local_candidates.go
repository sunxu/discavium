package archive

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"path"
	"sort"
	"strings"
)

// 未登记来源的证据与正式成员证据严格区分；仅由导入确认事务重算专用审核摘要。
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
	ReviewKey      string                        `json:"review_key,omitempty"`
}

type UngroupedLocalPreview struct {
	Candidates      []UngroupedLocalCandidate `json:"candidates"`
	ComparedSources int                       `json:"compared_sources"`
	IgnoredMembers  int                       `json:"ignored_members"`
}

// 只读普通分轨比较。来源、标签、目标及活动音源在同一读取事务核查。
// 含 CUE 的候选只在独立音频均有明确且互异的标签曲位时允许普通分轨路径；
// CUE 仅作为档案成员保留，不采用其声明或采样证据。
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
	input, err := readUngroupedLocalInput(ctx, tx, sources)
	if err != nil {
		return out, err
	}
	out.ComparedSources = len(input.compared)
	out.IgnoredMembers = input.ignored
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
		c, core, err := readUngroupedLocalCandidate(ctx, tx, input, release)
		if err != nil {
			return out, err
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

// 导入场景支持完整多碟专辑；沿用目标结构上限及现有证据字节预算。
const maxUngroupedLocalTracks = 100

type ungroupedLocalInput struct {
	fields    map[string]TagField
	positions []localPositionSource
	compared  []UngroupedSource
	ignored   int
	digest    string
}

func readUngroupedLocalInput(ctx context.Context, tx *sql.Tx, sources []UngroupedSource) (ungroupedLocalInput, error) {
	var input ungroupedLocalInput
	rows, err := readUngroupedSuggestions(ctx, tx, sources)
	if err != nil {
		return input, err
	}
	fields := make(map[string]TagField)
	var positions []localPositionSource
	var compared []UngroupedSource
	hasCUE := false
	independent := true
	for i, row := range rows {
		if strings.EqualFold(path.Ext(row.File.Path), ".cue") {
			hasCUE = true
			input.ignored++
			continue
		}
		if row.SampleRate == 0 || row.TotalSamples == 0 {
			// 未解析的音频可能是 CUE 声明来源，不能按普通附属资料忽略。
			switch row.File.Format {
			case "flac", "wav", "wave", "aiff", "aif", "ape", "wv", "alac", "m4a", "mp3", "ogg", "opus", "aac", "wma", "dsf", "dff", "tak", "tta", "mka":
				independent = false
			}
			input.ignored++
			continue
		}
		for _, key := range albumTagKeys {
			for _, value := range row.Fields[key].Values {
				f, err := addTagValue(fields[key], value)
				if err != nil {
					return input, err
				}
				fields[key] = f
			}
		}
		if row.Disc.Number == nil || row.Track.Number == nil || row.Duplicate || row.File.ObservationState != "observed_unverified" {
			independent = false
		}
		positions = append(positions, localPositionSource{SampleRate: row.SampleRate, TotalSamples: row.TotalSamples, Disc: row.Disc.Number, Track: row.Track.Number, Duplicate: row.Duplicate, Title: row.Fields["TITLE"], Observation: row.File.ObservationState})
		compared = append(compared, sources[i])
	}
	if len(positions) == 0 || len(positions) > maxUngroupedLocalTracks || (hasCUE && (!independent || len(positions) < 2)) {
		return input, ErrInvalidReleaseData
	}
	for _, key := range albumTagKeys {
		fields[key] = finishTagField(fields[key])
	}
	input.fields, input.positions, input.compared = fields, positions, compared
	raw, err := json.Marshal(struct {
		Sources []UngroupedSource   `json:"sources"`
		Rows    []UngroupedEvidence `json:"rows"`
	}{sources, rows})
	if err != nil {
		return input, err
	}
	if len(raw) > maxLocalEvidenceBytes {
		return input, ErrInvalidReleaseData
	}
	sum := sha256.Sum256(raw)
	input.digest = hex.EncodeToString(sum[:])
	return input, nil
}

func readUngroupedLocalCandidate(ctx context.Context, tx *sql.Tx, input ungroupedLocalInput, release Release) (UngroupedLocalCandidate, LocalReleaseCandidate, error) {
	var out UngroupedLocalCandidate
	fieldEvidence, credits, err := readLocalFieldEvidence(ctx, tx, input.fields, release)
	if err != nil {
		return out, LocalReleaseCandidate{}, err
	}
	core := LocalReleaseCandidate{Release: release, Fields: fieldEvidence, Tracks: []LocalTrackEvidence{}}
	structure, err := compareLocalPositions(ctx, tx, input.positions, &core)
	if err != nil {
		return out, LocalReleaseCandidate{}, err
	}
	c := UngroupedLocalCandidate{Release: release, Fields: fieldEvidence, Tracks: []UngroupedLocalTrackEvidence{}, KnownTracks: core.KnownTracks, MatchedTracks: core.MatchedTracks, StructureState: core.StructureState, TargetDiscs: structure, ActiveTrackIDs: []int64{}}
	for i, v := range core.Tracks {
		c.Tracks = append(c.Tracks, UngroupedLocalTrackEvidence{Source: input.compared[i], Disc: v.Disc, Track: v.Track, TrackID: v.TrackID, Title: v.Title, SourceTitle: v.SourceTitle, TargetTitle: v.TargetTitle, State: v.State, Observed: v.Observed})
	}
	if core.StructureState != "over_limit" {
		// 未登记候选没有可复用的正式成员。只呈现活动目标，绝不建议替换。
		active, err := readLocalActiveTracks(ctx, tx, release.ID, 0)
		if err != nil {
			return out, LocalReleaseCandidate{}, err
		}
		for _, v := range active {
			c.ActiveTrackIDs = append(c.ActiveTrackIDs, v.TrackID)
		}
	}
	if core.StructureState != "over_limit" {
		// 摘要绑定来源、标签、发行身份、署名及完整登记轨位结构。
		// 活动源是逐目标的即时约束，不属于发行结构；确认事务另行拒绝已占用目标。
		// 另一份无冲突档案的成功提交不应使当前审核摘要失效。
		stable := c
		stable.ActiveTrackIDs = []int64{}
		// 不允许用此摘要提交已登记档案的匹配接口。
		raw, err := json.Marshal(struct {
			Source    string                  `json:"source"`
			Candidate UngroupedLocalCandidate `json:"candidate"`
			Credits   []ArtistCredit          `json:"credits"`
		}{input.digest, stable, credits})
		if err != nil {
			return out, core, err
		}
		if len(raw) > maxLocalEvidenceBytes {
			return out, core, ErrInvalidReleaseData
		}
		sum := sha256.Sum256(raw)
		c.ReviewKey = hex.EncodeToString(sum[:])
	}
	return c, core, nil
}

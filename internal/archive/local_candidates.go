package archive

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"sort"
	"strings"
)

type LocalFieldEvidence struct {
	Field  string   `json:"field"`
	Source TagField `json:"source"`
	Target []string `json:"target"`
	State  string   `json:"state"`
}

type LocalTrackEvidence struct {
	Source      TagSource `json:"source"`
	Disc        *int64    `json:"disc"`
	Track       *int64    `json:"track"`
	TrackID     *int64    `json:"track_id"`
	Title       string    `json:"title_state"`
	SourceTitle TagField  `json:"source_title"`
	TargetTitle *string   `json:"target_title"`
	State       string    `json:"state"`
	Observed    string    `json:"observation_state"`
}

type LocalReleaseCandidate struct {
	Release        Release              `json:"release"`
	Fields         []LocalFieldEvidence `json:"fields"`
	Tracks         []LocalTrackEvidence `json:"tracks"`
	KnownTracks    int                  `json:"known_tracks"`
	MatchedTracks  int                  `json:"matched_tracks"`
	StructureState string               `json:"structure_state"`
	EvidenceKey    string               `json:"evidence_key"`
	TargetDiscs    []localDiscEvidence  `json:"target_discs,omitempty"`
}

const maxLocalEvidenceBytes = 8 << 20

type LocalCandidatePreview struct {
	Query      string                  `json:"query"`
	Candidates []LocalReleaseCandidate `json:"candidates"`
}

func localOptional(v *string) []string {
	if v == nil {
		return []string{}
	}
	return []string{*v}
}

// 比较保留原始值；多值或缺失不推定相同，不把名称相同当身份相同。
func localField(field string, source TagField, target []string) LocalFieldEvidence {
	out := LocalFieldEvidence{Field: field, Source: source, Target: target, State: "unknown"}
	if source.State == "multiple" || len(target) > 1 {
		out.State = "ambiguous"
	} else if source.State == "single" && len(target) == 1 && strings.TrimSpace(target[0]) != "" {
		out.State = "different"
		if strings.EqualFold(strings.TrimSpace(source.Values[0]), strings.TrimSpace(target[0])) {
			out.State = "equal"
		}
	}
	return out
}

// LocalReleaseCandidates 复用本地发行搜索及固定成员版本标签，只读、有界。
// 查询过宽时拒绝，不把按 ID 截断的结果冒充完整候选。排序不是概率或确认。
func (s *Store) LocalReleaseCandidates(ctx context.Context, archiveID int64, sources []TagSource, query string) (LocalCandidatePreview, error) {
	query = strings.TrimSpace(query)
	out := LocalCandidatePreview{Query: query, Candidates: []LocalReleaseCandidate{}}
	if query == "" {
		return out, ErrInvalidReleaseData
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	preview, err := readArchiveTagSuggestions(ctx, tx, archiveID, sources)
	if err != nil {
		return out, err
	}
	sourceDigest, err := localSourceDigest(preview)
	if err != nil {
		return out, err
	}
	releases, err := readSearchReleases(ctx, tx, query, 0, 51)
	if err != nil {
		return out, err
	}
	if len(releases) > 50 {
		return out, ErrInvalidReleaseData
	}
	size := 0
	for _, release := range releases {
		candidate, err := readLocalCandidate(ctx, tx, preview, sourceDigest, release)
		if err != nil {
			return out, err
		}
		raw, err := json.Marshal(candidate)
		if err != nil {
			return out, err
		}
		size += len(raw)
		if size > maxLocalEvidenceBytes {
			return LocalCandidatePreview{}, ErrInvalidReleaseData
		}
		out.Candidates = append(out.Candidates, candidate)
	}
	sort.SliceStable(out.Candidates, func(i, j int) bool {
		a, b := out.Candidates[i], out.Candidates[j]
		ae, ad := localEvidenceCounts(a)
		be, bd := localEvidenceCounts(b)
		if ae != be {
			return ae > be
		}
		if ad != bd {
			return ad < bd
		}
		return a.Release.ID < b.Release.ID
	})
	return out, tx.Commit()
}

// 完整有界结构参与摘要；包括未匹配曲目，避免遗漏审核后的目标变动。
type localDiscEvidence struct {
	Disc   Disc           `json:"disc"`
	Tracks []ReleaseTrack `json:"tracks"`
}

// 源标签摘要只计算一次，限制高基数候选重复编码的成本。
func localSourceDigest(preview ArchiveTagPreview) (string, error) {
	raw, err := json.Marshal(preview)
	if err != nil {
		return "", err
	}
	if len(raw) > maxLocalEvidenceBytes {
		return "", ErrInvalidReleaseData
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

func readLocalCandidate(ctx context.Context, tx *sql.Tx, preview ArchiveTagPreview, sourceDigest string, release Release) (LocalReleaseCandidate, error) {
	var candidate LocalReleaseCandidate
	credits, err := readCredits(ctx, tx, release.ID, "release", "release_artist_credit", "release_id")
	if err != nil {
		return candidate, err
	}
	names := []string{}
	for _, credit := range credits {
		names = append(names, credit.CreditedName)
	}
	candidate = LocalReleaseCandidate{
		Release: release,
		Fields: []LocalFieldEvidence{
			localField("ALBUM", preview.Fields["ALBUM"], []string{release.Title}),
			localField("ALBUMARTIST", preview.Fields["ALBUMARTIST"], names),
			localField("DATE", preview.Fields["DATE"], localOptional(release.Date)),
			localField("LABEL", preview.Fields["LABEL"], localOptional(release.Label)),
			localField("CATALOGNUMBER", preview.Fields["CATALOGNUMBER"], localOptional(release.CatalogNumber)),
		},
		Tracks: []LocalTrackEvidence{},
	}
	structure, err := compareLocalStructure(ctx, tx, preview, &candidate)
	if err != nil || candidate.StructureState == "over_limit" {
		return candidate, err
	}
	// 摘要只标识证据，不是授权或相似度；确认必须同事务重算。
	raw, err := json.Marshal(struct {
		Source    string              `json:"source"`
		Target    Release             `json:"target"`
		Credits   []ArtistCredit      `json:"credits"`
		Structure []localDiscEvidence `json:"structure"`
	}{sourceDigest, release, credits, structure})
	if err != nil {
		return candidate, err
	}
	sum := sha256.Sum256(raw)
	candidate.EvidenceKey = hex.EncodeToString(sum[:])
	candidate.TargetDiscs = structure
	return candidate, nil
}

func localEvidenceCounts(c LocalReleaseCandidate) (equal, different int) {
	for _, field := range c.Fields {
		if field.State == "equal" {
			equal++
		} else if field.State == "different" {
			different++
		}
	}
	for _, track := range c.Tracks {
		if track.State == "position_equal" && track.Title == "equal" {
			equal++
		} else if track.State == "position_absent" || track.Title == "different" {
			different++
		}
	}
	return
}

func compareLocalStructure(ctx context.Context, db metadataQuerier, preview ArchiveTagPreview, candidate *LocalReleaseCandidate) ([]localDiscEvidence, error) {
	// 候选结构最多50碟/100轨；超限明确保留未知，不使用部分数据推断缺轨。
	discs, err := readDiscs(ctx, db, candidate.Release.ID, 0, 51)
	if err != nil {
		return nil, err
	}
	if len(discs) > 50 {
		candidate.StructureState = "over_limit"
		return nil, nil
	}
	structure := []localDiscEvidence{}
	positions := make(map[[2]int64][]ReleaseTrack)
	discCounts := make(map[int64]int)
	unknownTarget := false
	for _, disc := range discs {
		if disc.Number == nil {
			unknownTarget = true
		} else {
			discCounts[*disc.Number]++
		}
		tracks, err := readReleaseTracks(ctx, db, disc.ID, 0, 101)
		if err != nil {
			return nil, err
		}
		candidate.KnownTracks += len(tracks)
		if candidate.KnownTracks > 100 {
			candidate.KnownTracks = 0
			candidate.StructureState = "over_limit"
			return nil, nil
		}
		structure = append(structure, localDiscEvidence{Disc: disc, Tracks: tracks})
		for _, track := range tracks {
			if disc.Number == nil || track.Number == nil {
				unknownTarget = true
				continue
			}
			key := [2]int64{*disc.Number, *track.Number}
			positions[key] = append(positions[key], track)
		}
	}
	for _, source := range preview.Tracks {
		row := LocalTrackEvidence{Source: source.Source, Disc: source.Disc.Number, Track: source.Track.Number, State: "unknown", Title: "unknown", SourceTitle: source.Fields["TITLE"], Observed: source.Observation}
		if source.Duplicate {
			row.State = "ambiguous"
		} else if source.Disc.Number != nil && source.Track.Number != nil {
			tracks := positions[[2]int64{*source.Disc.Number, *source.Track.Number}]
			switch {
			case len(tracks) > 1 || discCounts[*source.Disc.Number] > 1:
				row.State = "ambiguous"
			case len(tracks) == 1:
				row.State = "position_equal"
				row.TrackID = &tracks[0].ID
				row.TargetTitle = tracks[0].Title
				row.Title = localField("TITLE", source.Fields["TITLE"], localOptional(tracks[0].Title)).State
				candidate.MatchedTracks++
			case !unknownTarget && candidate.KnownTracks > 0:
				row.State = "position_absent"
			}
		}
		candidate.Tracks = append(candidate.Tracks, row)
	}
	candidate.StructureState = "partial_or_unknown"
	if !unknownTarget && candidate.KnownTracks > 0 && candidate.MatchedTracks == candidate.KnownTracks && candidate.MatchedTracks == len(preview.Tracks) {
		candidate.StructureState = "positions_equal"
	}
	return structure, nil
}

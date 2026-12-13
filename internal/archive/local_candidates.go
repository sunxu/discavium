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

// LocalTrackAddition 是有限的已存在碟内缺轨建议；不创建碟、不覆盖已有资料。
type LocalTrackAddition struct {
	TagSource
	Track         ReleaseTrack `json:"track"`
	DeclaredTotal *int64       `json:"declared_total"`
}

// LocalActiveTrack 是目标曲目的当前活动关系摘要，不是另一个选源入口。
type LocalActiveTrack struct {
	TrackID        int64      `json:"track_id"`
	ReusableSource *TagSource `json:"reusable_source,omitempty"`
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
	Additions      []LocalTrackAddition `json:"additions,omitempty"`
	AdditionKey    string               `json:"addition_key,omitempty"`
	ActiveTracks   []LocalActiveTrack   `json:"active_tracks,omitempty"`
}

const maxLocalEvidenceBytes = 8 << 20

type LocalCandidatePreview struct {
	Query      string                  `json:"query"`
	Conditions *ReleaseQuery           `json:"conditions,omitempty"`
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
	return s.localReleaseCandidates(ctx, archiveID, sources, strings.TrimSpace(query), nil)
}

// LocalReleaseCandidatesQuery 仅扩展只读候选收窄，沿用同一证据及确认契约。
func (s *Store) LocalReleaseCandidatesQuery(ctx context.Context, archiveID int64, sources []TagSource, conditions ReleaseQuery) (LocalCandidatePreview, error) {
	return s.localReleaseCandidates(ctx, archiveID, sources, "", &conditions)
}

func (s *Store) localReleaseCandidates(ctx context.Context, archiveID int64, sources []TagSource, query string, conditions *ReleaseQuery) (LocalCandidatePreview, error) {
	out := LocalCandidatePreview{Query: query, Conditions: conditions, Candidates: []LocalReleaseCandidate{}}
	if conditions == nil && query == "" {
		return out, ErrInvalidReleaseData
	}
	if conditions != nil {
		q := *conditions
		q.Text, q.Title, q.Artist, q.Label = strings.TrimSpace(q.Text), strings.TrimSpace(q.Title), strings.TrimSpace(q.Artist), strings.TrimSpace(q.Label)
		if q == (ReleaseQuery{}) {
			return out, ErrInvalidReleaseData
		}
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
	var releases []Release
	if conditions == nil {
		releases, err = readSearchReleases(ctx, tx, query, 0, 51)
	} else {
		releases, err = readQueryReleases(ctx, tx, *conditions, 0, 51)
	}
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
	fields, credits, err := readLocalFieldEvidence(ctx, tx, preview.Fields, release)
	if err != nil {
		return candidate, err
	}
	candidate = LocalReleaseCandidate{Release: release, Fields: fields, Tracks: []LocalTrackEvidence{}}
	structure, err := compareLocalStructure(ctx, tx, preview, &candidate)
	if err != nil || candidate.StructureState == "over_limit" {
		return candidate, err
	}
	candidate.ActiveTracks, err = readLocalActiveTracks(ctx, tx, release.ID, preview.ArchiveID)
	if err != nil {
		return LocalReleaseCandidate{}, err
	}
	// 摘要只标识证据，不是授权或相似度；确认必须同事务重算。
	raw, err := json.Marshal(struct {
		Source    string              `json:"source"`
		Target    Release             `json:"target"`
		Credits   []ArtistCredit      `json:"credits"`
		Structure []localDiscEvidence `json:"structure"`
		Active    []LocalActiveTrack  `json:"active,omitempty"`
	}{sourceDigest, release, credits, structure, candidate.ActiveTracks})
	if err != nil {
		return candidate, err
	}
	sum := sha256.Sum256(raw)
	candidate.EvidenceKey = hex.EncodeToString(sum[:])
	candidate.TargetDiscs = structure
	if err = proposeLocalAdditions(ctx, tx, preview, &candidate); err != nil {
		return LocalReleaseCandidate{}, err
	}
	return candidate, nil
}

func readLocalFieldEvidence(ctx context.Context, tx *sql.Tx, fields map[string]TagField, release Release) ([]LocalFieldEvidence, []ArtistCredit, error) {
	credits, err := readCredits(ctx, tx, release.ID, "release", "release_artist_credit", "release_id")
	if err != nil {
		return nil, nil, err
	}
	names := []string{}
	for _, credit := range credits {
		names = append(names, credit.CreditedName)
	}
	return []LocalFieldEvidence{
		localField("ALBUM", fields["ALBUM"], []string{release.Title}),
		localField("ALBUMARTIST", fields["ALBUMARTIST"], names),
		localField("DATE", fields["DATE"], localOptional(release.Date)),
		localField("LABEL", fields["LABEL"], localOptional(release.Label)),
		localField("CATALOGNUMBER", fields["CATALOGNUMBER"], localOptional(release.CatalogNumber)),
	}, credits, nil
}

// 仅在已核查的有界发行结构内汇总活动关系。相同普通分轨的单一关系可重放，
// 其他档案、复合区间及多个活动关系不作为可选择的固定音源。
func readLocalActiveTracks(ctx context.Context, tx *sql.Tx, releaseID, archiveID int64) ([]LocalActiveTrack, error) {
	rows, err := tx.QueryContext(ctx, `SELECT l.track_id,count(*),min(ar.archive_id),min(l.archive_member_id),min(a.content_version_id),
 max(EXISTS(SELECT 1 FROM cue_confirmation_track c WHERE c.track_asset_link_id=l.id))
 FROM track_asset_link l JOIN audio_asset a ON a.id=l.asset_id
 JOIN archive_release_link ar ON ar.id=l.archive_release_link_id
 JOIN release_track t ON t.id=l.track_id JOIN disc d ON d.id=t.disc_id
 WHERE d.release_id=? AND l.ended_at IS NULL
 GROUP BY l.track_id ORDER BY l.track_id`, releaseID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []LocalActiveTrack
	for rows.Next() {
		var v LocalActiveTrack
		var count, owner int64
		var source TagSource
		var cue bool
		if err = rows.Scan(&v.TrackID, &count, &owner, &source.MemberID, &source.VersionID, &cue); err != nil {
			return nil, err
		}
		if count == 1 && owner == archiveID && !cue {
			v.ReusableSource = &source
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// 补齐证据独立于旧归属摘要，保持旧版待重试请求及历史兼容。
// 只对专辑标题一致、明确缺失的现有唯一碟内轨位提供建议。
func proposeLocalAdditions(ctx context.Context, tx *sql.Tx, preview ArchiveTagPreview, candidate *LocalReleaseCandidate) error {
	if candidate.EvidenceKey == "" || candidate.Fields[0].State != "equal" {
		return nil
	}
	totals := make(map[int64]*int64)
	for i, row := range candidate.Tracks {
		if row.State != "position_absent" || row.Disc == nil || row.Track == nil || row.Observed != "observed_unverified" || row.SourceTitle.State != "single" || !validReleaseText(row.SourceTitle.Values[0]) {
			continue
		}
		var discID int64
		for _, target := range candidate.TargetDiscs {
			if target.Disc.Number != nil && *target.Disc.Number == *row.Disc {
				if discID != 0 {
					discID = 0
					break
				}
				discID = target.Disc.ID
			}
		}
		if discID == 0 {
			continue
		}
		total, known := totals[discID]
		if !known {
			if err := tx.QueryRowContext(ctx, "SELECT track_total FROM disc WHERE id=?", discID).Scan(&total); err != nil {
				return err
			}
			totals[discID] = total
		}
		if total != nil && *row.Track > *total {
			continue
		}
		raw := preview.Tracks[i].Track.Raw.Values[0]
		title := row.SourceTitle.Values[0]
		candidate.Additions = append(candidate.Additions, LocalTrackAddition{
			TagSource:     row.Source,
			Track:         ReleaseTrack{DiscID: discID, Number: row.Track, RawNumber: &raw, Title: &title},
			DeclaredTotal: total,
		})
	}
	if len(candidate.Additions) == 0 || candidate.KnownTracks+len(candidate.Additions) > 100 {
		candidate.Additions = nil
		return nil
	}
	raw, err := json.Marshal(struct {
		Evidence  string               `json:"evidence"`
		Additions []LocalTrackAddition `json:"additions"`
	}{candidate.EvidenceKey, candidate.Additions})
	if err != nil {
		return err
	}
	sum := sha256.Sum256(raw)
	candidate.AdditionKey = hex.EncodeToString(sum[:])
	return nil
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

type localPositionSource struct {
	SampleRate   uint32
	TotalSamples uint64
	Disc, Track  *int64
	Duplicate    bool
	Title        TagField
	Observation  string
}

func compareLocalStructure(ctx context.Context, db metadataQuerier, preview ArchiveTagPreview, candidate *LocalReleaseCandidate) ([]localDiscEvidence, error) {
	sources := make([]localPositionSource, 0, len(preview.Tracks))
	for _, v := range preview.Tracks {
		sources = append(sources, localPositionSource{Disc: v.Disc.Number, Track: v.Track.Number, Duplicate: v.Duplicate, Title: v.Fields["TITLE"], Observation: v.Observation})
	}
	structure, err := compareLocalPositions(ctx, db, sources, candidate)
	if err != nil {
		return nil, err
	}
	for i := range candidate.Tracks {
		candidate.Tracks[i].Source = preview.Tracks[i].Source
	}
	return structure, nil
}

// 共用纯位置比较；登记成员身份仅由正式档案入口填入，未登记入口使用自己的真实来源类型。
func compareLocalPositions(ctx context.Context, db metadataQuerier, sources []localPositionSource, candidate *LocalReleaseCandidate) ([]localDiscEvidence, error) {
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
	for _, source := range sources {
		row := LocalTrackEvidence{Disc: source.Disc, Track: source.Track, State: "unknown", Title: "unknown", SourceTitle: source.Title, Observed: source.Observation}
		if source.Duplicate {
			row.State = "ambiguous"
		} else if source.Disc != nil && source.Track != nil {
			tracks := positions[[2]int64{*source.Disc, *source.Track}]
			switch {
			case len(tracks) > 1 || discCounts[*source.Disc] > 1:
				row.State = "ambiguous"
			case len(tracks) == 1:
				row.State = "position_equal"
				row.TrackID = &tracks[0].ID
				row.TargetTitle = tracks[0].Title
				row.Title = localField("TITLE", source.Title, localOptional(tracks[0].Title)).State
				candidate.MatchedTracks++
			case !unknownTarget && candidate.KnownTracks > 0:
				row.State = "position_absent"
			}
		}
		candidate.Tracks = append(candidate.Tracks, row)
	}
	candidate.StructureState = "partial_or_unknown"
	if !unknownTarget && candidate.KnownTracks > 0 && candidate.MatchedTracks == candidate.KnownTracks && candidate.MatchedTracks == len(sources) {
		candidate.StructureState = "positions_equal"
	}
	return structure, nil
}

package archive

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"

	"github.com/sunxu/discavium/internal/musicbrainz"
)

type UngroupedMusicBrainzSource struct {
	Source       UngroupedSource `json:"source"`
	Disc         *int64          `json:"disc"`
	Track        *int64          `json:"track"`
	Title        TagField        `json:"title"`
	Observed     string          `json:"observation_state"`
	SampleRate   uint32          `json:"sample_rate,omitempty"`
	TotalSamples uint64          `json:"total_samples,omitempty"`
}

type UngroupedMusicBrainzPreview struct {
	Import            MusicBrainzImportPreview     `json:"import"`
	ReviewKey         string                       `json:"review_key"`
	Sources           []UngroupedMusicBrainzSource `json:"sources"`
	EditionOptions    []MusicBrainzEditionOption   `json:"edition_options"`
	ExistingReleaseID *int64                       `json:"existing_release_id,omitempty"`
}

type ReviewedUngroupedMusicBrainzTrack struct {
	UngroupedSource
	TrackMBID string `json:"track_mbid"`
}

type ReviewedUngroupedMusicBrainz struct {
	ReleaseMBID   string                              `json:"release_mbid"`
	EvidenceKey   string                              `json:"evidence_key"`
	ReviewKey     string                              `json:"review_key"`
	Coverage      string                              `json:"coverage"`
	EditionFields []string                            `json:"edition_fields,omitempty"`
	Acknowledged  bool                                `json:"acknowledged,omitempty"`
	Unassociated  []UngroupedSource                   `json:"unassociated,omitempty"`
	Mappings      []ReviewedUngroupedMusicBrainzTrack `json:"mappings"`
}

// 外部详情由可信缓存提供，不接受客户端自报来源。未登记来源不分配正式成员。
func (s *Store) PreviewUngroupedMusicBrainz(ctx context.Context, sources []UngroupedSource, snapshot musicbrainz.SourceResult[musicbrainz.Release]) (UngroupedMusicBrainzPreview, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return UngroupedMusicBrainzPreview{}, err
	}
	defer tx.Rollback()
	input, err := readUngroupedLocalInput(ctx, tx, sources)
	if err != nil {
		return UngroupedMusicBrainzPreview{}, err
	}
	out, err := readUngroupedMusicBrainzPreview(ctx, tx, input, snapshot)
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}

func readUngroupedMusicBrainzPreview(ctx context.Context, tx *sql.Tx, input ungroupedLocalInput, snapshot musicbrainz.SourceResult[musicbrainz.Release]) (UngroupedMusicBrainzPreview, error) {
	var out UngroupedMusicBrainzPreview
	preview, err := BuildMusicBrainzImportPreview(snapshot)
	if err != nil {
		return out, err
	}
	out.Import = preview
	out.EditionOptions = musicBrainzEditionOptions(preview)
	var id int64
	err = tx.QueryRowContext(ctx, "SELECT release_id FROM external_identity WHERE namespace='musicbrainz' AND object_type='release' AND external_id=? AND ended_at IS NULL", preview.Source.ID).Scan(&id)
	if err == nil {
		out.ExistingReleaseID = &id
	} else if !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	out.Sources = make([]UngroupedMusicBrainzSource, 0, len(input.compared))
	for i, source := range input.compared {
		v := input.positions[i]
		out.Sources = append(out.Sources, UngroupedMusicBrainzSource{Source: source, Disc: v.Disc, Track: v.Track, Title: v.Title, Observed: v.Observation, SampleRate: v.SampleRate, TotalSamples: v.TotalSamples})
	}
	if out.ExistingReleaseID != nil {
		// 已有明确外部身份时，采用已有本地发行，不能再创建同一 MBID。
		return out, nil
	}
	// 同时绑定完整本地成员范围及外部详情摘要。
	raw, err := json.Marshal([2]string{input.digest, preview.EvidenceKey})
	if err != nil {
		return out, err
	}
	sum := sha256.Sum256(raw)
	out.ReviewKey = hex.EncodeToString(sum[:])
	return out, nil
}

func validateUngroupedMusicBrainz(ctx context.Context, tx *sql.Tx, sources []UngroupedSource, choice ReviewedUngroupedMusicBrainz, snapshot *musicbrainz.SourceResult[musicbrainz.Release]) (ungroupedLocalInput, error) {
	var out ungroupedLocalInput
	if len(choice.ReleaseMBID) != 36 || len(choice.ReviewKey) != 64 || len(choice.EvidenceKey) != 64 || len(choice.Mappings) > maxUngroupedLocalTracks || len(choice.Unassociated) > maxUngroupedLocalTracks ||
		(choice.Coverage != "unknown" && choice.Coverage != "partial" && choice.Coverage != "whole") {
		return out, ErrInvalidReleaseData
	}
	// 历史已提交请求由外层同键同载荷回执先行处理；新提交必须明确审核。
	if !choice.Acknowledged {
		return out, ErrInvalidReleaseData
	}
	if snapshot == nil {
		return out, ErrReleaseConflict
	}
	input, err := readUngroupedLocalInput(ctx, tx, sources)
	if err != nil {
		return out, err
	}
	preview, err := readUngroupedMusicBrainzPreview(ctx, tx, input, *snapshot)
	if err != nil {
		return out, err
	}
	if preview.ExistingReleaseID != nil || preview.ReviewKey != choice.ReviewKey || preview.Import.EvidenceKey != choice.EvidenceKey || preview.Import.Source.ID != choice.ReleaseMBID {
		return out, ErrReleaseConflict
	}
	eligible := make(map[UngroupedSource]bool)
	for _, v := range preview.Sources {
		if v.Observed != "observed_unverified" {
			return out, ErrReleaseConflict
		}
		eligible[v.Source] = true
	}
	targets := make(map[string]int)
	for _, medium := range preview.Import.Source.Media {
		for _, track := range medium.Tracks {
			targets[track.ID]++
		}
	}
	for _, mapping := range choice.Mappings {
		if !eligible[mapping.UngroupedSource] || targets[mapping.TrackMBID] != 1 {
			return out, ErrReleaseConflict
		}
		delete(eligible, mapping.UngroupedSource)
		delete(targets, mapping.TrackMBID)
	}
	// 每个可比较来源必须恰好出现于对应或明确不关联范围。
	for _, source := range choice.Unassociated {
		if !eligible[source] {
			return out, ErrReleaseConflict
		}
		delete(eligible, source)
	}
	if len(eligible) != 0 {
		return out, ErrReleaseConflict
	}
	return input, nil
}

// 在同一个外层事务中取得实际新发行和轨位，复用普通分轨归属及固定来源确认。
func confirmUngroupedMusicBrainzTx(ctx context.Context, tx *sql.Tx, created ArchiveCreationReceipt, input ungroupedLocalInput, choice ReviewedUngroupedMusicBrainz, snapshot *musicbrainz.SourceResult[musicbrainz.Release]) (MusicBrainzImportReceipt, LocalMatchReceipt, error) {
	var mb MusicBrainzImportReceipt
	var local LocalMatchReceipt
	_, _, _, err := readExternalConfirmation(ctx, tx, "musicbrainz", "import", created.RequestKey)
	if err == nil {
		return mb, local, ErrReleaseConflict
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return mb, local, err
	}
	mb, err = confirmMusicBrainzImportTx(ctx, tx, ReviewedMusicBrainzImport{RequestKey: created.RequestKey, ReleaseMBID: choice.ReleaseMBID, EvidenceKey: choice.EvidenceKey, EditionFields: explicitEditionFields(choice.EditionFields)}, snapshot)
	if err != nil {
		return mb, local, err
	}
	tracks := make(map[string]int64)
	for _, v := range mb.Identities {
		if v.ObjectType == "track" && v.Created {
			tracks[v.ExternalID] = v.LocalID
		}
	}
	match := ReviewedUngroupedMatch{ReleaseID: mb.Release.ID, Coverage: choice.Coverage}
	for _, mapping := range choice.Mappings {
		id := tracks[mapping.TrackMBID]
		if id <= 0 {
			return mb, local, ErrReleaseConflict
		}
		match.Mappings = append(match.Mappings, ReviewedUngroupedTrack{UngroupedSource: mapping.UngroupedSource, TrackID: id})
	}
	local, err = confirmUngroupedMatchTx(ctx, tx, created, input, match)
	return mb, local, err
}

package archive

import (
	"context"
	"database/sql"
)

// LocalFixedSourceReplacementRequest 只由发行详情替换入口使用。
// 普通识别确认不接受此授权。
type LocalFixedSourceReplacementRequest struct {
	Match        ReviewedLocalMatch `json:"match"`
	PreviewToken string             `json:"preview_token"`
	Acknowledged bool               `json:"acknowledged"`
}

type LocalFixedSourceRange struct {
	TrackID int64 `json:"track_id"`
	Start   int64 `json:"start_sample"`
	End     int64 `json:"end_sample"`
}

type LocalFixedSourceReplacementPreview struct {
	ArchiveID   int64                   `json:"archive_id"`
	ArchiveName string                  `json:"archive_name"`
	Release     Release                 `json:"release"`
	Previous    []FixedSourceState      `json:"previous"`
	Mappings    []ReviewedLocalTrack    `json:"mappings"`
	Evidence    LocalReleaseCandidate   `json:"evidence"`
	Token       string                  `json:"token"`
	NewRanges   []LocalFixedSourceRange `json:"new_ranges"`
}

type localReplacementAuthorization struct {
	PreviewToken string
	Acknowledged bool
}

func validLocalReplacementInput(input ReviewedLocalMatch) bool {
	if input.ReleaseID <= 0 || input.ExpectedArchiveLinkID == nil || *input.ExpectedArchiveLinkID <= 0 ||
		len(input.Sources) == 0 || len(input.Sources) > 50 || len(input.Mappings) == 0 || len(input.Mappings) > len(input.Sources) ||
		len(input.EvidenceKey) != 64 || len(input.Additions) != 0 || input.AdditionKey != "" {
		return false
	}
	sources := make(map[int64]int64)
	for _, source := range input.Sources {
		if source.MemberID <= 0 || source.VersionID <= 0 || sources[source.MemberID] != 0 {
			return false
		}
		sources[source.MemberID] = source.VersionID
	}
	tracks, members, versions := map[int64]bool{}, map[int64]bool{}, map[int64]bool{}
	for _, m := range input.Mappings {
		if m.TrackID <= 0 || m.MemberID <= 0 || m.VersionID <= 0 || sources[m.MemberID] != m.VersionID ||
			tracks[m.TrackID] || members[m.MemberID] || versions[m.VersionID] {
			return false
		}
		tracks[m.TrackID], members[m.MemberID], versions[m.VersionID] = true, true, true
	}
	return true
}

// readLocalFixedReplacementPreview 由预览和正式确认共用；后者使用同一写事务。
// 已确认归属不等同于可用音源；新版本及完整分轨范围仍由原写入合同重验。
func readLocalFixedReplacementPreview(ctx context.Context, tx *sql.Tx, archiveID int64, input ReviewedLocalMatch, candidate LocalReleaseCandidate) (LocalFixedSourceReplacementPreview, error) {
	var out LocalFixedSourceReplacementPreview
	if archiveID <= 0 || !validLocalReplacementInput(input) {
		return out, ErrInvalidReleaseData
	}
	if candidate.Release.ID != input.ReleaseID || candidate.EvidenceKey != input.EvidenceKey {
		return out, ErrReleaseConflict
	}
	var currentLink int64
	var coverage, name string
	err := tx.QueryRowContext(ctx, `SELECT ar.id,ar.coverage,g.name FROM archive_release_link ar
 JOIN archive g ON g.id=ar.archive_id WHERE ar.archive_id=? AND ar.release_id=? AND ar.ended_at IS NULL`,
		archiveID, input.ReleaseID).Scan(&currentLink, &coverage, &name)
	if err != nil {
		return out, err
	}
	if currentLink != *input.ExpectedArchiveLinkID || coverage != input.Coverage {
		return out, ErrReleaseConflict
	}
	ids := make([]int64, 0, len(input.Mappings))
	for _, m := range input.Mappings {
		ids = append(ids, m.TrackID)
	}
	old, err := readFixedSourceStates(ctx, tx, input.ReleaseID, ids)
	if err != nil {
		return out, err
	}
	selected := make(map[int64]FixedSourceState, len(old))
	for _, state := range old {
		selected[state.Track.ID] = state
	}
	ranges := make([]LocalFixedSourceRange, 0, len(input.Mappings))
	for _, m := range input.Mappings {
		state := selected[m.TrackID]
		if len(state.Parts) == 1 {
			p := state.Parts[0]
			if p.CUEConfirmation == nil && p.ArchiveLinkID == currentLink && p.MemberID == m.MemberID && p.VersionID == m.VersionID {
				return out, ErrReleaseConflict
			}
		}
		// 同一新来源不可覆盖未选择曲目；已选择旧关系将在同一事务整体结束。
		rows, err := tx.QueryContext(ctx, `SELECT l.track_id FROM track_asset_link l JOIN audio_asset a ON a.id=l.asset_id
 WHERE l.archive_release_link_id=? AND l.ended_at IS NULL AND (l.archive_member_id=? OR a.content_version_id=?) LIMIT 201`,
			currentLink, m.MemberID, m.VersionID)
		if err != nil {
			return out, err
		}
		count := 0
		for rows.Next() {
			var trackID int64
			if err = rows.Scan(&trackID); err != nil {
				rows.Close()
				return out, err
			}
			count++
			if _, ok := selected[trackID]; !ok || count > 200 {
				rows.Close()
				return out, ErrReleaseConflict
			}
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return out, err
		}
		v, err := readVersionDetail(ctx, tx, m.VersionID)
		if err != nil {
			return out, err
		}
		if v.Format != "flac" || v.ParseState != "metadata_parsed" || v.Metadata == nil ||
			v.Metadata.TotalSamples == 0 || v.Metadata.TotalSamples > uint64(1<<63-1) {
			return out, ErrReleaseConflict
		}
		ranges = append(ranges, LocalFixedSourceRange{TrackID: m.TrackID, Start: 0, End: int64(v.Metadata.TotalSamples)})
	}
	out = LocalFixedSourceReplacementPreview{ArchiveID: archiveID, ArchiveName: name, Release: candidate.Release,
		Previous: old, Mappings: input.Mappings, Evidence: candidate, NewRanges: ranges}
	// 请求键只用于确认幂等，不是预览内容；选中范围、新旧证据和归属均绑定。
	input.RequestKey = ""
	out.Token, err = fixedReplacementDigest(struct {
		Match ReviewedLocalMatch
		State LocalFixedSourceReplacementPreview
	}{input, out})
	return out, err
}

func (s *Store) PreviewLocalFixedSourceReplacement(ctx context.Context, archiveID int64, input ReviewedLocalMatch) (LocalFixedSourceReplacementPreview, error) {
	var out LocalFixedSourceReplacementPreview
	if archiveID <= 0 || !validLocalReplacementInput(input) {
		return out, ErrInvalidReleaseData
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	preview, err := readArchiveTagSuggestionsBounded(ctx, tx, archiveID, input.Sources, 50)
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
	digest, err := localSourceDigest(preview)
	if err != nil {
		return out, err
	}
	candidate, err := readLocalCandidate(ctx, tx, preview, digest, release)
	if err != nil {
		return out, err
	}
	out, err = readLocalFixedReplacementPreview(ctx, tx, archiveID, input, candidate)
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}

func (s *Store) ConfirmLocalFixedSourceReplacement(ctx context.Context, archiveID int64, input LocalFixedSourceReplacementRequest) (LocalMatchReceipt, error) {
	if !input.Acknowledged || len(input.PreviewToken) != 64 || !validLocalReplacementInput(input.Match) {
		return LocalMatchReceipt{}, ErrInvalidReleaseData
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return LocalMatchReceipt{}, err
	}
	defer tx.Rollback()
	out, err := confirmLocalMatchTxAuthorized(ctx, tx, archiveID, input.Match, 50,
		&localReplacementAuthorization{PreviewToken: input.PreviewToken, Acknowledged: input.Acknowledged})
	if err != nil {
		return LocalMatchReceipt{}, err
	}
	return out, tx.Commit()
}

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

// 外部候选仍是资料证据。选定碟号、CUE 采样及 Track MBID 都参与确认。
type UngroupedCUEMusicBrainzPreview struct {
	Import            MusicBrainzImportPreview   `json:"import"`
	PlanToken         string                     `json:"plan_token"`
	ReviewKey         string                     `json:"review_key"`
	Comparisons       []CUEExternalComparison    `json:"comparisons"`
	EditionOptions    []MusicBrainzEditionOption `json:"edition_options"`
	ExistingReleaseID *int64                     `json:"existing_release_id,omitempty"`
}

type ReviewedCUEMusicBrainzTrack struct {
	Number               int    `json:"number"`
	TrackMBID            string `json:"track_mbid"`
	ManualCorrespondence bool   `json:"manual_correspondence,omitempty"`
}

type ReviewedCUEMusicBrainz struct {
	ReleaseMBID    string                        `json:"release_mbid"`
	EvidenceKey    string                        `json:"evidence_key"`
	ReviewKey      string                        `json:"review_key"`
	EditionFields  []string                      `json:"edition_fields,omitempty"`
	MediumPosition int                           `json:"medium_position"`
	Mappings       []ReviewedCUEMusicBrainzTrack `json:"mappings"`
}

// 只接受服务端真实采样计划和可信缓存。公开 HTTP 入口负责重新获取两者。
func (s *Store) PreviewUngroupedCUEMusicBrainz(ctx context.Context, plan UngroupedCUEPlan, snapshot musicbrainz.SourceResult[musicbrainz.Release]) (UngroupedCUEMusicBrainzPreview, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return UngroupedCUEMusicBrainzPreview{}, err
	}
	defer tx.Rollback()
	out, err := readUngroupedCUEMusicBrainzPreview(ctx, tx, plan, snapshot)
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}

func readUngroupedCUEMusicBrainzPreview(ctx context.Context, tx *sql.Tx, plan UngroupedCUEPlan, snapshot musicbrainz.SourceResult[musicbrainz.Release]) (UngroupedCUEMusicBrainzPreview, error) {
	var out UngroupedCUEMusicBrainzPreview
	if plan.Request.TargetDiscID != 0 || plan.Target != nil || len(plan.Token) != 64 {
		return out, ErrInvalidReleaseData
	}
	p, err := BuildMusicBrainzImportPreview(snapshot)
	if err != nil {
		return out, err
	}
	out.Import, out.PlanToken = p, plan.Token
	out.EditionOptions = musicBrainzEditionOptions(p)
	var existing int64
	err = tx.QueryRowContext(ctx, "SELECT release_id FROM external_identity WHERE namespace='musicbrainz' AND object_type='release' AND external_id=? AND ended_at IS NULL", p.Source.ID).Scan(&existing)
	if err == nil {
		out.ExistingReleaseID = &existing
	} else if !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	proposal := CUERegistrationProposal{Preview: CUEPreview{Tracks: plan.Samples, Rate: plan.Rate}, Document: plan.Document}
	for _, medium := range p.Source.Media {
		if medium.Position == nil {
			return out, ErrInvalidReleaseData
		}
		cmp, err := compareCUEMusicBrainz(proposal, p.Source, *medium.Position)
		if err != nil {
			return out, err
		}
		cmp.PreviewToken, cmp.FetchedAt = plan.Token, p.FetchedAt
		out.Comparisons = append(out.Comparisons, cmp)
	}
	if out.ExistingReleaseID != nil {
		return out, nil
	}
	raw, err := json.Marshal([3]string{"ungrouped-cue-musicbrainz-v1", plan.Token, p.EvidenceKey})
	if err != nil {
		return out, err
	}
	sum := sha256.Sum256(raw)
	out.ReviewKey = hex.EncodeToString(sum[:])
	return out, nil
}

func validateCUEMusicBrainzChoice(ctx context.Context, tx *sql.Tx, plan UngroupedCUEPlan, choice ReviewedCUEMusicBrainz, snapshot *musicbrainz.SourceResult[musicbrainz.Release]) error {
	if len(choice.ReleaseMBID) != 36 || len(choice.EvidenceKey) != 64 || len(choice.ReviewKey) != 64 || choice.MediumPosition <= 0 || len(choice.Mappings) > 99 {
		return ErrInvalidReleaseData
	}
	if snapshot == nil {
		return ErrReleaseConflict
	}
	p, err := readUngroupedCUEMusicBrainzPreview(ctx, tx, plan, *snapshot)
	if err != nil {
		return err
	}
	if p.ExistingReleaseID != nil || p.ReviewKey != choice.ReviewKey || p.Import.EvidenceKey != choice.EvidenceKey || p.Import.Source.ID != choice.ReleaseMBID {
		return ErrReleaseConflict
	}
	var selected *CUEExternalComparison
	for i := range p.Comparisons {
		if p.Comparisons[i].MediumPosition != nil && *p.Comparisons[i].MediumPosition == choice.MediumPosition {
			selected = &p.Comparisons[i]
		}
	}
	if selected == nil {
		return ErrReleaseConflict
	}
	// 同位置仍使用原比较证据；人工跨位置必须属于明确选定碟的真实 Track ID，
	// 有唯一实际可确认采样，且目标与来源均不得重复。不得使用 Recording ID。
	allowed := make(map[int]string)
	for _, row := range selected.Rows {
		if row.CUENumber > 0 && row.Samples > 0 && row.PositionState == "position_equal" && row.ExternalID != "" {
			allowed[row.CUENumber] = row.ExternalID
		}
	}
	targets := make(map[string]int)
	for _, medium := range p.Import.Source.Media {
		if medium.Position == nil || *medium.Position != choice.MediumPosition {
			continue
		}
		for _, track := range medium.Tracks {
			if track.Position != nil && *track.Position > 0 && track.ID != "" {
				targets[track.ID]++
			}
		}
	}
	used, numbers := make(map[string]bool), make(map[int]bool)
	for _, m := range choice.Mappings {
		validSamples := 0
		for _, sample := range plan.Samples {
			if sample.Number == m.Number && sample.Confirmable && sample.Samples > 0 {
				validSamples++
			}
		}
		if m.Number < 1 || m.Number > 99 || validSamples != 1 || targets[m.TrackMBID] != 1 || used[m.TrackMBID] || numbers[m.Number] || (!m.ManualCorrespondence && allowed[m.Number] != m.TrackMBID) {
			return ErrReleaseConflict
		}
		used[m.TrackMBID], numbers[m.Number] = true, true
	}
	return nil
}

// 新资料与原子建档同事务；只在取得正式新碟及轨位 ID 后复用固定采样确认。
func (s *Store) adoptCUEMusicBrainzTx(ctx context.Context, tx *sql.Tx, created ArchiveCreationReceipt, choice ReviewedUngroupedCUE, work ungroupedCUEWork, snapshot *musicbrainz.SourceResult[musicbrainz.Release]) (MusicBrainzImportReceipt, CUEConfirmationReceipt, error) {
	var mb MusicBrainzImportReceipt
	var receipt CUEConfirmationReceipt
	external := choice.External
	if external == nil {
		return mb, receipt, ErrInvalidReleaseData
	}
	// 未登记证据已核查；在同一事务中核对外部快照，任何失败均回滚成员与档案。
	if err := validateCUEMusicBrainzChoice(ctx, tx, work.plan, *external, snapshot); err != nil {
		return mb, receipt, err
	}
	_, _, _, err := readExternalConfirmation(ctx, tx, "musicbrainz", "import", created.RequestKey)
	if err == nil {
		return mb, receipt, ErrReleaseConflict
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return mb, receipt, err
	}
	mb, err = confirmMusicBrainzImportTx(ctx, tx, ReviewedMusicBrainzImport{RequestKey: created.RequestKey, ReleaseMBID: external.ReleaseMBID, EvidenceKey: external.EvidenceKey, EditionFields: explicitEditionFields(external.EditionFields)}, snapshot)
	if err != nil {
		return mb, receipt, err
	}
	var discID int64
	for _, d := range mb.Discs {
		if d.Disc.Number != nil && *d.Disc.Number == int64(external.MediumPosition) {
			if discID != 0 {
				return mb, receipt, ErrReleaseConflict
			}
			discID = d.Disc.ID
		}
	}
	if discID <= 0 {
		return mb, receipt, ErrReleaseConflict
	}
	target, err := readCUETarget(ctx, tx, discID)
	if err != nil {
		return mb, receipt, err
	}
	identities := make(map[string]int64)
	for _, v := range mb.Identities {
		if v.ObjectType == "track" && v.Created {
			identities[v.ExternalID] = v.LocalID
		}
	}
	choice.Plan.TargetDiscID, choice.External = discID, nil
	choice.Mappings = nil
	for _, m := range external.Mappings {
		id := identities[m.TrackMBID]
		if id <= 0 {
			return mb, receipt, ErrReleaseConflict
		}
		choice.Mappings = append(choice.Mappings, CUETrackMapping{Number: m.Number, TrackID: id, ManualCorrespondence: m.ManualCorrespondence})
	}
	// 已核查真实未登记来源。此时才绑定新建的目标碟；正式凭据不含虚构 ID。
	work.frozen.target, work.proposal.Preview.Target = target, target
	if err := s.preflightCUEConfirmationTx(ctx, work.proposal.Preview, choice.Mappings, work.audio, tx); err != nil {
		return mb, receipt, err
	}
	receipt, err = s.confirmUngroupedCUETx(ctx, tx, created, choice, work)
	return mb, receipt, err
}

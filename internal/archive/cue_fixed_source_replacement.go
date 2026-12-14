package archive

import (
	"context"
	"database/sql"
	"reflect"
	"slices"
)

type CUEFixedSourceReplacementRequest struct {
	Review       ReviewedCUE `json:"review"`
	PreviewToken string      `json:"preview_token"`
	Acknowledged bool        `json:"acknowledged"`
}

type CUEFixedSourceReplacementPreview struct {
	Preview  CUEPreview         `json:"preview"`
	Previous []FixedSourceState `json:"previous"`
	Mappings []CUETrackMapping  `json:"mappings"`
	Token    string             `json:"token"`
}

type cueReplacementAuthorization struct {
	Token        string
	Acknowledged bool
}

func validCUEReplacementInput(input ReviewedCUE) bool {
	if input.ExpectedArchiveLinkID == nil || *input.ExpectedArchiveLinkID <= 0 ||
		!validCUERegistrationInput(input) || len(input.Mappings) == 0 ||
		len(input.Unassociated) != 0 || len(input.Preview.ExcludedAudio) != 0 ||
		input.Preview.ExpectedCUESHA256 != "" || len(input.Token) != 64 ||
		(input.Coverage != "unknown" && input.Coverage != "partial" && input.Coverage != "whole") {
		return false
	}
	numbers, tracks := map[int]bool{}, map[int64]bool{}
	for _, m := range input.Mappings {
		if m.Number < 1 || m.Number > 99 || m.TrackID <= 0 || numbers[m.Number] || tracks[m.TrackID] {
			return false
		}
		numbers[m.Number], tracks[m.TrackID] = true, true
	}
	return true
}

// 只在独立替换事务的校验/写入视图中将明确选择的旧轨位视为空闲。
// 原始预览与历史凭据不变；普通确认不能调用此授权入口。
func cueReplacementTarget(p CUEPreview, old []FixedSourceState) CUEPreview {
	target := *p.Target
	target.Tracks = slices.Clone(target.Tracks)
	for i := range target.Tracks {
		for _, v := range old {
			if target.Tracks[i].Track.ID == v.Track.ID {
				target.Tracks[i].ActiveLinks = 0
				break
			}
		}
	}
	p.Target = &target
	return p
}

func (s *Store) readCUEFixedReplacementPreview(ctx context.Context, tx *sql.Tx, input ReviewedCUE, p CUEPreview, audio []*verifiedObservation) (CUEFixedSourceReplacementPreview, CUEPreview, error) {
	var out CUEFixedSourceReplacementPreview
	if !validCUEReplacementInput(input) {
		return out, p, ErrInvalidReleaseData
	}
	if p.Target == nil || p.Target.Release.ID != input.ExpectedReleaseID || p.Token != input.Token {
		return out, p, ErrReleaseConflict
	}
	var link int64
	var coverage string
	if err := tx.QueryRowContext(ctx, "SELECT id,coverage FROM archive_release_link WHERE archive_id=? AND release_id=? AND ended_at IS NULL", input.Preview.ArchiveID, input.ExpectedReleaseID).Scan(&link, &coverage); err != nil {
		return out, p, err
	}
	if link != *input.ExpectedArchiveLinkID || coverage != input.Coverage {
		return out, p, ErrReleaseConflict
	}
	ids := make([]int64, 0, len(input.Mappings))
	for _, m := range input.Mappings {
		ids = append(ids, m.TrackID)
	}
	old, err := readFixedSourceStates(ctx, tx, input.ExpectedReleaseID, ids)
	if err != nil {
		return out, p, err
	}
	work := cueReplacementTarget(p, old)
	selected := map[int64]bool{}
	for _, v := range old {
		selected[v.Track.ID] = true
	}
	// 预览也拒绝新采样与未选轨位重叠；最终写入再次检查所有范围。
	for _, m := range input.Mappings {
		allowed := false
		for _, t := range work.Target.Tracks {
			if cueMappingTargetAllowed(t, m, work.Target.Disc.ID) {
				allowed = true
			}
		}
		if !allowed {
			return out, p, ErrReleaseConflict
		}
		var spans []CUETrackPreview
		for _, track := range p.Tracks {
			if track.Number == m.Number && track.Confirmable {
				spans = append(spans, track)
			}
		}
		if len(spans) != 1 {
			return out, p, ErrReleaseConflict
		}
		physical, ok := cuePhysicalSpans(spans[0], len(audio), s.virtualConfig.MaxHandles)
		if !ok {
			return out, p, ErrReleaseConflict
		}
		for _, part := range physical {
			binding := input.Preview.audioBindings()[part.Source]
			rows, err := tx.QueryContext(ctx, `SELECT l.track_id FROM track_asset_link l JOIN audio_asset a ON a.id=l.asset_id
 WHERE l.archive_release_link_id=? AND l.ended_at IS NULL AND a.content_version_id=? AND a.start_frame<? AND a.end_frame>?`, link, binding.VersionID, part.End, part.Start)
			if err != nil {
				return out, p, err
			}
			for rows.Next() {
				var trackID int64
				if err = rows.Scan(&trackID); err != nil {
					rows.Close()
					return out, p, err
				}
				if !selected[trackID] {
					rows.Close()
					return out, p, ErrReleaseConflict
				}
			}
			err = rows.Err()
			rows.Close()
			if err != nil {
				return out, p, err
			}
		}
	}
	out = CUEFixedSourceReplacementPreview{Preview: p, Previous: old, Mappings: input.Mappings}
	input.RequestKey = ""
	out.Token, err = fixedReplacementDigest(struct {
		Review ReviewedCUE
		State  CUEFixedSourceReplacementPreview
	}{input, out})
	return out, work, err
}

func (s *Store) PreviewCUEFixedSourceReplacement(ctx context.Context, input ReviewedCUE) (CUEFixedSourceReplacementPreview, error) {
	var out CUEFixedSourceReplacementPreview
	if !validCUEReplacementInput(input) {
		return out, ErrInvalidReleaseData
	}
	if err := ctx.Err(); err != nil {
		return out, err
	}
	select {
	case s.prepareSlot <- struct{}{}:
		defer func() { <-s.prepareSlot }()
	default:
		return out, ErrVirtualPreparationBusy
	}
	_, err := s.previewCUE(ctx, input.Preview, func(p CUEPreview, frozen cuePreviewSource, c *verifiedObservation, audio []*verifiedObservation) error {
		tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
		if err != nil {
			return err
		}
		defer tx.Rollback()
		now, err := readCUEPreviewSource(ctx, tx, input.Preview)
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(now, frozen) || !cueSourceStable(frozen, c, audio) {
			return ErrReleaseConflict
		}
		v, work, err := s.readCUEFixedReplacementPreview(ctx, tx, input, p, audio)
		if err != nil {
			return err
		}
		if err := s.preflightCUEConfirmationTx(ctx, work, input.Mappings, audio, tx); err != nil {
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		out = v
		return nil
	})
	return out, err
}

func (s *Store) ConfirmCUEFixedSourceReplacement(ctx context.Context, input CUEFixedSourceReplacementRequest) (CUEConfirmationReceipt, error) {
	return s.confirmCUEAuthorized(ctx, input.Review, &cueReplacementAuthorization{Token: input.PreviewToken, Acknowledged: input.Acknowledged})
}

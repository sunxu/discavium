package archive

import (
	"context"
	"database/sql"
	"encoding/hex"
	"errors"

	"github.com/sunxu/discavium/internal/cue"
	"github.com/sunxu/discavium/internal/flac"
)

// 试构建已选复合轨；使用已持有源句柄及现有预算，不保存输出。
func (s *Store) preflightCUEConfirmation(ctx context.Context, p CUEPreview, mappings []CUETrackMapping, audio []*verifiedObservation) error {
	return s.preflightCUEConfirmationTx(ctx, p, mappings, audio, nil)
}

func (s *Store) preflightCUEConfirmationTx(ctx context.Context, p CUEPreview, mappings []CUETrackMapping, audio []*verifiedObservation, tx *sql.Tx) error {
	var resources *virtualResources
	for _, mapping := range mappings {
		allowed := false
		for _, target := range p.Target.Tracks {
			if cueMappingTargetAllowed(target, mapping, p.Target.Disc.ID) {
				allowed = true
				break
			}
		}
		if !allowed {
			return ErrReleaseConflict
		}
		var track *CUETrackPreview
		for i := range p.Tracks {
			if p.Tracks[i].Number == mapping.Number {
				track = &p.Tracks[i]
				break
			}
		}
		if track == nil || !track.Confirmable {
			return ErrReleaseConflict
		}
		physical, ok := cuePhysicalSpans(*track, len(audio), s.virtualConfig.MaxHandles)
		if !ok {
			return ErrReleaseConflict
		}
		if len(p.SourceFormats) > 0 && p.SourceFormats[physical[0].Source] != "flac" {
			if err := preflightPCMTrack(ctx, p, *track, audio); err != nil {
				return err
			}
			continue
		}
		if len(physical) == 1 {
			continue
		}
		if resources == nil {
			resources = newVirtualResources(s.virtualConfig)
			select {
			case resources.builders <- struct{}{}:
				defer func() { <-resources.builders }()
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		if err := s.preflightCompositeTrack(ctx, resources, p, *track, mapping.TrackID, audio, len(physical), tx); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) preflightCompositeTrack(ctx context.Context, resources *virtualResources, p CUEPreview, track CUETrackPreview, trackID int64, audio []*verifiedObservation, count int, tx *sql.Tx) error {
	own := tx == nil
	if own {
		var err error
		tx, err = s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
		if err != nil {
			return err
		}
		defer tx.Rollback()
	}
	metadata, err := readEffectiveMetadataWithParents(ctx, tx, "track", trackID, nil)
	if err != nil {
		return err
	}
	cover, err := readCoverView(ctx, tx, "track", trackID)
	if err != nil {
		return err
	}
	load := s.loadVirtualCover
	if own {
		if err := tx.Commit(); err != nil {
			return err
		}
	} else {
		// 写事务持有新实体，封面也从同一事务读取；避免嵌套数据库连接。
		load = func(ctx context.Context, img *CoverImage) (*flac.FrontCover, error) {
			return loadVirtualCoverFrom(ctx, tx, img)
		}
	}
	comments, err := virtualComments(metadata)
	if err != nil {
		return err
	}
	entry := frozenVirtualTrack{file: VirtualFile{HeaderSize: 1}, cover: cover.Effective.Image}
	if entry.cover != nil {
		entry.file.HeaderSize += entry.cover.ByteLength
	}
	image, release, err := resources.reserveSourcesWithCover(ctx, entry, count, load)
	if err != nil {
		return err
	}
	defer release()
	evidence := append([]CUEAudioEvidence{{p.AudioPath, p.FrameEvidenceSHA256}}, p.AdditionalEvidence...)
	var sources []flac.IndexedSource
	var spans []cue.Span
	for _, span := range track.Spans {
		if span.Source >= 0 {
			obs := audio[span.Source]
			idx, drop, err := resources.acquireFrameIndex(ctx, obs)
			if err != nil {
				return err
			}
			defer drop()
			sum := idx.FrameEvidence()
			if hex.EncodeToString(sum[:]) != evidence[span.Source].FrameEvidenceSHA256 {
				return ErrReleaseConflict
			}
			span.Source = len(sources)
			sources = append(sources, flac.IndexedSource{Index: idx, Reader: obs.file})
		}
		spans = append(spans, span)
	}
	hint, err := flac.CompositeViewBudgetHint(sources, spans, comments, image)
	if errors.Is(err, flac.ErrSampleViewBudget) {
		return ErrVirtualResourceLimit
	}
	if err != nil {
		return err
	}
	view, drop, err := resources.buildReservedSampleView(ctx, sources, spans, comments, image, hint)
	if err != nil {
		return err
	}
	defer drop()
	if view.TotalSamples() != track.Samples {
		return ErrReleaseConflict
	}
	return nil
}

package archive

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"

	"github.com/sunxu/discavium/internal/cue"
	"github.com/sunxu/discavium/internal/flac"
)

// 快照只冻结必要的物理身份、结构摘要及采样区间，不复制历史收据和原始标签。
type frozenCompositePart struct {
	Ref          VirtualTrackSource
	Start, End   int64
	FrameSHA256  string
	Metadata     [32]byte
	observed     verifySource
	SourceFormat string `json:",omitempty"`
}

type frozenCompositeEvidence struct {
	ConfirmationID int64
	Number         int
	CUESHA256      string
	Encoding       cue.Encoding
	Parts          []frozenCompositePart
	Spans          []cue.Span
	observed       verifySource
}

func freezeComposite(e *virtualCompositeEvidence) (*frozenCompositeEvidence, error) {
	if e == nil {
		return nil, nil
	}
	out := &frozenCompositeEvidence{ConfirmationID: e.ConfirmationID, Number: e.Number, CUESHA256: e.CUESHA256, Encoding: e.Encoding, observed: e.observed, Spans: append([]cue.Span(nil), e.Spans...)}
	for _, p := range e.Parts {
		hash, err := detailMetadataHash(p.detail)
		if err != nil {
			return nil, err
		}
		part := frozenCompositePart{Ref: p.Ref, Start: p.Start, End: p.End, FrameSHA256: p.FrameSHA256, Metadata: hash, observed: p.observed}
		if p.detail.Format != "flac" {
			part.SourceFormat = p.detail.Format
		}
		out.Parts = append(out.Parts, part)
	}
	return out, nil
}

func compositeDependency(base []byte, e *virtualCompositeEvidence) ([]byte, error) {
	frozen, err := freezeComposite(e)
	if err != nil {
		return nil, err
	}
	var observations []any
	for _, part := range frozen.Parts {
		observations = append(observations, previewObservationToken(part.observed))
	}
	return json.Marshal(struct {
		Base         json.RawMessage
		Rule         int
		Evidence     *frozenCompositeEvidence
		CUE          any
		Observations []any
	}{base, 1, frozen, previewObservationToken(frozen.observed), observations})
}

func (s *Store) checkCompositeCUE(e *frozenCompositeEvidence) error {
	return s.checkVirtualCUE(&virtualCUEEvidence{CUESHA256: e.CUESHA256, observed: e.observed})
}

// 调用方已持有 builders 槽。先预留全部物理来源，再打开句柄和共享索引。
// 失败按反序回收全部已获得的资源，成功后可将所有权交给 VirtualTrack。
type compositeLease struct {
	observations []*verifiedObservation
	sources      []flac.IndexedSource
	cover        *flac.PreparedCover
	drops        []func()
}

func (l *compositeLease) stable() bool {
	for _, obs := range l.observations {
		if !virtualObservationStable(obs) {
			return false
		}
	}
	return len(l.observations) > 0
}

func (l *compositeLease) drop() {
	for i := len(l.drops) - 1; i >= 0; i-- {
		l.drops[i]()
	}
	l.drops = nil
}

func (l *compositeLease) close() {
	for _, obs := range l.observations {
		obs.close()
	}
	l.observations = nil
	l.drop()
}

func (s *Store) acquireComposite(ctx context.Context, resources *virtualResources, entry frozenVirtualTrack) (*compositeLease, error) {
	e := entry.composite
	if e == nil || len(e.Parts) == 0 || (len(e.Parts) == 1 && entry.file.HTOAConfirmationID == 0) {
		return nil, ErrReleaseConflict
	}
	cover, release, err := resources.reserveSources(ctx, s, entry, len(e.Parts))
	if err != nil {
		return nil, err
	}
	l := &compositeLease{cover: cover, drops: []func(){release}}
	keep := false
	defer func() {
		if !keep {
			l.close()
		}
	}()
	if err := s.checkCompositeCUE(e); err != nil {
		return nil, err
	}
	for _, part := range e.Parts {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		obs, err := s.openFixedObservation(part.observed)
		if err != nil {
			return nil, errVirtualSiteUnavailable
		}
		l.observations = append(l.observations, obs)
		m, err := flac.Parse(obs.file, obs.source.size)
		if err != nil {
			return nil, ErrReleaseConflict
		}
		hash, err := metadataHash(m)
		if err != nil || hash != part.Metadata {
			return nil, ErrReleaseConflict
		}
		idx, drop, err := resources.acquireFrameIndex(ctx, obs)
		if err != nil {
			return nil, err
		}
		l.drops = append(l.drops, drop)
		sum := idx.FrameEvidence()
		if hex.EncodeToString(sum[:]) != part.FrameSHA256 {
			return nil, ErrReleaseConflict
		}
		l.sources = append(l.sources, flac.IndexedSource{Index: idx, Reader: obs.file})
	}
	if !l.stable() {
		return nil, ErrReleaseConflict
	}
	keep = true
	return l, nil
}

func (l *compositeLease) build(ctx context.Context, resources *virtualResources, entry frozenVirtualTrack) (*flac.SampleView, error) {
	var hint int64
	var err error
	if len(l.sources) == 1 {
		hint, err = flac.SingleSourceViewBudgetHint(l.sources[0].Index, entry.composite.Spans, entry.comments, l.cover)
	} else {
		hint, err = flac.CompositeViewBudgetHint(l.sources, entry.composite.Spans, entry.comments, l.cover)
	}
	if errors.Is(err, flac.ErrSampleViewBudget) {
		return nil, ErrVirtualResourceLimit
	}
	if err != nil {
		return nil, err
	}
	view, drop, err := resources.buildReservedSampleView(ctx, l.sources, entry.composite.Spans, entry.comments, l.cover, hint)
	if err != nil {
		return nil, err
	}
	l.drops = append(l.drops, drop)
	return view, nil
}

func (s *Store) prepareCompositeAttribute(ctx context.Context, p virtualTrackPlan, resources *virtualResources, out VirtualAttributes, comments []string) (VirtualAttributes, error) {
	e, err := freezeComposite(p.composite)
	if err != nil {
		return out, err
	}
	entry := frozenVirtualTrack{file: VirtualFile{HeaderSize: 1}, cover: p.cover.Effective.Image, comments: comments, composite: e}
	if entry.cover != nil {
		entry.file.HeaderSize += entry.cover.ByteLength
	}
	select {
	case resources.builders <- struct{}{}:
		defer func() { <-resources.builders }()
	case <-ctx.Done():
		return out, ctx.Err()
	}
	l, err := s.acquireComposite(ctx, resources, entry)
	if err != nil {
		return out, err
	}
	defer l.close()
	if !out.Reused {
		view, err := l.build(ctx, resources, entry)
		if err != nil {
			return out, err
		}
		out.Layout = flac.ViewLayout{HeaderSize: view.HeaderSize(), Size: view.Size(), FrameOffset: p.detail.Metadata.FrameOffset, FrameBytes: view.Size() - view.HeaderSize()}
	}
	return s.commitVirtualAttribute(ctx, p, out, l.stable, func() error { return s.checkCompositeCUE(e) })
}

func (v *VirtualSnapshot) openComposite(ctx context.Context, entry frozenVirtualTrack) (*VirtualTrack, error) {
	l, err := v.store.acquireComposite(ctx, v.resources, entry)
	if err != nil {
		return nil, err
	}
	keep := false
	defer func() {
		if !keep {
			l.close()
		}
	}()
	view, err := l.build(ctx, v.resources, entry)
	if err != nil {
		return nil, err
	}
	if view.Size() != entry.file.Size || view.HeaderSize() != entry.file.HeaderSize || !l.stable() {
		return nil, ErrReleaseConflict
	}
	keep = true
	return &VirtualTrack{ref: entry.file.Source, observation: l.observations[0], additionalObservations: l.observations[1:], view: view, size: view.Size(), headerSize: view.HeaderSize(), release: l.drop}, nil
}

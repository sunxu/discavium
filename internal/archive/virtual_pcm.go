package archive

import (
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"reflect"

	"github.com/sunxu/discavium/internal/ape"
	"github.com/sunxu/discavium/internal/cue"
	"github.com/sunxu/discavium/internal/flac"
)

var (
	errPCMLayout  = errors.New("虚拟 WAV 采样布局不支持")
	errPCMDecoder = errors.New("APE 解码组件或读取不可用")
)

func pcmLayoutError(err error) error {
	if errors.Is(err, ape.ErrDecoder) {
		return fmt.Errorf("%w: %w", errPCMDecoder, err)
	}
	if errors.Is(err, ErrVirtualLayout) {
		return fmt.Errorf("%w: %w", errPCMLayout, err)
	}
	return err
}

// 只记录固定阶段和错误类别，不记录音乐路径、标题、原始错误文本或私有身份。
type pcmOpenStageError struct {
	stage string
	err   error
}

func (e *pcmOpenStageError) Error() string { return e.stage + ": " + e.err.Error() }
func (e *pcmOpenStageError) Unwrap() error { return e.err }
func pcmOpenStage(stage string, err error) error {
	var prior *pcmOpenStageError
	if errors.As(err, &prior) {
		return err
	}
	return &pcmOpenStageError{stage, err}
}
func logPCMOpenFailure(err error) {
	stage, kind := "unknown", "other"
	var detail *pcmOpenStageError
	if errors.As(err, &detail) {
		stage = detail.stage
	}
	switch {
	case errors.Is(err, context.Canceled):
		kind = "canceled"
	case errors.Is(err, context.DeadlineExceeded):
		kind = "timeout"
	case errors.Is(err, ErrVirtualResourceLimit):
		kind = "resource_limit"
	case errors.Is(err, ape.ErrDecoder):
		kind = "decoder"
	case errors.Is(err, ErrReleaseConflict):
		kind = "source_conflict"
	case errors.Is(err, errVirtualSiteUnavailable):
		kind = "site_unavailable"
	case errors.Is(err, ErrVirtualLayout):
		kind = "layout"
	case errors.Is(err, ErrContentConflict):
		kind = "content_conflict"
	}
	slog.Warn("虚拟 PCM 打开失败", "stage", stage, "kind", kind)
}
func (p virtualTrackPlan) isPCM() bool {
	return p.cue != nil && p.cue.SourceFormat != "" || p.composite != nil && p.composite.Parts[0].detail.Format != "flac"
}
func (f VirtualFile) isPCM() bool { return f.Format == "wav" && f.HeaderSize > 0 }

// 新格式复用原有快照观察、物理关系、授权及资源计数，而不是创建另一个音频库。
func pcmEntry(p virtualTrackPlan) (frozenVirtualTrack, error) {
	h, err := planMetadataHash(p)
	if err != nil {
		return frozenVirtualTrack{}, err
	}
	e, err := freezeComposite(p.composite)
	if err != nil {
		return frozenVirtualTrack{}, err
	}
	return frozenVirtualTrack{file: VirtualFile{Format: "wav", Source: p.ref, HeaderSize: 68}, observation: p.observed, metadataHash: h, cue: p.cue, composite: e}, nil
}

type pcmContainerWitness struct{ change, digest string }

func (r *virtualResources) verifyPCMContainer(ctx context.Context, obs *verifiedObservation, want string) error {
	change := frameChangeToken(obs.file)
	r.mu.Lock()
	prior := r.pcmWitnesses[obs.source]
	r.mu.Unlock()
	if change != "" && prior.change == change && prior.digest == want {
		obs.contentChange = change
		if !virtualObservationStable(obs) {
			return ErrReleaseConflict
		}
		return nil
	}
	digest, err := pcmCUEContainerDigest(ctx, obs)
	if err != nil {
		return err
	}
	if hex.EncodeToString(digest[:]) != want {
		return ErrReleaseConflict
	}
	if change != "" && obs.contentChange == change {
		r.mu.Lock()
		if len(r.pcmWitnesses) >= 64 {
			clear(r.pcmWitnesses)
		}
		if r.pcmWitnesses == nil {
			r.pcmWitnesses = make(map[verifySource]pcmContainerWitness)
		}
		r.pcmWitnesses[obs.source] = pcmContainerWitness{change, want}
		r.mu.Unlock()
	}
	return nil
}

type pcmSnapshotLease struct {
	observations []*verifiedObservation
	view         *pcmCueLease
	release      func()
}

func (l *pcmSnapshotLease) stable() bool {
	for _, o := range l.observations {
		if !virtualObservationStable(o) {
			return false
		}
	}
	return len(l.observations) > 0
}
func (l *pcmSnapshotLease) close() {
	if l.view != nil {
		l.view.Close()
	}
	for _, o := range l.observations {
		o.close()
	}
	if l.release != nil {
		l.release()
	}
}

func (s *Store) acquirePCM(ctx context.Context, resources *virtualResources, e frozenVirtualTrack) (*pcmSnapshotLease, error) {
	var parts []frozenCompositePart
	var spans []cue.Span
	if e.composite != nil {
		if err := s.checkCompositeCUE(e.composite); err != nil {
			return nil, pcmOpenStage("cue_evidence", err)
		}
		parts, spans = e.composite.Parts, e.composite.Spans
	} else if e.cue != nil {
		if err := s.checkVirtualCUE(e.cue); err != nil {
			return nil, pcmOpenStage("cue_evidence", err)
		}
		parts = []frozenCompositePart{{Ref: e.file.Source, Start: e.cue.Start, End: e.cue.End, FrameSHA256: e.cue.FrameSHA256, Metadata: e.metadataHash, observed: e.observation, SourceFormat: e.cue.SourceFormat}}
		spans = e.cue.Spans
		if len(spans) == 0 {
			spans = []cue.Span{{Source: 0, Start: e.cue.Start, End: e.cue.End}}
		}
	} else {
		return nil, ErrReleaseConflict
	}
	_, release, err := resources.reserveSources(ctx, s, e, len(parts))
	if err != nil {
		return nil, pcmOpenStage("resource_reservation", err)
	}
	l := &pcmSnapshotLease{release: release}
	keep := false
	defer func() {
		if !keep {
			l.close()
		}
	}()
	var sources []pcmCueSource
	for _, p := range parts {
		if p.SourceFormat != "wav" && p.SourceFormat != "ape" {
			return nil, ErrVirtualLayout
		}
		o, err := s.openFixedObservation(p.observed)
		if err != nil {
			return nil, pcmOpenStage("open_fixed_source", errVirtualSiteUnavailable)
		}
		l.observations = append(l.observations, o)
		raw, err := inspectAudio(o.file, p.observed.size, p.SourceFormat)
		a, ok := raw.(AudioMetadata)
		if err != nil || !ok {
			return nil, pcmOpenStage("inspect_container", ErrReleaseConflict)
		}
		h, err := rawMetadataHash(a)
		if err != nil || h != p.Metadata {
			return nil, pcmOpenStage("metadata_identity", ErrReleaseConflict)
		}
		if err := resources.verifyPCMContainer(ctx, o, p.FrameSHA256); err != nil {
			return nil, pcmOpenStage("container_digest", err)
		}
		sources = append(sources, pcmCueSource{o, VersionDetail{ID: p.Ref.VersionID, Size: p.observed.size, Format: p.SourceFormat, ParseState: "metadata_parsed", Audio: &a}})
	}
	l.view, err = buildPCMCUEView(ctx, sources, spans)
	if err != nil {
		return nil, pcmOpenStage("build_view", pcmLayoutError(err))
	}
	if !l.stable() {
		return nil, pcmOpenStage("final_source_stability", ErrReleaseConflict)
	}
	keep = true
	return l, nil
}
func (s *Store) preparePCMAttribute(ctx context.Context, p virtualTrackPlan, r *virtualResources, out VirtualAttributes) (VirtualAttributes, error) {
	e, err := pcmEntry(p)
	if err != nil {
		return out, err
	}
	select {
	case r.builders <- struct{}{}:
		defer func() { <-r.builders }()
	case <-ctx.Done():
		return out, ctx.Err()
	}
	l, err := s.acquirePCM(ctx, r, e)
	if err != nil {
		return out, err
	}
	defer l.close()
	out.Layout = flac.ViewLayout{HeaderSize: l.view.HeaderSize(), Size: l.view.Size(), FrameBytes: l.view.Size() - l.view.HeaderSize()}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	now, err := readVirtualTrackPlan(ctx, tx, p.ref.TrackID)
	if err != nil {
		return out, err
	}
	if !reflect.DeepEqual(now, p) || !l.stable() {
		return out, ErrReleaseConflict
	}
	if err := s.checkPCMEntryCUE(e); err != nil {
		return out, err
	}
	return out, tx.Commit()
}
func (s *Store) checkPCMEntryCUE(e frozenVirtualTrack) error {
	if e.composite != nil {
		return s.checkCompositeCUE(e.composite)
	}
	return s.checkVirtualCUE(e.cue)
}
func (s *Store) verifyPCMProjectionSite(ctx context.Context, r *virtualResources, e frozenVirtualTrack) error {
	l, err := s.acquirePCM(ctx, r, e)
	if err != nil {
		return err
	}
	defer l.close()
	if l.view.Size() != e.file.Size || l.view.HeaderSize() != e.file.HeaderSize || !l.stable() {
		return ErrReleaseConflict
	}
	return s.checkPCMEntryCUE(e)
}
func (v *VirtualSnapshot) openPCM(ctx context.Context, e frozenVirtualTrack) (*VirtualTrack, error) {
	l, err := v.store.acquirePCM(ctx, v.resources, e)
	if err != nil {
		logPCMOpenFailure(err)
		return nil, err
	}
	if l.view.Size() != e.file.Size || l.view.HeaderSize() != e.file.HeaderSize || !l.stable() {
		l.close()
		err := pcmOpenStage("frozen_view_match", ErrReleaseConflict)
		logPCMOpenFailure(err)
		return nil, err
	}
	return &VirtualTrack{ref: e.file.Source, observation: l.observations[0], additionalObservations: l.observations[1:], view: l.view, size: l.view.Size(), headerSize: l.view.HeaderSize(), beforeClose: l.view.Close, release: l.release}, nil
}
func (v *VirtualSnapshot) preparePCMHTOA(ctx context.Context, e *frozenVirtualTrack) error {
	select {
	case v.resources.builders <- struct{}{}:
		defer func() { <-v.resources.builders }()
	case <-ctx.Done():
		return ctx.Err()
	}
	// 预留可能采用 extensible 头的最大长度，不先伪造实际文件属性。
	e.file.HeaderSize = 68
	l, err := v.store.acquirePCM(ctx, v.resources, *e)
	if err != nil {
		return err
	}
	defer l.close()
	if !l.stable() {
		return ErrReleaseConflict
	}
	e.file.Size, e.file.HeaderSize = l.view.Size(), l.view.HeaderSize()
	return v.store.checkPCMEntryCUE(*e)
}

func preflightPCMTrack(ctx context.Context, p CUEPreview, t CUETrackPreview, audio []*verifiedObservation) error {
	if len(p.SourceFormats) != len(audio) {
		return ErrReleaseConflict
	}
	sources := make([]pcmCueSource, len(audio))
	for _, sp := range t.Spans {
		if sp.Source < 0 {
			continue
		}
		i := sp.Source
		if i >= len(audio) || audio[i] == nil {
			return ErrReleaseConflict
		}
		if sources[i].observation != nil {
			continue
		}
		obs := audio[i]
		raw, err := inspectAudio(obs.file, obs.source.size, p.SourceFormats[i])
		a, ok := raw.(AudioMetadata)
		if err != nil || !ok {
			return ErrReleaseConflict
		}
		sources[i] = pcmCueSource{obs, VersionDetail{Size: obs.source.size, Format: p.SourceFormats[i], ParseState: "metadata_parsed", Audio: &a}}
	}
	l, err := buildPCMCUEView(ctx, sources, t.Spans)
	if err != nil {
		return err
	}
	defer l.Close()
	// 验证真实解码而非仅 SDK 进程启动；全量 PCM 并不被物化。
	var b [1]byte
	if _, err := l.ReadAt(b[:], l.HeaderSize()); err != nil {
		return fmt.Errorf("%w: %v", ErrVirtualLayout, err)
	}
	// 末尾可能有 RIFF 对齐字节，额外读取最后实际采样。
	last := l.Size() - 2
	if last < l.HeaderSize() {
		last = l.HeaderSize()
	}
	if _, err := l.ReadAt(b[:], last); err != nil {
		return fmt.Errorf("%w: %v", ErrVirtualLayout, err)
	}
	return nil
}

package archive

import (
	"context"

	"github.com/sunxu/discavium/internal/flac"
)

// 仅绑定已通过完整帧校验的本机变化观察值，不是内容摘要，不代替实际 Open/ReadAt。
// 无可用可靠变化观察值时保留完整现场检查。
func (e *frozenVirtualTrack) captureFrameChanges(resources *virtualResources) {
	e.frameChanges = nil
	if e.file.isPCM() {
		return
	}
	if e.composite != nil {
		for _, part := range e.composite.Parts {
			token := resources.frameChangeWitness(part.observed)
			if token == "" {
				e.frameChanges = nil
				return
			}
			e.frameChanges = append(e.frameChanges, token)
		}
	} else if e.cue != nil {
		if token := resources.frameChangeWitness(e.observation); token != "" {
			e.frameChanges = []string{token}
		}
	}
}

func (s *Store) verifyFrameChangeWitness(ctx context.Context, resources *virtualResources, e frozenVirtualTrack) (bool, error) {
	if len(e.frameChanges) == 0 {
		return false, nil
	}
	type source struct {
		observation verifySource
		metadata    [32]byte
	}
	sources := []source{{e.observation, e.metadataHash}}
	if e.composite != nil {
		_, release, err := resources.reserveSources(ctx, s, e, len(e.composite.Parts))
		if err != nil {
			return false, err
		}
		defer release()
		sources = nil
		for _, p := range e.composite.Parts {
			sources = append(sources, source{p.observed, p.Metadata})
		}
	}
	if len(sources) != len(e.frameChanges) {
		return false, ErrReleaseConflict
	}
	// 不保留新音频或全库帧索引。逐源验证，保留全部源句柄直至最终复核。
	held := make([]*verifiedObservation, 0, len(sources))
	defer func() {
		for _, obs := range held {
			obs.close()
		}
	}()
	for i, p := range sources {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		obs, err := s.openFixedObservation(p.observation)
		if err != nil {
			return false, errVirtualSiteUnavailable
		}
		held = append(held, obs)
		if frameChangeToken(obs.file) != e.frameChanges[i] {
			// 观察变化或不可用：调用方执行既有完整核验，而不是猜测内容未变。
			return false, nil
		}
		m, err := flac.Parse(obs.file, p.observation.size)
		if err != nil {
			return false, ErrReleaseConflict
		}
		hash, err := metadataHash(m)
		if err != nil || hash != p.metadata {
			return false, ErrReleaseConflict
		}
	}
	if e.composite != nil {
		if err := s.checkCompositeCUE(e.composite); err != nil {
			return false, err
		}
	} else if err := s.checkVirtualCUE(e.cue); err != nil {
		return false, err
	}
	for i, obs := range held {
		if !virtualObservationStable(obs) || frameChangeToken(obs.file) != e.frameChanges[i] {
			return false, ErrReleaseConflict
		}
	}
	return true, nil
}

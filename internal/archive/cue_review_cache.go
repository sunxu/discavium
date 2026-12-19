package archive

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"sync"
	"time"

	"github.com/sunxu/discavium/internal/flac"
)

const cueReviewCacheLimit = 32
const cueReviewCacheTTL = 2 * time.Minute

// 仅持有已完成的帧摘要和身份观察值，不持有索引、PCM 或文件句柄。
// 一次完整的计划可供紧随的外部预览使用一次，正式确认不访问此缓存。
type cueReviewFrame struct {
	source    verifySource
	change    string
	digest    [32]byte
	samples   int64
	budget    int64
	algorithm int
}

type cueReviewWitness struct {
	request, cue [32]byte
	at           time.Time
	origin       int64
	frames       []cueReviewFrame
}

type cueReviewCache struct {
	mu      sync.Mutex
	entries map[string]cueReviewWitness
}

func cueReviewRequestHash(req UngroupedCUEPlanRequest) [32]byte {
	raw, _ := json.Marshal(req) // 仅固定结构、字符串、整数、布尔和切片。
	return sha256.Sum256(raw)
}

func (c *cueReviewCache) take(token string, request [32]byte, at time.Time) (cueReviewWitness, string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[token]
	delete(c.entries, token)
	if !ok {
		return cueReviewWitness{}, "missing_or_consumed"
	}
	if at.Sub(entry.at) > cueReviewCacheTTL {
		return cueReviewWitness{}, "expired"
	}
	if entry.request != request {
		return cueReviewWitness{}, "request_changed"
	}
	return entry, "candidate"
}

func (c *cueReviewCache) put(token string, entry cueReviewWitness) {
	if token == "" || len(entry.frames) == 0 {
		return
	}
	for _, f := range entry.frames {
		if f.change == "" {
			return
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = make(map[string]cueReviewWitness)
	}
	for k, v := range c.entries {
		if entry.at.Sub(v.at) > cueReviewCacheTTL {
			delete(c.entries, k)
		}
	}
	if _, exists := c.entries[token]; !exists && len(c.entries) >= cueReviewCacheLimit {
		var oldest string
		var at time.Time
		for k, v := range c.entries {
			if oldest == "" || v.at.Before(at) {
				oldest, at = k, v.at
			}
		}
		delete(c.entries, oldest)
	}
	c.entries[token] = entry
}

func (t *cueReviewTrace) frameEvidence(ctx context.Context, a *verifiedObservation, samples, budget int64) ([32]byte, error) {
	if t == nil {
		idx, err := flac.BuildFrameIndex(ctx, a.file, a.source.size, budget)
		if err != nil {
			return [32]byte{}, err
		}
		if idx.TotalSamples() != samples {
			return [32]byte{}, ErrReleaseConflict
		}
		return idx.FrameEvidence(), nil
	}
	start := time.Now()
	counter := &cueCountingReaderAt{ReaderAt: a.file}
	result := "built"
	change := ""
	if t.stage != "confirm" {
		change = frameChangeToken(a.file)
		if change == "" {
			result = "built_untrusted_change_observation"
		}
		if t.stage == "external_preview" {
			if t.priorReason != "candidate" {
				result = "built_" + t.priorReason
			} else if t.prior.cue != t.cueDigest {
				result = "built_cue_changed"
			} else {
				result = "built_source_changed"
				for _, f := range t.prior.frames {
					if f.source == a.source && f.change != "" && f.change == change && f.samples == samples && f.budget == budget && f.algorithm == flac.FrameIndexAlgorithmVersion {
						if err := ctx.Err(); err != nil {
							return [32]byte{}, err
						}
						if !virtualObservationStable(a) || frameChangeToken(a.file) != change {
							return [32]byte{}, ErrReleaseConflict
						}
						elapsed := time.Since(start)
						t.frames += elapsed
						t.reused++
						t.captured = append(t.captured, f)
						t.sources = append(t.sources, cueReviewSourceTrace{id: cueTraceID(a.source.key), elapsed: elapsed, result: "reused_verified_change_token"})
						return f.digest, nil
					}
				}
			}
		}
	}
	idx, err := flac.BuildFrameIndex(ctx, counter, a.source.size, budget)
	var digest [32]byte
	if err == nil {
		if idx.TotalSamples() != samples {
			err = ErrReleaseConflict
		} else {
			digest = idx.FrameEvidence()
		}
	}
	if err == nil && change != "" && (!virtualObservationStable(a) || frameChangeToken(a.file) != change) {
		err = ErrReleaseConflict
	}
	elapsed := time.Since(start)
	t.frames += elapsed
	t.attempts++
	t.bytes += counter.read
	if err == nil {
		t.builds++
		if t.stage != "confirm" {
			t.captured = append(t.captured, cueReviewFrame{a.source, change, digest, samples, budget, flac.FrameIndexAlgorithmVersion})
		}
	} else {
		result = "failed"
	}
	t.sources = append(t.sources, cueReviewSourceTrace{id: cueTraceID(a.source.key), bytes: counter.read, elapsed: elapsed, result: result})
	return digest, err
}

func (t *cueReviewTrace) stableFrames(audio []*verifiedObservation) bool {
	if t == nil || t.stage == "confirm" {
		return true
	}
	for _, f := range t.captured {
		found := false
		for _, a := range audio {
			if a == nil || f.source != a.source {
				continue
			}
			found = virtualObservationStable(a) && (f.change == "" || frameChangeToken(a.file) == f.change)
			break
		}
		if !found {
			return false
		}
	}
	return true
}

// 新格式使用完整容器摘要而不是 FLAC 帧索引。仅复用计划→外部预览的一次性证据，
// 正式确认始终重新读取；可靠变化观察不可用时不复用。
const pcmCUEEvidenceAlgorithm = -1

func (t *cueReviewTrace) pcmEvidence(ctx context.Context, a *verifiedObservation, samples int64) ([32]byte, error) {
	if t == nil {
		return pcmCUEContainerDigest(ctx, a)
	}
	start := time.Now()
	change := frameChangeToken(a.file)
	if t.stage == "external_preview" && t.priorReason == "candidate" && t.prior.cue == t.cueDigest && change != "" {
		for _, f := range t.prior.frames {
			if f.source == a.source && f.change == change && f.samples == samples && f.algorithm == pcmCUEEvidenceAlgorithm {
				if err := ctx.Err(); err != nil {
					return [32]byte{}, err
				}
				a.contentChange = change
				if !virtualObservationStable(a) {
					return [32]byte{}, ErrReleaseConflict
				}
				elapsed := time.Since(start)
				t.frames += elapsed
				t.reused++
				t.captured = append(t.captured, f)
				t.sources = append(t.sources, cueReviewSourceTrace{id: cueTraceID(a.source.key), elapsed: elapsed, result: "reused_verified_container_change_token"})
				return f.digest, nil
			}
		}
	}
	digest, err := pcmCUEContainerDigest(ctx, a)
	elapsed := time.Since(start)
	t.frames += elapsed
	t.attempts++
	result := "container_failed"
	var n int64
	if err == nil {
		n = a.source.size
		t.bytes += n
		t.builds++
		result = "container_verified"
		if t.stage != "confirm" {
			t.captured = append(t.captured, cueReviewFrame{a.source, a.contentChange, digest, samples, 0, pcmCUEEvidenceAlgorithm})
		}
	}
	t.sources = append(t.sources, cueReviewSourceTrace{id: cueTraceID(a.source.key), bytes: n, elapsed: elapsed, result: result})
	return digest, err
}

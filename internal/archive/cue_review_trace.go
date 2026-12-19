package archive

import (
	"crypto/sha256"
	"fmt"
	"io"
	"log/slog"
	"time"
)

// 对同一采样计划的脱敏性能观察。不参与业务令牌、持久化或确认授权。
type cueReviewTrace struct {
	start                             time.Time
	stage                             string
	authorize, parse, frames, mapping time.Duration
	attempts, builds, reused          int
	bytes                             int64
	sources                           []cueReviewSourceTrace
	prior                             cueReviewWitness
	priorReason, expected             string
	cueDigest                         [32]byte
	captured                          []cueReviewFrame
}

type cueReviewSourceTrace struct {
	id      string
	bytes   int64
	elapsed time.Duration
	result  string
}

type cueCountingReaderAt struct {
	io.ReaderAt
	read int64
}

func (r *cueCountingReaderAt) ReadAt(p []byte, off int64) (int, error) {
	n, err := r.ReaderAt.ReadAt(p, off)
	r.read += int64(n)
	return n, err
}

func cueTraceID(v string) string {
	if v == "" {
		return "unsealed"
	}
	h := sha256.Sum256([]byte(v))
	return fmt.Sprintf("%x", h[:8])
}

func (t *cueReviewTrace) report(token string, err error) {
	if t.expected != "" {
		token = t.expected
	}
	total := time.Since(t.start)
	remaining := max(0, total-t.authorize-t.parse-t.frames-t.mapping)
	result := "ok"
	if err != nil {
		result = "failed"
	}
	// 不写入原始路径、文件名、标签、CUE 内容、令牌或错误详情。
	for _, f := range t.sources {
		slog.Info("CUE 审核来源", "review", cueTraceID(token), "stage", t.stage, "attempt", t.start.UnixNano(), "source", f.id, "result", f.result, "scan_bytes", f.bytes, "frame_ms", float64(f.elapsed.Microseconds())/1000)
	}
	slog.Info("CUE 审核阶段", "review", cueTraceID(token), "stage", t.stage, "attempt", t.start.UnixNano(), "prior_attempt", t.prior.origin, "result", result,
		"attempts", t.attempts, "builds", t.builds, "reused", t.reused, "scan_bytes", t.bytes,
		"source_ms", float64(t.authorize.Microseconds())/1000, "cue_ms", float64(t.parse.Microseconds())/1000,
		"frame_ms", float64(t.frames.Microseconds())/1000, "mapping_ms", float64(t.mapping.Microseconds())/1000,
		"other_ms", float64(remaining.Microseconds())/1000, "total_ms", float64(total.Microseconds())/1000)
}

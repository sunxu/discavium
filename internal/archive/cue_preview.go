package archive

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"reflect"
	"strings"
	"time"

	"github.com/sunxu/discavium/internal/cue"
	"github.com/sunxu/discavium/internal/flac"
)

const cuePreviewRuleVersion = 4
const cuePreviewMaxBytes = 1 << 20

var ErrCUEPlan = errors.New("CUE 解析或采样规划失败")

// CUEBinding 必须由调用者明确选择现有档案成员、当前登记位置和固定版本。
type CUEBinding struct {
	MemberID   int64 `json:"member_id"`
	LocationID int64 `json:"location_id"`
	VersionID  int64 `json:"version_id"`
}

type CUEPreviewRequest struct {
	TargetDiscID int64      `json:"target_disc_id,omitempty"`
	ArchiveID    int64      `json:"archive_id"`
	CUE          CUEBinding `json:"cue"`
	Audio        CUEBinding `json:"audio"`
	// Audio 为第一个明确绑定的来源；AdditionalAudio 仅追加其余来源，旧请求保持兼容。
	AdditionalAudio []CUEBinding `json:"additional_audio,omitempty"`
	Mode            cue.GapMode  `json:"mode"`
	Encoding        cue.Encoding `json:"encoding,omitempty"`
	ShowShortHTOA   bool         `json:"show_short_htoa"`
	// Partial plans explicitly exclude FILE indexes. Their stored metadata is used
	// for geometry only; no physical verification or frame digest is claimed.
	ExcludedAudio     []int  `json:"excluded_audio,omitempty"`
	ExpectedCUESHA256 string `json:"expected_cue_sha256,omitempty"`
	ReboundFiles      []int  `json:"rebound_files,omitempty"`
}

type CUETrackPreview struct {
	Number      int        `json:"number"`
	Spans       []cue.Span `json:"spans"`
	Samples     int64      `json:"samples"`
	Confirmable bool       `json:"confirmable"`
	Reason      string     `json:"reason,omitempty"`
}

// 仅接受一个真实物理区间，声明静音始终保留在收据中而不创建虚假资产。
// 复合关系使用下方组内物理区间核查。
func cuePhysicalSpan(track CUETrackPreview) (cue.Span, bool) {
	var physical cue.Span
	var total int64
	found := false
	for _, span := range track.Spans {
		if span.Start < 0 || span.End <= span.Start || span.End-span.Start >= 1<<36-total {
			return cue.Span{}, false
		}
		total += span.End - span.Start
		switch {
		case span.Source == -1:
			if span.Start != 0 {
				return cue.Span{}, false
			}
		case span.Source >= 0 && !found:
			physical, found = span, true
		default:
			return cue.Span{}, false
		}
	}
	return physical, found && total == track.Samples && flac.SinglePhysicalSilenceSupported(track.Spans)
}

// 物理区间按输出顺序保留；声明静音不创建 AudioAsset。
func cuePhysicalSpans(track CUETrackPreview, sources, maxPhysical int) ([]cue.Span, bool) {
	if span, ok := cuePhysicalSpan(track); ok {
		if span.Source >= sources || maxPhysical < 1 {
			return nil, false
		}
		return []cue.Span{span}, true
	}
	if !flac.CompositeSpansSupported(track.Spans, sources) {
		return nil, false
	}
	var physical []cue.Span
	var total int64
	for _, span := range track.Spans {
		total += span.End - span.Start
		if span.Source >= 0 {
			physical = append(physical, span)
		}
	}
	return physical, len(physical) <= maxPhysical && total == track.Samples
}

type CUEAudioEvidence struct {
	Path                string `json:"path"`
	FrameEvidenceSHA256 string `json:"frame_evidence_sha256"`
}

type CUEPreview struct {
	Target              *CUETarget         `json:"target,omitempty"`
	Request             CUEPreviewRequest  `json:"request"`
	DecodedEncoding     cue.Encoding       `json:"decoded_encoding"`
	CUEPath             string             `json:"cue_path"`
	AudioPath           string             `json:"audio_path"`
	CUESHA256           string             `json:"cue_sha256"`
	FrameEvidenceSHA256 string             `json:"frame_evidence_sha256"`
	AdditionalEvidence  []CUEAudioEvidence `json:"additional_evidence,omitempty"`
	Rate                int                `json:"rate"`
	Bits                int                `json:"bits"`
	Tracks              []CUETrackPreview  `json:"tracks"`
	Hidden              []cue.Span         `json:"hidden"`
	Indexes             [][]cue.Index      `json:"indexes"`
	Token               string             `json:"token"`
}

type cuePreviewSource struct {
	target     *CUETarget
	cue, audio verifySource
	detail     VersionDetail
	additional []cueAudioSource
	excluded   []int
}

type cueAudioSource struct {
	observed verifySource
	detail   VersionDetail
}

func (req CUEPreviewRequest) audioBindings() []CUEBinding {
	return append([]CUEBinding{req.Audio}, req.AdditionalAudio...)
}

func (f cuePreviewSource) audioSources() []cueAudioSource {
	return append([]cueAudioSource{{f.audio, f.detail}}, f.additional...)
}

// Empty exclusions preserve the original full-source contract. A partial plan
// must retain at least one source, use canonical unique indexes, and pin the
// previously reviewed CUE bytes. Exclusion never authorizes a replacement FILE.
func validCUEExclusions(excluded []int, sources int, expected string) bool {
	if len(excluded) == 0 {
		return expected == ""
	}
	if len(excluded) >= sources || !validCUEDigest(expected) {
		return false
	}
	prior := -1
	for _, i := range excluded {
		if i <= prior || i >= sources {
			return false
		}
		prior = i
	}
	return true
}
func cueExcluded(excluded []int, index int) bool {
	for _, i := range excluded {
		if i == index {
			return true
		}
	}
	return false
}

func cueSourceStable(f cuePreviewSource, c *verifiedObservation, audio []*verifiedObservation) bool {
	if c == nil || c.source != f.cue || !virtualObservationStable(c) {
		return false
	}
	sources := f.audioSources()
	if len(audio) != len(sources) {
		return false
	}
	for i, a := range audio {
		if cueExcluded(f.excluded, i) {
			if a != nil {
				return false
			}
			continue
		}
		if a == nil || a.source != sources[i].observed || !virtualObservationStable(a) {
			return false
		}
	}
	return true
}

// readCUEBoundSource 是资料检查与采样预览共用的固定成员、版本、位置授权门槛。
func readCUEBoundSource(ctx context.Context, tx *sql.Tx, archiveID int64, b CUEBinding) (verifySource, error) {
	if archiveID <= 0 || b.MemberID <= 0 || b.LocationID <= 0 || b.VersionID <= 0 {
		return verifySource{}, ErrInvalidReleaseData
	}
	var allowed bool
	q := `SELECT EXISTS(SELECT 1 FROM archive_member m JOIN content_version v ON v.original_file_id=m.original_file_id
 WHERE m.archive_id=? AND m.id=? AND v.id=? AND m.ended_at IS NULL AND NOT ` + versionConflicted("v.id") + ")"
	if err := tx.QueryRowContext(ctx, q, archiveID, b.MemberID, b.VersionID).Scan(&allowed); err != nil {
		return verifySource{}, err
	}
	if !allowed {
		return verifySource{}, ErrReleaseConflict
	}
	observed, err := readVerifySource(tx.QueryRowContext(ctx, verifyQuery, b.LocationID))
	if err != nil || observed.version != b.VersionID {
		return verifySource{}, ErrReleaseConflict
	}
	return observed, nil
}

func readCUEPreviewSource(ctx context.Context, tx *sql.Tx, req CUEPreviewRequest) (cuePreviewSource, error) {
	return readCUEPreviewSourceMode(ctx, tx, req, false)
}

// Only virtual consumption of a persisted partial receipt may omit authorization
// lookup of the excluded (non-output) sources. All preview and confirmation paths
// still revalidate every declared binding. Indexes remain identical to the receipt.
func readCUEPreviewSourceMode(ctx context.Context, tx *sql.Tx, req CUEPreviewRequest, virtual bool) (cuePreviewSource, error) {
	var out cuePreviewSource
	if req.ArchiveID <= 0 || len(req.AdditionalAudio) > 98 || req.Mode < cue.AppendGap || req.Mode > cue.OmitGap || !validCUEExclusions(req.ExcludedAudio, len(req.audioBindings()), req.ExpectedCUESHA256) {
		return out, ErrInvalidReleaseData
	}
	out.excluded = append([]int(nil), req.ExcludedAudio...)
	members, locations, versions := map[int64]bool{}, map[int64]bool{}, map[int64]bool{}
	for i, b := range append([]CUEBinding{req.CUE}, req.audioBindings()...) {
		if b.MemberID <= 0 || b.LocationID <= 0 || b.VersionID <= 0 || members[b.MemberID] || locations[b.LocationID] || versions[b.VersionID] {
			return out, ErrInvalidReleaseData
		}
		members[b.MemberID], locations[b.LocationID], versions[b.VersionID] = true, true, true
		if virtual && i > 0 && cueExcluded(req.ExcludedAudio, i-1) {
			if i > 1 {
				out.additional = append(out.additional, cueAudioSource{})
			}
			continue
		}
		observed, err := readCUEBoundSource(ctx, tx, req.ArchiveID, b)
		if err != nil {
			return out, err
		}
		if i == 0 {
			out.cue = observed
			if !strings.EqualFold(path.Ext(observed.path), ".cue") || observed.size <= 0 || observed.size > cuePreviewMaxBytes {
				return out, ErrInvalidReleaseData
			}
			continue
		}
		if out.cue.storage != observed.storage || out.cue.root != observed.root || out.cue.rootKey != observed.rootKey || path.Dir(out.cue.path) != path.Dir(observed.path) {
			return out, fmt.Errorf("%w: CUE 仅支持同授权目录内明确绑定的 FILE", ErrInvalidReleaseData)
		}
		detail, err := readVersionDetail(ctx, tx, b.VersionID)
		if err != nil {
			return out, err
		}
		if detail.Format != "flac" || detail.ParseState != "metadata_parsed" || detail.Metadata == nil || detail.Size != observed.size || detail.Metadata.TotalSamples == 0 {
			return out, ErrInvalidReleaseData
		}
		if i == 1 {
			out.audio, out.detail = observed, detail
		} else {
			out.additional = append(out.additional, cueAudioSource{observed, detail})
		}
	}
	if req.TargetDiscID != 0 {
		var err error
		out.target, err = readCUETarget(ctx, tx, req.TargetDiscID)
		if err != nil {
			return cuePreviewSource{}, err
		}
	}
	return out, nil
}

func (s *Store) cuePreviewSource(ctx context.Context, req CUEPreviewRequest) (cuePreviewSource, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return cuePreviewSource{}, err
	}
	defer tx.Rollback()
	out, err := readCUEPreviewSource(ctx, tx, req)
	if err != nil {
		return cuePreviewSource{}, err
	}
	return out, tx.Commit()
}

func previewObservationToken(x verifySource) any {
	// 无变化的重新扫描不改变版本证据；固定身份、路径、版本及实际内容均参与令牌。
	return struct {
		IDs   [5]int64
		Paths [4]string
	}{[5]int64{x.storage, x.binding, x.version, x.size, x.mtime}, [4]string{x.root, x.rootKey, x.path, x.key}}
}

// PreviewCUE 只读已登记源与 CUE，返回可重新计算的证据令牌，不创建任何资产或关系。
// 同目录明确绑定多 FILE；一个或多个有限物理区间及声明静音可确认。
func (s *Store) PreviewCUE(ctx context.Context, req CUEPreviewRequest) (CUEPreview, error) {
	if len(req.ExcludedAudio) > 0 || req.ExpectedCUESHA256 != "" {
		return CUEPreview{}, ErrInvalidReleaseData
	}
	if err := ctx.Err(); err != nil {
		return CUEPreview{}, err
	}
	select {
	case s.prepareSlot <- struct{}{}:
		defer func() { <-s.prepareSlot }()
	default:
		return CUEPreview{}, ErrVirtualPreparationBusy
	}
	return s.previewCUE(ctx, req, nil)
}

func (s *Store) previewCUE(ctx context.Context, req CUEPreviewRequest, apply func(CUEPreview, cuePreviewSource, *verifiedObservation, []*verifiedObservation) error) (CUEPreview, error) {
	return s.previewCUEWithSource(ctx, req, func(ctx context.Context) (cuePreviewSource, error) {
		return s.cuePreviewSource(ctx, req)
	}, func(p CUEPreview, frozen cuePreviewSource, c *verifiedObservation, audio []*verifiedObservation) error {
		if err := validateRegisteredCUERebind(ctx, s.db, req, p.CUESHA256); err != nil {
			return err
		}
		if apply != nil {
			return apply(p, frozen, c, audio)
		}
		return nil
	})
}

// 共享真实文件句柄、帧索引、采样规划及重复核查。来源授权由调用方提供；
// 正式成员预览的请求及历史令牌算法保持不变。
func (s *Store) previewCUEWithSource(ctx context.Context, req CUEPreviewRequest, read func(context.Context) (cuePreviewSource, error), apply func(CUEPreview, cuePreviewSource, *verifiedObservation, []*verifiedObservation) error, traces ...*cueReviewTrace) (CUEPreview, error) {
	var trace *cueReviewTrace
	if len(traces) > 0 {
		trace = traces[0]
	}
	started := time.Now()
	frozen, err := read(ctx)
	if err != nil {
		return CUEPreview{}, err
	}
	c, err := s.openVerifiedObservation(ctx, req.CUE.LocationID)
	if err != nil {
		return CUEPreview{}, ErrVirtualSourceUnavailable
	}
	defer c.close()
	audio := make([]*verifiedObservation, 0, 1+len(req.AdditionalAudio))
	defer func() {
		for _, a := range audio {
			if a != nil {
				a.close()
			}
		}
	}()
	for i, binding := range req.audioBindings() {
		if cueExcluded(frozen.excluded, i) {
			audio = append(audio, nil)
			continue
		}
		a, err := s.openVerifiedObservation(ctx, binding.LocationID)
		if err != nil {
			return CUEPreview{}, ErrVirtualSourceUnavailable
		}
		audio = append(audio, a)
	}
	if !cueSourceStable(frozen, c, audio) {
		return CUEPreview{}, ErrReleaseConflict
	}
	if trace != nil {
		trace.authorize += time.Since(started)
	}
	started = time.Now()
	data, err := io.ReadAll(io.NewSectionReader(c.file, 0, frozen.cue.size))
	if err != nil {
		return CUEPreview{}, err
	}
	if int64(len(data)) != frozen.cue.size {
		return CUEPreview{}, ErrReleaseConflict
	}
	sources := frozen.audioSources()
	specs := make([]cue.Source, 0, len(sources))
	metadata := make([]flac.Metadata, 0, len(sources))
	observations := make([]any, 0, len(sources))
	for i, a := range audio {
		f := sources[i]
		m := *f.detail.Metadata
		if a != nil {
			actual, err := flac.Parse(a.file, f.observed.size)
			if err != nil {
				return CUEPreview{}, err
			}
			if !reflect.DeepEqual(actual, m) {
				return CUEPreview{}, ErrReleaseConflict
			}
			m = actual
		}
		metadata = append(metadata, m)
		observations = append(observations, previewObservationToken(f.observed))
		specs = append(specs, cue.Source{Name: path.Base(f.observed.path), Samples: int64(m.TotalSamples), Rate: int(m.SampleRate), Bits: int(m.BitsPerSample), Channels: int(m.Channels)})
	}
	plan, actualEncoding, err := cue.DecodePlan(data, req.Encoding, specs, req.Mode, req.ShowShortHTOA)
	if err != nil {
		if errors.Is(err, cue.ErrEncoding) || errors.Is(err, cue.ErrEncodingAmbiguous) {
			return CUEPreview{}, err
		}
		return CUEPreview{}, fmt.Errorf("%w: %v", ErrCUEPlan, err)
	}
	if trace != nil {
		trace.parse += time.Since(started)
	}
	// 逐源验证并释放索引，不同时持有多份完整索引。
	budget := int64(s.virtualConfig.HeaderMiB) << 20
	evidence := make([]CUEAudioEvidence, 0, len(sources))
	for i, a := range audio {
		if a == nil {
			evidence = append(evidence, CUEAudioEvidence{Path: sources[i].observed.path})
			continue
		}
		started = time.Now()
		counter := &cueCountingReaderAt{ReaderAt: a.file}
		idx, err := flac.BuildFrameIndex(ctx, counter, sources[i].observed.size, budget)
		if trace != nil {
			elapsed := time.Since(started)
			trace.frames += elapsed
			trace.attempts++
			trace.bytes += counter.read
			result := "failed"
			if err == nil {
				trace.builds++
				result = "built"
			}
			trace.sources = append(trace.sources, cueReviewSourceTrace{id: cueTraceID(a.source.key), bytes: counter.read, elapsed: elapsed, result: result})
		}
		if err != nil {
			return CUEPreview{}, err
		}
		if idx.TotalSamples() != specs[i].Samples {
			return CUEPreview{}, ErrReleaseConflict
		}
		digest := idx.FrameEvidence()
		evidence = append(evidence, CUEAudioEvidence{sources[i].observed.path, hex.EncodeToString(digest[:])})
	}
	started = time.Now()
	cDigest := sha256.Sum256(data)
	if len(frozen.excluded) > 0 && hex.EncodeToString(cDigest[:]) != req.ExpectedCUESHA256 {
		return CUEPreview{}, ErrReleaseConflict
	}
	out := CUEPreview{Target: frozen.target, Request: req, DecodedEncoding: actualEncoding, CUEPath: frozen.cue.path, AudioPath: evidence[0].Path, CUESHA256: hex.EncodeToString(cDigest[:]), FrameEvidenceSHA256: evidence[0].FrameEvidenceSHA256, Rate: specs[0].Rate, Bits: specs[0].Bits, Hidden: plan.Hidden, Indexes: plan.Indexes}
	if len(evidence) > 1 {
		out.AdditionalEvidence = evidence[1:]
	}
	usable := false
	for _, track := range plan.Tracks {
		p := CUETrackPreview{Number: track.Number, Spans: track.Spans, Samples: track.Samples}
		_, physical := cuePhysicalSpans(p, len(sources), s.virtualConfig.MaxHandles)
		blocked := false
		if len(frozen.excluded) > 0 {
			deps, valid := cue.PhysicalDependencies(track, len(sources))
			blocked = !valid
			for _, d := range deps {
				blocked = blocked || cueExcluded(frozen.excluded, d)
			}
		}
		switch {
		case track.Number == 0:
			p.Reason = "HTOA 保留为独立证据，暂不自动录入正式曲目"
		case !physical:
			p.Reason = "区间或来源数量超出当前确认范围"
		case blocked:
			p.Reason = "依赖待核查 FILE，保持未关联"
		default:
			p.Confirmable = true
			usable = true
		}
		out.Tracks = append(out.Tracks, p)
	}
	if len(frozen.excluded) > 0 && !usable {
		return CUEPreview{}, ErrReleaseConflict
	}
	if err := ctx.Err(); err != nil {
		return CUEPreview{}, err
	}
	now, err := read(ctx)
	if err != nil {
		return CUEPreview{}, err
	}
	if !reflect.DeepEqual(now, frozen) || !cueSourceStable(frozen, c, audio) {
		return CUEPreview{}, ErrReleaseConflict
	}
	out.Token, err = sealCUEPreview(out, previewObservationToken(c.source), observations, metadata)
	if err != nil {
		return CUEPreview{}, err
	}
	if apply != nil {
		if err := apply(out, frozen, c, audio); err != nil {
			return CUEPreview{}, err
		}
	}
	if trace != nil {
		trace.mapping += time.Since(started)
	}
	return out, nil
}

func sealCUEPreview(out CUEPreview, cueObservation any, observations []any, metadata []flac.Metadata) (string, error) {
	// 令牌始终以尚未设置 Token 的预览内容计算，兼容原有历史算法。
	out.Token = ""
	token, err := json.Marshal(struct {
		Rule, FrameAlgorithm             int
		Preview                          CUEPreview
		CUEObservation, AudioObservation any
		Metadata                         flac.Metadata
	}{cuePreviewRuleVersion, flac.FrameIndexAlgorithmVersion, out, cueObservation, observations[0], metadata[0]})
	if len(out.Request.AdditionalAudio) > 0 {
		token, err = json.Marshal(struct {
			Rule, FrameAlgorithm int
			Preview              CUEPreview
			CUEObservation       any
			AudioObservations    []any
			Metadata             []flac.Metadata
		}{5, flac.FrameIndexAlgorithmVersion, out, cueObservation, observations, metadata})
	}
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(token)
	return hex.EncodeToString(digest[:]), nil
}

package archive

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"

	"github.com/sunxu/discavium/internal/cue"
	"github.com/sunxu/discavium/internal/flac"
)

// 只冻结确认范围、摘要、编码和当前登记观察，不复制整个历史收据。
// 原始 CUE 是分轨证据，不是运行时音频字节来源。
type virtualCUEEvidence struct {
	ConfirmationID         int64
	Number                 int
	Start, End             int64
	CUESHA256, FrameSHA256 string
	Encoding               cue.Encoding
	// 仅含声明静音时才额外冻结输出区间，旧单物理依赖保持不变。
	Spans        []cue.Span `json:",omitempty"`
	SourceFormat string     `json:",omitempty"`
	observed     verifySource
}

func validCUEDigest(s string) bool {
	b, err := hex.DecodeString(s)
	return err == nil && len(b) == 32
}

// Validate explicit exclusion and evidence shape before any virtual read. Old
// receipts continue through their existing validations; excluded files must have
// no frame proof, and every retained file must have a real digest.
func validPartialCUEReceipt(p CUEPreview) bool {
	req := p.Request
	if len(req.ExcludedAudio) == 0 {
		return req.ExpectedCUESHA256 == ""
	}
	if !validCUEExclusions(req.ExcludedAudio, len(req.audioBindings()), req.ExpectedCUESHA256) || req.ExpectedCUESHA256 != p.CUESHA256 {
		return false
	}
	ev := append([]CUEAudioEvidence{{p.AudioPath, p.FrameEvidenceSHA256}}, p.AdditionalEvidence...)
	if len(ev) != len(req.audioBindings()) {
		return false
	}
	for i, v := range ev {
		if cueExcluded(req.ExcludedAudio, i) {
			if v.FrameEvidenceSHA256 != "" {
				return false
			}
		} else if !validCUEDigest(v.FrameEvidenceSHA256) {
			return false
		}
	}
	return true
}

func readVirtualCUEEvidence(ctx context.Context, tx *sql.Tx, p virtualTrackPlan, start, end int64, caches ...*virtualCUESourceCache) (*virtualCUEEvidence, error) {
	var e virtualCUEEvidence
	var archiveLink, cueVersion, audioVersion int64
	var raw string
	var physicalCount int
	err := tx.QueryRowContext(ctx, `SELECT c.id,t.cue_track_number,c.archive_release_link_id,c.cue_version_id,c.audio_version_id,c.receipt_json,
 (SELECT count(*) FROM cue_confirmation_track sibling WHERE sibling.confirmation_id=t.confirmation_id AND sibling.cue_track_number=t.cue_track_number)
 FROM cue_confirmation_track t JOIN cue_confirmation c ON c.id=t.confirmation_id
 WHERE t.track_asset_link_id=?`, p.ref.LinkID).Scan(&e.ConfirmationID, &e.Number, &archiveLink, &cueVersion, &audioVersion, &raw, &physicalCount)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	// 组内任一成员失效时也不能退化为单源播放；完整复合读取尚未开放。
	if physicalCount != 1 {
		return nil, ErrVirtualSourceAmbiguous
	}
	if len(raw) > 1<<20 {
		return nil, ErrReleaseConflict
	}
	var receipt CUEConfirmationReceipt
	if json.Unmarshal([]byte(raw), &receipt) != nil {
		return nil, ErrReleaseConflict
	}
	q := receipt.Preview
	req := q.Request
	if receipt.ArchiveReleaseLinkID != archiveLink || req.CUE.VersionID != cueVersion || req.Audio.VersionID != audioVersion ||
		q.DecodedEncoding == cue.EncodingAuto || !validPartialCUEReceipt(q) ||
		!validCUEDigest(q.CUESHA256) || (!cueExcluded(req.ExcludedAudio, 0) && !validCUEDigest(q.FrameEvidenceSHA256)) {
		return nil, ErrReleaseConflict
	}
	var mapped, spanFound bool
	source := -1
	bindings := req.audioBindings()
	evidence := append([]CUEAudioEvidence{{q.AudioPath, q.FrameEvidenceSHA256}}, q.AdditionalEvidence...)
	if len(bindings) != len(evidence) {
		return nil, ErrReleaseConflict
	}
	for _, m := range receipt.Mappings {
		if m.LinkID == p.ref.LinkID && m.TrackID == p.ref.TrackID && m.Number == e.Number {
			mapped = true
		}
	}
	for _, t := range q.Tracks {
		if t.Number != e.Number || !t.Confirmable {
			continue
		}
		span, ok := cuePhysicalSpan(t)
		if ok && span.Start == start && span.End == end {
			source = span.Source
			spanFound = source < len(bindings)
			if len(t.Spans) > 1 {
				e.Spans = append([]cue.Span(nil), t.Spans...)
				for i := range e.Spans {
					if e.Spans[i].Source >= 0 {
						e.Spans[i].Source = 0
					}
				}
			}
		}
	}
	if !mapped || !spanFound || cueExcluded(req.ExcludedAudio, source) || bindings[source].VersionID != p.ref.VersionID || bindings[source].LocationID != p.ref.LocationID || !validCUEDigest(evidence[source].FrameEvidenceSHA256) {
		return nil, ErrReleaseConflict
	}
	var authorized bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM track_asset_link l JOIN archive_release_link ar ON ar.id=l.archive_release_link_id
 WHERE l.id=? AND l.archive_release_link_id=? AND ar.archive_id=? AND l.archive_member_id=?)`, p.ref.LinkID, archiveLink, req.ArchiveID, bindings[source].MemberID).Scan(&authorized)
	if err != nil {
		return nil, err
	}
	if !authorized {
		return nil, ErrReleaseConflict
	}
	// 当前目标标签可独立编辑，不用旧预览的目标结构阻止正常元数据编辑。
	req.TargetDiscID = 0
	frozen, err := readVirtualCUESource(ctx, tx, req, caches...)
	if err != nil {
		return nil, ErrReleaseConflict
	}
	if frozen.audioSources()[source].observed != p.observed || q.CUEPath != frozen.cue.path || evidence[source].Path != p.observed.path || !cueReceiptSourceMatches(q, source, p.detail, end) {
		return nil, ErrReleaseConflict
	}
	if p.detail.Format != "flac" {
		e.SourceFormat = p.detail.Format
	}
	e.Start, e.End = start, end
	e.CUESHA256, e.FrameSHA256, e.Encoding = q.CUESHA256, evidence[source].FrameEvidenceSHA256, q.DecodedEncoding
	e.observed = frozen.cue
	return &e, nil
}

func (e *virtualCUEEvidence) matchesIndex(idx *flac.FrameIndex) bool {
	sum := idx.FrameEvidence()
	return hex.EncodeToString(sum[:]) == e.FrameSHA256
}

func (s *Store) checkVirtualCUE(e *virtualCUEEvidence) error {
	obs, err := s.openFixedObservation(e.observed)
	if err != nil {
		return ErrReleaseConflict
	}
	defer obs.close()
	h := sha256.New()
	n, err := io.Copy(h, io.NewSectionReader(obs.file, 0, e.observed.size))
	if err != nil || n != e.observed.size || hex.EncodeToString(h.Sum(nil)) != e.CUESHA256 || !virtualObservationStable(obs) {
		return ErrReleaseConflict
	}
	return nil
}

// 只预留单物理区间的有限布局预算，不占尽其他构建可用空间。
// 既有索引租约和封面租约由调用方持有，失败释放所有临时预留。
func (v *virtualResources) buildCUESampleView(ctx context.Context, source *verifiedObservation, idx *flac.FrameIndex, e *virtualCUEEvidence, comments []string, cover *flac.PreparedCover) (*flac.SampleView, func(), error) {
	span := cue.Span{Source: 0, Start: e.Start, End: e.End}
	spans := e.Spans
	if len(spans) == 0 {
		spans = []cue.Span{span}
	}
	hint, err := flac.SingleSourceViewBudgetHint(idx, spans, comments, cover)
	if err != nil {
		return nil, nil, err
	}
	return v.buildReservedSampleView(ctx, []flac.IndexedSource{{Index: idx, Reader: source.file}}, spans, comments, cover, hint)
}

// 单源与复合源使用同一布局预算预留及失败回收，不新增资源池。
func (v *virtualResources) buildReservedSampleView(ctx context.Context, sources []flac.IndexedSource, spans []cue.Span, comments []string, cover *flac.PreparedCover, hint int64) (*flac.SampleView, func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	v.mu.Lock()
	for hint > v.indexRoom() && v.evictIdleIndex() {
	}
	budget := min(hint, v.indexRoom())
	if budget <= 0 {
		v.mu.Unlock()
		return nil, nil, ErrVirtualResourceLimit
	}
	v.headerBytes += budget
	v.work.SampleViewBuilds++
	v.mu.Unlock()
	view, err := flac.NewSampleView(ctx, sources, spans, comments, cover, budget)
	v.mu.Lock()
	v.headerBytes -= budget
	if err != nil {
		v.mu.Unlock()
		if errors.Is(err, flac.ErrSampleViewBudget) {
			return nil, nil, ErrVirtualResourceLimit
		}
		return nil, nil, err
	}
	used := view.RetainedBytes()
	v.headerBytes += used
	v.mu.Unlock()
	// 由单个 VirtualTrack.Close 或单次准备 defer 释放。
	return view, func() { v.mu.Lock(); v.headerBytes -= used; v.mu.Unlock() }, nil
}

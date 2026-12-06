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
	TargetDiscID  int64        `json:"target_disc_id,omitempty"`
	ArchiveID     int64        `json:"archive_id"`
	CUE           CUEBinding   `json:"cue"`
	Audio         CUEBinding   `json:"audio"`
	Mode          cue.GapMode  `json:"mode"`
	Encoding      cue.Encoding `json:"encoding,omitempty"`
	ShowShortHTOA bool         `json:"show_short_htoa"`
}

type CUETrackPreview struct {
	Number      int        `json:"number"`
	Spans       []cue.Span `json:"spans"`
	Samples     int64      `json:"samples"`
	Confirmable bool       `json:"confirmable"`
	Reason      string     `json:"reason,omitempty"`
}

type CUEPreview struct {
	Target              *CUETarget        `json:"target,omitempty"`
	Request             CUEPreviewRequest `json:"request"`
	DecodedEncoding     cue.Encoding      `json:"decoded_encoding"`
	CUEPath             string            `json:"cue_path"`
	AudioPath           string            `json:"audio_path"`
	CUESHA256           string            `json:"cue_sha256"`
	FrameEvidenceSHA256 string            `json:"frame_evidence_sha256"`
	Rate                int               `json:"rate"`
	Bits                int               `json:"bits"`
	Tracks              []CUETrackPreview `json:"tracks"`
	Hidden              []cue.Span        `json:"hidden"`
	Indexes             [][]cue.Index     `json:"indexes"`
	Token               string            `json:"token"`
}

type cuePreviewSource struct {
	target     *CUETarget
	cue, audio verifySource
	detail     VersionDetail
}

func readCUEPreviewSource(ctx context.Context, tx *sql.Tx, req CUEPreviewRequest) (cuePreviewSource, error) {
	var out cuePreviewSource
	if req.ArchiveID <= 0 || req.CUE == req.Audio || req.CUE.MemberID == req.Audio.MemberID || req.CUE.LocationID == req.Audio.LocationID || req.CUE.VersionID == req.Audio.VersionID || req.Mode < cue.AppendGap || req.Mode > cue.OmitGap {
		return out, ErrInvalidReleaseData
	}
	for i, b := range []CUEBinding{req.CUE, req.Audio} {
		if b.MemberID <= 0 || b.LocationID <= 0 || b.VersionID <= 0 {
			return out, ErrInvalidReleaseData
		}
		var allowed bool
		q := `SELECT EXISTS(SELECT 1 FROM archive_member m JOIN content_version v ON v.original_file_id=m.original_file_id
 WHERE m.archive_id=? AND m.id=? AND v.id=? AND m.ended_at IS NULL AND NOT ` + versionConflicted("v.id") + ")"
		if err := tx.QueryRowContext(ctx, q, req.ArchiveID, b.MemberID, b.VersionID).Scan(&allowed); err != nil {
			return out, err
		}
		if !allowed {
			return out, ErrReleaseConflict
		}
		observed, err := readVerifySource(tx.QueryRowContext(ctx, verifyQuery, b.LocationID))
		if err != nil {
			return out, ErrReleaseConflict
		}
		if observed.version != b.VersionID {
			return out, ErrReleaseConflict
		}
		if i == 0 {
			out.cue = observed
		} else {
			out.audio = observed
		}
	}
	if out.cue.storage != out.audio.storage || out.cue.root != out.audio.root || out.cue.rootKey != out.audio.rootKey || path.Dir(out.cue.path) != path.Dir(out.audio.path) || !strings.EqualFold(path.Ext(out.cue.path), ".cue") || out.cue.size <= 0 || out.cue.size > cuePreviewMaxBytes {
		return out, fmt.Errorf("%w: 首切片仅支持同授权目录内已绑定的单 FILE CUE", ErrInvalidReleaseData)
	}
	detail, err := readVersionDetail(ctx, tx, req.Audio.VersionID)
	if err != nil {
		return out, err
	}
	if detail.Format != "flac" || detail.ParseState != "metadata_parsed" || detail.Metadata == nil || detail.Size != out.audio.size || detail.Metadata.TotalSamples == 0 {
		return out, ErrInvalidReleaseData
	}
	out.detail = detail
	if req.TargetDiscID != 0 {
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
// 首切片同目录单 FILE；多源或声明静音的持久关联暂不接受，不丢弃预览证据。
func (s *Store) PreviewCUE(ctx context.Context, req CUEPreviewRequest) (CUEPreview, error) {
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

func (s *Store) previewCUE(ctx context.Context, req CUEPreviewRequest, apply func(CUEPreview, cuePreviewSource, *verifiedObservation, *verifiedObservation) error) (CUEPreview, error) {
	frozen, err := s.cuePreviewSource(ctx, req)
	if err != nil {
		return CUEPreview{}, err
	}
	c, err := s.openVerifiedObservation(ctx, req.CUE.LocationID)
	if err != nil {
		return CUEPreview{}, ErrVirtualSourceUnavailable
	}
	defer c.close()
	a, err := s.openVerifiedObservation(ctx, req.Audio.LocationID)
	if err != nil {
		return CUEPreview{}, ErrVirtualSourceUnavailable
	}
	defer a.close()
	if c.source != frozen.cue || a.source != frozen.audio || !virtualObservationStable(c) || !virtualObservationStable(a) {
		return CUEPreview{}, ErrReleaseConflict
	}
	data, err := io.ReadAll(io.NewSectionReader(c.file, 0, frozen.cue.size))
	if err != nil {
		return CUEPreview{}, err
	}
	if int64(len(data)) != frozen.cue.size {
		return CUEPreview{}, ErrReleaseConflict
	}
	m, err := flac.Parse(a.file, frozen.audio.size)
	if err != nil {
		return CUEPreview{}, err
	}
	if !reflect.DeepEqual(m, *frozen.detail.Metadata) {
		return CUEPreview{}, ErrReleaseConflict
	}
	plan, actualEncoding, err := cue.DecodePlan(data, req.Encoding, []cue.Source{{Name: path.Base(frozen.audio.path), Samples: int64(m.TotalSamples), Rate: int(m.SampleRate), Bits: int(m.BitsPerSample), Channels: int(m.Channels)}}, req.Mode, req.ShowShortHTOA)
	if err != nil {
		if errors.Is(err, cue.ErrEncoding) || errors.Is(err, cue.ErrEncodingAmbiguous) {
			return CUEPreview{}, err
		}
		return CUEPreview{}, fmt.Errorf("%w: %v", ErrCUEPlan, err)
	}
	// 完整逐帧验证实际采样，预览不能只信 STREAMINFO 声明。
	budget := int64(s.virtualConfig.HeaderMiB) << 20
	idx, err := flac.BuildFrameIndex(ctx, a.file, frozen.audio.size, budget)
	if err != nil {
		return CUEPreview{}, err
	}
	if idx.TotalSamples() != int64(m.TotalSamples) {
		return CUEPreview{}, ErrReleaseConflict
	}
	cDigest, fDigest := sha256.Sum256(data), idx.FrameEvidence()
	out := CUEPreview{Target: frozen.target, Request: req, DecodedEncoding: actualEncoding, CUEPath: frozen.cue.path, AudioPath: frozen.audio.path, CUESHA256: hex.EncodeToString(cDigest[:]), FrameEvidenceSHA256: hex.EncodeToString(fDigest[:]), Rate: int(m.SampleRate), Bits: int(m.BitsPerSample), Hidden: plan.Hidden, Indexes: plan.Indexes}
	for _, track := range plan.Tracks {
		p := CUETrackPreview{Number: track.Number, Spans: track.Spans, Samples: track.Samples}
		switch {
		case track.Number == 0:
			p.Reason = "HTOA 保留为独立证据，暂不自动录入正式曲目"
		case len(track.Spans) != 1 || track.Spans[0].Source != 0:
			p.Reason = "复合或声明静音区间暂不支持持久确认"
		default:
			p.Confirmable = true
		}
		out.Tracks = append(out.Tracks, p)
	}
	if err := ctx.Err(); err != nil {
		return CUEPreview{}, err
	}
	now, err := s.cuePreviewSource(ctx, req)
	if err != nil {
		return CUEPreview{}, err
	}
	if !reflect.DeepEqual(now, frozen) || !virtualObservationStable(c) || !virtualObservationStable(a) {
		return CUEPreview{}, ErrReleaseConflict
	}
	token, err := json.Marshal(struct {
		Rule, FrameAlgorithm             int
		Preview                          CUEPreview
		CUEObservation, AudioObservation any
		Metadata                         flac.Metadata
	}{cuePreviewRuleVersion, flac.FrameIndexAlgorithmVersion, out, previewObservationToken(c.source), previewObservationToken(a.source), m})
	if err != nil {
		return CUEPreview{}, err
	}
	digest := sha256.Sum256(token)
	out.Token = hex.EncodeToString(digest[:])
	if apply != nil {
		if err := apply(out, frozen, c, a); err != nil {
			return CUEPreview{}, err
		}
	}
	return out, nil
}

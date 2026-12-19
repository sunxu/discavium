package archive

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path"
	"time"

	"github.com/sunxu/discavium/internal/cue"
)

// 未登记采样计划只接受真实观察身份，不接受或构造正式档案成员 ID。
type UngroupedCUEPlanRequest struct {
	CUE               UngroupedSource   `json:"cue"`
	Audio             UngroupedSource   `json:"audio"`
	AdditionalAudio   []UngroupedSource `json:"additional_audio,omitempty"`
	TargetDiscID      int64             `json:"target_disc_id,omitempty"`
	Mode              cue.GapMode       `json:"mode"`
	Encoding          cue.Encoding      `json:"encoding,omitempty"`
	ShowShortHTOA     bool              `json:"show_short_htoa"`
	ExcludedAudio     []int             `json:"excluded_audio,omitempty"`
	ExpectedCUESHA256 string            `json:"expected_cue_sha256,omitempty"`
}

// 对外使用未登记专用请求及令牌，绝不暴露内部正式成员请求或混用令牌。
type UngroupedCUEPlan struct {
	Request         UngroupedCUEPlanRequest `json:"request"`
	Token           string                  `json:"token"`
	DecodedEncoding cue.Encoding            `json:"decoded_encoding"`
	CUESHA256       string                  `json:"cue_sha256"`
	AudioEvidence   []CUEAudioEvidence      `json:"audio_evidence"`
	Rate            int                     `json:"rate"`
	Bits            int                     `json:"bits"`
	Samples         []CUETrackPreview       `json:"samples"`
	Hidden          []cue.Span              `json:"hidden"`
	Indexes         [][]cue.Index           `json:"indexes"`
	Target          *CUETarget              `json:"target,omitempty"`
	Document        cue.Document            `json:"document"`
	DraftRelease    *Release                `json:"draft_release,omitempty"`
	DraftDisc       *Disc                   `json:"draft_disc,omitempty"`
	Tracks          []CUERegistrationTrack  `json:"tracks"`
	InitialFields   []CUEInitialField       `json:"initial_fields"`
	InitialCredits  []CUEPerformerCandidate `json:"initial_credits"`
}

func (req UngroupedCUEPlanRequest) audioSources() []UngroupedSource {
	return append([]UngroupedSource{req.Audio}, req.AdditionalAudio...)
}

func readUngroupedCUEPlanSource(ctx context.Context, tx *sql.Tx, req UngroupedCUEPlanRequest) (cuePreviewSource, error) {
	var out cuePreviewSource
	if len(req.AdditionalAudio) > 98 || req.TargetDiscID < 0 || req.Mode < cue.AppendGap || req.Mode > cue.OmitGap || !validCUEExclusions(req.ExcludedAudio, len(req.audioSources()), req.ExpectedCUESHA256) {
		return out, ErrInvalidReleaseData
	}
	out.excluded = append([]int(nil), req.ExcludedAudio...)
	x, err := readUngroupedCUE(ctx, tx, UngroupedCUERequest{CUE: req.CUE, Encoding: req.Encoding})
	if err != nil {
		return out, err
	}
	out.cue = x
	originals, locations, versions := map[int64]bool{req.CUE.OriginalFileID: true}, map[int64]bool{req.CUE.LocationID: true}, map[int64]bool{req.CUE.VersionID: true}
	for i, source := range req.audioSources() {
		if source.OriginalFileID <= 0 || source.LocationID <= 0 || source.VersionID <= 0 || originals[source.OriginalFileID] || locations[source.LocationID] || versions[source.VersionID] {
			return out, ErrInvalidReleaseData
		}
		originals[source.OriginalFileID], locations[source.LocationID], versions[source.VersionID] = true, true, true
		f, err := readUngroupedSource(ctx, tx, source)
		if err != nil {
			return out, err
		}
		var conflict bool
		if err := tx.QueryRowContext(ctx, "SELECT "+versionConflicted("?"), source.VersionID).Scan(&conflict); err != nil {
			return out, err
		}
		if conflict || f.ObservationState != "observed_unverified" {
			return out, ErrReleaseConflict
		}
		observed, err := readVerifySource(tx.QueryRowContext(ctx, verifyQuery, source.LocationID))
		if err != nil || observed.version != source.VersionID || observed.path != f.Path || observed.storage != f.StorageID {
			return out, ErrReleaseConflict
		}
		if out.cue.storage != observed.storage || out.cue.root != observed.root || out.cue.rootKey != observed.rootKey || path.Dir(out.cue.path) != path.Dir(observed.path) {
			return out, fmt.Errorf("%w: CUE 仅支持同授权目录内明确绑定的 FILE", ErrInvalidReleaseData)
		}
		detail, err := readVersionDetail(ctx, tx, source.VersionID)
		if err != nil {
			return out, err
		}
		if detail.Format != "flac" || detail.ParseState != "metadata_parsed" || detail.Metadata == nil || detail.Size != observed.size || detail.Metadata.TotalSamples == 0 {
			return out, ErrInvalidReleaseData
		}
		if i == 0 {
			out.audio, out.detail = observed, detail
		} else {
			out.additional = append(out.additional, cueAudioSource{observed, detail})
		}
	}
	if req.TargetDiscID != 0 {
		out.target, err = readCUETarget(ctx, tx, req.TargetDiscID)
		if err != nil {
			return cuePreviewSource{}, err
		}
	}
	return out, nil
}

func (s *Store) ungroupedCUEPlanSource(ctx context.Context, req UngroupedCUEPlanRequest) (cuePreviewSource, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return cuePreviewSource{}, err
	}
	defer tx.Rollback()
	out, err := readUngroupedCUEPlanSource(ctx, tx, req)
	if err != nil {
		return cuePreviewSource{}, err
	}
	return out, tx.Commit()
}

func (s *Store) PreviewUngroupedCUEPlan(ctx context.Context, req UngroupedCUEPlanRequest) (UngroupedCUEPlan, error) {
	return s.previewUngroupedCUERead(ctx, req, "plan", "")
}

// PreviewUngroupedCUEForExternal 重验外部预览所用的原固定计划。
func (s *Store) PreviewUngroupedCUEForExternal(ctx context.Context, req UngroupedCUEPlanRequest, token string) (UngroupedCUEPlan, error) {
	return s.previewUngroupedCUERead(ctx, req, "external_preview", token)
}

func (s *Store) previewUngroupedCUERead(ctx context.Context, req UngroupedCUEPlanRequest, stage, token string) (UngroupedCUEPlan, error) {
	trace := &cueReviewTrace{start: time.Now(), stage: stage, expected: token}
	requestHash := cueReviewRequestHash(req)
	if stage == "external_preview" {
		if !validCUEDigest(token) {
			return UngroupedCUEPlan{}, ErrInvalidReleaseData
		}
		trace.prior, trace.priorReason = s.cueReview.take(token, requestHash, time.Now())
	}
	if err := ctx.Err(); err != nil {
		return UngroupedCUEPlan{}, err
	}
	select {
	case s.prepareSlot <- struct{}{}:
		defer func() { <-s.prepareSlot }()
	default:
		return UngroupedCUEPlan{}, ErrVirtualPreparationBusy
	}
	out, err := s.previewUngroupedCUEPlan(ctx, req, nil, trace)
	if err != nil {
		return UngroupedCUEPlan{}, err
	}
	if err = ctx.Err(); err != nil {
		return UngroupedCUEPlan{}, err
	}
	if stage == "plan" && len(req.ExcludedAudio) == 0 && len(trace.captured) == len(req.audioSources()) {
		s.cueReview.put(out.Token, cueReviewWitness{request: requestHash, cue: trace.cueDigest, at: time.Now(), origin: trace.start.UnixNano(), frames: trace.captured})
	}
	return out, nil
}

func (s *Store) previewUngroupedCUEPlan(ctx context.Context, req UngroupedCUEPlanRequest, apply func(UngroupedCUEPlan, CUERegistrationProposal, cuePreviewSource, *verifiedObservation, []*verifiedObservation) error, traces ...*cueReviewTrace) (UngroupedCUEPlan, error) {
	var out UngroupedCUEPlan
	trace := &cueReviewTrace{start: time.Now(), stage: "confirm"}
	if len(traces) > 0 {
		trace = traces[0]
	}
	// 共享内核仅消费位置与采样选项；不填入不存在的成员或档案身份。
	options := CUEPreviewRequest{TargetDiscID: req.TargetDiscID, CUE: CUEBinding{LocationID: req.CUE.LocationID, VersionID: req.CUE.VersionID}, Audio: CUEBinding{LocationID: req.Audio.LocationID, VersionID: req.Audio.VersionID}, Mode: req.Mode, Encoding: req.Encoding, ShowShortHTOA: req.ShowShortHTOA, ExcludedAudio: req.ExcludedAudio, ExpectedCUESHA256: req.ExpectedCUESHA256}
	for _, source := range req.AdditionalAudio {
		options.AdditionalAudio = append(options.AdditionalAudio, CUEBinding{LocationID: source.LocationID, VersionID: source.VersionID})
	}
	_, err := s.previewCUEWithSource(ctx, options, func(ctx context.Context) (cuePreviewSource, error) {
		return s.ungroupedCUEPlanSource(ctx, req)
	}, func(p CUEPreview, frozen cuePreviewSource, c *verifiedObservation, audio []*verifiedObservation) error {
		proposal, err := readCUERegistrationProposal(ctx, p, frozen, c, audio)
		if err != nil {
			return err
		}
		raw, err := json.Marshal(struct {
			Scope   string
			Request UngroupedCUEPlanRequest
			Plan    string
		}{"ungrouped-cue-plan-v1", req, p.Token})
		if err != nil {
			return err
		}
		sum := sha256.Sum256(raw)
		out = UngroupedCUEPlan{
			Request: req, Token: hex.EncodeToString(sum[:]), DecodedEncoding: p.DecodedEncoding, CUESHA256: p.CUESHA256,
			AudioEvidence: append([]CUEAudioEvidence{{p.AudioPath, p.FrameEvidenceSHA256}}, p.AdditionalEvidence...),
			Rate:          p.Rate, Bits: p.Bits, Samples: p.Tracks, Hidden: p.Hidden, Indexes: p.Indexes, Target: p.Target,
			Document: proposal.Document, DraftRelease: proposal.DraftRelease, DraftDisc: proposal.DraftDisc,
			Tracks: proposal.Tracks, InitialFields: proposal.InitialFields, InitialCredits: proposal.InitialCredits,
		}
		if apply != nil {
			return apply(out, proposal, frozen, c, audio)
		}
		return nil
	}, trace)
	if err == nil && trace.stage == "external_preview" && out.Token != trace.expected {
		err = ErrReleaseConflict
	}
	trace.report(out.Token, err)
	if err != nil {
		return UngroupedCUEPlan{}, err
	}
	return out, nil
}

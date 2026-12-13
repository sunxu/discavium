package archive

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"reflect"

	"github.com/sunxu/discavium/internal/flac"
)

type ReviewedUngroupedCUE struct {
	// Omit false to keep pre-TF historical receipt hashes replayable. New writes require explicit ACK.
	Ack          bool                    `json:"ack,omitempty"`
	Plan         UngroupedCUEPlanRequest `json:"plan"`
	Token        string                  `json:"token"`
	Coverage     string                  `json:"coverage"`
	Mappings     []CUETrackMapping       `json:"mappings"`
	Unassociated []int                   `json:"unassociated,omitempty"`
	Registration *CUERegistrationInput   `json:"registration,omitempty"`
	External     *ReviewedCUEMusicBrainz `json:"external,omitempty"`
}

// 仅在采样预览持有的真实句柄生命周期内使用，不跨请求保存句柄或中间业务记录。
type ungroupedCUEWork struct {
	plan     UngroupedCUEPlan
	proposal CUERegistrationProposal
	frozen   cuePreviewSource
	cue      *verifiedObservation
	audio    []*verifiedObservation
}

func validateUngroupedCUEChoice(sources []UngroupedSource, choice ReviewedUngroupedCUE) error {
	if !choice.Ack || len(choice.Token) != 64 || (choice.Coverage != "unknown" && choice.Coverage != "partial" && choice.Coverage != "whole") {
		return ErrInvalidReleaseData
	}
	selected := make(map[UngroupedSource]bool)
	for _, source := range sources {
		selected[source] = true
	}
	for _, source := range append([]UngroupedSource{choice.Plan.CUE}, choice.Plan.audioSources()...) {
		if !selected[source] {
			return ErrReleaseConflict
		}
	}
	if len(choice.Plan.ExcludedAudio) == 0 && len(choice.Unassociated) != 0 {
		return ErrInvalidReleaseData
	}
	if choice.External != nil {
		if choice.Plan.TargetDiscID != 0 || choice.Registration != nil || len(choice.Mappings) != 0 || len(choice.External.ReleaseMBID) != 36 || len(choice.External.ReviewKey) != 64 || len(choice.External.EvidenceKey) != 64 || choice.External.MediumPosition <= 0 || len(choice.External.Mappings) > 99 {
			return ErrInvalidReleaseData
		}
		return nil
	}
	input := ReviewedCUE{Preview: CUEPreviewRequest{TargetDiscID: choice.Plan.TargetDiscID}, Mappings: choice.Mappings, Registration: choice.Registration}
	// 明确附加档案仅归属时允许零音源；不得创建第二活动来源。
	affiliationOnly := input.Registration == nil && input.Preview.TargetDiscID > 0 && len(input.Mappings) == 0
	if !affiliationOnly && !validCUERegistrationInput(input) {
		return ErrInvalidReleaseData
	}
	numbers, tracks := map[int]bool{}, map[int64]bool{}
	for _, mapping := range choice.Mappings {
		if mapping.Number < 1 || mapping.Number > 99 || mapping.TrackID <= 0 || numbers[mapping.Number] || tracks[mapping.TrackID] {
			return ErrInvalidReleaseData
		}
		numbers[mapping.Number], tracks[mapping.TrackID] = true, true
	}
	return nil
}

// 文件 I/O 和索引验证在写事务前完成；既有目标与实际复合预检保持原门槛。
func (s *Store) withUngroupedCUEWork(ctx context.Context, sources []UngroupedSource, choice ReviewedUngroupedCUE, apply func(ungroupedCUEWork) error) error {
	if err := validateUngroupedCUEChoice(sources, choice); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case s.prepareSlot <- struct{}{}:
		defer func() { <-s.prepareSlot }()
	default:
		return ErrVirtualPreparationBusy
	}
	_, err := s.previewUngroupedCUEPlan(ctx, choice.Plan, func(plan UngroupedCUEPlan, proposal CUERegistrationProposal, frozen cuePreviewSource, c *verifiedObservation, audio []*verifiedObservation) error {
		if plan.Token != choice.Token || choice.External == nil && choice.Registration == nil && plan.Target == nil {
			return ErrReleaseConflict
		}
		if err := validatePartialCUEChoice(plan, choice); err != nil {
			return err
		}
		if choice.External == nil && choice.Registration == nil {
			if err := s.preflightCUEConfirmation(ctx, proposal.Preview, choice.Mappings, audio); err != nil {
				return err
			}
		}
		return apply(ungroupedCUEWork{plan: plan, proposal: proposal, frozen: frozen, cue: c, audio: audio})
	})
	return err
}

func (w ungroupedCUEWork) recheck(ctx context.Context, tx *sql.Tx) error {
	now, err := readUngroupedCUEPlanSource(ctx, tx, w.plan.Request)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(now, w.frozen) || !cueSourceStable(w.frozen, w.cue, w.audio) {
		return ErrReleaseConflict
	}
	return nil
}

// 只在建档事务取得真实成员 ID 后转换为正式 CUE 确认合同；保留已有虚拟输出和来源凭据格式。
func (s *Store) confirmUngroupedCUETx(ctx context.Context, tx *sql.Tx, created ArchiveCreationReceipt, choice ReviewedUngroupedCUE, work ungroupedCUEWork) (CUEConfirmationReceipt, error) {
	var out CUEConfirmationReceipt
	members := make(map[UngroupedSource]int64)
	for _, source := range created.Sources {
		members[source.UngroupedSource] = source.MemberID
	}
	binding := func(source UngroupedSource) CUEBinding {
		return CUEBinding{MemberID: members[source], LocationID: source.LocationID, VersionID: source.VersionID}
	}
	req := CUEPreviewRequest{
		TargetDiscID: choice.Plan.TargetDiscID, ArchiveID: created.Archive.ID,
		CUE: binding(choice.Plan.CUE), Audio: binding(choice.Plan.Audio), Mode: choice.Plan.Mode,
		Encoding: choice.Plan.Encoding, ShowShortHTOA: choice.Plan.ShowShortHTOA, ExcludedAudio: choice.Plan.ExcludedAudio, ExpectedCUESHA256: choice.Plan.ExpectedCUESHA256,
	}
	for _, source := range choice.Plan.AdditionalAudio {
		req.AdditionalAudio = append(req.AdditionalAudio, binding(source))
	}
	now, err := readCUEPreviewSource(ctx, tx, req)
	if err != nil {
		return out, err
	}
	if !reflect.DeepEqual(now, work.frozen) || !cueSourceStable(work.frozen, work.cue, work.audio) {
		return out, ErrReleaseConflict
	}
	p := work.proposal.Preview
	p.Request = req
	var observations []any
	var metadata []flac.Metadata
	for _, source := range work.frozen.audioSources() {
		observations = append(observations, previewObservationToken(source.observed))
		metadata = append(metadata, *source.detail.Metadata)
	}
	p.Token, err = sealCUEPreview(p, previewObservationToken(work.cue.source), observations, metadata)
	if err != nil {
		return out, err
	}
	input := ReviewedCUE{RequestKey: created.RequestKey, Preview: req, Token: p.Token, Coverage: choice.Coverage, Mappings: choice.Mappings, Registration: choice.Registration, Unassociated: choice.Unassociated}
	raw, err := json.Marshal(input)
	if err != nil {
		return out, err
	}
	sum := sha256.Sum256(raw)
	hash := hex.EncodeToString(sum[:])
	// 不允许把已有独立确认凭据移植到本次新档案。
	if _, ok, err := readCUEReceipt(ctx, tx, input.RequestKey, hash); err != nil || ok {
		if err == nil {
			err = ErrReleaseConflict
		}
		return out, err
	}
	proposal := work.proposal
	proposal.Preview = p
	return s.applyReviewedCUETx(ctx, tx, input, hash, p, proposal, work.frozen, work.cue, work.audio)
}

// Partial confirmation requires explicit disposition of every ordinary source
// track, including all locally blocked tracks. Zero mappings cannot turn a
// globally failed plan into a successful association. Normal plans retain their
// existing contract, including explicit affiliation-only confirmation.
func validatePartialCUEChoice(plan UngroupedCUEPlan, choice ReviewedUngroupedCUE) error {
	if len(plan.Request.ExcludedAudio) == 0 {
		return nil
	}
	eligible := map[int]bool{}
	for _, t := range plan.Samples {
		if t.Number <= 0 {
			continue
		}
		if _, exists := eligible[t.Number]; exists {
			return ErrReleaseConflict
		}
		eligible[t.Number] = t.Confirmable
	}
	selected := map[int]bool{}
	add := func(n int) bool {
		if !eligible[n] || selected[n] {
			return false
		}
		selected[n] = true
		return true
	}
	for _, m := range choice.Mappings {
		if !add(m.Number) {
			return ErrReleaseConflict
		}
	}
	if choice.External != nil {
		for _, m := range choice.External.Mappings {
			if !add(m.Number) {
				return ErrReleaseConflict
			}
		}
	}
	if choice.Registration != nil {
		for _, a := range choice.Registration.Additions {
			if a.Number == nil || *a.Number < 1 || *a.Number > 99 || !add(int(*a.Number)) {
				return ErrReleaseConflict
			}
		}
	}
	if len(selected) == 0 {
		return ErrInvalidReleaseData
	}
	for _, n := range choice.Unassociated {
		if _, exists := eligible[n]; !exists || selected[n] {
			return ErrInvalidReleaseData
		}
		selected[n] = true
	}
	if len(selected) != len(eligible) {
		return ErrInvalidReleaseData
	}
	return nil
}

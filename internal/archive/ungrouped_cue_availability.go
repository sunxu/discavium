package archive

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"reflect"

	"github.com/sunxu/discavium/internal/cue"
	"github.com/sunxu/discavium/internal/flac"
)

// Availability is read-only diagnostic evidence, NOT a confirmation plan or token.
// Previously reviewed digests are used only to detect changes, never to authorize a write.
type UngroupedCUEAvailabilityRequest struct {
	Plan          UngroupedCUEPlanRequest `json:"plan"`
	CUESHA256     string                  `json:"cue_sha256"`
	AudioEvidence []CUEAudioEvidence      `json:"audio_evidence"`
}

type CUEFileAvailability struct {
	Index int    `json:"index"`
	Path  string `json:"path"`
	State string `json:"state"`
}

type CUETrackAvailability struct {
	Number       int   `json:"number"`
	Dependencies []int `json:"dependencies"`
	Blocked      bool  `json:"blocked"`
}

type UngroupedCUEAvailability struct {
	GlobalBlocked bool                   `json:"global_blocked"`
	Files         []CUEFileAvailability  `json:"files"`
	Tracks        []CUETrackAvailability `json:"tracks"`
}

// InspectUngroupedCUEAvailability replays the sampling planner using the immutable
// metadata of the still-current, authorized bindings. Missing/changed physical bytes
// only invalidate dependent tracks. A changed CUE, database identity or a concurrent target change fails
// closed. No new preview token is issued; all existing write gates remain unchanged.
func (s *Store) InspectUngroupedCUEAvailability(ctx context.Context, req UngroupedCUEAvailabilityRequest) (UngroupedCUEAvailability, error) {
	var out UngroupedCUEAvailability
	if len(req.Plan.ExcludedAudio) > 0 || req.Plan.ExpectedCUESHA256 != "" || !validCUEDigest(req.CUESHA256) || len(req.AudioEvidence) != len(req.Plan.audioSources()) || len(req.AudioEvidence) > 99 {
		return out, ErrInvalidReleaseData
	}
	for _, v := range req.AudioEvidence {
		if !validCUEDigest(v.FrameEvidenceSHA256) {
			return out, ErrInvalidReleaseData
		}
	}
	if err := ctx.Err(); err != nil {
		return out, err
	}
	select {
	case s.prepareSlot <- struct{}{}:
		defer func() { <-s.prepareSlot }()
	default:
		return out, ErrVirtualPreparationBusy
	}
	frozen, err := s.ungroupedCUEPlanSource(ctx, req.Plan)
	if err != nil {
		return out, err
	}
	c, err := s.openFixedObservation(frozen.cue)
	if err != nil {
		return out, ErrVirtualSourceUnavailable
	}
	defer c.close()
	data, err := io.ReadAll(cancellableReader{ctx, io.NewSectionReader(c.file, 0, frozen.cue.size)})
	if err != nil {
		return out, err
	}
	digest := sha256.Sum256(data)
	if int64(len(data)) != frozen.cue.size || hex.EncodeToString(digest[:]) != req.CUESHA256 || !virtualObservationStable(c) {
		return out, ErrReleaseConflict
	}
	sources := frozen.audioSources()
	specs := make([]cue.Source, len(sources))
	for i, f := range sources {
		if req.AudioEvidence[i].Path != f.observed.path {
			return out, ErrReleaseConflict
		}
		specs[i] = cueSourceSpec(f)
	}
	plan, _, err := cue.DecodePlan(data, req.Plan.Encoding, specs, req.Plan.Mode, req.Plan.ShowShortHTOA)
	if err != nil {
		return out, err
	}
	// Only successfully verified handles survive to the final recheck. Never substitute
	// another version or use unavailable sources' historical metadata as current bytes.
	audio := make([]*verifiedObservation, len(sources))
	defer func() {
		for _, a := range audio {
			if a != nil {
				a.close()
			}
		}
	}()
	available := make([]bool, len(sources))
	out.Files = make([]CUEFileAvailability, len(sources))
	budget := int64(s.virtualConfig.HeaderMiB) << 20
	for i, f := range sources {
		if err := ctx.Err(); err != nil {
			return UngroupedCUEAvailability{}, err
		}
		out.Files[i] = CUEFileAvailability{Index: i, Path: f.observed.path, State: "requires_recheck"}
		a, err := s.openFixedObservation(f.observed)
		if err != nil {
			continue
		}
		if !cueAudioMetadataStable(a, f.detail) {
			a.close()
			continue
		}
		var frame [32]byte
		if f.detail.Format == "flac" {
			idx, err := flac.BuildFrameIndex(ctx, a.file, f.observed.size, budget)
			if err != nil || idx.TotalSamples() != specs[i].Samples {
				a.close()
				continue
			}
			frame = idx.FrameEvidence()
		} else {
			frame, err = pcmCUEContainerDigest(ctx, a)
			if err != nil {
				a.close()
				continue
			}
		}
		if hex.EncodeToString(frame[:]) != req.AudioEvidence[i].FrameEvidenceSHA256 || !virtualObservationStable(a) {
			a.close()
			continue
		}
		audio[i] = a
		available[i] = true
	}
	if err := ctx.Err(); err != nil {
		return UngroupedCUEAvailability{}, err
	}
	now, err := s.ungroupedCUEPlanSource(ctx, req.Plan)
	if err != nil {
		return UngroupedCUEAvailability{}, err
	}
	if !reflect.DeepEqual(now, frozen) || !virtualObservationStable(c) {
		return UngroupedCUEAvailability{}, ErrReleaseConflict
	}
	// Recheck CUE bytes as well as its stat/key, and fail closed on global change.
	data, err = io.ReadAll(cancellableReader{ctx, io.NewSectionReader(c.file, 0, frozen.cue.size)})
	if err != nil {
		return UngroupedCUEAvailability{}, err
	}
	if sha256.Sum256(data) != digest || !virtualObservationStable(c) {
		return UngroupedCUEAvailability{}, ErrReleaseConflict
	}
	out.GlobalBlocked = true
	for i, a := range audio {
		available[i] = available[i] && a != nil && virtualObservationStable(a)
		if available[i] {
			out.Files[i].State = "verified"
		}
	}
	out.Tracks = make([]CUETrackAvailability, 0, len(plan.Tracks))
	for _, track := range plan.Tracks {
		deps, valid := cue.PhysicalDependencies(track, len(sources))
		_, supported := cuePhysicalSpans(CUETrackPreview{Number: track.Number, Spans: track.Spans, Samples: track.Samples}, len(sources), s.virtualConfig.MaxHandles)
		blocked := !valid || !supported || track.Number == 0 || !cueTrackFormatsSupported(CUETrackPreview{Spans: track.Spans}, sources)
		for _, d := range deps {
			if !available[d] {
				blocked = true
			}
		}
		if !blocked {
			out.GlobalBlocked = false
		}
		out.Tracks = append(out.Tracks, CUETrackAvailability{Number: track.Number, Dependencies: deps, Blocked: blocked})
	}
	return out, nil
}

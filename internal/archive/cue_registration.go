package archive

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io"

	"github.com/sunxu/discavium/internal/cue"
)

// CUERegistrationProposal 是只读建档建议，明确分开原始声明、真实采样证据与管理草稿。
// 轨号只是有限候选收窄条件；没有自动映射、自动采用字段或发行身份确认。
type CUERegistrationProposal struct {
	Preview        CUEPreview              `json:"preview"`
	Document       cue.Document            `json:"document"`
	DraftRelease   *Release                `json:"draft_release,omitempty"`
	DraftDisc      *Disc                   `json:"draft_disc,omitempty"`
	Tracks         []CUERegistrationTrack  `json:"tracks"`
	InitialFields  []CUEInitialField       `json:"initial_fields"`
	InitialCredits []CUEPerformerCandidate `json:"initial_credits"`
}

type CUERegistrationTrack struct {
	Number   int              `json:"number"`
	State    string           `json:"state"`
	Existing []CUETargetTrack `json:"existing"`
	Draft    *ReleaseTrack    `json:"draft,omitempty"`
}

// 不将多个不一致值任意压缩为一个正式管理值。
func uniqueCUEField(fields []cue.DocumentField, key string) *string {
	var value *string
	for _, f := range fields {
		if f.Key != key {
			continue
		}
		if !validReleaseText(f.Value) || value != nil && *value != f.Value {
			return nil
		}
		v := f.Value
		value = &v
	}
	return value
}

func proposeCUERegistration(p CUEPreview, doc cue.Document) (CUERegistrationProposal, error) {
	out := CUERegistrationProposal{Preview: p, Document: doc, Tracks: []CUERegistrationTrack{}}
	unknownNumber := false
	if p.Target == nil {
		// CATALOG 是 CUE 的介质目录/UPC 声明，不等同于厂牌目录号。
		out.DraftRelease = &Release{}
		if title := uniqueCUEField(doc.Fields, "TITLE"); title != nil {
			out.DraftRelease.Title = *title
		}
		// CUE 不证明整发行的碟片总数，也不自动指定碟号。
		out.DraftDisc = &Disc{}
	} else {
		for _, t := range p.Target.Tracks {
			unknownNumber = unknownNumber || t.Track.Number == nil
		}
	}
	for _, t := range doc.Tracks {
		item := CUERegistrationTrack{Number: t.Number, State: "unsupported", Existing: []CUETargetTrack{}}
		var physical *CUETrackPreview
		for i := range p.Tracks {
			if p.Tracks[i].Number == t.Number {
				physical = &p.Tracks[i]
				break
			}
		}
		if physical == nil || !physical.Confirmable {
			out.Tracks = append(out.Tracks, item)
			continue
		}
		if p.Target != nil {
			for _, v := range p.Target.Tracks {
				if v.Track.Number != nil && *v.Track.Number == int64(t.Number) {
					item.Existing = append(item.Existing, v)
				}
			}
		}
		switch {
		case len(item.Existing) > 1:
			item.State = "ambiguous"
		case len(item.Existing) == 1:
			item.State = "existing"
			if item.Existing[0].ActiveLinks != 0 {
				item.State = "occupied"
			}
		case unknownNumber:
			// 未编号的既有曲目可能正是该曲，不能据此认定缺失。
			item.State = "unknown_existing_number"
		default:
			n, raw := int64(t.Number), t.RawNumber
			item.Draft = &ReleaseTrack{Number: &n, RawNumber: &raw, Title: uniqueCUEField(t.Fields, "TITLE")}
			item.State = "new"
			if p.Target != nil {
				item.Draft.DiscID = p.Target.Disc.ID
				item.State = "missing"
			}
		}
		out.Tracks = append(out.Tracks, item)
	}
	out.InitialFields = cueInitialCandidates(out)
	out.InitialCredits = cuePerformerCandidates(out)
	return out, nil
}

// PreviewCUERegistration 复用既有实际采样预览及持有句柄；不重新打开任意源、不写入。
// 后续正式确认必须重新核验相同预览令牌、目标与全部明确选择。
func (s *Store) PreviewCUERegistration(ctx context.Context, req CUEPreviewRequest) (CUERegistrationProposal, error) {
	var out CUERegistrationProposal
	if len(req.ExcludedAudio) > 0 || req.ExpectedCUESHA256 != "" {
		return out, ErrInvalidReleaseData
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
	_, err := s.previewCUE(ctx, req, func(p CUEPreview, frozen cuePreviewSource, c *verifiedObservation, audio []*verifiedObservation) error {
		var err error
		out, err = readCUERegistrationProposal(ctx, p, frozen, c, audio)
		return err
	})
	if err != nil {
		return CUERegistrationProposal{}, err
	}
	return out, nil
}

func readCUERegistrationProposal(ctx context.Context, p CUEPreview, frozen cuePreviewSource, c *verifiedObservation, audio []*verifiedObservation) (CUERegistrationProposal, error) {
	data, err := io.ReadAll(cancellableReader{ctx, io.NewSectionReader(c.file, 0, frozen.cue.size)})
	if err != nil {
		return CUERegistrationProposal{}, err
	}
	sum := sha256.Sum256(data)
	if int64(len(data)) != frozen.cue.size || hex.EncodeToString(sum[:]) != p.CUESHA256 || !cueSourceStable(frozen, c, audio) {
		return CUERegistrationProposal{}, ErrReleaseConflict
	}
	decoded, _, err := cue.DecodeText(data, p.DecodedEncoding)
	if err != nil {
		return CUERegistrationProposal{}, err
	}
	doc, err := cue.ParseDocument(decoded)
	if err != nil {
		return CUERegistrationProposal{}, fmt.Errorf("%w: %v", ErrCUEPlan, err)
	}
	return proposeCUERegistration(p, doc)
}

// 所有新字段及曲目均由请求明确审核。新发行只允许新碟；既有碟只允许补齐缺失轨号。
type CUERegistrationInput struct {
	NewRelease     *Release                `json:"new_release,omitempty"`
	NewDisc        *Disc                   `json:"new_disc,omitempty"`
	Additions      []ReleaseTrack          `json:"additions"`
	AdoptedFields  []CUEInitialSelection   `json:"adopted_fields,omitempty"`
	AdoptedCredits []CUEPerformerSelection `json:"adopted_credits,omitempty"`
}

// 保留原始 CUE 资料与实际登记结果，独立于后续管理字段修改。
type CUERegistrationResult struct {
	CreatedRelease   bool                   `json:"created_release"`
	Target           CUETarget              `json:"target"`
	AddedTrackIDs    []int64                `json:"added_track_ids"`
	Document         cue.Document           `json:"document"`
	InitialAdoptions []CUEInitialAdoption   `json:"initial_adoptions,omitempty"`
	InitialCredits   []CUEPerformerAdoption `json:"initial_credits,omitempty"`
}

func validCUERegistrationInput(input ReviewedCUE) bool {
	if input.ExpectedArchiveLinkID != nil {
		return *input.ExpectedArchiveLinkID >= 0 && input.ExpectedReleaseID > 0 && input.Preview.TargetDiscID > 0 && input.Registration == nil && len(input.Mappings) <= 99 && (*input.ExpectedArchiveLinkID == 0 || len(input.Mappings) > 0)
	}
	if input.ExpectedReleaseID != 0 {
		return false
	}
	if input.Registration == nil {
		return input.Preview.TargetDiscID > 0 && len(input.Mappings) > 0 && len(input.Mappings) <= 99
	}
	r := input.Registration
	if len(r.AdoptedFields) > 301 || len(r.AdoptedCredits) > 100 || len(r.Additions) == 0 || len(r.Additions)+len(input.Mappings) > 99 || input.Preview.TargetDiscID < 0 {
		return false
	}
	if input.Preview.TargetDiscID == 0 {
		if r.NewRelease == nil || r.NewDisc == nil || r.NewRelease.ID != 0 || r.NewDisc.ID != 0 || r.NewDisc.ReleaseID != 0 || len(input.Mappings) != 0 {
			return false
		}
	} else if r.NewRelease != nil || r.NewDisc != nil {
		return false
	}
	seen := map[int64]bool{}
	for _, m := range input.Mappings {
		seen[int64(m.Number)] = true
	}
	for _, a := range r.Additions {
		if a.ID != 0 || a.DiscID != input.Preview.TargetDiscID || a.Number == nil || *a.Number < 1 || *a.Number > 99 || seen[*a.Number] || !validOptionalReleaseText(a.Title) || !validOptionalReleaseText(a.RawNumber) {
			return false
		}
		seen[*a.Number] = true
	}
	return true
}

func applyCUERegistrationTx(ctx context.Context, tx *sql.Tx, p CUERegistrationProposal, input CUERegistrationInput) (*CUERegistrationResult, []CUETrackMapping, error) {
	// 只允许实际采样可确认、明确无既有目标的轨号；未知或重号不自动补齐。
	states := map[int]string{}
	for _, t := range p.Tracks {
		states[t.Number] = t.State
	}
	var discID int64
	expected := "new"
	if p.Preview.Target != nil {
		expected, discID = "missing", p.Preview.Target.Disc.ID
		if len(p.Preview.Target.Tracks)+len(input.Additions) > 99 {
			return nil, nil, ErrInvalidReleaseData
		}
	}
	for _, a := range input.Additions {
		if states[int(*a.Number)] != expected {
			return nil, nil, ErrReleaseConflict
		}
	}
	selected, err := reviewCUEInitialFields(p, input)
	if err != nil {
		return nil, nil, err
	}
	out := &CUERegistrationResult{Document: p.Document, AddedTrackIDs: []int64{}}
	if p.Preview.Target == nil {
		r, err := createRelease(ctx, tx, *input.NewRelease)
		if err != nil {
			return nil, nil, err
		}
		d := *input.NewDisc
		d.ReleaseID = r.ID
		d, err = createDisc(ctx, tx, d)
		if err != nil {
			return nil, nil, err
		}
		discID, out.CreatedRelease = d.ID, true
	}
	var mappings []CUETrackMapping
	for _, a := range input.Additions {
		a.DiscID = discID
		v, err := createReleaseTrack(ctx, tx, a)
		if err != nil {
			return nil, nil, err
		}
		out.AddedTrackIDs = append(out.AddedTrackIDs, v.ID)
		mappings = append(mappings, CUETrackMapping{Number: int(*v.Number), TrackID: v.ID})
	}
	target, err := readCUETarget(ctx, tx, discID)
	if err != nil {
		return nil, nil, err
	}
	out.Target = *target
	for _, field := range selected {
		id := target.Release.ID
		if field.TrackNumber != 0 {
			id = 0
			for _, m := range mappings {
				if m.Number == field.TrackNumber {
					id = m.TrackID
					break
				}
			}
		}
		if id <= 0 {
			return nil, nil, ErrReleaseConflict
		}
		if field.Field == "comment" || field.Field == "genres" {
			kind := "release"
			if field.TrackNumber > 0 {
				kind = "track"
			}
			if err := writeCUEInitialExtraTx(ctx, tx, kind, id, field); err != nil {
				return nil, nil, err
			}
		}
		out.InitialAdoptions = append(out.InitialAdoptions, CUEInitialAdoption{CUEInitialField: field, TargetID: id})
	}
	if err := applyCUEPerformerSelections(ctx, tx, p, input.AdoptedCredits, out, mappings); err != nil {
		return nil, nil, err
	}
	return out, mappings, nil
}

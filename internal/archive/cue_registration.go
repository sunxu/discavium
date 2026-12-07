package archive

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"

	"github.com/sunxu/discavium/internal/cue"
)

// CUERegistrationProposal 是只读建档建议，明确分开原始声明、真实采样证据与管理草稿。
// 轨号只是有限候选收窄条件；没有自动映射、自动采用字段或发行身份确认。
type CUERegistrationProposal struct {
	Preview      CUEPreview             `json:"preview"`
	Document     cue.Document           `json:"document"`
	DraftRelease *Release               `json:"draft_release,omitempty"`
	DraftDisc    *Disc                  `json:"draft_disc,omitempty"`
	Tracks       []CUERegistrationTrack `json:"tracks"`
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
		out.DraftRelease = &Release{CatalogNumber: uniqueCUEField(doc.Fields, "CATALOG")}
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
	return out, nil
}

// PreviewCUERegistration 复用既有实际采样预览及持有句柄；不重新打开任意源、不写入。
// 后续正式确认必须重新核验相同预览令牌、目标与全部明确选择。
func (s *Store) PreviewCUERegistration(ctx context.Context, req CUEPreviewRequest) (CUERegistrationProposal, error) {
	var out CUERegistrationProposal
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
		data, err := io.ReadAll(cancellableReader{ctx, io.NewSectionReader(c.file, 0, frozen.cue.size)})
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		if int64(len(data)) != frozen.cue.size || hex.EncodeToString(sum[:]) != p.CUESHA256 || !cueSourceStable(frozen, c, audio) {
			return ErrReleaseConflict
		}
		decoded, _, err := cue.DecodeText(data, p.DecodedEncoding)
		if err != nil {
			return err
		}
		doc, err := cue.ParseDocument(decoded)
		if err != nil {
			return fmt.Errorf("%w: %v", ErrCUEPlan, err)
		}
		out, err = proposeCUERegistration(p, doc)
		return err
	})
	if err != nil {
		return CUERegistrationProposal{}, err
	}
	return out, nil
}

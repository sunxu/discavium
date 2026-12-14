package archive

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"

	"github.com/sunxu/discavium/internal/cue"
)

// PERFORMER 只证明署名文本，不证明同名 Artist 是同一实体。
type CUEPerformerCandidate struct {
	TrackNumber int    `json:"track_number"`
	Value       string `json:"value"`
	Lines       []int  `json:"lines"`
}

// Key 仅在本次确认内有效。只有显式选择同一草案键才共用新身份。
type CUEArtistDraft struct {
	Key  int    `json:"key"`
	Name string `json:"name"`
}

type CUEPerformerSelection struct {
	CUEPerformerCandidate
	ArtistID  int64           `json:"artist_id"`
	NewArtist *CUEArtistDraft `json:"new_artist,omitempty"`
}

type CUEPerformerAdoption struct {
	CUEPerformerSelection
	TargetID int64 `json:"target_id"`
}

func cuePerformerCandidates(p CUERegistrationProposal) []CUEPerformerCandidate {
	out := []CUEPerformerCandidate{}
	add := func(number int, fields []cue.DocumentField) {
		value := uniqueCUEField(fields, "PERFORMER")
		if value == nil {
			return
		}
		v := CUEPerformerCandidate{TrackNumber: number, Value: *value}
		for _, f := range fields {
			if f.Key == "PERFORMER" {
				if f.Line <= 0 {
					return
				}
				v.Lines = append(v.Lines, f.Line)
			}
		}
		if len(v.Lines) > 0 {
			out = append(out, v)
		}
	}
	if p.DraftRelease != nil {
		add(0, p.Document.Fields)
	}
	for _, t := range p.Tracks {
		if t.Draft == nil {
			continue
		}
		for _, source := range p.Document.Tracks {
			if source.Number == t.Number {
				add(t.Number, source.Fields)
				break
			}
		}
	}
	return out
}

// 仅为本次新建发行或补齐的新轨登记一个完整原始署名。
// 不分割人名、不猜测角色/连接语、不修改既有对象、不按名称合并 Artist。
func applyCUEPerformerSelections(ctx context.Context, tx *sql.Tx, p CUERegistrationProposal, selections []CUEPerformerSelection, out *CUERegistrationResult, mappings []CUETrackMapping) error {
	// Check existing identities before allocating any new IDs in this transaction.
	existing := make([]ArtistCredit, 0, len(selections))
	for _, v := range selections {
		if v.NewArtist == nil {
			if v.ArtistID <= 0 {
				return ErrInvalidReleaseData
			}
			existing = append(existing, ArtistCredit{ArtistID: v.ArtistID})
		}
	}
	if err := validateBatchArtists(ctx, tx, existing); err != nil {
		return err
	}
	seen := map[int]bool{}
	drafts := map[int]Artist{}
	for _, v := range selections {
		if seen[v.TrackNumber] || len(v.Lines) == 0 ||
			(v.NewArtist == nil && v.ArtistID <= 0) ||
			(v.NewArtist != nil && (v.ArtistID != 0 || v.NewArtist.Key < 1 || v.NewArtist.Key > 100 || !validReleaseText(v.NewArtist.Name))) {
			return ErrInvalidReleaseData
		}
		seen[v.TrackNumber] = true
		found := false
		for _, c := range p.InitialCredits {
			if c.TrackNumber == v.TrackNumber && c.Value == v.Value && slices.Equal(c.Lines, v.Lines) {
				found = true
				break
			}
		}
		if !found {
			return ErrReleaseConflict
		}
		kind, id := "release", out.Target.Release.ID
		if v.TrackNumber == 0 {
			if !out.CreatedRelease {
				return ErrReleaseConflict
			}
		} else {
			kind, id = "track", 0
			for _, m := range mappings {
				if m.Number == v.TrackNumber {
					id = m.TrackID
					break
				}
			}
		}
		if id <= 0 {
			return ErrReleaseConflict
		}
		if v.NewArtist != nil {
			draft := *v.NewArtist
			artist, ok := drafts[draft.Key]
			if ok && artist.Name != draft.Name {
				return ErrReleaseConflict
			}
			if !ok {
				var err error
				artist, err = createArtist(ctx, tx, Artist{Name: draft.Name})
				if err != nil {
					return err
				}
				drafts[draft.Key] = artist
			}
			v.ArtistID = artist.ID
		}
		credits := []ArtistCredit{{ArtistID: v.ArtistID, CreditedName: v.Value}}
		if err := validateBatchArtists(ctx, tx, credits); err != nil {
			return err
		}
		parent, table, key, err := creditTarget(kind)
		if err != nil {
			return err
		}
		if err := setCreditsTx(ctx, tx, id, credits, parent, table, key); err != nil {
			return err
		}
		out.InitialCredits = append(out.InitialCredits, CUEPerformerAdoption{CUEPerformerSelection: v, TargetID: id})
	}
	return nil
}

// 凭据已写入同一确认事务；关联当前新建的署名历史行，不另建管理值。
func attachCUEPerformerEvidence(ctx context.Context, tx *sql.Tx, receipt CUEConfirmationReceipt) error {
	if receipt.Registration == nil {
		return nil
	}
	for _, v := range receipt.Registration.InitialCredits {
		kind := "release"
		fields := receipt.Registration.Document.Fields
		if v.TrackNumber != 0 {
			kind, fields = "track", nil
			for _, t := range receipt.Registration.Document.Tracks {
				if t.Number == v.TrackNumber {
					fields = t.Fields
					break
				}
			}
		}
		source := CUEInitialSource{RequestKey: receipt.RequestKey, CUEVersionID: receipt.Preview.Request.CUE.VersionID, CUESHA256: receipt.Preview.CUESHA256, CUEPath: receipt.Preview.CUEPath, TrackNumber: v.TrackNumber}
		for _, line := range v.Lines {
			for _, f := range fields {
				if f.Line == line && f.Key == "PERFORMER" && f.Value == v.Value {
					source.Fields = append(source.Fields, f)
					break
				}
			}
		}
		if len(source.Fields) != len(v.Lines) || len(source.Fields) == 0 {
			return ErrReleaseConflict
		}
		raw, err := json.Marshal(source)
		if err != nil {
			return err
		}
		_, table, key, err := creditTarget(kind)
		if err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, "UPDATE "+table+" SET cue_request_key=?,cue_source_json=? WHERE "+key+"=? AND position=1 AND ended_at IS NULL AND artist_id=? AND credited_name=?", receipt.RequestKey, string(raw), v.TargetID, v.ArtistID, v.Value)
		if err != nil {
			return err
		}
		if err := releaseUpdateResult(res); err != nil {
			return err
		}
	}
	return nil
}

package archive

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"strings"
)

type CUETargetTrack struct {
	Track       ReleaseTrack `json:"track"`
	ActiveLinks int          `json:"active_links"`
}

type CUETarget struct {
	Release Release          `json:"release"`
	Disc    Disc             `json:"disc"`
	Tracks  []CUETargetTrack `json:"tracks"`
}

// 目标结构和当前关联参与预览令牌，不按曲序自动确认。
func readCUETarget(ctx context.Context, tx *sql.Tx, discID int64) (*CUETarget, error) {
	d, err := readDisc(ctx, tx, discID)
	if err != nil {
		return nil, err
	}
	r, err := readRelease(ctx, tx, d.ReleaseID)
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT t.id,t.disc_id,t.number,t.raw_number,t.title,
 (SELECT count(*) FROM track_asset_link l WHERE l.track_id=t.id AND l.ended_at IS NULL)
 FROM release_track t WHERE t.disc_id=? ORDER BY t.id LIMIT 100`, discID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := &CUETarget{Release: r, Disc: d, Tracks: []CUETargetTrack{}}
	for rows.Next() {
		var v CUETargetTrack
		if err := rows.Scan(&v.Track.ID, &v.Track.DiscID, &v.Track.Number, &v.Track.RawNumber, &v.Track.Title, &v.ActiveLinks); err != nil {
			return nil, err
		}
		out.Tracks = append(out.Tracks, v)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out.Tracks) > 99 {
		return nil, ErrInvalidReleaseData
	}
	return out, nil
}

type CUETrackMapping struct {
	Number               int   `json:"number"`
	TrackID              int64 `json:"track_id"`
	ManualCorrespondence bool  `json:"manual_correspondence,omitempty"`
}

// 跨曲位只接受明确人工对应；目标仍须属于固定目标碟，且没有活动音源。
func cueMappingTargetAllowed(target CUETargetTrack, mapping CUETrackMapping, discID int64) bool {
	return target.Track.ID == mapping.TrackID && target.Track.DiscID == discID && target.ActiveLinks == 0 && target.Track.Number != nil && (mapping.ManualCorrespondence || *target.Track.Number == int64(mapping.Number))
}

type ReviewedCUE struct {
	RequestKey            string                         `json:"request_key"`
	Preview               CUEPreviewRequest              `json:"preview"`
	Token                 string                         `json:"token"`
	Coverage              string                         `json:"coverage"`
	Mappings              []CUETrackMapping              `json:"mappings"`
	Unassociated          []int                          `json:"unassociated,omitempty"`
	Registration          *CUERegistrationInput          `json:"registration,omitempty"`
	ExpectedArchiveLinkID *int64                         `json:"expected_archive_link_id,omitempty"`
	ExpectedReleaseID     int64                          `json:"expected_release_id,omitempty"`
	Recheck               *IndependentCollectionEvidence `json:"recheck,omitempty"`
}
type CUEConfirmedTrack struct {
	CUETrackMapping
	LinkID            int64   `json:"track_asset_link_id"`
	AdditionalLinkIDs []int64 `json:"additional_track_asset_link_ids,omitempty"`
}
type CUEConfirmationReceipt struct {
	RequestKey           string                         `json:"request_key"`
	ArchiveReleaseLinkID int64                          `json:"archive_release_link_id"`
	Preview              CUEPreview                     `json:"preview"`
	Mappings             []CUEConfirmedTrack            `json:"mappings"`
	Unassociated         []int                          `json:"unassociated,omitempty"`
	Coverage             string                         `json:"coverage"`
	ConfirmedAt          string                         `json:"confirmed_at"`
	Registration         *CUERegistrationResult         `json:"registration,omitempty"`
	ReleaseTrackCount    *int                           `json:"release_track_count,omitempty"`
	Replaced             []FixedSourceState             `json:"replaced,omitempty"`
	RecheckedEvidence    *IndependentCollectionEvidence `json:"rechecked_evidence,omitempty"`
	RecheckEvidenceID    int64                          `json:"recheck_evidence_id,omitempty"`
}

func readCUEReceipt(ctx context.Context, db metadataReader, key, digest string) (CUEConfirmationReceipt, bool, error) {
	var out CUEConfirmationReceipt
	var saved, raw string
	err := db.QueryRowContext(ctx, "SELECT request_hash,receipt_json FROM cue_confirmation WHERE request_key=?", key).Scan(&saved, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return out, false, nil
	}
	if err != nil {
		return out, false, err
	}
	if saved != digest {
		return out, false, ErrReleaseConflict
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return CUEConfirmationReceipt{}, false, err
	}
	if out.RecheckEvidenceID > 0 {
		var result string
		if err := db.QueryRowContext(ctx, `SELECT r.result_json FROM collection_evidence_receipt r JOIN collection_evidence_review_event e ON e.request_key=r.request_key WHERE r.request_key=? AND e.evidence_id=? AND e.action='recheck'`, key, out.RecheckEvidenceID).Scan(&result); err != nil {
			return CUEConfirmationReceipt{}, false, err
		}
		var v IndependentCollectionEvidence
		if err := json.Unmarshal([]byte(result), &v); err != nil {
			return CUEConfirmationReceipt{}, false, err
		}
		if v.EvidenceID != out.RecheckEvidenceID || len(out.Mappings) != 1 || v.CurrentAnchorID != out.Mappings[0].LinkID {
			return CUEConfirmationReceipt{}, false, ErrReleaseConflict
		}
		out.RecheckedEvidence = &v
	}
	return out, true, nil
}

// ConfirmCUE 仅接受明确选择的目标碟、曲目及最新令牌，单事务保存原关系和凭据。
// 可选登记只创建明确审核的新实体，不修改既有资料；历史重试不恢复已解除关系。
func (s *Store) ConfirmCUE(ctx context.Context, input ReviewedCUE) (CUEConfirmationReceipt, error) {
	return s.confirmCUEAuthorized(ctx, input, nil)
}

func (s *Store) confirmCUEAuthorized(ctx context.Context, input ReviewedCUE, replacement *cueReplacementAuthorization) (CUEConfirmationReceipt, error) {
	var out CUEConfirmationReceipt
	if replacement != nil && (!replacement.Acknowledged || len(replacement.Token) != 64 || !validCUEReplacementInput(input)) {
		return out, ErrInvalidReleaseData
	}
	if len(input.RequestKey) < 16 || len(input.RequestKey) > 128 || strings.TrimSpace(input.RequestKey) != input.RequestKey || len(input.Token) != 64 || !validCUERegistrationInput(input) || (input.Coverage != "unknown" && input.Coverage != "partial" && input.Coverage != "whole") {
		// 归属范围只接受显式人工声明；不依据 CUE 曲目数量推断整版或完整原抓。
		return out, ErrInvalidReleaseData
	}
	seenN, seenT := map[int]bool{}, map[int64]bool{}
	for _, m := range input.Mappings {
		if m.Number < 1 || m.Number > 99 || m.TrackID <= 0 || seenN[m.Number] || seenT[m.TrackID] {
			return out, ErrInvalidReleaseData
		}
		seenN[m.Number], seenT[m.TrackID] = true, true
	}
	var request any = input
	if replacement != nil {
		request = struct {
			Review      ReviewedCUE
			Replacement cueReplacementAuthorization
		}{input, *replacement}
	}
	raw, err := json.Marshal(request)
	if err != nil {
		return out, err
	}
	digest := sha256.Sum256(raw)
	hash := hex.EncodeToString(digest[:])
	if old, ok, err := readCUEReceipt(ctx, s.db, input.RequestKey, hash); err != nil || ok {
		return old, err
	}
	if len(input.Preview.ExcludedAudio) > 0 || input.Preview.ExpectedCUESHA256 != "" || len(input.Unassociated) > 0 {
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
	_, err = s.previewCUE(ctx, input.Preview, func(p CUEPreview, frozen cuePreviewSource, c *verifiedObservation, audio []*verifiedObservation) error {
		if p.Token != input.Token || input.Registration == nil && p.Target == nil {
			return ErrReleaseConflict
		}
		var proposal CUERegistrationProposal
		if replacement != nil {
			// 在下方写事务内核对旧关系并执行复合资源预检。
		} else if input.Registration == nil {
			if err := s.preflightCUEConfirmation(ctx, p, input.Mappings, audio); err != nil {
				return err
			}
		} else {
			var err error
			proposal, err = readCUERegistrationProposal(ctx, p, frozen, c, audio)
			if err != nil {
				return err
			}
		}
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if old, ok, err := readCUEReceipt(ctx, tx, input.RequestKey, hash); err != nil {
			return err
		} else if ok {
			out = old
			return tx.Commit()
		}
		if err := validateRegisteredCUERebind(ctx, tx, input.Preview, p.CUESHA256); err != nil {
			return err
		}
		now, err := readCUEPreviewSource(ctx, tx, input.Preview)
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(now, frozen) || !cueSourceStable(frozen, c, audio) {
			return ErrReleaseConflict
		}
		var replaced []FixedSourceState
		if replacement != nil {
			v, work, err := s.readCUEFixedReplacementPreview(ctx, tx, input, p, audio)
			if err != nil {
				return err
			}
			if v.Token != replacement.Token {
				return ErrReleaseConflict
			}
			if err := s.preflightCUEConfirmationTx(ctx, work, input.Mappings, audio, tx); err != nil {
				return err
			}
			replaced = v.Previous
			if err := endFixedSourceStates(ctx, tx, replaced); err != nil {
				return err
			}
		}
		receipt, err := s.applyReviewedCUETx(ctx, tx, input, hash, p, proposal, frozen, c, audio, replaced...)
		if err != nil {
			return err
		}
		if err = tx.Commit(); err != nil {
			return err
		}
		out = receipt
		return nil
	})
	if err != nil {
		return CUEConfirmationReceipt{}, err
	}
	return out, nil
}

// 调用方已在持有的真实源句柄上核查采样，并在同一事务内重验来源及目标。
// 这里仅复用正式确认写入；不提交事务，由外层统一决定提交或回滚。
func (s *Store) applyReviewedCUETx(ctx context.Context, tx *sql.Tx, input ReviewedCUE, hash string, p CUEPreview, proposal CUERegistrationProposal, frozen cuePreviewSource, c *verifiedObservation, audio []*verifiedObservation, replaced ...FixedSourceState) (CUEConfirmationReceipt, error) {
	var err error
	work := p
	if len(replaced) != 0 {
		work = cueReplacementTarget(p, replaced)
	}
	mappings := append([]CUETrackMapping(nil), input.Mappings...)
	var registration *CUERegistrationResult
	if input.Registration != nil {
		var added []CUETrackMapping
		registration, added, err = applyCUERegistrationTx(ctx, tx, proposal, *input.Registration)
		if err != nil {
			return CUEConfirmationReceipt{}, err
		}
		work.Target = &registration.Target
		mappings = append(mappings, added...)
		// 新曲目在同一事务内可读取真实生效资料和封面；不跳过复合资源预检。
		if err := s.preflightCUEConfirmationTx(ctx, work, mappings, audio, tx); err != nil {
			return CUEConfirmationReceipt{}, err
		}
	}
	// 发行详情的严格确认独立核验归属身份，避免预览后新增或解除关系被默默接受。
	// 零映射仅允许建立新归属；既有普通 CUE 请求继续使用原契约。
	if input.ExpectedArchiveLinkID != nil {
		if work.Target == nil || work.Target.Release.ID != input.ExpectedReleaseID {
			return CUEConfirmationReceipt{}, ErrReleaseConflict
		}
		var currentID int64
		var coverage string
		err = tx.QueryRowContext(ctx, "SELECT id,coverage FROM archive_release_link WHERE archive_id=? AND release_id=? AND ended_at IS NULL", input.Preview.ArchiveID, work.Target.Release.ID).Scan(&currentID, &coverage)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return CUEConfirmationReceipt{}, err
		}
		if currentID != *input.ExpectedArchiveLinkID || (currentID != 0 && (coverage != input.Coverage || len(mappings) == 0)) {
			return CUEConfirmationReceipt{}, ErrReleaseConflict
		}
	}
	if input.Recheck != nil {
		if len(replaced) != 0 || input.Registration != nil || input.ExpectedArchiveLinkID == nil || len(mappings) != 1 || work.Target == nil {
			return CUEConfirmationReceipt{}, ErrInvalidReleaseData
		}
		if err = validateEvidenceRecheck(ctx, tx, input.Recheck, work.Target.Release.ID, input.Preview.ArchiveID, mappings[0].TrackID); err != nil {
			return CUEConfirmationReceipt{}, err
		}
	}
	link, err := confirmArchiveReleaseTx(ctx, tx, input.Preview.ArchiveID, work.Target.Release.ID, input.Coverage)
	if err != nil {
		return CUEConfirmationReceipt{}, err
	}
	// 以同一确认事务内的全部登记曲位为分母；目标碟仍由实际目标结构提供。
	var releaseTrackCount int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE d.release_id=?", work.Target.Release.ID).Scan(&releaseTrackCount); err != nil {
		return CUEConfirmationReceipt{}, err
	}
	receipt := CUEConfirmationReceipt{RequestKey: input.RequestKey, ArchiveReleaseLinkID: link, Preview: p, Coverage: input.Coverage, ConfirmedAt: associationStamp(), Registration: registration, ReleaseTrackCount: &releaseTrackCount, Unassociated: append([]int(nil), input.Unassociated...), Replaced: replaced}
	for _, mapping := range mappings {
		var target *CUETargetTrack
		for i := range work.Target.Tracks {
			if work.Target.Tracks[i].Track.ID == mapping.TrackID {
				target = &work.Target.Tracks[i]
				break
			}
		}
		if target == nil || !cueMappingTargetAllowed(*target, mapping, work.Target.Disc.ID) {
			return CUEConfirmationReceipt{}, ErrReleaseConflict
		}
		var track *CUETrackPreview
		for i := range p.Tracks {
			if p.Tracks[i].Number == mapping.Number {
				track = &p.Tracks[i]
				break
			}
		}
		if track == nil || !track.Confirmable {
			return CUEConfirmationReceipt{}, ErrReleaseConflict
		}
		spans, ok := cuePhysicalSpans(*track, len(audio), s.virtualConfig.MaxHandles)
		if !ok {
			return CUEConfirmationReceipt{}, ErrReleaseConflict
		}
		var ids []int64
		for _, span := range spans {
			binding := input.Preview.audioBindings()[span.Source]
			// 包括同事务已写入的区间，不允许任何活动重叠。
			var conflict bool
			err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM track_asset_link l JOIN audio_asset a ON a.id=l.asset_id
 WHERE l.archive_release_link_id=? AND l.ended_at IS NULL AND a.content_version_id=? AND a.start_frame<? AND a.end_frame>?)`,
				link, binding.VersionID, span.End, span.Start).Scan(&conflict)
			if err != nil {
				return CUEConfirmationReceipt{}, err
			}
			if conflict {
				return CUEConfirmationReceipt{}, ErrReleaseConflict
			}
			id, err := confirmTrackAssetRangeTx(ctx, tx, mapping.TrackID, link, binding.MemberID, binding.VersionID, &assetSampleRange{span.Start, span.End})
			if err != nil {
				return CUEConfirmationReceipt{}, err
			}
			ids = append(ids, id)
		}
		receipt.Mappings = append(receipt.Mappings, CUEConfirmedTrack{CUETrackMapping: mapping, LinkID: ids[0], AdditionalLinkIDs: append([]int64(nil), ids[1:]...)})
	}
	if input.Recheck != nil {
		receipt.RecheckEvidenceID = input.Recheck.EvidenceID
	}
	raw, err := json.Marshal(receipt)
	if err != nil {
		return CUEConfirmationReceipt{}, err
	}
	if len(raw) > 1<<20 {
		return CUEConfirmationReceipt{}, ErrInvalidReleaseData
	}
	row, err := tx.ExecContext(ctx, `INSERT INTO cue_confirmation(request_key,request_hash,archive_release_link_id,cue_version_id,audio_version_id,receipt_json,confirmed_at) VALUES(?,?,?,?,?,?,?)`, input.RequestKey, hash, link, input.Preview.CUE.VersionID, input.Preview.Audio.VersionID, string(raw), receipt.ConfirmedAt)
	if err != nil {
		return CUEConfirmationReceipt{}, err
	}
	id, err := row.LastInsertId()
	if err != nil {
		return CUEConfirmationReceipt{}, err
	}
	if err := attachCUEPerformerEvidence(ctx, tx, receipt); err != nil {
		return CUEConfirmationReceipt{}, err
	}
	for _, m := range receipt.Mappings {
		for position, linkID := range append([]int64{m.LinkID}, m.AdditionalLinkIDs...) {
			if _, err = tx.ExecContext(ctx, "INSERT INTO cue_confirmation_track(track_asset_link_id,confirmation_id,cue_track_number,physical_position) VALUES(?,?,?,?)", linkID, id, m.Number, position); err != nil {
				return CUEConfirmationReceipt{}, err
			}
		}
		if len(m.AdditionalLinkIDs) > 0 {
			if _, err := readVirtualCompositeEvidence(ctx, tx, m.TrackID, m.LinkID); err != nil {
				return CUEConfirmationReceipt{}, err
			}
		}
	}
	if input.Recheck != nil {
		receipt.RecheckedEvidence, err = recordEvidenceRecheck(ctx, tx, input.Recheck, receipt.Mappings[0].LinkID, input.RequestKey)
		if err != nil {
			return CUEConfirmationReceipt{}, err
		}
		// 固定 CUE 回执保存证据 ID；重放时从同事务不可变证据回执读取完整快照。
	}
	// 小型 CUE 再读原字节摘要，音频已在同一持有句柄中逐帧核查。
	data, err := io.ReadAll(io.NewSectionReader(c.file, 0, frozen.cue.size))
	if err != nil {
		return CUEConfirmationReceipt{}, err
	}
	sum := sha256.Sum256(data)
	if int64(len(data)) != frozen.cue.size || hex.EncodeToString(sum[:]) != p.CUESHA256 || !cueSourceStable(frozen, c, audio) {
		return CUEConfirmationReceipt{}, ErrReleaseConflict
	}
	return receipt, nil
}

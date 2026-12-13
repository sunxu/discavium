package archive

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/sunxu/discavium/internal/cue"
)

// 组内每条物理关联仍引用真实资产。顺序及声明静音取自固定收据。
type virtualCompositePart struct {
	Ref         VirtualTrackSource
	Start, End  int64
	FrameSHA256 string
	observed    verifySource
	detail      VersionDetail
}

type virtualCompositeEvidence struct {
	ConfirmationID int64
	Number         int
	CUESHA256      string
	Encoding       cue.Encoding
	Parts          []virtualCompositePart
	Spans          []cue.Span
	observed       verifySource
}

// 只核查固定分组，不写业务或现场数据。
// anchor 必须为收据中的首个物理关系；所有物理区间按收据顺序逐项比对。
func readVirtualCompositeEvidence(ctx context.Context, tx *sql.Tx, trackID, anchor int64, caches ...*virtualCUESourceCache) (*virtualCompositeEvidence, error) {
	var e virtualCompositeEvidence
	var archiveLink, cueVersion, audioVersion int64
	var raw string
	err := tx.QueryRowContext(ctx, `SELECT c.id,t.cue_track_number,c.archive_release_link_id,c.cue_version_id,c.audio_version_id,c.receipt_json
 FROM cue_confirmation_track t JOIN cue_confirmation c ON c.id=t.confirmation_id
 WHERE t.track_asset_link_id=? AND t.physical_position=0`, anchor).Scan(&e.ConfirmationID, &e.Number, &archiveLink, &cueVersion, &audioVersion, &raw)
	if err != nil {
		return nil, err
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
		q.DecodedEncoding == cue.EncodingAuto || !validPartialCUEReceipt(q) || !validCUEDigest(q.CUESHA256) {
		return nil, ErrReleaseConflict
	}
	mapped := 0
	var expectedIDs []int64
	for _, m := range receipt.Mappings {
		if m.TrackID == trackID || m.Number == e.Number {
			if m.TrackID != trackID || m.Number != e.Number || m.LinkID != anchor {
				return nil, ErrReleaseConflict
			}
			mapped++
			expectedIDs = append([]int64{m.LinkID}, m.AdditionalLinkIDs...)
		}
	}
	if mapped != 1 {
		return nil, ErrReleaseConflict
	}
	var selected *CUETrackPreview
	for i := range q.Tracks {
		if q.Tracks[i].Number == e.Number {
			if selected != nil {
				return nil, ErrReleaseConflict
			}
			selected = &q.Tracks[i]
		}
	}
	if selected == nil || !selected.Confirmable || e.Number <= 0 || len(selected.Spans) > 200 {
		return nil, ErrReleaseConflict
	}
	bindings := req.audioBindings()
	evidence := append([]CUEAudioEvidence{{q.AudioPath, q.FrameEvidenceSHA256}}, q.AdditionalEvidence...)
	if len(bindings) != len(evidence) {
		return nil, ErrReleaseConflict
	}
	req.TargetDiscID = 0
	frozen, err := readVirtualCUESource(ctx, tx, req, caches...)
	if err != nil || q.CUEPath != frozen.cue.path {
		return nil, ErrReleaseConflict
	}
	sources := frozen.audioSources()
	// 不过滤失效成员，否则可能将复合组退化为单源。一次读取所有历史组员。
	rows, err := tx.QueryContext(ctx, `SELECT t.physical_position,l.id,l.track_id,l.asset_id,a.content_version_id,l.archive_member_id,
 l.archive_release_link_id,a.start_frame,a.end_frame,
 (l.ended_at IS NULL AND ar.ended_at IS NULL AND m.ended_at IS NULL AND ar.archive_id=m.archive_id AND ar.archive_id=? AND ar.release_id=d.release_id AND v.original_file_id=m.original_file_id)
 FROM cue_confirmation_track t JOIN track_asset_link l ON l.id=t.track_asset_link_id
 JOIN audio_asset a ON a.id=l.asset_id JOIN content_version v ON v.id=a.content_version_id
 JOIN archive_release_link ar ON ar.id=l.archive_release_link_id JOIN archive_member m ON m.id=l.archive_member_id
 JOIN release_track rt ON rt.id=l.track_id JOIN disc d ON d.id=rt.disc_id
 WHERE t.confirmation_id=? AND t.cue_track_number=? ORDER BY t.physical_position LIMIT 201`, req.ArchiveID, e.ConfirmationID, e.Number)
	if err != nil {
		return nil, err
	}
	type member struct {
		position     int
		ref          VirtualTrackSource
		member, link int64
		start, end   int64
		active       bool
	}
	var members []member
	for rows.Next() {
		var m member
		if err := rows.Scan(&m.position, &m.ref.LinkID, &m.ref.TrackID, &m.ref.AssetID, &m.ref.VersionID, &m.member, &m.link, &m.start, &m.end, &m.active); err != nil {
			rows.Close()
			return nil, err
		}
		members = append(members, m)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	if len(members) < 2 || len(members) > 100 || len(expectedIDs) != len(members) {
		return nil, ErrVirtualSourceAmbiguous
	}
	var active int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM track_asset_link WHERE track_id=? AND ended_at IS NULL", trackID).Scan(&active); err != nil {
		return nil, err
	}
	if active != len(members) {
		return nil, ErrVirtualSourceAmbiguous
	}
	var total int64
	for _, span := range selected.Spans {
		if span.Start < 0 || span.End <= span.Start || span.End-span.Start >= 1<<36-total {
			return nil, ErrReleaseConflict
		}
		total += span.End - span.Start
		if span.Source == -1 && span.Start == 0 {
			e.Spans = append(e.Spans, span)
			continue
		}
		if span.Source < 0 || span.Source >= len(bindings) || cueExcluded(req.ExcludedAudio, span.Source) || len(e.Parts) >= len(members) {
			return nil, ErrReleaseConflict
		}
		i := len(e.Parts)
		m, b, src, ev := members[i], bindings[span.Source], sources[span.Source], evidence[span.Source]
		if !m.active || m.position != i || m.ref.LinkID != expectedIDs[i] || m.ref.TrackID != trackID || m.link != archiveLink || m.member != b.MemberID ||
			m.ref.VersionID != b.VersionID || m.start != span.Start || m.end != span.End || src.observed.path != ev.Path ||
			!validCUEDigest(ev.FrameEvidenceSHA256) || src.detail.Metadata == nil ||
			uint64(span.End) > src.detail.Metadata.TotalSamples || int(src.detail.Metadata.SampleRate) != q.Rate ||
			int(src.detail.Metadata.BitsPerSample) != q.Bits {
			return nil, ErrReleaseConflict
		}
		if i == 0 && m.ref.LinkID != anchor {
			return nil, ErrReleaseConflict
		}
		var locationCount int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM location_binding b JOIN file_location l ON l.id=b.location_id
 JOIN storage_location s ON s.id=l.storage_id WHERE b.version_id=? AND b.ended_at IS NULL AND l.retired_at IS NULL
 AND b.observation_state='observed_unverified' AND s.scan_state='complete'
 AND NOT EXISTS(SELECT 1 FROM scan_run r WHERE r.storage_id=s.id AND r.state='running')`, b.VersionID).Scan(&locationCount); err != nil {
			return nil, err
		}
		if locationCount != 1 {
			return nil, ErrVirtualSourceAmbiguous
		}
		m.ref.LocationID = b.LocationID
		e.Parts = append(e.Parts, virtualCompositePart{m.ref, span.Start, span.End, ev.FrameEvidenceSHA256, src.observed, src.detail})
		span.Source = i
		e.Spans = append(e.Spans, span)
	}
	if len(e.Parts) != len(members) || total != selected.Samples {
		return nil, ErrReleaseConflict
	}
	e.CUESHA256, e.Encoding, e.observed = q.CUESHA256, q.DecodedEncoding, frozen.cue
	return &e, nil
}

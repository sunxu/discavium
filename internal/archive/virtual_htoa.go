package archive

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path"
	"reflect"
	"strings"

	"github.com/sunxu/discavium/internal/cue"
)

// HTOA 只从已核对且当前有效的第01轨确认收据派生；不是正式曲目或新资产。
// 首轨未明确确认时不自动推断收藏或输出来源。00轨不占普通属性表的 track_id。
func readVirtualHTOA(ctx context.Context, tx *sql.Tx, p virtualTrackPlan, naming string, caches ...*virtualCUESourceCache) (*frozenVirtualTrack, error) {
	var id int64
	switch {
	case p.cue != nil && p.cue.Number == 1:
		id = p.cue.ConfirmationID
	case p.composite != nil && p.composite.Number == 1:
		id = p.composite.ConfirmationID
	default:
		return nil, nil
	}
	var raw string
	if err := tx.QueryRowContext(ctx, "SELECT receipt_json FROM cue_confirmation WHERE id=?", id).Scan(&raw); err != nil {
		return nil, err
	}
	var receipt CUEConfirmationReceipt
	if len(raw) > 1<<20 || json.Unmarshal([]byte(raw), &receipt) != nil {
		return nil, ErrReleaseConflict
	}
	q, req := receipt.Preview, receipt.Preview.Request
	if !validPartialCUEReceipt(q) {
		return nil, ErrReleaseConflict
	}
	if req.Mode != cue.AppendGap {
		return nil, nil
	}
	var selected *CUETrackPreview
	for i := range q.Tracks {
		if q.Tracks[i].Number == 0 {
			if selected != nil {
				return nil, ErrReleaseConflict
			}
			selected = &q.Tracks[i]
		}
	}
	if selected == nil {
		return nil, nil
	}
	// No derived output may use an explicitly unverified FILE.
	for _, sp := range selected.Spans {
		if cueExcluded(req.ExcludedAudio, sp.Source) {
			return nil, nil
		}
	}
	if q.Rate <= 0 || q.DecodedEncoding == cue.EncodingAuto || !validCUEDigest(q.CUESHA256) || !reflect.DeepEqual(selected.Spans, q.Hidden) {
		return nil, ErrReleaseConflict
	}
	// 只输出实际原始采样，声明静音不属于 HTOA。
	var real, total int64
	for _, sp := range selected.Spans {
		if sp.Start < 0 || sp.End <= sp.Start || sp.End-sp.Start >= 1<<36-total || sp.Source < -1 {
			return nil, ErrReleaseConflict
		}
		total += sp.End - sp.Start
		if sp.Source >= 0 {
			real += sp.End - sp.Start
		}
	}
	if total != selected.Samples || real <= 0 || (!req.ShowShortHTOA && real <= 5*int64(q.Rate)) {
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
	e := &virtualCompositeEvidence{ConfirmationID: id, Number: 0, CUESHA256: q.CUESHA256, Encoding: q.DecodedEncoding, observed: frozen.cue}
	for _, sp := range selected.Spans {
		if sp.Source == -1 {
			continue
		}
		if sp.Source >= len(bindings) {
			return nil, ErrReleaseConflict
		}
		b, src, ev := bindings[sp.Source], sources[sp.Source], evidence[sp.Source]
		if !cueReceiptSourceMatches(q, sp.Source, src.detail, sp.End) || src.observed.path != ev.Path || !validCUEDigest(ev.FrameEvidenceSHA256) {
			return nil, ErrReleaseConflict
		}
		var locations int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM location_binding b JOIN file_location l ON l.id=b.location_id
 JOIN storage_location s ON s.id=l.storage_id WHERE b.version_id=? AND b.ended_at IS NULL AND l.retired_at IS NULL
 AND b.observation_state='observed_unverified' AND s.scan_state='complete'
 AND NOT EXISTS(SELECT 1 FROM scan_run r WHERE r.storage_id=s.id AND r.state='running')`, b.VersionID).Scan(&locations); err != nil {
			return nil, err
		}
		if locations != 1 {
			return nil, ErrVirtualSourceAmbiguous
		}
		// LinkID 为已确认的授权锚；AssetID=0 明确没有独立的正式采样资产。
		ref := VirtualTrackSource{TrackID: p.ref.TrackID, LinkID: p.ref.LinkID, VersionID: b.VersionID, LocationID: b.LocationID}
		e.Parts = append(e.Parts, virtualCompositePart{ref, sp.Start, sp.End, ev.FrameEvidenceSHA256, src.observed, src.detail})
		sp.Source = len(e.Parts) - 1
		e.Spans = append(e.Spans, sp)
	}
	if len(e.Parts) == 0 {
		return nil, ErrReleaseConflict
	}
	composite, err := freezeComposite(e)
	if err != nil {
		return nil, err
	}
	normalPath, err := virtualPath(p, naming)
	if err != nil {
		return nil, err
	}
	// 不继承01轨标题、曲目艺术家/编号等轨专属标签。正式 TRACKTOTAL 不增加。
	tags, err := virtualComments(p.metadata)
	if err != nil {
		return nil, err
	}
	comments := []string{"TITLE=HTOA", "TRACKNUMBER=00"}
	for _, tag := range tags {
		key, _, _ := strings.Cut(tag, "=")
		switch key {
		case "ALBUM", "ALBUMARTIST", "DISCNUMBER", "DISCTOTAL", "DATE", "EDITION", "LABEL", "CATALOGNUMBER":
			comments = append(comments, tag)
		}
	}
	file := VirtualFile{Path: path.Join(path.Dir(normalPath), fmt.Sprintf("00 - HTOA [c%d].flac", id)), TrackID: p.ref.TrackID, Source: e.Parts[0].Ref, HTOAConfirmationID: id, HeaderSize: 1}
	// 当前派生投影继承所属发行版封面；不采用01轨的独立封面。
	tr, err := readReleaseTrack(ctx, tx, p.ref.TrackID)
	if err != nil {
		return nil, err
	}
	disc, err := readDisc(ctx, tx, tr.DiscID)
	if err != nil {
		return nil, err
	}
	cover, err := readCoverView(ctx, tx, "release", disc.ReleaseID)
	if err != nil {
		return nil, err
	}
	entry := &frozenVirtualTrack{file: file, comments: comments, cover: cover.Effective.Image, composite: composite}
	if composite.Parts[0].SourceFormat != "" {
		entry.file.Format = "wav"
		entry.file.Path = path.Join(path.Dir(normalPath), fmt.Sprintf("00 - HTOA [c%d].wav", id))
		entry.cover = nil
		entry.comments = nil
		file = entry.file
		comments = nil
	}
	if entry.cover != nil {
		entry.file.HeaderSize += entry.cover.ByteLength
	}
	base, err := json.Marshal(struct {
		File     VirtualFile
		Comments []string
		Cover    *CoverImage
	}{file, comments, entry.cover})
	if err != nil {
		return nil, err
	}
	dep, err := compositeDependency(base, e)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(dep)
	entry.file.Dependency = hex.EncodeToString(sum[:])
	return entry, nil
}

// 先复用原共享索引、样本视图及租约计算精确属性；派生00不污染普通轨属性表。
// 初版只在当前快照保存00属性，下次准备重新计算；不新增缓存迁移。
func (v *VirtualSnapshot) prepareHTOA(ctx context.Context, entry *frozenVirtualTrack) error {
	if entry.file.Format == "wav" {
		return v.preparePCMHTOA(ctx, entry)
	}
	if len(entry.composite.Parts) > v.resources.maxHandles {
		return ErrVirtualResourceLimit
	}
	select {
	case v.resources.builders <- struct{}{}:
		defer func() { <-v.resources.builders }()
	case <-ctx.Done():
		return ctx.Err()
	}
	l, err := v.store.acquireComposite(ctx, v.resources, *entry)
	if err != nil {
		return err
	}
	defer l.close()
	view, err := l.build(ctx, v.resources, *entry)
	if err != nil {
		return err
	}
	var samples int64
	for _, sp := range entry.composite.Spans {
		samples += sp.End - sp.Start
	}
	if !l.stable() || view.TotalSamples() != samples {
		return ErrReleaseConflict
	}
	if err := v.store.checkCompositeCUE(entry.composite); err != nil {
		return err
	}
	entry.file.HeaderSize, entry.file.Size = view.HeaderSize(), view.Size()
	return nil
}

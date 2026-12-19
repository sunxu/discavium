package archive

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"sync"
	"sync/atomic"

	"github.com/sunxu/discavium/internal/flac"
)

var (
	ErrVirtualSourceUnavailable = errors.New("没有可用的已确认音频来源")
	ErrVirtualSourceAmbiguous   = errors.New("存在多个来源或位置，需要明确选择")
	errVirtualMissingLink       = fmt.Errorf("缺少有效固定音频关联: %w", ErrVirtualSourceUnavailable)
	errVirtualMissingLocation   = fmt.Errorf("固定版本无当前可用登记位置: %w", ErrVirtualSourceUnavailable)
	errVirtualInvalidRange      = fmt.Errorf("固定音频格式或范围不支持: %w", ErrVirtualSourceUnavailable)
	errVirtualSiteUnavailable   = fmt.Errorf("现场源文件无法安全打开: %w", ErrVirtualSourceUnavailable)
)

// VirtualTrackSource 只引用既有身份和固定版本；不创建第三套音频资产。
type VirtualTrackSource struct {
	TrackID    int64 `json:"track_id"`
	LinkID     int64 `json:"link_id"`
	AssetID    int64 `json:"asset_id"`
	VersionID  int64 `json:"version_id"`
	LocationID int64 `json:"location_id"`
}

type virtualTrackPlan struct {
	ref       VirtualTrackSource
	observed  verifySource
	detail    VersionDetail
	metadata  EffectiveMetadata
	cover     CoverView
	cue       *virtualCUEEvidence
	composite *virtualCompositeEvidence
}

// 先完整核对有效人工关联，再核对当前固定版本。即使另一候选离线，
// 也不擅自择优；首轮也不允许多位置的自动切换。
func readVirtualTrackPlan(ctx context.Context, tx *sql.Tx, trackID int64) (virtualTrackPlan, error) {
	return readVirtualTrackPlanWithParents(ctx, tx, trackID, nil)
}

func readVirtualTrackPlanWithParents(ctx context.Context, tx *sql.Tx, trackID int64, parents *effectiveParents, caches ...*virtualCUESourceCache) (virtualTrackPlan, error) {
	var p virtualTrackPlan
	p.ref.TrackID = trackID
	if _, err := readReleaseTrack(ctx, tx, trackID); err != nil {
		return p, err
	}
	const links = `SELECT l.id,l.asset_id,a.content_version_id,a.start_frame,a.end_frame,EXISTS(SELECT 1 FROM cue_confirmation_track c WHERE c.track_asset_link_id=l.id)
 FROM track_asset_link l JOIN audio_asset a ON a.id=l.asset_id
 JOIN archive_release_link ar ON ar.id=l.archive_release_link_id
 JOIN archive_member m ON m.id=l.archive_member_id
 JOIN content_version v ON v.id=a.content_version_id AND v.original_file_id=m.original_file_id
 JOIN release_track t ON t.id=l.track_id JOIN disc d ON d.id=t.disc_id
 WHERE l.track_id=? AND ar.release_id=d.release_id AND ar.archive_id=m.archive_id
 AND l.ended_at IS NULL AND ar.ended_at IS NULL AND m.ended_at IS NULL
 ORDER BY l.id LIMIT 2`
	rows, err := tx.QueryContext(ctx, links, trackID)
	if err != nil {
		return p, err
	}
	var start, end int64
	var hasCUE bool
	count := 0
	for rows.Next() {
		count++
		if err = rows.Scan(&p.ref.LinkID, &p.ref.AssetID, &p.ref.VersionID, &start, &end, &hasCUE); err != nil {
			rows.Close()
			return p, err
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return p, err
	}
	if count == 0 {
		return p, errVirtualMissingLink
	}
	if count != 1 {
		var anchor int64
		err = tx.QueryRowContext(ctx, `SELECT l.id FROM track_asset_link l JOIN cue_confirmation_track c ON c.track_asset_link_id=l.id
 WHERE l.track_id=? AND l.ended_at IS NULL AND c.physical_position=0 ORDER BY l.id LIMIT 1`, trackID).Scan(&anchor)
		if errors.Is(err, sql.ErrNoRows) {
			return p, ErrVirtualSourceAmbiguous
		}
		if err != nil {
			return p, err
		}
		p.composite, err = readVirtualCompositeEvidence(ctx, tx, trackID, anchor, caches...)
		if errors.Is(err, ErrReleaseConflict) || errors.Is(err, sql.ErrNoRows) {
			return p, ErrVirtualSourceAmbiguous
		}
		if err != nil {
			return p, err
		}
		first := p.composite.Parts[0]
		p.ref, p.observed, p.detail = first.Ref, first.observed, first.detail
		p.metadata, err = readEffectiveMetadataWithParents(ctx, tx, "track", trackID, parents)
		if err != nil {
			return p, err
		}
		p.cover, err = readCoverView(ctx, tx, "track", trackID)
		return p, err
	}
	p.detail, err = readVersionDetail(ctx, tx, p.ref.VersionID)
	if err != nil {
		return p, err
	}
	_, _, _, samples, _, ok := p.detail.audioFacts()
	if !ok || start < 0 || end <= start || uint64(end) > samples {
		return p, errVirtualInvalidRange
	}
	var conflict bool
	if err = tx.QueryRowContext(ctx, "SELECT "+versionConflicted("?"), p.ref.VersionID).Scan(&conflict); err != nil {
		return p, err
	}
	if conflict {
		return p, ErrContentConflict
	}
	const locations = `SELECT l.id FROM location_binding b JOIN file_location l ON l.id=b.location_id
 JOIN storage_location s ON s.id=l.storage_id
 WHERE b.version_id=? AND b.ended_at IS NULL AND l.retired_at IS NULL
 AND b.observation_state='observed_unverified' AND s.scan_state='complete'
 AND NOT EXISTS(SELECT 1 FROM scan_run r WHERE r.storage_id=s.id AND r.state='running')
 ORDER BY l.id LIMIT 2`
	rows, err = tx.QueryContext(ctx, locations, p.ref.VersionID)
	if err != nil {
		return p, err
	}
	count = 0
	for rows.Next() {
		count++
		if err = rows.Scan(&p.ref.LocationID); err != nil {
			rows.Close()
			return p, err
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return p, err
	}
	if count == 0 {
		return p, errVirtualMissingLocation
	}
	if count != 1 {
		return p, ErrVirtualSourceAmbiguous
	}
	p.observed, err = readVerifySource(tx.QueryRowContext(ctx, verifyQuery, p.ref.LocationID))
	if err != nil {
		return p, err
	}
	if p.observed.version != p.ref.VersionID || p.observed.size != p.detail.Size {
		return p, ErrReleaseConflict
	}
	if hasCUE {
		p.cue, err = readVirtualCUEEvidence(ctx, tx, p, start, end, caches...)
		if err != nil {
			return p, err
		}
		if p.cue == nil {
			return p, ErrReleaseConflict
		}
	}
	if p.cue == nil && (start != 0 || uint64(end) != samples) {
		return p, errVirtualInvalidRange
	}
	p.metadata, err = readEffectiveMetadataWithParents(ctx, tx, "track", trackID, parents)
	if err != nil {
		return p, err
	}
	p.cover, err = readCoverView(ctx, tx, "track", trackID)
	return p, err
}

func (s *Store) virtualPlan(ctx context.Context, trackID int64) (virtualTrackPlan, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return virtualTrackPlan{}, err
	}
	defer tx.Rollback()
	p, err := readVirtualTrackPlan(ctx, tx, trackID)
	if err != nil {
		return p, err
	}
	return p, tx.Commit()
}

func (s *Store) virtualCover(ctx context.Context, p virtualTrackPlan) (*flac.FrontCover, error) {
	return s.loadVirtualCover(ctx, p.cover.Effective.Image)
}

func (s *Store) loadVirtualCover(ctx context.Context, img *CoverImage) (*flac.FrontCover, error) {
	return loadVirtualCoverFrom(ctx, s.db, img)
}

func loadVirtualCoverFrom(ctx context.Context, db metadataReader, img *CoverImage) (*flac.FrontCover, error) {
	if img == nil {
		return nil, nil
	}
	mime, body, err := readCoverBytes(ctx, db, img.ID)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(body)
	if mime != img.MIME || int64(len(body)) != img.ByteLength || hex.EncodeToString(sum[:]) != img.SHA256 {
		return nil, ErrContentConflict
	}
	return &flac.FrontCover{MIME: mime, Body: body}, nil
}

// VirtualTrack 持有只读现场句柄及不可变输出。读取不查询数据库；后续管理编辑
// 不改变已经构造的输出，源实际变化则明确失败。调用者必须 Close。
type VirtualTrack struct {
	ref                    VirtualTrackSource
	observation            *verifiedObservation
	additionalObservations []*verifiedObservation
	view                   virtualReader
	size                   int64
	headerSize             int64
	mu                     sync.RWMutex
	closed                 bool
	failed                 atomic.Bool
	release                func()
	rawChange              string
	beforeClose            func()
}

type virtualReader interface {
	io.ReaderAt
	Size() int64
	HeaderSize() int64
}

func (v *VirtualTrack) Source() VirtualTrackSource { return v.ref }

func (v *VirtualTrack) Size() int64 { return v.size }

func (v *VirtualTrack) HeaderSize() int64 { return v.headerSize }

// root 句柄在原目录被改名后可能仍可读；同时比较当前登记根，避免离线时
// 因旧句柄而继续将旧位置视为在线。原有 stable 负责文件及路径身份。
func virtualObservationStable(v *verifiedObservation) bool {
	if !v.stable() {
		return false
	}
	held, err := v.root.Lstat(".")
	if err != nil {
		return false
	}
	current, err := os.Lstat(v.source.root)
	return err == nil && current.IsDir() && os.SameFile(held, current)
}

// observationsStable 检查全部冻结来源；不检查可变的管理标签或自动替换位置。
func (v *VirtualTrack) observationsStable() bool {
	if v.observation == nil || !virtualObservationStable(v.observation) || (v.rawChange != "" && frameChangeToken(v.observation.file) != v.rawChange) {
		return false
	}
	for _, source := range v.additionalObservations {
		if source == nil || !virtualObservationStable(source) {
			return false
		}
	}
	return true
}

func (v *VirtualTrack) ReadAt(p []byte, off int64) (int, error) {
	v.mu.RLock()
	defer v.mu.RUnlock()
	if v.closed {
		return 0, os.ErrClosed
	}
	if off < 0 {
		return 0, ErrInvalidReleaseData
	}
	if v.failed.Load() || !v.observationsStable() {
		v.failed.Store(true)
		clear(p)
		return 0, ErrReleaseConflict
	}
	n, err := v.view.ReadAt(p, off)
	if !v.observationsStable() || v.failed.Load() {
		v.failed.Store(true)
		clear(p)
		return 0, ErrReleaseConflict
	}
	if err != nil && err != io.EOF {
		v.failed.Store(true)
		clear(p)
		return 0, err
	}
	return n, err
}

func (v *VirtualTrack) Close() error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if !v.closed {
		v.closed = true
		if v.beforeClose != nil {
			v.beforeClose()
			v.beforeClose = nil
		}
		v.observation.close()
		for _, source := range v.additionalObservations {
			source.close()
		}
		v.additionalObservations = nil
		v.observation, v.view = nil, nil
		if v.release != nil {
			v.release()
			v.release = nil
		}
	}
	return nil
}

// OpenVirtualTrack 不接受任意路径，不把标签录入凭据当作音频关联。
// 先短事务冻结依赖，事务外读源与封面，再短事务核对登记及最新投影。
// 现场观察不等同于完整音频 SHA-256 校验。
func (s *Store) OpenVirtualTrack(ctx context.Context, trackID int64) (*VirtualTrack, error) {
	p, err := s.virtualPlan(ctx, trackID)
	if err != nil {
		return nil, err
	}
	if p.isRaw() || p.cue != nil || p.composite != nil {
		resources := newVirtualResources(s.virtualConfig)
		a, err := s.prepareVirtualAttributeWithResources(ctx, p, resources)
		if err != nil {
			return nil, err
		}
		comments, err := virtualComments(p.metadata)
		if err != nil {
			return nil, err
		}
		hash, err := planMetadataHash(p)
		if err != nil {
			return nil, err
		}
		entry := frozenVirtualTrack{file: VirtualFile{TrackID: trackID, Source: p.ref, Size: a.Layout.Size, HeaderSize: a.Layout.HeaderSize, Dependency: a.Dependency}, observation: p.observed, metadataHash: hash, comments: comments, cover: p.cover.Effective.Image, cue: p.cue}
		entry.file.Format = p.outputFormat()
		if p.isRaw() || p.isPCM() {
			entry.comments, entry.cover, entry.rawChange = nil, nil, a.rawChange
		}
		entry.composite, err = freezeComposite(p.composite)
		if err != nil {
			return nil, err
		}
		v := &VirtualSnapshot{store: s, resources: resources, entries: map[string]frozenVirtualTrack{"": entry}}
		return v.Open(ctx, "")
	}
	comments, err := virtualComments(p.metadata)
	if err != nil {
		return nil, err
	}
	cover, err := s.virtualCover(ctx, p)
	if err != nil {
		return nil, err
	}
	observed, err := s.openVerifiedObservation(ctx, p.ref.LocationID)
	if err != nil {
		return nil, ErrVirtualSourceUnavailable
	}
	keep := false
	defer func() {
		if !keep {
			observed.close()
		}
	}()
	if observed.source != p.observed {
		return nil, ErrReleaseConflict
	}
	view, m, err := flac.NewView(observed.file, p.detail.Size, comments, cover)
	if err != nil {
		return nil, err
	}
	if !reflect.DeepEqual(m, *p.detail.Metadata) || !virtualObservationStable(observed) {
		return nil, ErrReleaseConflict
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	now, err := readVirtualTrackPlan(ctx, tx, trackID)
	if err != nil {
		return nil, err
	}
	if !reflect.DeepEqual(p, now) || !virtualObservationStable(observed) {
		return nil, ErrReleaseConflict
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	keep = true
	return &VirtualTrack{ref: p.ref, observation: observed, view: view, size: view.Size(), headerSize: view.HeaderSize()}, nil
}

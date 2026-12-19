package archive

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"io"
	"reflect"

	"github.com/sunxu/discavium/internal/flac"
)

// 分轨 WAV/APE 原样映射：管理资料仅决定逻辑名称，不重写容器或标签。
// FLAC 既有依赖、属性缓存、索引与布局规则均保持不变。
func (p virtualTrackPlan) isRaw() bool {
	return p.cue == nil && p.composite == nil && (p.detail.Format == "wav" || p.detail.Format == "ape")
}
func (p virtualTrackPlan) outputFormat() string {
	if p.isPCM() {
		return "wav"
	}
	if p.isRaw() {
		return p.detail.Format
	}
	return ""
}
func (f VirtualFile) isRaw() bool {
	return f.HeaderSize == 0 && (f.Format == "wav" || f.Format == "ape")
}
func outputExtension(format string) string {
	if format == "" {
		return "flac"
	}
	return format
}
func planMetadataHash(p virtualTrackPlan) ([32]byte, error) {
	return detailMetadataHash(p.detail)
}
func detailMetadataHash(v VersionDetail) ([32]byte, error) {
	if v.Format == "flac" && v.Metadata != nil {
		return metadataHash(*v.Metadata)
	}
	if v.Audio != nil {
		return rawMetadataHash(*v.Audio)
	}
	return [32]byte{}, ErrReleaseConflict
}
func rawMetadataHash(a AudioMetadata) ([32]byte, error) {
	b, err := json.Marshal(a)
	return sha256.Sum256(b), err
}

type rawAudioView struct{ *io.SectionReader }

func (rawAudioView) HeaderSize() int64 { return 0 }

// 不让原样输出冒充 FLAC 布局，也不扩大既有属性缓存表约束。
// 冻结投影持久化真实容器属性，冷准备只读取有界容器头及标签。
func (s *Store) prepareRawAttribute(ctx context.Context, p virtualTrackPlan, out VirtualAttributes) (VirtualAttributes, error) {
	obs, err := s.openVerifiedObservation(ctx, p.ref.LocationID)
	if err != nil {
		return out, errVirtualSiteUnavailable
	}
	defer obs.close()
	change := frameChangeToken(obs.file)
	if obs.source != p.observed {
		return out, ErrReleaseConflict
	}
	meta, err := inspectAudio(obs.file, p.detail.Size, p.detail.Format)
	if err != nil || !reflect.DeepEqual(meta, *p.detail.Audio) {
		return out, ErrReleaseConflict
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	now, err := readVirtualTrackPlan(ctx, tx, p.ref.TrackID)
	if err != nil {
		return out, err
	}
	if !reflect.DeepEqual(now, p) || !virtualObservationStable(obs) || (change != "" && frameChangeToken(obs.file) != change) {
		return out, ErrReleaseConflict
	}
	if err = tx.Commit(); err != nil {
		return out, err
	}
	out.Layout = flac.ViewLayout{Size: p.detail.Size, FrameBytes: p.detail.Size}
	out.rawChange = change
	return out, nil
}
func verifyRawSite(obs *verifiedObservation, e frozenVirtualTrack) error {
	if e.file.Size != obs.source.size || e.file.HeaderSize != 0 || !virtualObservationStable(obs) || (e.rawChange != "" && frameChangeToken(obs.file) != e.rawChange) {
		return ErrReleaseConflict
	}
	meta, err := inspectAudio(obs.file, obs.source.size, e.file.Format)
	a, ok := meta.(AudioMetadata)
	if err != nil || !ok {
		return ErrReleaseConflict
	}
	hash, err := rawMetadataHash(a)
	if err != nil || hash != e.metadataHash || !virtualObservationStable(obs) || (e.rawChange != "" && frameChangeToken(obs.file) != e.rawChange) {
		return ErrReleaseConflict
	}
	return nil
}

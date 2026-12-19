package archive

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"

	"github.com/sunxu/discavium/internal/flac"
)

var ErrVirtualLayout = errors.New("虚拟 FLAC 布局暂不支持或源结构无效")

// VirtualAttributes 仅为可重建的精确派生属性；Reused 表示本次复用有效持久记录。
type VirtualAttributes struct {
	Source     VirtualTrackSource
	Dependency string
	Layout     flac.ViewLayout
	Reused     bool
	rawChange  string
}

// 依赖实际输出，而不是全库 revision 或最近扫描号。不同来源、版本、位置、
// 实际输出标签、图片及编码规则改变才影响该轨。原始结构参与核对。
func virtualAttributeDependency(p virtualTrackPlan, comments []string) (string, error) {
	x := p.observed
	raw, err := json.Marshal(struct {
		Rule      int
		Source    VirtualTrackSource
		Identity  [5]int64
		Path      [4]string
		Structure *flac.Metadata
		Comments  []string
		Cover     *CoverImage
	}{VirtualOutputVersion, p.ref, [5]int64{x.storage, x.binding, x.version, x.size, x.mtime}, [4]string{x.root, x.rootKey, x.path, x.key}, p.detail.Metadata, comments, p.cover.Effective.Image})
	if err != nil {
		return "", err
	}
	if p.detail.Audio != nil {
		raw, err = json.Marshal(struct {
			Base   json.RawMessage
			Format string
			Audio  *AudioMetadata
		}{raw, p.detail.Format, p.detail.Audio})
		if err != nil {
			return "", err
		}
	}
	if p.cue != nil {
		raw, err = json.Marshal(struct {
			Base        json.RawMessage
			Rule        int
			Evidence    *virtualCUEEvidence
			Observation any
		}{raw, 1, p.cue, previewObservationToken(p.cue.observed)})
		if err != nil {
			return "", err
		}
	}
	if p.composite != nil {
		raw, err = compositeDependency(raw, p.composite)
		if err != nil {
			return "", err
		}
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

func virtualLayout(p virtualTrackPlan, comments []string) (flac.ViewLayout, error) {
	var mime string
	var size int64
	if img := p.cover.Effective.Image; img != nil {
		mime, size = img.MIME, img.ByteLength
	}
	return flac.PlanView(*p.detail.Metadata, comments, mime, size)
}

func readVirtualAttribute(ctx context.Context, db metadataReader, p virtualTrackPlan, dep string) (flac.ViewLayout, bool, error) {
	var v flac.ViewLayout
	var version int64
	err := db.QueryRowContext(ctx, "SELECT content_version_id,header_size,virtual_size,frame_offset,frame_bytes FROM virtual_track_attribute WHERE track_id=? AND dependency_hash=?", p.ref.TrackID, dep).Scan(&version, &v.HeaderSize, &v.Size, &v.FrameOffset, &v.FrameBytes)
	if errors.Is(err, sql.ErrNoRows) {
		return v, false, nil
	}
	if err != nil {
		return v, false, err
	}
	m := p.detail.Metadata
	valid := version == p.ref.VersionID && v.HeaderSize >= 42 && v.HeaderSize <= flac.MetadataLimit && v.Size > v.HeaderSize && v.Size-v.HeaderSize == v.FrameBytes && v.FrameOffset == m.FrameOffset && (p.cue != nil || p.composite != nil || v.FrameBytes == m.FrameBytes)
	return v, valid, nil
}

func saveVirtualAttribute(ctx context.Context, tx *sql.Tx, v VirtualAttributes) error {
	l := v.Layout
	_, err := tx.ExecContext(ctx, `INSERT INTO virtual_track_attribute(track_id,content_version_id,dependency_hash,header_size,virtual_size,frame_offset,frame_bytes)
 VALUES(?,?,?,?,?,?,?) ON CONFLICT(track_id) DO UPDATE SET content_version_id=excluded.content_version_id,
 dependency_hash=excluded.dependency_hash,header_size=excluded.header_size,virtual_size=excluded.virtual_size,
 frame_offset=excluded.frame_offset,frame_bytes=excluded.frame_bytes`, v.Source.TrackID, v.Source.VersionID, v.Dependency, l.HeaderSize, l.Size, l.FrameOffset, l.FrameBytes)
	return err
}

// VirtualTrackAttributes 只保存精确派生值，不读取图片正文、不复制音频。
// 复用时仍检查源现场身份与可用性，但不重读 FLAC 头部或重算有效长度。
func (s *Store) VirtualTrackAttributes(ctx context.Context, trackID int64) (VirtualAttributes, error) {
	p, err := s.virtualPlan(ctx, trackID)
	if err != nil {
		return VirtualAttributes{}, err
	}
	return s.prepareVirtualAttribute(ctx, p)
}

func (s *Store) prepareVirtualAttribute(ctx context.Context, p virtualTrackPlan) (VirtualAttributes, error) {
	return s.prepareVirtualAttributeWithResources(ctx, p, newVirtualResources(s.virtualConfig))
}

func (s *Store) prepareVirtualAttributeWithResources(ctx context.Context, p virtualTrackPlan, resources *virtualResources) (VirtualAttributes, error) {
	out := VirtualAttributes{Source: p.ref}
	comments, err := virtualComments(p.metadata)
	if err != nil {
		return out, err
	}
	out.Dependency, err = virtualAttributeDependency(p, comments)
	if err != nil {
		return out, err
	}
	if p.isRaw() {
		return s.prepareRawAttribute(ctx, p, out)
	}
	if p.isPCM() {
		return s.preparePCMAttribute(ctx, p, resources, out)
	}
	out.Layout, out.Reused, err = readVirtualAttribute(ctx, s.db, p, out.Dependency)
	if err != nil {
		return out, err
	}
	if p.composite != nil {
		return s.prepareCompositeAttribute(ctx, p, resources, out, comments)
	}
	observed, err := s.openVerifiedObservation(ctx, p.ref.LocationID)
	if err != nil {
		return out, errVirtualSiteUnavailable
	}
	defer observed.close()
	if observed.source != p.observed {
		return out, ErrReleaseConflict
	}
	if p.cue != nil {
		m, err := flac.Parse(observed.file, p.detail.Size)
		if err != nil || !reflect.DeepEqual(m, *p.detail.Metadata) {
			return out, ErrReleaseConflict
		}
		if err := s.checkVirtualCUE(p.cue); err != nil {
			return out, err
		}
		// 暖属性仍核对固定 CUE 与已验证音频索引；冷属性只保留精确派生数值。
		select {
		case resources.builders <- struct{}{}:
			defer func() { <-resources.builders }()
		case <-ctx.Done():
			return out, ctx.Err()
		}
		idx, drop, err := resources.acquireFrameIndex(ctx, observed)
		if err != nil {
			return out, err
		}
		defer drop()
		if !p.cue.matchesIndex(idx) {
			return out, ErrReleaseConflict
		}
		if !out.Reused {
			entry := frozenVirtualTrack{file: VirtualFile{HeaderSize: 1}, cover: p.cover.Effective.Image, cue: p.cue, comments: comments}
			if entry.cover != nil {
				entry.file.HeaderSize += entry.cover.ByteLength
			}
			cover, release, err := resources.reserve(ctx, s, entry)
			if err != nil {
				return out, err
			}
			defer release()
			view, releaseView, err := resources.buildCUESampleView(ctx, observed, idx, p.cue, comments, cover)
			if err != nil {
				return out, err
			}
			defer releaseView()
			out.Layout = flac.ViewLayout{HeaderSize: view.HeaderSize(), Size: view.Size(), FrameOffset: p.detail.Metadata.FrameOffset, FrameBytes: view.Size() - view.HeaderSize()}
		}
	} else if !out.Reused {
		m, err := flac.ValidateViewSource(observed.file, p.detail.Size)
		if err != nil {
			return out, fmt.Errorf("%w: %v", ErrVirtualLayout, err)
		}
		if !reflect.DeepEqual(m, *p.detail.Metadata) {
			return out, ErrReleaseConflict
		}
		resources.mu.Lock()
		resources.work.OrdinaryLayoutBuilds++
		resources.mu.Unlock()
		out.Layout, err = virtualLayout(p, comments)
		if err != nil {
			return out, fmt.Errorf("%w: %v", ErrVirtualLayout, err)
		}
	}
	return s.commitVirtualAttribute(ctx, p, out, func() bool { return virtualObservationStable(observed) }, func() error {
		if p.cue != nil {
			return s.checkVirtualCUE(p.cue)
		}
		return nil
	})
}

func (s *Store) commitVirtualAttribute(ctx context.Context, p virtualTrackPlan, out VirtualAttributes, stable func() bool, checkEvidence func() error) (VirtualAttributes, error) {
	if !stable() {
		return out, ErrReleaseConflict
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	now, err := readVirtualTrackPlan(ctx, tx, p.ref.TrackID)
	if err != nil {
		return out, err
	}
	if !reflect.DeepEqual(now, p) || !stable() {
		return out, ErrReleaseConflict
	}
	if err := checkEvidence(); err != nil {
		return out, err
	}
	// 并发的同依赖准备已完成时复用，不重复写；缓存丢失可安全重建。
	if existing, ok, err := readVirtualAttribute(ctx, tx, p, out.Dependency); err != nil {
		return out, err
	} else if ok && existing == out.Layout {
		out.Reused = true
	} else {
		if err = saveVirtualAttribute(ctx, tx, out); err != nil {
			return out, err
		}
		out.Reused = false
	}
	return out, tx.Commit()
}

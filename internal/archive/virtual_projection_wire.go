package archive

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"io"
	"path"
	"strings"
)

// 记录格式版本与音频输出算法版本分别失效；快照分页游标在发布时重新分配。
const frozenProjectionVersion = 2
const maxFrozenProjectionBytes = 1 << 20

type projectionObservation struct {
	Storage, Binding, Version, Scan, Size, Mtime int64
	Path, Key, Root, RootKey                     string
}

func freezeProjectionObservation(x verifySource) projectionObservation {
	return projectionObservation{x.storage, x.binding, x.version, x.scan, x.size, x.mtime, x.path, x.key, x.root, x.rootKey}
}

func (x projectionObservation) thaw() verifySource {
	return verifySource{x.Storage, x.Binding, x.Version, x.Scan, x.Size, x.Mtime, x.Path, x.Key, x.Root, x.RootKey}
}

// 只持久化冻结输出所需字段，不保存封面正文、原音频或完整确认收据。
// 私有观察字段显式映射，不依赖 JSON 自动序列化。
type frozenProjectionWire struct {
	Format               int
	Rule                 int
	Naming               string
	File                 VirtualFile
	Observation          projectionObservation
	MetadataHash         [32]byte
	Comments             []string
	Cover                *CoverImage
	CUE                  *virtualCUEEvidence
	CUEObservation       *projectionObservation
	Composite            *frozenCompositeEvidence
	CompositeObservation *projectionObservation
	PartObservations     []projectionObservation
	FrameChanges         []string `json:",omitempty"`
	RawChange            string   `json:",omitempty"`
}

func validProjectionObservation(x projectionObservation, version int64) bool {
	return version > 0 && x.Version == version && x.Storage > 0 && x.Binding > 0 && x.Size > 0 && x.Path != "" && x.Root != ""
}

func validProjectionRef(ref VirtualTrackSource, trackID int64, hidden bool) bool {
	return ref.TrackID == trackID && ref.LinkID > 0 && ref.VersionID > 0 && ref.LocationID > 0 && ((!hidden && ref.AssetID > 0) || (hidden && ref.AssetID == 0))
}

func validateFrozenProjection(w frozenProjectionWire, naming string) error {
	f := w.File
	if w.Format != frozenProjectionVersion || w.Rule != VirtualOutputVersion || w.Naming != naming ||
		(naming != "number-title" && naming != "title-only") ||
		f.TrackID <= 0 || f.Size <= f.HeaderSize || f.CursorID != 0 ||
		f.Path == "" || len(f.Path) > 512 || !strings.HasSuffix(f.Path, "."+outputExtension(f.Format)) ||
		strings.ContainsAny(f.Path, "\\:\x00") || path.IsAbs(f.Path) || path.Clean(f.Path) != f.Path ||
		strings.HasPrefix(f.Path, "../") || len(strings.Split(f.Path, "/")) != 3 || !validCUEDigest(f.Dependency) {
		return ErrReleaseConflict
	}
	if f.isRaw() {
		if f.HeaderSize != 0 || f.Size != w.Observation.Size || w.CUE != nil || w.Composite != nil || f.HTOAConfirmationID != 0 || w.Cover != nil || len(w.Comments) != 0 || len(w.FrameChanges) != 0 || len(w.RawChange) > 96 || strings.ContainsAny(w.RawChange, "\x00\r\n") {
			return ErrReleaseConflict
		}
	} else if f.isPCM() {
		if (f.HeaderSize != 44 && f.HeaderSize != 68) || (w.CUE == nil && w.Composite == nil) || w.Cover != nil || len(w.Comments) != 0 || w.RawChange != "" {
			return ErrReleaseConflict
		}
	} else if f.Format != "" || f.HeaderSize < 42 || w.RawChange != "" {
		return ErrReleaseConflict
	}
	hidden := f.HTOAConfirmationID != 0
	if f.HTOAConfirmationID < 0 || !validProjectionRef(f.Source, f.TrackID, hidden) ||
		(w.CUE == nil) != (w.CUEObservation == nil) ||
		(w.Composite == nil) != (w.CompositeObservation == nil) ||
		(w.CUE != nil && w.Composite != nil) || (hidden && w.Composite == nil) {
		return ErrReleaseConflict
	}
	if len(w.FrameChanges) != 0 {
		want := 0
		if w.CUE != nil {
			want = 1
		}
		if w.Composite != nil {
			want = len(w.Composite.Parts)
		}
		if len(w.FrameChanges) != want {
			return ErrReleaseConflict
		}
		for _, v := range w.FrameChanges {
			if len(v) == 0 || len(v) > 96 || strings.ContainsAny(v, "\x00\r\n") {
				return ErrReleaseConflict
			}
		}
	}
	if w.Cover != nil && (w.Cover.ID <= 0 || w.Cover.ByteLength <= 0 || w.Cover.ByteLength >= f.HeaderSize || !validCUEDigest(w.Cover.SHA256)) {
		return ErrReleaseConflict
	}
	if !hidden && !validProjectionObservation(w.Observation, f.Source.VersionID) {
		return ErrReleaseConflict
	}
	if w.CUE != nil {
		e := w.CUE
		if (f.isPCM() && e.SourceFormat != "wav" && e.SourceFormat != "ape") || (!f.isPCM() && e.SourceFormat != "") {
			return ErrReleaseConflict
		}
		if e.ConfirmationID <= 0 || e.Number <= 0 || e.Start < 0 || e.End <= e.Start ||
			!validCUEDigest(e.CUESHA256) || !validCUEDigest(e.FrameSHA256) ||
			!validProjectionObservation(*w.CUEObservation, w.CUEObservation.Version) {
			return ErrReleaseConflict
		}
	}
	if w.Composite != nil {
		e := w.Composite
		if e.ConfirmationID <= 0 || len(e.Parts) == 0 || len(e.Parts) != len(w.PartObservations) ||
			!validCUEDigest(e.CUESHA256) || !validProjectionObservation(*w.CompositeObservation, w.CompositeObservation.Version) ||
			(hidden && (e.Number != 0 || f.HTOAConfirmationID != e.ConfirmationID)) ||
			(!hidden && (e.Number <= 0 || len(e.Parts) < 2)) || len(e.Spans) == 0 {
			return ErrReleaseConflict
		}
		if e.Parts[0].Ref != f.Source {
			return ErrReleaseConflict
		}
		for i, p := range e.Parts {
			if (f.isPCM() && p.SourceFormat != "wav" && p.SourceFormat != "ape") || (!f.isPCM() && p.SourceFormat != "") {
				return ErrReleaseConflict
			}
			if !validProjectionRef(p.Ref, f.TrackID, hidden) || p.Start < 0 || p.End <= p.Start ||
				!validCUEDigest(p.FrameSHA256) || !validProjectionObservation(w.PartObservations[i], p.Ref.VersionID) {
				return ErrReleaseConflict
			}
		}
		var total int64
		for _, sp := range e.Spans {
			if sp.Source < -1 || sp.Source >= len(e.Parts) || sp.Start < 0 || sp.End <= sp.Start || sp.End-sp.Start >= 1<<36-total {
				return ErrReleaseConflict
			}
			if sp.Source >= 0 {
				p := e.Parts[sp.Source]
				if sp.Start < p.Start || sp.End > p.End {
					return ErrReleaseConflict
				}
			}
			total += sp.End - sp.Start
		}
	} else if len(w.PartObservations) != 0 {
		return ErrReleaseConflict
	}
	return nil
}

func encodeFrozenProjection(e frozenVirtualTrack, naming string) ([]byte, [32]byte, error) {
	file := e.file
	file.CursorID = 0
	w := frozenProjectionWire{
		Format: frozenProjectionVersion, Rule: VirtualOutputVersion, Naming: naming,
		File: file, Observation: freezeProjectionObservation(e.observation),
		MetadataHash: e.metadataHash, Comments: e.comments, Cover: e.cover, CUE: e.cue, Composite: e.composite, FrameChanges: e.frameChanges, RawChange: e.rawChange,
	}
	if e.cue != nil {
		v := freezeProjectionObservation(e.cue.observed)
		w.CUEObservation = &v
	}
	if e.composite != nil {
		v := freezeProjectionObservation(e.composite.observed)
		w.CompositeObservation = &v
		for _, p := range e.composite.Parts {
			w.PartObservations = append(w.PartObservations, freezeProjectionObservation(p.observed))
		}
	}
	if err := validateFrozenProjection(w, naming); err != nil {
		return nil, [32]byte{}, err
	}
	raw, err := json.Marshal(w)
	if err != nil {
		return nil, [32]byte{}, err
	}
	if len(raw) > maxFrozenProjectionBytes {
		return nil, [32]byte{}, ErrVirtualResourceLimit
	}
	return raw, sha256.Sum256(raw), nil
}

func decodeFrozenProjection(raw []byte, digest [32]byte, naming string) (frozenVirtualTrack, error) {
	var out frozenVirtualTrack
	if len(raw) == 0 || len(raw) > maxFrozenProjectionBytes || sha256.Sum256(raw) != digest {
		return out, ErrReleaseConflict
	}
	var w frozenProjectionWire
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&w); err != nil {
		return out, err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return out, ErrReleaseConflict
	}
	if err := validateFrozenProjection(w, naming); err != nil {
		return out, err
	}
	if w.CUE != nil {
		w.CUE.observed = w.CUEObservation.thaw()
	}
	if w.Composite != nil {
		w.Composite.observed = w.CompositeObservation.thaw()
		for i := range w.Composite.Parts {
			w.Composite.Parts[i].observed = w.PartObservations[i].thaw()
		}
	}
	return frozenVirtualTrack{file: w.File, observation: w.Observation.thaw(), metadataHash: w.MetadataHash, comments: w.Comments, cover: w.Cover, cue: w.CUE, composite: w.Composite, frameChanges: w.FrameChanges, rawChange: w.RawChange}, nil
}

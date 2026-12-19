package archive

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io"
	"path"
	"strings"

	"github.com/sunxu/discavium/internal/cue"
)

// CUEInspectionRequest 仅选择一个当前已授权的 CUE 文件，不需要音源或发行目标。
type CUEInspectionRequest struct {
	ArchiveID int64        `json:"archive_id"`
	CUE       CUEBinding   `json:"cue"`
	Encoding  cue.Encoding `json:"encoding,omitempty"`
}

type CUEInspection struct {
	Request         CUEInspectionRequest `json:"request"`
	DecodedEncoding cue.Encoding         `json:"decoded_encoding"`
	CUEPath         string               `json:"cue_path"`
	CUESHA256       string               `json:"cue_sha256"`
	Document        cue.Document         `json:"document"`
	Files           []CUEFileCandidates  `json:"files"`
	RebindRequired  []int                `json:"rebind_required,omitempty"`
}

type CUEFileCandidates struct {
	Reference  string               `json:"reference"`
	State      string               `json:"state"`
	Candidates []CUECandidateSource `json:"candidates"`
}

type CUECandidateSource struct {
	Binding    CUEBinding `json:"binding"`
	Path       string     `json:"path"`
	Format     string     `json:"format"`
	ParseState string     `json:"parse_state"`
	Match      string     `json:"match"`
	State      string     `json:"state"`
}

func readInspectionCUE(ctx context.Context, tx *sql.Tx, req CUEInspectionRequest) (verifySource, error) {
	x, err := readCUEBoundSource(ctx, tx, req.ArchiveID, req.CUE)
	if err != nil {
		return verifySource{}, err
	}
	if !strings.EqualFold(path.Ext(x.path), ".cue") || x.size <= 0 || x.size > cuePreviewMaxBytes {
		return verifySource{}, ErrInvalidReleaseData
	}
	return x, nil
}

// 只枚举当前授权成员的登记观察；FILE 文字永不作为文件系统路径使用。
// 同目录之外的候选不枚举；格式、弱名称及冲突不作为固定音频证据。
func readCUEFileCandidates(ctx context.Context, tx *sql.Tx, req CUEInspectionRequest, x verifySource, doc cue.Document) ([]CUEFileCandidates, error) {
	prefix := ""
	if dir := path.Dir(x.path); dir != "." {
		prefix = dir + "/"
	}
	q := `SELECT m.id,l.id,v.id,l.relative_path,v.format,v.parse_state,b.observation_state,` + versionConflicted("v.id") + `
 FROM archive_member m JOIN content_version v ON v.original_file_id=m.original_file_id
 JOIN location_binding b ON b.version_id=v.id AND b.ended_at IS NULL
 JOIN file_location l ON l.id=b.location_id AND l.retired_at IS NULL
 WHERE m.archive_id=? AND m.ended_at IS NULL AND l.storage_id=? AND l.id<>?
 AND substr(l.relative_path,1,length(?))=? AND instr(substr(l.relative_path,length(?)+1),'/')=0
 ORDER BY l.id,m.id LIMIT 501`
	rows, err := tx.QueryContext(ctx, q, req.ArchiveID, x.storage, req.CUE.LocationID, prefix, prefix, prefix)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	all := []CUECandidateSource{}
	for rows.Next() {
		var a CUECandidateSource
		var observation string
		var conflict bool
		if err := rows.Scan(&a.Binding.MemberID, &a.Binding.LocationID, &a.Binding.VersionID, &a.Path, &a.Format, &a.ParseState, &observation, &conflict); err != nil {
			return nil, err
		}
		if path.Dir(a.Path) != path.Dir(x.path) {
			return nil, ErrReleaseConflict
		}
		switch {
		case conflict || observation != "observed_unverified":
			a.State = "unavailable"
		case !supportedAudioFormat(a.Format) || a.ParseState != "metadata_parsed":
			a.State = "unsupported"
		default:
			a.State = "candidate"
		}
		all = append(all, a)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(all) > 500 {
		return nil, fmt.Errorf("%w: 同目录授权来源超过500项，请缩小档案范围", ErrInvalidReleaseData)
	}
	return matchCUEFileCandidates(doc, all), nil
}

// 共享 FILE 匹配规则；调用方负责提供明确授权范围内的登记来源。
func matchCUEFileCandidates(doc cue.Document, all []CUECandidateSource) []CUEFileCandidates {
	out := make([]CUEFileCandidates, 0, len(doc.Files))
	for _, file := range doc.Files {
		group := CUEFileCandidates{Reference: file.Reference, State: "missing", Candidates: []CUECandidateSource{}}
		if !file.Safe || path.Base(file.Reference) != file.Reference || strings.Contains(file.Reference, "\\") {
			group.State = "unsafe_or_outside_directory"
			out = append(out, group)
			continue
		}
		for _, a := range all {
			name := path.Base(a.Path)
			switch {
			case name == file.Reference:
				a.Match = "exact"
			case releaseComparisonText(name) == releaseComparisonText(file.Reference):
				a.Match = "weak"
			default:
				continue
			}
			if !strings.EqualFold(file.Kind, "WAVE") {
				a.State = "unsupported"
			} else if a.Match == "weak" && a.State == "candidate" {
				a.State = "name_mismatch"
			}
			group.Candidates = append(group.Candidates, a)
		}
		switch {
		case len(group.Candidates) > 1:
			group.State = "ambiguous"
		case len(group.Candidates) == 1:
			a := group.Candidates[0]
			group.State = a.State
			if a.State == "candidate" && a.Match == "exact" {
				group.State = "exact"
			}
		case !strings.EqualFold(file.Kind, "WAVE"):
			group.State = "unsupported"
		}
		out = append(out, group)
	}
	return out
}

// InspectCUE 只打开明确选择的 CUE；候选只依据已登记观察，不证明当前音频可读、
// PCM 或采样范围。后续 PreviewCUE 仍须明确选择来源并重新检查真实字节。
func (s *Store) InspectCUE(ctx context.Context, req CUEInspectionRequest) (CUEInspection, error) {
	if err := ctx.Err(); err != nil {
		return CUEInspection{}, err
	}
	select {
	case s.prepareSlot <- struct{}{}:
		defer func() { <-s.prepareSlot }()
	default:
		return CUEInspection{}, ErrVirtualPreparationBusy
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return CUEInspection{}, err
	}
	defer tx.Rollback()
	frozen, err := readInspectionCUE(ctx, tx, req)
	if err != nil {
		return CUEInspection{}, err
	}
	if err := tx.Commit(); err != nil {
		return CUEInspection{}, err
	}
	v, err := s.openFixedObservation(frozen)
	if err != nil {
		return CUEInspection{}, ErrVirtualSourceUnavailable
	}
	defer v.close()
	data, err := io.ReadAll(cancellableReader{ctx, io.NewSectionReader(v.file, 0, frozen.size)})
	if err != nil {
		return CUEInspection{}, err
	}
	if int64(len(data)) != frozen.size || !virtualObservationStable(v) {
		return CUEInspection{}, ErrReleaseConflict
	}
	decoded, encoding, err := cue.DecodeDocumentText(data, req.Encoding)
	if err != nil {
		return CUEInspection{}, err
	}
	doc, err := cue.ParseDocument(decoded)
	if err != nil {
		return CUEInspection{}, fmt.Errorf("%w: %v", ErrCUEPlan, err)
	}
	digest := sha256.Sum256(data)
	tx, err = s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return CUEInspection{}, err
	}
	defer tx.Rollback()
	now, err := readInspectionCUE(ctx, tx, req)
	if err != nil {
		return CUEInspection{}, err
	}
	if now != frozen || !virtualObservationStable(v) {
		return CUEInspection{}, ErrReleaseConflict
	}
	files, err := readCUEFileCandidates(ctx, tx, req, frozen, doc)
	if err != nil {
		return CUEInspection{}, err
	}
	sha := hex.EncodeToString(digest[:])
	rebind, err := registeredCUERebindFiles(ctx, tx, req.ArchiveID, req.CUE, sha, len(files))
	if err != nil {
		return CUEInspection{}, err
	}
	if err := tx.Commit(); err != nil {
		return CUEInspection{}, err
	}
	return CUEInspection{Request: req, DecodedEncoding: encoding, CUEPath: frozen.path, CUESHA256: sha, Document: doc, Files: files, RebindRequired: rebind}, nil
}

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

type UngroupedCUERequest struct {
	CUE      UngroupedSource `json:"cue"`
	Encoding cue.Encoding    `json:"encoding,omitempty"`
}

type UngroupedCUECandidate struct {
	Source UngroupedSource `json:"source"`
	Path   string          `json:"path"`
	Match  string          `json:"match"`
	State  string          `json:"state"`
}

type UngroupedCUEReference struct {
	Reference  string                  `json:"reference"`
	State      string                  `json:"state"`
	Candidates []UngroupedCUECandidate `json:"candidates"`
}

type UngroupedCUEEvidence struct {
	Request         UngroupedCUERequest     `json:"request"`
	DecodedEncoding cue.Encoding            `json:"decoded_encoding"`
	CUESHA256       string                  `json:"cue_sha256"`
	Document        cue.Document            `json:"document"`
	Files           []UngroupedCUEReference `json:"files"`
}

func readUngroupedCUE(ctx context.Context, tx *sql.Tx, req UngroupedCUERequest) (verifySource, error) {
	if req.CUE.LocationID <= 0 || req.CUE.OriginalFileID <= 0 || req.CUE.VersionID <= 0 {
		return verifySource{}, ErrInvalidReleaseData
	}
	f, err := readUngroupedSource(ctx, tx, req.CUE)
	if err != nil {
		return verifySource{}, err
	}
	if !strings.EqualFold(path.Ext(f.Path), ".cue") || f.Size <= 0 || f.Size > cuePreviewMaxBytes {
		return verifySource{}, ErrInvalidReleaseData
	}
	var conflict bool
	if err := tx.QueryRowContext(ctx, "SELECT "+versionConflicted("?"), f.VersionID).Scan(&conflict); err != nil {
		return verifySource{}, err
	}
	if conflict {
		return verifySource{}, ErrReleaseConflict
	}
	x, err := readVerifySource(tx.QueryRowContext(ctx, verifyQuery, f.ID))
	if err != nil || x.version != f.VersionID || x.path != f.Path || x.storage != f.StorageID {
		return verifySource{}, ErrReleaseConflict
	}
	return x, nil
}

// InspectUngroupedCUE 仅打开用户明确选择的已登记 CUE，不创建临时档案。
// FILE 原文只参与同目录登记记录的比较，绝不作为文件系统访问路径。
func (s *Store) InspectUngroupedCUE(ctx context.Context, req UngroupedCUERequest) (UngroupedCUEEvidence, error) {
	var out UngroupedCUEEvidence
	if err := ctx.Err(); err != nil {
		return out, err
	}
	select {
	case s.prepareSlot <- struct{}{}:
		defer func() { <-s.prepareSlot }()
	default:
		return out, ErrVirtualPreparationBusy
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	frozen, err := readUngroupedCUE(ctx, tx, req)
	if err != nil {
		return out, err
	}
	if err := tx.Commit(); err != nil {
		return out, err
	}
	v, err := s.openFixedObservation(frozen)
	if err != nil {
		return out, ErrVirtualSourceUnavailable
	}
	defer v.close()
	data, err := io.ReadAll(cancellableReader{ctx, io.NewSectionReader(v.file, 0, frozen.size)})
	if err != nil {
		return out, err
	}
	if int64(len(data)) != frozen.size || !virtualObservationStable(v) {
		return out, ErrReleaseConflict
	}
	decoded, enc, err := cue.DecodeDocumentText(data, req.Encoding)
	if err != nil {
		return out, err
	}
	doc, err := cue.ParseDocument(decoded)
	if err != nil {
		return out, fmt.Errorf("%w: %v", ErrCUEPlan, err)
	}
	tx, err = s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	now, err := readUngroupedCUE(ctx, tx, req)
	if err != nil {
		return out, err
	}
	if now != frozen || !virtualObservationStable(v) {
		return out, ErrReleaseConflict
	}
	files, err := readUngroupedCUEReferences(ctx, tx, req, frozen, doc)
	if err != nil {
		return out, err
	}
	if err := tx.Commit(); err != nil {
		return out, err
	}
	sum := sha256.Sum256(data)
	return UngroupedCUEEvidence{Request: req, DecodedEncoding: enc, CUESHA256: hex.EncodeToString(sum[:]), Document: doc, Files: files}, nil
}

func readUngroupedCUEReferences(ctx context.Context, tx *sql.Tx, req UngroupedCUERequest, x verifySource, doc cue.Document) ([]UngroupedCUEReference, error) {
	prefix := ""
	if dir := path.Dir(x.path); dir != "." {
		prefix = dir + "/"
	}
	q := `SELECT l.id,b.original_file_id,v.id,l.relative_path,v.format,v.parse_state,b.observation_state,` + versionConflicted("v.id") + `
 FROM file_location l JOIN location_binding b ON b.location_id=l.id AND b.ended_at IS NULL
 JOIN content_version v ON v.id=b.version_id
 WHERE l.retired_at IS NULL AND l.storage_id=? AND l.id<>?
 AND NOT EXISTS(SELECT 1 FROM archive_member m WHERE m.original_file_id=b.original_file_id AND m.ended_at IS NULL)
 AND substr(l.relative_path,1,length(?))=? AND instr(substr(l.relative_path,length(?)+1),'/')=0
 ORDER BY l.id LIMIT 501`
	rows, err := tx.QueryContext(ctx, q, x.storage, req.CUE.LocationID, prefix, prefix, prefix)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	all := []CUECandidateSource{}
	sources := map[int64]UngroupedSource{}
	for rows.Next() {
		var a CUECandidateSource
		var source UngroupedSource
		var observation string
		var conflict bool
		if err := rows.Scan(&source.LocationID, &source.OriginalFileID, &source.VersionID, &a.Path, &a.Format, &a.ParseState, &observation, &conflict); err != nil {
			return nil, err
		}
		if path.Dir(a.Path) != path.Dir(x.path) {
			return nil, ErrReleaseConflict
		}
		// 仅供共享纯匹配函数内部使用，不构造正式档案成员凭据。
		a.Binding.LocationID, a.Binding.VersionID = source.LocationID, source.VersionID
		switch {
		case conflict || observation != "observed_unverified":
			a.State = "unavailable"
		case !supportedAudioFormat(a.Format) || a.ParseState != "metadata_parsed":
			a.State = "unsupported"
		default:
			a.State = "candidate"
		}
		sources[source.LocationID] = source
		all = append(all, a)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(all) > 500 {
		return nil, fmt.Errorf("%w: 同目录登记来源超过500项", ErrInvalidReleaseData)
	}
	out := make([]UngroupedCUEReference, 0, len(doc.Files))
	for _, group := range matchCUEFileCandidates(doc, all) {
		result := UngroupedCUEReference{Reference: group.Reference, State: group.State, Candidates: []UngroupedCUECandidate{}}
		for _, a := range group.Candidates {
			result.Candidates = append(result.Candidates, UngroupedCUECandidate{Source: sources[a.Binding.LocationID], Path: a.Path, Match: a.Match, State: a.State})
		}
		out = append(out, result)
	}
	return out, nil
}

package archive

import (
	"context"
	"database/sql"
	"encoding/hex"
)

// 选择只包含当前未归组成员、图片索引和已核验的图片摘要；不接受任意路径或图片字节。
type UngroupedCoverSelection struct {
	Kind           string          `json:"kind"`
	Source         UngroupedSource `json:"source"`
	PictureIndex   *int            `json:"picture_index,omitempty"`
	ExpectedSHA256 string          `json:"expected_sha256,omitempty"`
}

type ungroupedCoverWork struct {
	selection   UngroupedCoverSelection
	observation *verifiedObservation
	image       CoverImage
	body        []byte
}

func validUngroupedCoverSelection(v UngroupedCoverSelection, requireDigest bool) bool {
	if v.Source.LocationID <= 0 || v.Source.OriginalFileID <= 0 || v.Source.VersionID <= 0 {
		return false
	}
	if !(v.Kind == "directory" && v.PictureIndex == nil || v.Kind == "embedded" && v.PictureIndex != nil && *v.PictureIndex >= 0) {
		return false
	}
	if !requireDigest && v.ExpectedSHA256 == "" {
		return true
	}
	b, err := hex.DecodeString(v.ExpectedSHA256)
	return err == nil && len(b) == 32
}

func checkUngroupedCoverObservation(ctx context.Context, db metadataReader, v UngroupedCoverSelection) error {
	f, err := readUngroupedSource(ctx, db, v.Source)
	if err != nil {
		return err
	}
	if f.ObservationState != "observed_unverified" {
		return ErrReleaseConflict
	}
	var allowed bool
	query := "SELECT EXISTS(SELECT 1 FROM storage_location s WHERE s.id=? AND s.scan_state='complete' AND NOT EXISTS(SELECT 1 FROM scan_run r WHERE r.storage_id=s.id AND r.state='running')) AND NOT " + versionConflicted("?")
	if err = db.QueryRowContext(ctx, query, f.StorageID, v.Source.VersionID).Scan(&allowed); err != nil {
		return err
	}
	if !allowed {
		return ErrReleaseConflict
	}
	return nil
}

func (s *Store) prepareUngroupedCover(ctx context.Context, v UngroupedCoverSelection, requireDigest bool) (*ungroupedCoverWork, error) {
	if !validUngroupedCoverSelection(v, requireDigest) {
		return nil, ErrInvalidReleaseData
	}
	if err := checkUngroupedCoverObservation(ctx, s.db, v); err != nil {
		return nil, err
	}
	obs, err := s.openVerifiedObservation(ctx, v.Source.LocationID)
	if err != nil {
		return nil, ErrReleaseConflict
	}
	ok := false
	defer func() {
		if !ok {
			obs.close()
		}
	}()
	if obs.source.version != v.Source.VersionID {
		return nil, ErrReleaseConflict
	}
	detail, err := s.VersionDetail(ctx, v.Source.VersionID)
	if err != nil {
		return nil, err
	}
	body, image, err := readCoverBody(ctx, obs, detail, v.Kind, v.PictureIndex)
	if err != nil {
		return nil, err
	}
	if v.ExpectedSHA256 != "" && v.ExpectedSHA256 != image.SHA256 {
		return nil, ErrReleaseConflict
	}
	work := &ungroupedCoverWork{selection: v, observation: obs, image: image, body: body}
	if err = work.recheck(ctx, s, s.db); err != nil {
		return nil, err
	}
	ok = true
	return work, nil
}

func (w *ungroupedCoverWork) recheck(ctx context.Context, s *Store, db metadataReader) error {
	if err := checkUngroupedCoverObservation(ctx, db, w.selection); err != nil {
		return err
	}
	return s.checkVerifiedObservation(ctx, db, w.selection.Source.LocationID, w.observation)
}

// 预览保持只读，与采用使用相同图片读取、解码和版本校验。
func (s *Store) PreviewUngroupedCover(ctx context.Context, v UngroupedCoverSelection) (CoverImage, []byte, error) {
	work, err := s.prepareUngroupedCover(ctx, v, false)
	if err != nil {
		return CoverImage{}, nil, err
	}
	defer work.observation.close()
	return work.image, work.body, nil
}

func (w *ungroupedCoverWork) adopt(ctx context.Context, tx *sql.Tx, receipt ArchiveCreationReceipt) (CoverView, error) {
	var releaseID int64
	switch {
	case receipt.MusicBrainz != nil:
		releaseID = receipt.MusicBrainz.Release.ID
	case receipt.LocalMatch != nil:
		releaseID = receipt.LocalMatch.ReleaseID
	case receipt.CUE != nil && receipt.CUE.Registration != nil:
		releaseID = receipt.CUE.Registration.Target.Release.ID
	case receipt.CUE != nil && receipt.CUE.Preview.Target != nil:
		releaseID = receipt.CUE.Preview.Target.Release.ID
	}
	if releaseID <= 0 {
		return CoverView{}, ErrInvalidReleaseData
	}
	current, err := readCoverView(ctx, tx, "release", releaseID)
	if err != nil {
		return CoverView{}, err
	}
	// 初始采用只允许未建立任何封面历史的发行；不覆盖已有图或明确清除/恢复。
	if current.Current.ID != 0 || current.Current.Mode != "default" || current.Effective.Image != nil {
		return CoverView{}, ErrReleaseConflict
	}
	v := w.selection
	source := CoverSource{LocationID: v.Source.LocationID, VersionID: v.Source.VersionID, PictureIndex: v.PictureIndex}
	for _, member := range receipt.Sources {
		if member.UngroupedSource == v.Source {
			source.MemberID = member.MemberID
			break
		}
	}
	if source.MemberID <= 0 {
		return CoverView{}, ErrReleaseConflict
	}
	if v.Kind == "embedded" {
		// 与既有内嵌封面采用合同一致：实际录入凭据或活动音源必须属于该发行。
		var track int64
		err = tx.QueryRowContext(ctx, `SELECT t.id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE d.release_id=? AND (
 EXISTS(SELECT 1 FROM tag_import_source i JOIN tag_import p ON p.request_key=i.request_key WHERE i.track_id=t.id AND i.archive_member_id=? AND i.content_version_id=? AND p.archive_id=? AND p.release_id=d.release_id)
 OR EXISTS(SELECT 1 FROM track_asset_link l JOIN audio_asset a ON a.id=l.asset_id JOIN archive_release_link ar ON ar.id=l.archive_release_link_id WHERE l.track_id=t.id AND l.archive_member_id=? AND a.content_version_id=? AND ar.archive_id=? AND ar.release_id=d.release_id AND l.ended_at IS NULL AND ar.ended_at IS NULL)) ORDER BY t.id LIMIT 1`, releaseID, source.MemberID, source.VersionID, receipt.Archive.ID, source.MemberID, source.VersionID, receipt.Archive.ID).Scan(&track)
		if err == sql.ErrNoRows {
			return CoverView{}, ErrReleaseConflict
		}
		if err != nil {
			return CoverView{}, err
		}
		source.TrackID = &track
	}
	if err = checkCoverScope(ctx, tx, "release", releaseID, CoverAdoption{Kind: v.Kind, Source: source, ExpectedSHA256: v.ExpectedSHA256}); err != nil {
		return CoverView{}, err
	}
	if !w.observation.stable() {
		return CoverView{}, ErrReleaseConflict
	}
	return saveCoverTx(ctx, tx, "release", "release_id", releaseID, w.body, w.image, v.Kind, &source)
}

// 按图片内容摘要合并展示候选，保留每个真实来源；发现和预览均不写入管理数据。
type UngroupedCoverCandidate struct {
	Image   CoverImage                `json:"image"`
	Sources []UngroupedCoverSelection `json:"sources"`
}
type UngroupedCoverIssue struct {
	Source UngroupedSource `json:"source"`
	Reason string          `json:"reason"`
}
type UngroupedCoverCandidates struct {
	Candidates []UngroupedCoverCandidate `json:"candidates"`
	Issues     []UngroupedCoverIssue     `json:"issues"`
}

func (s *Store) ListUngroupedCovers(ctx context.Context, sources []UngroupedSource) (UngroupedCoverCandidates, error) {
	out := UngroupedCoverCandidates{Candidates: []UngroupedCoverCandidate{}, Issues: []UngroupedCoverIssue{}}
	if len(sources) == 0 || len(sources) > maxReviewedArchiveMembers {
		return out, ErrInvalidReleaseData
	}
	seen := make(map[int64]bool, len(sources))
	for _, source := range sources {
		if source.LocationID <= 0 || source.OriginalFileID <= 0 || source.VersionID <= 0 || seen[source.OriginalFileID] {
			return out, ErrInvalidReleaseData
		}
		seen[source.OriginalFileID] = true
	}
	byDigest := make(map[string]int)
	attempts := 0
	issue := func(source UngroupedSource, reason string) {
		out.Issues = append(out.Issues, UngroupedCoverIssue{Source: source, Reason: reason})
	}
	for _, source := range sources {
		if err := ctx.Err(); err != nil {
			return UngroupedCoverCandidates{}, err
		}
		f, err := readUngroupedSource(ctx, s.db, source)
		if err != nil {
			issue(source, "当前未归组来源已失效")
			continue
		}
		var choices []UngroupedCoverSelection
		switch f.Format {
		case "png", "jpg", "jpeg":
			choices = append(choices, UngroupedCoverSelection{Kind: "directory", Source: source})
		case "flac":
			if err = checkUngroupedCoverObservation(ctx, s.db, UngroupedCoverSelection{Source: source}); err != nil {
				issue(source, "来源状态不可核验")
				continue
			}
			pictures, err := s.Pictures(ctx, source.LocationID)
			if err != nil || pictures.VersionID != source.VersionID {
				issue(source, "内嵌图证据不可核验")
				continue
			}
			for i, p := range pictures.Pictures {
				if p.Type != 3 || (p.MIME != "image/png" && p.MIME != "image/jpeg") || p.DataLength <= 0 || p.DataLength > MaxCoverBytes {
					continue
				}
				index := i
				choices = append(choices, UngroupedCoverSelection{Kind: "embedded", Source: source, PictureIndex: &index})
			}
		}
		for _, choice := range choices {
			attempts++
			if attempts > maxReviewedArchiveMembers {
				return UngroupedCoverCandidates{}, ErrInvalidReleaseData
			}
			if err := ctx.Err(); err != nil {
				return UngroupedCoverCandidates{}, err
			}
			work, err := s.prepareUngroupedCover(ctx, choice, false)
			if err != nil {
				issue(source, "图片读取、解码或固定版本核验失败")
				continue
			}
			work.observation.close()
			choice.ExpectedSHA256 = work.image.SHA256
			if i, ok := byDigest[work.image.SHA256]; ok {
				out.Candidates[i].Sources = append(out.Candidates[i].Sources, choice)
			} else {
				byDigest[work.image.SHA256] = len(out.Candidates)
				out.Candidates = append(out.Candidates, UngroupedCoverCandidate{Image: work.image, Sources: []UngroupedCoverSelection{choice}})
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return UngroupedCoverCandidates{}, err
	}
	return out, nil
}

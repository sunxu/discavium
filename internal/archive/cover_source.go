package archive

import (
	"context"
	"database/sql"
	"io"
)

type CoverSource struct {
	LocationID   int64  `json:"location_id"`
	MemberID     int64  `json:"archive_member_id"`
	VersionID    int64  `json:"content_version_id"`
	TrackID      *int64 `json:"track_id"`
	PictureIndex *int   `json:"picture_index"`
}

type CoverAdoption struct {
	Kind   string      `json:"kind"`
	Source CoverSource `json:"source"`
}

func checkCoverScope(ctx context.Context, tx *sql.Tx, kind string, id int64, input CoverAdoption) error {
	releaseID, err := coverReleaseID(ctx, tx, kind, id)
	if err != nil {
		return err
	}
	v := input.Source
	if v.LocationID <= 0 || v.MemberID <= 0 || v.VersionID <= 0 {
		return ErrInvalidReleaseData
	}
	switch input.Kind {
	case "embedded":
		if v.TrackID == nil || *v.TrackID <= 0 || v.PictureIndex == nil || *v.PictureIndex < 0 {
			return ErrInvalidReleaseData
		}
		_, err = readAdoptableRawTags(ctx, tx, kind, id, MetadataRawSource{TrackID: *v.TrackID, TagSource: TagSource{MemberID: v.MemberID, VersionID: v.VersionID}})
		return err
	case "directory":
		if v.TrackID != nil || v.PictureIndex != nil {
			return ErrInvalidReleaseData
		}
		// 必须是所属发行版已确认档案的活动成员，或该发行版录入凭据对应档案成员。
		query := "SELECT EXISTS(SELECT 1 FROM archive_member m JOIN content_version v ON v.original_file_id=m.original_file_id WHERE m.id=? AND v.id=? AND m.ended_at IS NULL AND (EXISTS(SELECT 1 FROM archive_release_link ar WHERE ar.archive_id=m.archive_id AND ar.release_id=? AND ar.ended_at IS NULL) OR EXISTS(SELECT 1 FROM tag_import p WHERE p.archive_id=m.archive_id AND p.release_id=?))) AND " + versionObserved("?") + " AND NOT " + versionConflicted("?")
		var allowed bool
		if err = tx.QueryRowContext(ctx, query, v.MemberID, v.VersionID, releaseID, releaseID, v.VersionID, v.VersionID).Scan(&allowed); err != nil {
			return err
		}
		if !allowed {
			return ErrReleaseConflict
		}
		return nil
	default:
		return ErrInvalidReleaseData
	}
}

// 先核对范围，再在事务外读取及验证有限图片，提交前复核登记及现场。
// 不读取任意路径，不声称观察等同完整音频 SHA-256 校验。
func (s *Store) AdoptCover(ctx context.Context, kind string, id int64, input CoverAdoption) (CoverView, error) {
	key, err := coverTarget(kind)
	if err != nil {
		return CoverView{}, err
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return CoverView{}, err
	}
	err = checkCoverScope(ctx, tx, kind, id, input)
	tx.Rollback()
	if err != nil {
		return CoverView{}, err
	}
	source := input.Source
	v, err := s.openVerifiedObservation(ctx, source.LocationID)
	if err != nil {
		return CoverView{}, ErrReleaseConflict
	}
	defer v.close()
	if v.source.version != source.VersionID {
		return CoverView{}, ErrReleaseConflict
	}
	detail, err := s.VersionDetail(ctx, source.VersionID)
	if err != nil {
		return CoverView{}, err
	}
	var offset, length int64
	var expectedMIME string
	if input.Kind == "embedded" {
		pictures, err := readObservedPictures(ctx, v, detail)
		if err != nil {
			return CoverView{}, ErrReleaseConflict
		}
		if *source.PictureIndex >= len(pictures.Pictures) {
			return CoverView{}, ErrInvalidReleaseData
		}
		p := pictures.Pictures[*source.PictureIndex]
		if p.Type != 3 || (p.MIME != "image/jpeg" && p.MIME != "image/png") {
			return CoverView{}, ErrInvalidReleaseData
		}
		offset, length, expectedMIME = p.DataOffset, p.DataLength, p.MIME
	} else {
		switch detail.Format {
		case "png":
			expectedMIME = "image/png"
		case "jpg", "jpeg":
			expectedMIME = "image/jpeg"
		default:
			return CoverView{}, ErrInvalidReleaseData
		}
		length = v.source.size
	}
	if length <= 0 || length > MaxCoverBytes || offset < 0 || offset > v.source.size || length > v.source.size-offset {
		return CoverView{}, ErrInvalidReleaseData
	}
	body := make([]byte, int(length))
	if _, err = io.ReadFull(io.NewSectionReader(v.file, offset, length), body); err != nil {
		return CoverView{}, ErrReleaseConflict
	}
	image, err := validateCover(ctx, body)
	if err != nil {
		return CoverView{}, err
	}
	if image.MIME != expectedMIME {
		return CoverView{}, ErrInvalidReleaseData
	}
	tx, err = s.db.BeginTx(ctx, nil)
	if err != nil {
		return CoverView{}, err
	}
	defer tx.Rollback()
	if err = checkCoverScope(ctx, tx, kind, id, input); err != nil {
		return CoverView{}, err
	}
	if err = s.checkVerifiedObservation(ctx, tx, source.LocationID, v); err != nil {
		return CoverView{}, err
	}
	out, err := saveCoverTx(ctx, tx, kind, key, id, body, image, input.Kind, &source)
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}

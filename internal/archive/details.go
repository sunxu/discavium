package archive

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"reflect"

	"github.com/sunxu/discavium/internal/flac"
)

type VersionDetail struct {
	ID             int64          `json:"version_id"`
	OriginalFileID int64          `json:"original_file_id"`
	Size           int64          `json:"size"`
	Format         string         `json:"format"`
	ParseState     string         `json:"parse_state"`
	ParseError     *string        `json:"parse_error"`
	Metadata       *flac.Metadata `json:"metadata"`
	Audio          *AudioMetadata `json:"audio,omitempty"`
}

// VersionDetail 查询已有历史观察，不声明当前文件可读，也不触发扫描。
func (s *Store) VersionDetail(ctx context.Context, id int64) (VersionDetail, error) {
	return readVersionDetail(ctx, s.db, id)
}

func readVersionDetail(ctx context.Context, db metadataReader, id int64) (VersionDetail, error) {
	var v VersionDetail
	var raw sql.NullString
	if id <= 0 {
		return v, errors.New("版本 ID 无效")
	}
	err := db.QueryRowContext(ctx, "SELECT id,original_file_id,byte_length,format,parse_state,parse_error,metadata_json FROM content_version WHERE id=?", id).Scan(&v.ID, &v.OriginalFileID, &v.Size, &v.Format, &v.ParseState, &v.ParseError, &raw)
	if err != nil {
		return v, err
	}
	if raw.Valid {
		if v.Format == "flac" {
			v.Metadata = new(flac.Metadata)
			if err = json.Unmarshal([]byte(raw.String), v.Metadata); err != nil {
				return VersionDetail{}, err
			}
		} else if v.Format == "wav" || v.Format == "ape" {
			v.Audio = new(AudioMetadata)
			if err = json.Unmarshal([]byte(raw.String), v.Audio); err != nil {
				return VersionDetail{}, err
			}
		} else {
			return VersionDetail{}, ErrInvalidReleaseData
		}
	}
	return v, nil
}

type PictureObservation struct {
	VersionID int64          `json:"version_id"`
	Pictures  []flac.Picture `json:"pictures"`
}

// verifiedObservation 复用既有路径及现场身份核查；不宣称完整文件字节校验。
type verifiedObservation struct {
	source        verifySource
	file          *os.File
	root          *os.Root
	contentChange string // 新格式完整容器证据的变化观察；空值保持原合同。
}

func (v *verifiedObservation) close() {
	v.file.Close()
	v.root.Close()
}

func (v *verifiedObservation) stable() bool {
	x := v.source
	if v.contentChange != "" && frameChangeToken(v.file) != v.contentChange {
		return false
	}
	info, err := v.file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != x.size || info.ModTime().UnixNano() != x.mtime {
		return false
	}
	key, err := observedKey(v.file, info)
	if err != nil || key != x.key {
		return false
	}
	current, err := v.root.Lstat(x.path)
	return err == nil && current.Mode().IsRegular() && os.SameFile(info, current) && current.Size() == x.size && current.ModTime().UnixNano() == x.mtime
}

func (s *Store) openVerifiedObservation(ctx context.Context, id int64) (*verifiedObservation, error) {
	x, err := readVerifySource(s.db.QueryRowContext(ctx, verifyQuery, id))
	if err != nil {
		return nil, err
	}
	return s.openFixedObservation(x)
}

// 快照打开固定的已授权观察，不重新读取可变的当前位置或选择关系。
func (s *Store) openFixedObservation(x verifySource) (*verifiedObservation, error) {
	if err := s.checkMovePath(x, false); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(x.root)
	if err != nil {
		return nil, err
	}
	f, err := root.Open(x.path)
	if err != nil {
		root.Close()
		return nil, err
	}
	v := &verifiedObservation{source: x, file: f, root: root}
	if !v.stable() {
		v.close()
		return nil, ErrReleaseConflict
	}
	return v, nil
}

func (s *Store) checkVerifiedObservation(ctx context.Context, db metadataReader, id int64, v *verifiedObservation) error {
	if err := s.checkMovePath(v.source, false); err != nil {
		return ErrReleaseConflict
	}
	current, err := readVerifySource(db.QueryRowContext(ctx, verifyQuery, id))
	if err != nil || current != v.source || !v.stable() {
		return ErrReleaseConflict
	}
	return nil
}

func readObservedPictures(ctx context.Context, v *verifiedObservation, detail VersionDetail) (PictureObservation, error) {
	out := PictureObservation{VersionID: v.source.version, Pictures: make([]flac.Picture, 0)}
	if detail.Format != "flac" || detail.ID != v.source.version {
		return out, ErrInvalidReleaseData
	}
	m, err := flac.Parse(v.file, v.source.size)
	if err != nil {
		return out, err
	}
	if detail.Metadata == nil || !reflect.DeepEqual(*detail.Metadata, m) {
		return out, ErrReleaseConflict
	}
	for _, b := range m.Blocks {
		if err = ctx.Err(); err != nil {
			return PictureObservation{}, err
		}
		if b.Kind != 6 {
			continue
		}
		p, err := flac.ParsePicture(v.file, b, v.source.size)
		if err != nil {
			return PictureObservation{}, err
		}
		out.Pictures = append(out.Pictures, p)
	}
	return out, nil
}

// Pictures 按需读当前 FLAC 头部，复用扫描解析器及已登记路径核查。
func (s *Store) Pictures(ctx context.Context, id int64) (PictureObservation, error) {
	v, err := s.openVerifiedObservation(ctx, id)
	if err != nil {
		return PictureObservation{}, err
	}
	defer v.close()
	detail, err := s.VersionDetail(ctx, v.source.version)
	if err != nil {
		return PictureObservation{}, err
	}
	out, err := readObservedPictures(ctx, v, detail)
	if err != nil {
		return PictureObservation{}, err
	}
	if err = s.checkVerifiedObservation(ctx, s.db, id, v); err != nil {
		return PictureObservation{}, err
	}
	return out, nil
}

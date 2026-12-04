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
		v.Metadata = new(flac.Metadata)
		if err := json.Unmarshal([]byte(raw.String), v.Metadata); err != nil {
			return VersionDetail{}, err
		}
	}
	return v, nil
}

type PictureObservation struct {
	VersionID int64          `json:"version_id"`
	Pictures  []flac.Picture `json:"pictures"`
}

// Pictures 按需读当前 FLAC 头部，复用扫描解析器及已登记路径核查。
// 结果是现场观察，不代表字节校验，也不改写已保存的历史元数据或文件身份。
func (s *Store) Pictures(ctx context.Context, id int64) (PictureObservation, error) {
	var out PictureObservation
	x, err := readVerifySource(s.db.QueryRowContext(ctx, verifyQuery, id))
	if err != nil {
		return out, err
	}
	v, err := s.VersionDetail(ctx, x.version)
	if err != nil {
		return out, err
	}
	if v.Format != "flac" {
		return out, errors.New("仅支持原生 FLAC 图片块")
	}
	if err = s.checkMovePath(x, false); err != nil {
		return out, err
	}
	root, err := os.OpenRoot(x.root)
	if err != nil {
		return out, err
	}
	defer root.Close()
	f, err := root.Open(x.path)
	if err != nil {
		return out, err
	}
	defer f.Close()
	stable := func() bool {
		info, e := f.Stat()
		if e != nil || !info.Mode().IsRegular() || info.Size() != x.size || info.ModTime().UnixNano() != x.mtime {
			return false
		}
		key, e := observedKey(f, info)
		if e != nil || key != x.key {
			return false
		}
		current, e := root.Lstat(x.path)
		return e == nil && current.Mode().IsRegular() && os.SameFile(info, current) && current.Size() == x.size && current.ModTime().UnixNano() == x.mtime
	}
	if !stable() {
		return out, errors.New("图片读取前文件观察变化")
	}
	m, err := flac.Parse(f, x.size)
	if err != nil {
		return out, err
	}
	if v.Metadata == nil || !reflect.DeepEqual(*v.Metadata, m) {
		return out, errors.New("现场元数据与已登记观察不同，需重新扫描")
	}
	out.VersionID = x.version
	out.Pictures = make([]flac.Picture, 0)
	for _, b := range m.Blocks {
		if err = ctx.Err(); err != nil {
			return PictureObservation{}, err
		}
		if b.Kind != 6 {
			continue
		}
		p, err := flac.ParsePicture(f, b, x.size)
		if err != nil {
			return PictureObservation{}, err
		}
		out.Pictures = append(out.Pictures, p)
	}
	if err = s.checkMovePath(x, false); err != nil {
		return PictureObservation{}, err
	}
	current, err := readVerifySource(s.db.QueryRowContext(ctx, verifyQuery, id))
	if err != nil || current != x || !stable() {
		return PictureObservation{}, errors.New("图片读取期间登记或文件观察变化")
	}
	return out, nil
}

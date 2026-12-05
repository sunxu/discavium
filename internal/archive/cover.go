package archive

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"reflect"
)

const MaxCoverBytes = 8 << 20
const maxCoverPixels = 40000000

// 限制同时完整解码的图片数量，避免压缩图触发并发的大内存分配。
var coverDecodeSlot = make(chan struct{}, 1)

type CoverImage struct {
	ID         int64  `json:"id"`
	SHA256     string `json:"sha256"`
	MIME       string `json:"mime"`
	Width      int    `json:"width"`
	Height     int    `json:"height"`
	ByteLength int64  `json:"byte_length"`
}

type CoverChange struct {
	ID             int64        `json:"id"`
	Mode           string       `json:"mode"`
	Image          *CoverImage  `json:"image"`
	SourceKind     *string      `json:"source_kind"`
	Source         *CoverSource `json:"source"`
	RestoredFromID *int64       `json:"restored_from_id"`
	SelectedFromID *int64       `json:"selected_from_id,omitempty"`
	ChangedAt      string       `json:"changed_at"`
}

type CoverView struct {
	Current   CoverChange `json:"current"`
	Effective CoverChange `json:"effective"`
	OwnerKind string      `json:"owner_kind"`
	OwnerID   int64       `json:"owner_id"`
	Inherited bool        `json:"inherited"`
}

type CoverRequest struct {
	Mode      string `json:"mode"`
	HistoryID *int64 `json:"history_id"`
}

// PNG 拒绝动画块和 IEND 后附加数据；完整解码负责校验像素内容。
func staticPNG(body []byte) bool {
	if len(body) < 8 || !bytes.Equal(body[:8], []byte{137, 80, 78, 71, 13, 10, 26, 10}) {
		return false
	}
	for p := 8; p+12 <= len(body); {
		n := int64(binary.BigEndian.Uint32(body[p : p+4]))
		if n > int64(len(body)-p-12) {
			return false
		}
		kind := string(body[p+4 : p+8])
		p += int(n) + 12
		switch kind {
		case "acTL", "fcTL", "fdAT":
			return false
		case "IEND":
			return n == 0 && p == len(body)
		}
	}
	return false
}

func validateCover(ctx context.Context, body []byte) (CoverImage, error) {
	var out CoverImage
	if len(body) == 0 || len(body) > MaxCoverBytes {
		return out, ErrInvalidReleaseData
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(body))
	if err != nil || config.Width <= 0 || config.Height <= 0 || config.Width > maxCoverPixels/config.Height {
		return out, ErrInvalidReleaseData
	}
	switch format {
	case "png":
		if !staticPNG(body) {
			return out, ErrInvalidReleaseData
		}
	case "jpeg":
		if len(body) < 4 || body[len(body)-2] != 0xff || body[len(body)-1] != 0xd9 {
			return out, ErrInvalidReleaseData
		}
	default:
		return out, ErrInvalidReleaseData
	}
	select {
	case coverDecodeSlot <- struct{}{}:
		defer func() { <-coverDecodeSlot }()
	case <-ctx.Done():
		return out, ctx.Err()
	}
	decoded, actual, err := image.Decode(bytes.NewReader(body))
	if err != nil || actual != format || decoded.Bounds().Dx() != config.Width || decoded.Bounds().Dy() != config.Height {
		return out, ErrInvalidReleaseData
	}
	sum := sha256.Sum256(body)
	return CoverImage{SHA256: hex.EncodeToString(sum[:]), MIME: "image/" + format, Width: config.Width, Height: config.Height, ByteLength: int64(len(body))}, ctx.Err()
}

func coverTarget(kind string) (string, error) {
	switch kind {
	case "release":
		return "release_id", nil
	case "track":
		return "track_id", nil
	default:
		return "", ErrInvalidReleaseData
	}
}

func coverReleaseID(ctx context.Context, tx *sql.Tx, kind string, id int64) (int64, error) {
	if id <= 0 {
		return 0, ErrInvalidReleaseData
	}
	var releaseID int64
	var err error
	switch kind {
	case "release":
		err = tx.QueryRowContext(ctx, "SELECT id FROM release WHERE id=?", id).Scan(&releaseID)
	case "track":
		err = tx.QueryRowContext(ctx, "SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=?", id).Scan(&releaseID)
	default:
		return 0, ErrInvalidReleaseData
	}
	return releaseID, err
}

const coverColumns = "c.id,c.mode,c.source_kind,c.restored_from_id,c.changed_at,i.id,i.sha256,i.mime,i.width,i.height,i.byte_length,c.source_location_id,c.source_member_id,c.source_version_id,c.source_track_id,c.picture_index,c.selected_from_id"

func scanCoverChange(row interface{ Scan(...any) error }) (CoverChange, error) {
	var v CoverChange
	var imageID *int64
	var sha, mime *string
	var width, height *int
	var size, location, member, version *int64
	var source CoverSource
	if err := row.Scan(&v.ID, &v.Mode, &v.SourceKind, &v.RestoredFromID, &v.ChangedAt, &imageID, &sha, &mime, &width, &height, &size, &location, &member, &version, &source.TrackID, &source.PictureIndex, &v.SelectedFromID); err != nil {
		return v, err
	}
	if imageID != nil {
		v.Image = &CoverImage{ID: *imageID, SHA256: *sha, MIME: *mime, Width: *width, Height: *height, ByteLength: *size}
	}
	if location != nil && member != nil && version != nil {
		source.LocationID, source.MemberID, source.VersionID = *location, *member, *version
		v.Source = &source
	}
	return v, nil
}

func coverQuery(key string) string {
	return "SELECT " + coverColumns + " FROM cover_change c LEFT JOIN cover_image i ON i.id=c.image_id WHERE c." + key + "=?"
}

func currentCover(ctx context.Context, tx *sql.Tx, key string, id int64) (CoverChange, error) {
	v, err := scanCoverChange(tx.QueryRowContext(ctx, coverQuery(key)+" ORDER BY c.id DESC LIMIT 1", id))
	if errors.Is(err, sql.ErrNoRows) {
		return CoverChange{Mode: "default"}, nil
	}
	return v, err
}

func readCoverView(ctx context.Context, tx *sql.Tx, kind string, id int64) (CoverView, error) {
	key, err := coverTarget(kind)
	if err != nil {
		return CoverView{}, err
	}
	releaseID, err := coverReleaseID(ctx, tx, kind, id)
	if err != nil {
		return CoverView{}, err
	}
	return readCoverViewForRelease(ctx, tx, kind, key, id, releaseID)
}

// 归属已在同一事务内核对时复用；封面选择和继承规则保持唯一实现。
func readCoverViewForRelease(ctx context.Context, tx *sql.Tx, kind, key string, id, releaseID int64) (CoverView, error) {
	current, err := currentCover(ctx, tx, key, id)
	if err != nil {
		return CoverView{}, err
	}
	var parent CoverChange
	if kind == "track" && current.Mode == "default" {
		parent, err = currentCover(ctx, tx, "release_id", releaseID)
		if err != nil {
			return CoverView{}, err
		}
	}
	return projectCover(kind, id, releaseID, current, parent), nil
}

func projectCover(kind string, id, releaseID int64, current, parent CoverChange) CoverView {
	v := CoverView{Current: current, Effective: current, OwnerKind: kind, OwnerID: id}
	if kind == "track" && current.Mode == "default" {
		v.Effective = parent
		v.OwnerKind, v.OwnerID, v.Inherited = "release", releaseID, true
	}
	return v
}

func (s *Store) Cover(ctx context.Context, kind string, id int64) (CoverView, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return CoverView{}, err
	}
	defer tx.Rollback()
	v, err := readCoverView(ctx, tx, kind, id)
	if err != nil {
		return v, err
	}
	return v, tx.Commit()
}

func sameCover(a, b CoverChange) bool {
	if a.Mode != b.Mode {
		return false
	}
	if a.Image == nil || b.Image == nil {
		return a.Image == nil && b.Image == nil
	}
	return a.Image.ID == b.Image.ID && a.SourceKind != nil && b.SourceKind != nil && *a.SourceKind == *b.SourceKind && reflect.DeepEqual(a.Source, b.Source) && reflect.DeepEqual(a.SelectedFromID, b.SelectedFromID)
}

func appendCoverChange(ctx context.Context, tx *sql.Tx, key string, id int64, v CoverChange) error {
	current, err := currentCover(ctx, tx, key, id)
	if err != nil || sameCover(current, v) {
		return err
	}
	var imageID *int64
	if v.Image != nil {
		imageID = &v.Image.ID
	}
	var location, member, version, track, picture any
	if v.Source != nil {
		location, member, version, track, picture = v.Source.LocationID, v.Source.MemberID, v.Source.VersionID, v.Source.TrackID, v.Source.PictureIndex
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO cover_change("+key+",mode,image_id,source_kind,restored_from_id,changed_at,source_location_id,source_member_id,source_version_id,source_track_id,picture_index,selected_from_id) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)", id, v.Mode, imageID, v.SourceKind, v.RestoredFromID, associationStamp(), location, member, version, track, picture, v.SelectedFromID)
	return err
}

// 图片验证在事务外；同一事务去重保存原图与目标选择，不修改源文件。
func (s *Store) UploadCover(ctx context.Context, kind string, id int64, body []byte) (CoverView, error) {
	key, err := coverTarget(kind)
	if err != nil || id <= 0 {
		return CoverView{}, ErrInvalidReleaseData
	}
	v, err := validateCover(ctx, body)
	if err != nil {
		return CoverView{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return CoverView{}, err
	}
	defer tx.Rollback()
	if _, err = coverReleaseID(ctx, tx, kind, id); err != nil {
		return CoverView{}, err
	}
	source := "upload"
	out, err := saveCoverTx(ctx, tx, kind, key, id, body, v, source, nil)
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}

func saveCoverTx(ctx context.Context, tx *sql.Tx, kind, key string, id int64, body []byte, v CoverImage, source string, evidence *CoverSource) (CoverView, error) {
	if _, err := tx.ExecContext(ctx, "INSERT INTO cover_image(sha256,mime,width,height,byte_length,body) VALUES(?,?,?,?,?,?) ON CONFLICT(sha256) DO NOTHING", v.SHA256, v.MIME, v.Width, v.Height, v.ByteLength, body); err != nil {
		return CoverView{}, err
	}
	if err := tx.QueryRowContext(ctx, "SELECT id FROM cover_image WHERE sha256=?", v.SHA256).Scan(&v.ID); err != nil {
		return CoverView{}, err
	}
	if err := appendCoverChange(ctx, tx, key, id, CoverChange{Mode: "selected", Image: &v, SourceKind: &source, Source: evidence}); err != nil {
		return CoverView{}, err
	}
	return readCoverView(ctx, tx, kind, id)
}

// 仅同一对象历史可恢复；历史图保留，不要求原件仍在线。
func (s *Store) SetCover(ctx context.Context, kind string, id int64, input CoverRequest) (CoverView, error) {
	key, err := coverTarget(kind)
	if err != nil || id <= 0 {
		return CoverView{}, ErrInvalidReleaseData
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return CoverView{}, err
	}
	defer tx.Rollback()
	if _, err = coverReleaseID(ctx, tx, kind, id); err != nil {
		return CoverView{}, err
	}
	v := CoverChange{Mode: input.Mode}
	switch input.Mode {
	case "cleared", "default":
		if input.HistoryID != nil {
			return CoverView{}, ErrInvalidReleaseData
		}
	case "restore":
		if input.HistoryID == nil || *input.HistoryID <= 0 {
			return CoverView{}, ErrInvalidReleaseData
		}
		v, err = scanCoverChange(tx.QueryRowContext(ctx, coverQuery(key)+" AND c.id=?", id, *input.HistoryID))
		if errors.Is(err, sql.ErrNoRows) {
			return CoverView{}, ErrReleaseConflict
		}
		if err != nil {
			return CoverView{}, err
		}
		v.RestoredFromID = input.HistoryID
	default:
		return CoverView{}, ErrInvalidReleaseData
	}
	if err = appendCoverChange(ctx, tx, key, id, v); err != nil {
		return CoverView{}, err
	}
	out, err := readCoverView(ctx, tx, kind, id)
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}

func (s *Store) CoverHistory(ctx context.Context, kind string, id, after int64, limit int) ([]CoverChange, error) {
	key, err := coverTarget(kind)
	if err != nil || id <= 0 || !validReleasePage(after, limit) {
		return nil, ErrInvalidReleaseData
	}
	rows, err := s.db.QueryContext(ctx, coverQuery(key)+" AND c.id>? ORDER BY c.id LIMIT ?", id, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]CoverChange, 0)
	for rows.Next() {
		v, err := scanCoverChange(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *Store) CoverBytes(ctx context.Context, id int64) (string, []byte, error) {
	if id <= 0 {
		return "", nil, ErrInvalidReleaseData
	}
	var mime string
	var body []byte
	err := s.db.QueryRowContext(ctx, "SELECT mime,body FROM cover_image WHERE id=?", id).Scan(&mime, &body)
	return mime, body, err
}

package archive

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"reflect"
	"testing"
)

func coverFixture(t *testing.T, format string) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 3))
	img.Set(1, 1, color.RGBA{R: 220, A: 255})
	var b bytes.Buffer
	if format == "jpeg" {
		check(t, jpeg.Encode(&b, img, nil))
	} else {
		check(t, png.Encode(&b, img))
	}
	return b.Bytes()
}

func TestCoverStorage(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s, err := Open(ctx, dir)
	check(t, err)
	defer func() { s.Close() }()
	r, err := s.CreateRelease(ctx, Release{Title: "album"})
	check(t, err)
	other, err := s.CreateRelease(ctx, Release{Title: "album"})
	check(t, err)
	d, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID})
	check(t, err)
	tr, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID})
	check(t, err)
	first := coverFixture(t, "png")
	second := coverFixture(t, "jpeg")
	v, err := s.Cover(ctx, "track", tr.ID)
	check(t, err)
	if !v.Inherited || v.Effective.Image != nil {
		t.Fatal("初始封面", v)
	}
	v, err = s.UploadCover(ctx, "release", r.ID, first)
	check(t, err)
	firstChoice := v.Current.ID
	firstImage := v.Current.Image
	if firstImage.MIME != "image/png" || firstImage.Width != 4 || firstImage.Height != 3 || firstImage.ByteLength != int64(len(first)) {
		t.Fatal(firstImage)
	}
	dup, err := s.UploadCover(ctx, "release", r.ID, first)
	check(t, err)
	if dup.Current.ID != firstChoice {
		t.Fatal("重复上传增加历史", dup)
	}
	independent, err := s.UploadCover(ctx, "release", other.ID, first)
	check(t, err)
	if independent.Current.Image.ID != firstImage.ID || independent.Current.ID == firstChoice {
		t.Fatal("未共享原图或误共享选择", independent)
	}
	v, err = s.Cover(ctx, "track", tr.ID)
	check(t, err)
	if !v.Inherited || v.OwnerID != r.ID || v.Effective.Image.ID != firstImage.ID {
		t.Fatal("曲目未继承", v)
	}
	v, err = s.SetCover(ctx, "track", tr.ID, CoverRequest{Mode: "cleared"})
	check(t, err)
	if v.Inherited || v.Effective.Image != nil || v.Effective.Mode != "cleared" {
		t.Fatal("清除仍继承", v)
	}
	v, err = s.UploadCover(ctx, "track", tr.ID, second)
	check(t, err)
	overrideID := v.Current.ID
	secondImage := v.Current.Image
	if v.Inherited || secondImage.ID == firstImage.ID || secondImage.MIME != "image/jpeg" {
		t.Fatal("曲目覆盖失败", v)
	}
	v, err = s.SetCover(ctx, "track", tr.ID, CoverRequest{Mode: "default"})
	check(t, err)
	if !v.Inherited || v.Effective.Image.ID != firstImage.ID {
		t.Fatal("默认继承恢复失败", v)
	}
	if _, err = s.SetCover(ctx, "release", other.ID, CoverRequest{Mode: "restore", HistoryID: &firstChoice}); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("跨发行历史恢复", err)
	}
	v, err = s.SetCover(ctx, "track", tr.ID, CoverRequest{Mode: "restore", HistoryID: &overrideID})
	check(t, err)
	if v.Inherited || v.Current.RestoredFromID == nil || *v.Current.RestoredFromID != overrideID || v.Effective.Image.ID != secondImage.ID {
		t.Fatal("历史恢复失败", v)
	}
	replay, err := s.SetCover(ctx, "track", tr.ID, CoverRequest{Mode: "restore", HistoryID: &overrideID})
	check(t, err)
	if !reflect.DeepEqual(replay, v) {
		t.Fatal("恢复重试改变历史", replay)
	}
	_, err = s.SetCover(ctx, "release", r.ID, CoverRequest{Mode: "cleared"})
	check(t, err)
	independent, err = s.Cover(ctx, "release", other.ID)
	check(t, err)
	if independent.Effective.Image.ID != firstImage.ID {
		t.Fatal("跨发行选择受影响", independent)
	}
	var count int
	check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM cover_image").Scan(&count))
	if count != 2 {
		t.Fatal("去重数量", count)
	}
	check(t, s.Close())
	s, err = Open(ctx, dir)
	check(t, err)
	reopened, err := s.Cover(ctx, "track", tr.ID)
	check(t, err)
	if !reflect.DeepEqual(reopened, v) {
		t.Fatal("重启丢失历史", reopened)
	}
	for _, fixture := range []struct {
		id   int64
		mime string
		body []byte
	}{{firstImage.ID, "image/png", first}, {secondImage.ID, "image/jpeg", second}} {
		mime, body, err := s.CoverBytes(ctx, fixture.id)
		check(t, err)
		if mime != fixture.mime || !bytes.Equal(body, fixture.body) {
			t.Fatal("原图字节改变")
		}
	}
	history, err := s.CoverHistory(ctx, "track", tr.ID, 0, 100)
	check(t, err)
	if len(history) != 4 {
		t.Fatal("历史数量", history)
	}
}

func TestCoverValidation(t *testing.T) {
	ctx := context.Background()
	pngBody := coverFixture(t, "png")
	jpegBody := coverFixture(t, "jpeg")
	oversizePixels := append([]byte(nil), pngBody...)
	binary.BigEndian.PutUint32(oversizePixels[16:20], 40000001)
	binary.BigEndian.PutUint32(oversizePixels[29:33], crc32.ChecksumIEEE(oversizePixels[12:29]))
	animated := append([]byte(nil), pngBody[:len(pngBody)-12]...)
	animated = append(animated, []byte{0, 0, 0, 0, 'a', 'c', 'T', 'L', 0, 0, 0, 0}...)
	animated = append(animated, pngBody[len(pngBody)-12:]...)
	for _, body := range [][]byte{nil, []byte("not an image"), pngBody[:len(pngBody)-3], jpegBody[:len(jpegBody)-2], oversizePixels, animated, append(append([]byte(nil), pngBody...), 1), make([]byte, MaxCoverBytes+1)} {
		if _, err := validateCover(ctx, body); !errors.Is(err, ErrInvalidReleaseData) {
			t.Fatal("接受非法或超限图片", len(body), err)
		}
	}
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	if _, err = s.UploadCover(ctx, "release", 999, pngBody); err == nil {
		t.Fatal("接受不存在的发行")
	}
	var count int
	check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM cover_image").Scan(&count))
	if count != 0 {
		t.Fatal("失败上传残留图片")
	}
}

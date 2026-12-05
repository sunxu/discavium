package archive

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func coverFLACFixture(t *testing.T, png []byte) []byte {
	t.Helper()
	out := tagFixture(t, []string{"ALBUM=cover fixture", "TITLE=track"})
	out = out[:len(out)-3]
	out[42] = 4
	for _, typ := range []uint32{3, 4} {
		var picture bytes.Buffer
		put := func(v uint32) { check(t, binary.Write(&picture, binary.BigEndian, v)) }
		put(typ)
		put(9)
		picture.WriteString("image/png")
		put(0)
		for _, v := range []uint32{4, 3, 32, 0, uint32(len(png))} {
			put(v)
		}
		picture.Write(png)
		n := picture.Len()
		kind := byte(6)
		if typ == 4 {
			kind |= 0x80
		}
		out = append(out, kind, byte(n>>16), byte(n>>8), byte(n))
		out = append(out, picture.Bytes()...)
	}
	return append(out, 0xff, 0xf8, 0)
}

func TestCoverRegisteredSources(t *testing.T) {
	ctx := context.Background()
	root, data := t.TempDir(), t.TempDir()
	png := coverFixture(t, "png")
	flac := coverFLACFixture(t, png)
	flacPath, pngPath := filepath.Join(root, "track.flac"), filepath.Join(root, "cover.png")
	check(t, os.WriteFile(flacPath, flac, 0600))
	check(t, os.WriteFile(pngPath, png, 0600))
	s, err := Open(ctx, data)
	check(t, err)
	defer func() { s.Close() }()
	scan, err := s.Scan(ctx, root, false)
	check(t, err)
	group, err := s.CreateGroup(ctx, "cover archive")
	check(t, err)
	source := func(path string) CoverSource {
		t.Helper()
		var v CoverSource
		var fileID int64
		check(t, s.db.QueryRowContext(ctx, "SELECT l.id,b.version_id,b.original_file_id FROM file_location l JOIN location_binding b ON b.location_id=l.id AND b.ended_at IS NULL WHERE l.relative_path=?", path).Scan(&v.LocationID, &v.VersionID, &fileID))
		check(t, s.AddMember(ctx, group.ID, fileID))
		check(t, s.db.QueryRowContext(ctx, "SELECT id FROM archive_member WHERE archive_id=? AND original_file_id=? AND ended_at IS NULL", group.ID, fileID).Scan(&v.MemberID))
		return v
	}
	embedded, directory := source("track.flac"), source("cover.png")
	id, err := s.ConfirmTagRelease(ctx, group.ID, ReviewedTagRelease{RequestKey: "cover-source-test-001", Release: Release{Title: "album"}, Discs: []ReviewedTagDisc{{Tracks: []ReviewedTagTrack{{Source: TagSource{MemberID: embedded.MemberID, VersionID: embedded.VersionID}}}}}})
	check(t, err)
	receipt, err := s.TagImportReceipt(ctx, id)
	check(t, err)
	trackID := receipt.Sources[0].TrackID
	index := 0
	embedded.TrackID, embedded.PictureIndex = &trackID, &index
	input := CoverAdoption{Kind: "embedded", Source: embedded}
	pictures, err := s.Pictures(ctx, embedded.LocationID)
	check(t, err)
	if len(pictures.Pictures) != 2 || pictures.Pictures[0].Type != 3 {
		t.Fatal("图片描述回归", pictures)
	}
	previewImage, previewBody, err := s.PreviewCover(ctx, "release", id, input)
	check(t, err)
	if previewImage.MIME != "image/png" || !bytes.Equal(previewBody, png) || previewImage.SHA256 == "" {
		t.Fatal("内嵌预览字节错误", previewImage)
	}
	var count int
	check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM cover_image").Scan(&count))
	if count != 0 {
		t.Fatal("预览写入管理图片")
	}
	history, err := s.CoverHistory(ctx, "release", id, 0, 100)
	check(t, err)
	if len(history) != 0 {
		t.Fatal("预览写入选择历史", history)
	}
	input.ExpectedSHA256 = "wrong"
	if _, err = s.AdoptCover(ctx, "release", id, input); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("接受过期预览摘要", err)
	}
	input.ExpectedSHA256 = previewImage.SHA256
	view, err := s.AdoptCover(ctx, "release", id, input)
	check(t, err)
	if view.Current.Source == nil || !reflect.DeepEqual(view.Current.Source, &embedded) {
		t.Fatal("内嵌来源缺失", view)
	}
	first := view.Current
	repeated, err := s.AdoptCover(ctx, "release", id, input)
	check(t, err)
	if repeated.Current.ID != first.ID {
		t.Fatal("重复采用增加历史", repeated)
	}
	for _, bad := range []int{1, 2, -1} {
		invalid := input
		invalid.Source.PictureIndex = &bad
		if _, _, err = s.PreviewCover(ctx, "release", id, invalid); !errors.Is(err, ErrInvalidReleaseData) {
			t.Fatal("预览接受非法图片序号", bad, err)
		}
		if _, err = s.AdoptCover(ctx, "release", id, invalid); !errors.Is(err, ErrInvalidReleaseData) {
			t.Fatal("接受非正面图或越界序号", bad, err)
		}
	}
	wrong := input
	wrong.Source.LocationID = directory.LocationID
	if _, err = s.AdoptCover(ctx, "release", id, wrong); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("接受错误位置/版本", err)
	}
	other, err := s.CreateRelease(ctx, Release{Title: "album"})
	check(t, err)
	dirInput := CoverAdoption{Kind: "directory", Source: directory}
	if _, err = s.AdoptCover(ctx, "release", other.ID, dirInput); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("跨发行采用目录图片", err)
	}
	if _, _, err = s.PreviewCover(ctx, "release", other.ID, dirInput); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("跨发行预览目录图片", err)
	}
	dirImage, dirBody, err := s.PreviewCover(ctx, "release", id, dirInput)
	check(t, err)
	if !bytes.Equal(dirBody, png) || dirImage.SHA256 != previewImage.SHA256 {
		t.Fatal("目录预览字节错误", dirImage)
	}
	dirInput.ExpectedSHA256 = dirImage.SHA256
	view, err = s.AdoptCover(ctx, "release", id, dirInput)
	check(t, err)
	if view.Current.ID == first.ID || view.Current.Image.ID != first.Image.ID || !reflect.DeepEqual(view.Current.Source, &directory) {
		t.Fatal("同图异源未独立审计或未去重", view)
	}
	track, err := s.AdoptCover(ctx, "track", trackID, input)
	check(t, err)
	if track.Inherited || track.Current.Image.ID != first.Image.ID {
		t.Fatal("曲目独立采用", track)
	}
	for path, want := range map[string][]byte{flacPath: flac, pngPath: png} {
		actual, err := os.ReadFile(path)
		check(t, err)
		if !bytes.Equal(actual, want) {
			t.Fatal("原件改变", path)
		}
	}
	check(t, os.Remove(flacPath))
	check(t, os.Remove(pngPath))
	_, err = s.ScanRegistered(ctx, scan.StorageID, false)
	check(t, err)
	if _, _, err = s.PreviewCover(ctx, "release", id, input); err == nil {
		t.Fatal("离线原件仍可预览")
	}
	if _, err = s.AdoptCover(ctx, "release", id, input); err == nil {
		t.Fatal("离线原件仍可新采用")
	}
	restored, err := s.SetCover(ctx, "release", id, CoverRequest{Mode: "restore", HistoryID: &first.ID})
	check(t, err)
	if restored.Current.RestoredFromID == nil || *restored.Current.RestoredFromID != first.ID || !reflect.DeepEqual(restored.Current.Source, &embedded) {
		t.Fatal("离线恢复丢失来源", restored)
	}
	// 已管理的正面封面可在原件离线后明确选择，不重新采用原始标签。
	raw, err := json.Marshal(first.ID)
	check(t, err)
	req := MetadataBatchRequest{TrackIDs: []int64{trackID}, Field: "cover", Operation: "set", Value: raw}
	preview, err := s.PreviewMetadataBatch(ctx, id, req)
	check(t, err)
	batch, err := s.ConfirmMetadataBatch(ctx, id, MetadataBatchConfirm{RequestKey: "offline-cover-batch-001", Token: preview.Token, Request: req})
	check(t, err)
	copied, err := s.Cover(ctx, "track", trackID)
	check(t, err)
	if copied.Current.SelectedFromID == nil || *copied.Current.SelectedFromID != first.ID || !reflect.DeepEqual(copied.Current.Source, &embedded) || copied.Current.Image.ID != first.Image.ID {
		t.Fatal("离线选择丢失原来源或选择引用", copied)
	}
	_, err = s.RestoreMetadataBatch(ctx, id, batch.ID)
	check(t, err)
	copied, err = s.Cover(ctx, "track", trackID)
	check(t, err)
	if copied.Current.SelectedFromID != nil || !reflect.DeepEqual(copied.Current.Source, &embedded) || copied.Current.RestoredFromID == nil || *copied.Current.RestoredFromID != track.Current.ID {
		t.Fatal("恢复原曲目来源", copied)
	}
	check(t, s.Close())
	s, err = Open(ctx, data)
	check(t, err)
	mime, body, err := s.CoverBytes(ctx, first.Image.ID)
	check(t, err)
	if mime != "image/png" || !bytes.Equal(body, png) {
		t.Fatal("已管理原图不可用")
	}
	reopened, err := s.Cover(ctx, "release", id)
	check(t, err)
	if !reflect.DeepEqual(restored, reopened) {
		t.Fatal("重启丢失恢复", reopened)
	}
}

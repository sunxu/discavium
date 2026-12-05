package archive

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/sunxu/discavium/internal/flac"
)

func TestVirtualTrackSource(t *testing.T) {
	ctx := context.Background()
	parent, data := t.TempDir(), t.TempDir()
	root := filepath.Join(parent, "music")
	check(t, os.Mkdir(root, 0700))
	file := filepath.Join(root, "track.flac")
	rawTags := []string{"TITLE=Original", "ALBUM=Wrong Album", "ARTIST=Wrong", "GENRE=Old", "CUSTOM=preserved"}
	original := tagFixture(t, rawTags)
	check(t, os.WriteFile(file, original, 0600))
	s, err := Open(ctx, data)
	check(t, err)
	defer s.Close()
	scan, err := s.Scan(ctx, root, false)
	check(t, err)
	files, err := s.List(ctx, 0, 100)
	check(t, err)
	g, err := s.CreateGroup(ctx, "archive")
	check(t, err)
	check(t, s.AddMember(ctx, g.ID, files[0].OriginalFileID))
	members, err := s.Members(ctx, g.ID, 0, 100)
	check(t, err)
	source := TagSource{MemberID: members[0].ID, VersionID: files[0].VersionID}
	date, edition, label, catalog := "2024-03", "CD", "Label", "CAT01"
	one, two, ten := int64(1), int64(2), int64(10)
	title := "管理曲目"
	r, err := s.ConfirmTagRelease(ctx, g.ID, ReviewedTagRelease{RequestKey: "virtual-track-source-test", Release: Release{Title: "管理专辑", Date: &date, Edition: &edition, Label: &label, CatalogNumber: &catalog}, Discs: []ReviewedTagDisc{{Tracks: []ReviewedTagTrack{{Source: source}}}}})
	check(t, err)
	receipt, err := s.TagImportReceipt(ctx, r)
	check(t, err)
	id := receipt.Sources[0].TrackID
	track, err := s.ReleaseTrack(ctx, id)
	check(t, err)
	track.Title, track.Number = &title, &two
	check(t, s.UpdateReleaseTrack(ctx, track))
	d, err := s.Disc(ctx, track.DiscID)
	check(t, err)
	d.Number = &one
	check(t, s.UpdateDisc(ctx, d))
	check(t, s.SetMetadataFields(ctx, "release", r, MetadataFields{DeclaredTotal: &one, Genres: []string{"Folk", "Pop"}}))
	check(t, s.SetMetadataFields(ctx, "disc", d.ID, MetadataFields{DeclaredTotal: &ten}))
	check(t, s.SetMetadataFields(ctx, "track", id, MetadataFields{Composers: []string{"Composer A", "Composer B"}}))
	if v, err := s.OpenVirtualTrack(ctx, id); !errors.Is(err, ErrVirtualSourceUnavailable) {
		if v != nil {
			v.Close()
		}
		t.Fatal("标签录入凭据错误成为音频来源", err)
	}
	ar, err := s.ConfirmArchiveRelease(ctx, g.ID, r, "partial")
	check(t, err)
	link, err := s.ConfirmTrackAsset(ctx, id, ar, source.MemberID, source.VersionID)
	check(t, err)
	a, err := s.CreateArtist(ctx, Artist{Name: "A"})
	check(t, err)
	b, err := s.CreateArtist(ctx, Artist{Name: "B"})
	check(t, err)
	c, err := s.CreateArtist(ctx, Artist{Name: "C"})
	check(t, err)
	check(t, s.SetReleaseCredits(ctx, r, []ArtistCredit{{ArtistID: a.ID, CreditedName: "A", JoinPhrase: " feat. "}, {ArtistID: b.ID, CreditedName: "B"}, {ArtistID: c.ID, CreditedName: "C"}}))
	check(t, s.SetMetadataMode(ctx, "track", id, MetadataModeRequest{Field: "credits", Mode: "inherit"}))
	cover := coverFixture(t, "jpeg")
	_, err = s.UploadCover(ctx, "release", r, cover)
	check(t, err)
	assertPlanProjection := func() {
		t.Helper()
		p, err := s.virtualPlan(ctx, id)
		check(t, err)
		effective, err := s.EffectiveMetadata(ctx, "track", id)
		check(t, err)
		image, err := s.Cover(ctx, "track", id)
		check(t, err)
		if !reflect.DeepEqual(p.metadata, effective) || !reflect.DeepEqual(p.cover, image) {
			t.Fatal("复用事务内归属后，完整元数据或封面投影与管理 API 不一致")
		}
	}
	assertPlanProjection()
	v, err := s.OpenVirtualTrack(ctx, id)
	check(t, err)
	defer v.Close()
	if v.Source().TrackID != id || v.Source().LinkID != link || v.Source().VersionID != source.VersionID || v.Source().LocationID != files[0].ID {
		t.Fatal("来源引用不符", v.Source())
	}
	expected := []string{"TITLE=管理曲目", "ALBUM=管理专辑", "ALBUMARTIST=A feat. B", "ALBUMARTIST=C", "ARTIST=A feat. B", "ARTIST=C", "TRACKNUMBER=2", "TRACKTOTAL=10", "DISCNUMBER=1", "DISCTOTAL=1", "DATE=2024-03", "EDITION=CD", "LABEL=Label", "CATALOGNUMBER=CAT01", "GENRE=Folk", "GENRE=Pop", "COMPOSER=Composer A", "COMPOSER=Composer B"}
	body, err := io.ReadAll(io.NewSectionReader(v, 0, v.Size()))
	check(t, err)
	m, err := flac.Parse(bytes.NewReader(body), int64(len(body)))
	check(t, err)
	if !reflect.DeepEqual(m.Comments, expected) || m.FrameOffset != v.HeaderSize() {
		t.Fatal("固定生效字段映射不符", m.Comments)
	}
	p, err := flac.ParsePicture(bytes.NewReader(body), m.Blocks[len(m.Blocks)-1], int64(len(body)))
	check(t, err)
	if !bytes.Equal(body[p.DataOffset:p.DataOffset+p.DataLength], cover) {
		t.Fatal("共享封面字节不符")
	}
	om, err := flac.Parse(bytes.NewReader(original), int64(len(original)))
	check(t, err)
	if !bytes.Equal(body[m.FrameOffset:], original[om.FrameOffset:]) {
		t.Fatal("原帧改变")
	}
	// 管理修改后已有虚拟句柄仍按冻结的旧投影读；新句柄采用新值。
	check(t, s.SetMetadataMode(ctx, "track", id, MetadataModeRequest{Field: "genres", Mode: "cleared"}))
	check(t, s.SetMetadataMode(ctx, "track", id, MetadataModeRequest{Field: "number", Mode: "cleared"}))
	check(t, s.SetMetadataMode(ctx, "track", id, MetadataModeRequest{Field: "credits", Mode: "cleared"}))
	_, err = s.SetCover(ctx, "track", id, CoverRequest{Mode: "cleared"})
	check(t, err)
	assertPlanProjection()
	again, err := io.ReadAll(io.NewSectionReader(v, 0, v.Size()))
	check(t, err)
	if !bytes.Equal(body, again) {
		t.Fatal("旧句柄受管理编辑污染")
	}
	next, err := s.OpenVirtualTrack(ctx, id)
	check(t, err)
	defer next.Close()
	got, err := flac.Parse(next, next.Size())
	check(t, err)
	if len(got.Blocks) != 2 {
		t.Fatal("清除封面仍回退原图", got.Blocks)
	}
	want := make([]string, 0)
	for _, tag := range expected {
		if tag != "GENRE=Folk" && tag != "GENRE=Pop" && tag != "TRACKNUMBER=2" && tag != "ARTIST=A feat. B" && tag != "ARTIST=C" {
			want = append(want, tag)
		}
	}
	if !reflect.DeepEqual(got.Comments, want) {
		t.Fatal("清除字段错误回退", got.Comments)
	}
	raw, err := s.MetadataRawTags(ctx, "track", id, MetadataRawSource{TrackID: id, TagSource: source})
	check(t, err)
	if !reflect.DeepEqual(raw.Comments, rawTags) {
		t.Fatal("原始未知标签丢失")
	}
	check(t, s.EndTrackAsset(ctx, link))
	if _, err = s.OpenVirtualTrack(ctx, id); !errors.Is(err, ErrVirtualSourceUnavailable) {
		t.Fatal("接受解除关联", err)
	}
	_, err = s.ConfirmTrackAsset(ctx, id, ar, source.MemberID, source.VersionID)
	check(t, err)
	// 同一目标出现另一明确关系也不自动选择。
	g2, err := s.CreateGroup(ctx, "other archive")
	check(t, err)
	check(t, s.AddMember(ctx, g2.ID, files[0].OriginalFileID))
	m2, err := s.Members(ctx, g2.ID, 0, 100)
	check(t, err)
	ar2, err := s.ConfirmArchiveRelease(ctx, g2.ID, r, "partial")
	check(t, err)
	secondLink, err := s.ConfirmTrackAsset(ctx, id, ar2, m2[0].ID, source.VersionID)
	check(t, err)
	if _, err = s.OpenVirtualTrack(ctx, id); !errors.Is(err, ErrVirtualSourceAmbiguous) {
		t.Fatal("多候选静默选择", err)
	}
	check(t, s.EndTrackAsset(ctx, secondLink))
	after, err := os.ReadFile(file)
	check(t, err)
	if !bytes.Equal(after, original) {
		t.Fatal("管理或虚拟读取修改原件")
	}
	// 不依赖后续扫描：源现场发生变化时连旧头部也不能再作为有效文件返回。
	check(t, os.WriteFile(file, append(original, 9), 0600))
	if n, err := v.ReadAt(make([]byte, 4), 0); n != 0 || !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("旧句柄未拒绝变化源", n, err)
	}
	if _, err = s.OpenVirtualTrack(ctx, id); err == nil {
		t.Fatal("未扫描的变化源仍可打开")
	}
	check(t, next.Close())
	check(t, next.Close())
	if _, err = next.ReadAt(make([]byte, 1), 0); !errors.Is(err, os.ErrClosed) {
		t.Fatal("已关闭句柄仍可读", err)
	}
	_, err = s.ScanRegistered(ctx, scan.StorageID, false)
	check(t, err)
	if _, err = s.OpenVirtualTrack(ctx, id); !errors.Is(err, ErrVirtualSourceUnavailable) {
		t.Fatal("旧关系自动迁移至新版本", err)
	}
}

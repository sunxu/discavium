package archive

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"
)

type sampleMetadataCheck struct {
	releaseID int64
	trackIDs  []int64
	source    MetadataAdoptionSource
	title     json.RawMessage
	cover     CoverView
	coverBody []byte
	batches   []MetadataBatchReceipt
	embedded  bool
	directory bool
}

// 私人样本仅在既有隔离管理库内操作；选取实际可采用候选，不输出内容、文件名或哈希。
// 真实样本需有可采用 ALBUM 与至少一种受支持的封面来源；缺少另一来源如实记录。
func acceptSampleMetadata(t *testing.T, ctx context.Context, s *Store, root string, receipt TagImportReceipt, files []Entry, members []Member) *sampleMetadataCheck {
	t.Helper()
	v := &sampleMetadataCheck{releaseID: receipt.ReleaseID}
	for _, source := range receipt.Sources {
		v.trackIDs = append(v.trackIDs, source.TrackID)
		rawSource := MetadataRawSource{TrackID: source.TrackID, TagSource: source.TagSource}
		raw, err := s.MetadataRawTags(ctx, "release", v.releaseID, rawSource)
		check(t, err)
		if raw.Observation != "observed_unverified" {
			t.Fatal("实际原始标签观察失效")
		}
		if v.title != nil {
			continue
		}
		for i, comment := range raw.Comments {
			key, value, ok := strings.Cut(comment, "=")
			if !ok || !strings.EqualFold(key, "ALBUM") || !validReleaseText(value) {
				continue
			}
			v.source = MetadataAdoptionSource{MetadataRawSource: rawSource, Selections: []MetadataRawSelection{{Position: i, Comment: comment}}}
			v.title, err = json.Marshal(value)
			check(t, err)
			break
		}
	}
	if v.title == nil {
		t.Fatal("真实样本缺少可采用 ALBUM 标签")
	}
	check(t, s.AdoptMetadata(ctx, "release", v.releaseID, MetadataAdoption{Field: "title", Source: v.source}))
	parent, err := s.EffectiveMetadata(ctx, "release", v.releaseID)
	check(t, err)
	f := effectiveByField(t, parent, "album_title")
	if !bytes.Equal(f.Value, v.title) || !reflect.DeepEqual(f.Source, &v.source) {
		t.Fatal("实际标签采用或来源不符")
	}
	// 父级清除不改变管理值，恢复应保留原来源，并通过实际子级投影。
	p, err := s.PreviewParentImpact(ctx, v.releaseID, ParentImpactRequest{Kind: "release", ParentID: v.releaseID, Field: "title", Operation: "cleared"})
	check(t, err)
	if len(p.Items) != 1+len(v.trackIDs)+sampleDiscCount(t, ctx, s, v.releaseID) {
		t.Fatal("真实样本父级范围不完整")
	}
	input := ParentImpactConfirm{RequestKey: "local-metadata-parent-001", Token: p.Token, Request: p.Request}
	batch, err := s.ConfirmParentImpact(ctx, v.releaseID, input)
	check(t, err)
	parent, err = s.EffectiveMetadata(ctx, "release", v.releaseID)
	check(t, err)
	f = effectiveByField(t, parent, "album_title")
	if !bytes.Equal(f.Managed, v.title) || string(f.Value) != "null" || f.Mode != "cleared" {
		t.Fatal("父级明确清除不应改写登记标题")
	}
	for _, id := range v.trackIDs {
		m, err := s.EffectiveMetadata(ctx, "track", id)
		check(t, err)
		f := effectiveByField(t, m, "album_title")
		if !f.Inherited || f.OwnerKind != "release" || f.OwnerID != v.releaseID || f.OwnerMode != "cleared" || f.State != "cleared" || string(f.Value) != "null" || string(f.Managed) != "null" {
			t.Fatal("真实样本父级清除投影不符")
		}
	}
	batch, err = s.RestoreMetadataBatch(ctx, v.releaseID, batch.ID)
	check(t, err)
	replayed, err := s.ConfirmParentImpact(ctx, v.releaseID, input)
	check(t, err)
	if !reflect.DeepEqual(batch, replayed) {
		t.Fatal("父级确认重试不幂等")
	}
	v.batches = append(v.batches, batch)

	// 选中有限曲目；有多条时留一条未选，验证真实范围隔离。
	ids := v.trackIDs
	if len(ids) > 1 {
		ids = ids[:len(ids)-1]
	}
	req := MetadataBatchRequest{TrackIDs: ids, Field: "comment", Operation: "set", Value: json.RawMessage("\"temporary acceptance\"")}
	bp, err := s.PreviewMetadataBatch(ctx, v.releaseID, req)
	check(t, err)
	confirm := MetadataBatchConfirm{RequestKey: "local-metadata-track-001", Token: bp.Token, Request: bp.Request}
	check(t, s.SetMetadataMode(ctx, "track", ids[0], MetadataModeRequest{Field: "comment", Mode: "cleared"}))
	check(t, s.SetMetadataMode(ctx, "track", ids[0], MetadataModeRequest{Field: "comment", Mode: "default"}))
	if _, err = s.ConfirmMetadataBatch(ctx, v.releaseID, confirm); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("实际样本过期批次未拒绝")
	}
	bp, err = s.PreviewMetadataBatch(ctx, v.releaseID, req)
	check(t, err)
	confirm.Token, confirm.Request = bp.Token, bp.Request
	batch, err = s.ConfirmMetadataBatch(ctx, v.releaseID, confirm)
	check(t, err)
	for i, id := range v.trackIDs {
		m, err := s.MetadataFields(ctx, "track", id)
		check(t, err)
		if i < len(ids) && (m.Comment == nil || *m.Comment != "temporary acceptance") || i >= len(ids) && m.Comment != nil {
			t.Fatal("真实样本批次目标范围错误")
		}
	}
	batch, err = s.RestoreMetadataBatch(ctx, v.releaseID, batch.ID)
	check(t, err)
	replayed, err = s.ConfirmMetadataBatch(ctx, v.releaseID, confirm)
	check(t, err)
	if !reflect.DeepEqual(batch, replayed) {
		t.Fatal("曲目确认重试不幂等")
	}
	v.batches = append(v.batches, batch)

	// 实际内嵌与目录候选各最多成功采用一张，核对原件独立读取的精确字节。
	byVersion := make(map[int64]Entry)
	byFile := make(map[int64]int64)
	for _, f := range files {
		byVersion[f.VersionID] = f
	}
	for _, m := range members {
		byFile[m.OriginalFileID] = m.ID
	}
	original, err := os.OpenRoot(root)
	check(t, err)
	defer original.Close()
	adopt := func(input CoverAdoption, f Entry, offset, length int64) bool {
		t.Helper()
		if length <= 0 || length > MaxCoverBytes || offset < 0 || offset > f.Size || length > f.Size-offset {
			return false
		}
		file, err := original.Open(f.Path)
		check(t, err)
		defer file.Close()
		want := make([]byte, int(length))
		_, err = io.ReadFull(io.NewSectionReader(file, offset, length), want)
		check(t, err)
		view, err := s.AdoptCover(ctx, "release", v.releaseID, input)
		if errors.Is(err, ErrInvalidReleaseData) {
			// 扩展名/描述不保证满足实际图片内容限制；拒绝的候选不计入通过。
			return false
		}
		check(t, err)
		if view.Current.Image == nil || !reflect.DeepEqual(view.Current.Source, &input.Source) {
			t.Fatal("真实图片来源未保留")
		}
		_, body, err := s.CoverBytes(ctx, view.Current.Image.ID)
		check(t, err)
		if !bytes.Equal(body, want) {
			t.Fatal("实际原图字节不同")
		}
		v.cover, v.coverBody = view, want
		return true
	}
	for _, source := range receipt.Sources {
		f := byVersion[source.VersionID]
		pictures, err := s.Pictures(ctx, f.ID)
		check(t, err)
		for i, p := range pictures.Pictures {
			if p.Type == 3 && (p.MIME == "image/jpeg" || p.MIME == "image/png") && adopt(CoverAdoption{Kind: "embedded", Source: CoverSource{LocationID: f.ID, MemberID: source.MemberID, VersionID: f.VersionID, TrackID: &source.TrackID, PictureIndex: &i}}, f, p.DataOffset, p.DataLength) {
				v.embedded = true
				break
			}
		}
		if v.embedded {
			break
		}
	}
	for _, f := range files {
		if (f.Format == "jpeg" || f.Format == "jpg" || f.Format == "png") && adopt(CoverAdoption{Kind: "directory", Source: CoverSource{LocationID: f.ID, MemberID: byFile[f.OriginalFileID], VersionID: f.VersionID}}, f, 0, f.Size) {
			v.directory = true
			break
		}
	}
	if !v.embedded && !v.directory {
		t.Fatal("真实样本无满足限制的正面封面或登记目录图片")
	}
	for _, id := range v.trackIDs {
		got, err := s.Cover(ctx, "track", id)
		check(t, err)
		if !got.Inherited || !reflect.DeepEqual(got.Effective, v.cover.Current) {
			t.Fatal("真实封面继承不符")
		}
	}
	// 实际原图的批量独立选择、恢复与共享存储，不引入另一份图片。
	raw, err := json.Marshal(v.cover.Current.ID)
	check(t, err)
	cp, err := s.PreviewMetadataBatch(ctx, v.releaseID, MetadataBatchRequest{TrackIDs: ids, Field: "cover", Operation: "set", Value: raw})
	check(t, err)
	batch, err = s.ConfirmMetadataBatch(ctx, v.releaseID, MetadataBatchConfirm{RequestKey: "local-metadata-cover-001", Token: cp.Token, Request: cp.Request})
	check(t, err)
	for _, id := range ids {
		got, err := s.Cover(ctx, "track", id)
		check(t, err)
		if got.Inherited || got.Current.Image.ID != v.cover.Current.Image.ID || !reflect.DeepEqual(got.Current.Source, v.cover.Current.Source) {
			t.Fatal("实际封面批次未复用图像或来源")
		}
	}
	batch, err = s.RestoreMetadataBatch(ctx, v.releaseID, batch.ID)
	check(t, err)
	v.batches = append(v.batches, batch)
	v.verify(t, ctx, s)
	return v
}

func sampleDiscCount(t *testing.T, ctx context.Context, s *Store, id int64) int {
	t.Helper()
	rows, err := s.Discs(ctx, id, 0, 100)
	check(t, err)
	return len(rows)
}

func (v *sampleMetadataCheck) verify(t *testing.T, ctx context.Context, s *Store) {
	t.Helper()
	for _, id := range v.trackIDs {
		m, err := s.EffectiveMetadata(ctx, "track", id)
		check(t, err)
		f := effectiveByField(t, m, "album_title")
		if !bytes.Equal(f.Value, v.title) || !f.Inherited || !reflect.DeepEqual(f.Source, &v.source) {
			t.Fatal("恢复或重启后实际来源与生效值不符")
		}
		fields, err := s.MetadataFields(ctx, "track", id)
		check(t, err)
		if fields.Comment != nil {
			t.Fatal("实际样本批次未恢复基线")
		}
		cv, err := s.Cover(ctx, "track", id)
		check(t, err)
		if !cv.Inherited || !reflect.DeepEqual(cv.Effective, v.cover.Current) {
			t.Fatal("实际封面继承恢复或重启不符")
		}
	}
	cover, err := s.Cover(ctx, "release", v.releaseID)
	check(t, err)
	if !reflect.DeepEqual(cover, v.cover) {
		t.Fatal("实际原图选择历史变化")
	}
	_, body, err := s.CoverBytes(ctx, cover.Current.Image.ID)
	check(t, err)
	if !bytes.Equal(body, v.coverBody) {
		t.Fatal("重启后实际图片字节变化")
	}
	list, err := s.MetadataBatches(ctx, v.releaseID, 0, 100)
	check(t, err)
	if len(list) != len(v.batches) {
		t.Fatal("实际样本批次凭据数量变化")
	}
	for _, batch := range v.batches {
		got, err := s.RestoreMetadataBatch(ctx, v.releaseID, batch.ID)
		check(t, err)
		if got.RestoredAt == nil || !reflect.DeepEqual(got, batch) {
			t.Fatal("恢复重试或重启凭据不符")
		}
	}
}

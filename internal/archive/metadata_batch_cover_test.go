package archive

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"testing"
)

func TestMetadataBatchCovers(t *testing.T) {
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
	a, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID})
	check(t, err)
	b, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID})
	check(t, err)
	c, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID})
	check(t, err)
	png, jpeg := coverFixture(t, "png"), coverFixture(t, "jpeg")
	parent, err := s.UploadCover(ctx, "release", r.ID, png)
	check(t, err)
	foreign, err := s.UploadCover(ctx, "release", other.ID, png)
	check(t, err)
	beforeB, err := s.UploadCover(ctx, "track", b.ID, jpeg)
	check(t, err)
	preview := func(req MetadataBatchRequest) MetadataBatchPreview {
		t.Helper()
		v, err := s.PreviewMetadataBatch(ctx, r.ID, req)
		check(t, err)
		return v
	}
	confirm := func(key string, p MetadataBatchPreview) (MetadataBatchReceipt, error) {
		return s.ConfirmMetadataBatch(ctx, r.ID, MetadataBatchConfirm{RequestKey: key, Token: p.Token, Request: p.Request})
	}
	value, err := json.Marshal(parent.Current.ID)
	check(t, err)
	req := MetadataBatchRequest{TrackIDs: []int64{a.ID, b.ID}, Field: "cover", Operation: "set", Value: value}
	invalid := req
	invalid.Value, err = json.Marshal(foreign.Current.ID)
	check(t, err)
	if _, err = s.PreviewMetadataBatch(ctx, r.ID, invalid); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("跨发行封面选择", err)
	}
	invalid.Value, err = json.Marshal(beforeB.Current.ID)
	check(t, err)
	if _, err = s.PreviewMetadataBatch(ctx, r.ID, invalid); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("将曲目历史误作发行版历史", err)
	}
	p := preview(req)
	if !p.Items[0].CoverBefore.Inherited || p.Items[1].CoverBefore.Inherited || p.Items[0].CoverAfter.Inherited || p.Items[0].CoverAfter.Current.ID != 0 || *p.Items[0].CoverAfter.Current.SelectedFromID != parent.Current.ID || p.Items[1].CoverAfter.Effective.Image.ID != parent.Current.Image.ID {
		t.Fatal("封面预览语义", p)
	}
	history, err := s.CoverHistory(ctx, "track", a.ID, 0, 100)
	check(t, err)
	if len(history) != 0 {
		t.Fatal("只读预览写入历史", history)
	}
	_, err = s.SetCover(ctx, "release", r.ID, CoverRequest{Mode: "cleared"})
	check(t, err)
	_, err = s.SetCover(ctx, "release", r.ID, CoverRequest{Mode: "restore", HistoryID: &parent.Current.ID})
	check(t, err)
	if _, err = confirm("cover-stale-parent-001", p); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("父级往返历史变化未绑定", err)
	}
	p = preview(req)
	_, err = s.db.ExecContext(ctx, fmt.Sprintf("CREATE TRIGGER reject_cover_second BEFORE INSERT ON cover_change WHEN NEW.track_id=%d BEGIN SELECT RAISE(ABORT,'cover rollback'); END", b.ID))
	check(t, err)
	if _, err = confirm("cover-batch-confirm-001", p); err == nil {
		t.Fatal("第二项失败未回滚")
	}
	history, err = s.CoverHistory(ctx, "track", a.ID, 0, 100)
	check(t, err)
	if len(history) != 0 {
		t.Fatal("第一项部分提交", history)
	}
	_, err = s.db.ExecContext(ctx, "DROP TRIGGER reject_cover_second")
	check(t, err)
	batch, err := confirm("cover-batch-confirm-001", p)
	check(t, err)
	if !batch.Items[0].Changed || !batch.Items[1].Changed || batch.Items[0].BeforeCoverID != nil || batch.Items[1].BeforeCoverID == nil || *batch.Items[1].BeforeCoverID != beforeB.Current.ID {
		t.Fatal("封面历史引用", batch)
	}
	replay, err := confirm("cover-batch-confirm-001", p)
	check(t, err)
	if !reflect.DeepEqual(replay, batch) {
		t.Fatal("确认重试", replay)
	}
	noop, err := confirm("cover-batch-noop-001", preview(req))
	check(t, err)
	if noop.Items[0].Changed || noop.Items[1].Changed {
		t.Fatal("相同选择产生冗余历史", noop)
	}
	for _, id := range []int64{a.ID, b.ID} {
		v, err := s.Cover(ctx, "track", id)
		check(t, err)
		if v.Inherited || v.Current.Image.ID != parent.Current.Image.ID || *v.Current.SelectedFromID != parent.Current.ID {
			t.Fatal("确认与预览不一致", v)
		}
	}
	v, err := s.Cover(ctx, "track", c.ID)
	check(t, err)
	if !v.Inherited || v.Current.ID != 0 {
		t.Fatal("修改未选中曲目", v)
	}
	newParent, err := s.UploadCover(ctx, "release", r.ID, jpeg)
	check(t, err)
	restored, err := s.RestoreMetadataBatch(ctx, r.ID, batch.ID)
	check(t, err)
	if restored.RestoredAt == nil || restored.Items[0].RestoreCoverID == nil || restored.Items[1].RestoreCoverID == nil {
		t.Fatal("恢复凭据缺失", restored)
	}
	v, err = s.Cover(ctx, "track", a.ID)
	check(t, err)
	if !v.Inherited || v.Effective.Image.ID != newParent.Current.Image.ID {
		t.Fatal("恢复应继承当前父级", v)
	}
	v, err = s.Cover(ctx, "track", b.ID)
	check(t, err)
	if v.Inherited || v.Effective.Image.ID != beforeB.Current.Image.ID || v.Current.RestoredFromID == nil || *v.Current.RestoredFromID != beforeB.Current.ID {
		t.Fatal("独立封面恢复失败", v)
	}
	clear, err := confirm("cover-batch-clear-001", preview(MetadataBatchRequest{TrackIDs: []int64{a.ID, b.ID}, Field: "cover", Operation: "cleared"}))
	check(t, err)
	_, err = s.SetCover(ctx, "track", b.ID, CoverRequest{Mode: "default"})
	check(t, err)
	_, err = s.SetCover(ctx, "track", b.ID, CoverRequest{Mode: "cleared"})
	check(t, err)
	if _, err = s.RestoreMetadataBatch(ctx, r.ID, clear.ID); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("后续封面往返编辑未拒绝", err)
	}
	v, err = s.Cover(ctx, "track", a.ID)
	check(t, err)
	if v.Current.Mode != "cleared" || v.Effective.Image != nil {
		t.Fatal("冲突恢复部分提交", v)
	}
	_, err = confirm("cover-batch-default-001", preview(MetadataBatchRequest{TrackIDs: []int64{a.ID, b.ID}, Field: "cover", Operation: "default"}))
	check(t, err)
	v, err = s.Cover(ctx, "track", a.ID)
	check(t, err)
	if !v.Inherited || v.Effective.Image.ID != newParent.Current.Image.ID {
		t.Fatal("恢复默认继承", v)
	}
	var count int
	check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM cover_image").Scan(&count))
	if count != 2 {
		t.Fatal("批次复制原图", count)
	}
	_, body, err := s.CoverBytes(ctx, parent.Current.Image.ID)
	check(t, err)
	if !bytes.Equal(body, png) {
		t.Fatal("原图字节改变")
	}
	check(t, s.Close())
	s, err = Open(ctx, dir)
	check(t, err)
	replay, err = s.RestoreMetadataBatch(ctx, r.ID, batch.ID)
	check(t, err)
	if !reflect.DeepEqual(replay, restored) {
		t.Fatal("重启恢复重试", replay)
	}
}

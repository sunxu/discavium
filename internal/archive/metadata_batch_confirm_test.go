package archive

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"testing"
)

func TestMetadataBatchConfirm(t *testing.T) {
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
	unselected, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID})
	check(t, err)
	check(t, s.SetMetadataFields(ctx, "release", r.ID, MetadataFields{Genres: []string{"Folk"}}))
	check(t, s.SetMetadataFields(ctx, "track", b.ID, MetadataFields{Genres: []string{"Rock"}}))
	check(t, s.SetMetadataMode(ctx, "track", b.ID, MetadataModeRequest{Field: "genres", Mode: "cleared"}))
	req := MetadataBatchRequest{TrackIDs: []int64{b.ID, a.ID}, Field: "genres", Operation: "set", Value: json.RawMessage("[\"Jazz\"]")}
	p, err := s.PreviewMetadataBatch(ctx, r.ID, req)
	check(t, err)
	input := MetadataBatchConfirm{RequestKey: "batch-confirm-test-001", Token: p.Token, Request: req}
	counts := func() [4]int {
		var out [4]int
		for i, table := range []string{"metadata_batch", "metadata_batch_item", "metadata_change", "metadata_mode_change"} {
			check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&out[i]))
		}
		return out
	}
	check(t, s.SetMetadataFields(ctx, "release", r.ID, MetadataFields{Genres: []string{"Blues"}}))
	before := counts()
	if _, err = s.ConfirmMetadataBatch(ctx, r.ID, input); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("接受过期预览", err)
	}
	if counts() != before {
		t.Fatal("过期请求残留数据")
	}
	p, err = s.PreviewMetadataBatch(ctx, r.ID, req)
	check(t, err)
	input.Token = p.Token
	// 注入仅第二条曲目写入失败，验证第一条已执行的更新、历史及批次凭据都回滚。
	_, err = s.db.ExecContext(ctx, fmt.Sprintf("CREATE TRIGGER reject_batch_second BEFORE UPDATE OF genres_json ON release_track WHEN NEW.id=%d BEGIN SELECT RAISE(ABORT,'test rollback'); END", b.ID))
	check(t, err)
	if _, err = s.ConfirmMetadataBatch(ctx, r.ID, input); err == nil {
		t.Fatal("未传播第二条失败")
	}
	if counts() != before {
		t.Fatal("部分提交或残留凭据", counts(), before)
	}
	f, err := s.MetadataFields(ctx, "track", a.ID)
	check(t, err)
	if f.Genres != nil {
		t.Fatal("第一条曲目未回滚", f)
	}
	_, err = s.db.ExecContext(ctx, "DROP TRIGGER reject_batch_second")
	check(t, err)
	receipt, err := s.ConfirmMetadataBatch(ctx, r.ID, input)
	check(t, err)
	if len(receipt.Items) != 2 || receipt.Items[0].BeforeValueID != nil || receipt.Items[0].AfterValueID == nil || receipt.Items[1].BeforeValueID == nil || receipt.Items[1].BeforeModeID == nil || receipt.Items[1].AfterModeID == nil {
		t.Fatal("前后历史引用不完整", receipt)
	}
	for _, item := range receipt.Items {
		if !item.Changed {
			t.Fatal("缺少变更标记", item)
		}
		v, err := s.EffectiveMetadata(ctx, "track", item.TrackID)
		check(t, err)
		if got := effectiveByField(t, v, "genres"); got.Mode != "default" || string(got.Value) != "[\"Jazz\"]" || got.Inherited {
			t.Fatal("确认与预览不一致", got)
		}
	}
	f, err = s.MetadataFields(ctx, "track", unselected.ID)
	check(t, err)
	if f.Genres != nil {
		t.Fatal("修改未选中曲目", f)
	}
	after := counts()
	repeat, err := s.ConfirmMetadataBatch(ctx, r.ID, input)
	check(t, err)
	if !reflect.DeepEqual(receipt, repeat) || counts() != after {
		t.Fatal("重试不幂等", repeat)
	}
	wrong := input
	wrong.Request.Value = json.RawMessage("[\"Other\"]")
	if _, err = s.ConfirmMetadataBatch(ctx, r.ID, wrong); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("同键异内容", err)
	}
	if _, err = s.ConfirmMetadataBatch(ctx, other.ID, input); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("同键跨发行", err)
	}
	if _, err = s.MetadataBatchReceipt(ctx, other.ID, receipt.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("跨发行读取凭据", err)
	}
	check(t, s.SetMetadataFields(ctx, "track", a.ID, MetadataFields{Genres: []string{"Later"}}))
	repeat, err = s.ConfirmMetadataBatch(ctx, r.ID, input)
	check(t, err)
	f, err = s.MetadataFields(ctx, "track", a.ID)
	check(t, err)
	if !reflect.DeepEqual(receipt, repeat) || !reflect.DeepEqual(f.Genres, []string{"Later"}) {
		t.Fatal("旧重试覆盖后续独立修改", f, repeat)
	}
	// 无变化请求仍有幂等凭据，不生成冗余字段/状态历史。
	noOp := MetadataBatchRequest{TrackIDs: []int64{b.ID}, Field: "genres", Operation: "set", Value: json.RawMessage("[\"Jazz\"]")}
	p, err = s.PreviewMetadataBatch(ctx, r.ID, noOp)
	check(t, err)
	before = counts()
	n, err := s.ConfirmMetadataBatch(ctx, r.ID, MetadataBatchConfirm{RequestKey: "batch-confirm-noop-001", Token: p.Token, Request: noOp})
	check(t, err)
	if n.Items[0].Changed || counts()[2] != before[2] || counts()[3] != before[3] {
		t.Fatal("无变化产生冗余历史", n)
	}
	check(t, s.Close())
	s, err = Open(ctx, dir)
	check(t, err)
	reopened, err := s.MetadataBatchReceipt(ctx, r.ID, receipt.ID)
	check(t, err)
	if !reflect.DeepEqual(receipt, reopened) {
		t.Fatal("重启丢失批次凭据", reopened)
	}
	repeat, err = s.ConfirmMetadataBatch(ctx, r.ID, input)
	check(t, err)
	if !reflect.DeepEqual(receipt, repeat) {
		t.Fatal("重启后重试错误", repeat)
	}
}

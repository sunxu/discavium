package archive

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
)

func TestMetadataBatchNumbers(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	r, err := s.CreateRelease(ctx, Release{Title: "album"})
	check(t, err)
	d, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID})
	check(t, err)
	e, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID})
	check(t, err)
	one, two, three := int64(1), int64(2), int64(3)
	a, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID, Number: &one})
	check(t, err)
	b, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID, Number: &two})
	check(t, err)
	c, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: e.ID, Number: &one})
	check(t, err)
	check(t, s.SetMetadataFields(ctx, "disc", d.ID, MetadataFields{DeclaredTotal: &three}))
	check(t, s.SetMetadataFields(ctx, "disc", e.ID, MetadataFields{DeclaredTotal: &three}))
	preview := func(ids []int64, raw string) MetadataBatchPreview {
		t.Helper()
		v, err := s.PreviewMetadataBatch(ctx, r.ID, MetadataBatchRequest{TrackIDs: ids, Field: "number", Operation: "set", Value: json.RawMessage(raw)})
		check(t, err)
		return v
	}
	confirm := func(key string, v MetadataBatchPreview) (MetadataBatchReceipt, error) {
		return s.ConfirmMetadataBatch(ctx, r.ID, MetadataBatchConfirm{RequestKey: key, Token: v.Token, Request: v.Request})
	}
	for _, tc := range []struct {
		ids  []int64
		raw  string
		want []string
	}{
		{[]int64{a.ID, b.ID}, "3", []string{"duplicate_batch_number"}},
		{[]int64{a.ID}, "2", []string{"number_occupied"}},
		{[]int64{a.ID}, "4", []string{"exceeds_declared_total"}},
	} {
		v := preview(tc.ids, tc.raw)
		if v.Items[0].NumberCheck == nil || !reflect.DeepEqual(v.Items[0].NumberCheck.Conflicts, tc.want) {
			t.Fatal("编号冲突未列出", v)
		}
		if _, err = confirm("number-conflict-test", v); !errors.Is(err, ErrReleaseConflict) {
			t.Fatal("确认了冲突预览", err)
		}
	}
	for _, raw := range []string{"0", "-1", "1.5", "\"01\""} {
		_, err = s.PreviewMetadataBatch(ctx, r.ID, MetadataBatchRequest{TrackIDs: []int64{a.ID}, Field: "number", Operation: "set", Value: json.RawMessage(raw)})
		if !errors.Is(err, ErrInvalidReleaseData) {
			t.Fatal("非法规范编号", raw, err)
		}
	}
	v := preview([]int64{a.ID, c.ID}, "3")
	for _, item := range v.Items {
		if item.After.Field != "track_number" || string(item.Before.Managed) != "1" || string(item.After.Value) != "3" || len(item.NumberCheck.Conflicts) != 0 {
			t.Fatal("不同碟片同号应合法", item)
		}
	}
	check(t, s.SetMetadataFields(ctx, "disc", d.ID, MetadataFields{DeclaredTotal: &two}))
	check(t, s.SetMetadataFields(ctx, "disc", d.ID, MetadataFields{DeclaredTotal: &three}))
	if _, err = confirm("number-stale-total-01", v); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("总数往返变化未绑定", err)
	}
	v = preview([]int64{a.ID, c.ID}, "3")
	// 新占位使原无冲突的预览失效。
	b.Number = &three
	check(t, s.UpdateReleaseTrack(ctx, b))
	if _, err = confirm("number-stale-occupied", v); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("新占位未拒绝", err)
	}
	b.Number = &two
	check(t, s.UpdateReleaseTrack(ctx, b))
	v = preview([]int64{a.ID, c.ID}, "3")
	saved, err := confirm("number-batch-success", v)
	check(t, err)
	for _, id := range []int64{a.ID, c.ID} {
		tr, err := s.ReleaseTrack(ctx, id)
		check(t, err)
		if tr.Number == nil || *tr.Number != three {
			t.Fatal("编号确认失败", tr)
		}
	}
	b.Number = &one
	check(t, s.UpdateReleaseTrack(ctx, b))
	if _, err = s.RestoreMetadataBatch(ctx, r.ID, saved.ID); err == nil {
		t.Fatal("恢复旧编号占位冲突")
	}
	tr, err := s.ReleaseTrack(ctx, c.ID)
	check(t, err)
	if tr.Number == nil || *tr.Number != three {
		t.Fatal("恢复冲突后部分写入", tr)
	}
	b.Number = &two
	check(t, s.UpdateReleaseTrack(ctx, b))
	_, err = s.RestoreMetadataBatch(ctx, r.ID, saved.ID)
	check(t, err)
	v = preview([]int64{a.ID, b.ID}, "null")
	for _, item := range v.Items {
		if item.NumberCheck != nil || string(item.After.Managed) != "null" {
			t.Fatal("未知编号不占位", item)
		}
	}
	_, err = confirm("number-batch-null-001", v)
	check(t, err)
	for _, id := range []int64{a.ID, b.ID} {
		tr, err := s.ReleaseTrack(ctx, id)
		check(t, err)
		if tr.Number != nil {
			t.Fatal("未知编号未保存", tr)
		}
	}
}

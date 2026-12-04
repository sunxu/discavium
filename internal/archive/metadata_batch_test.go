package archive

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
)

func TestMetadataBatchPreview(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	r, err := s.CreateRelease(ctx, Release{Title: "album"})
	check(t, err)
	other, err := s.CreateRelease(ctx, Release{Title: "album"})
	check(t, err)
	d, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID})
	check(t, err)
	d2, err := s.CreateDisc(ctx, Disc{ReleaseID: other.ID})
	check(t, err)
	a, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID})
	check(t, err)
	b, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID})
	check(t, err)
	unselected, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID})
	check(t, err)
	foreign, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d2.ID})
	check(t, err)
	check(t, s.SetMetadataFields(ctx, "release", r.ID, MetadataFields{Genres: []string{"Folk"}}))
	check(t, s.SetMetadataFields(ctx, "track", b.ID, MetadataFields{Genres: []string{"Rock"}}))
	check(t, s.SetMetadataMode(ctx, "track", b.ID, MetadataModeRequest{Field: "genres", Mode: "cleared"}))
	var fieldCount, modeCount int
	counts := func() (int, int) {
		var a, b int
		check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM metadata_change").Scan(&a))
		check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM metadata_mode_change").Scan(&b))
		return a, b
	}
	fieldCount, modeCount = counts()
	input := MetadataBatchRequest{TrackIDs: []int64{b.ID, a.ID}, Field: "genres", Operation: "set", Value: json.RawMessage("[\"Jazz\",\"Folk\"]")}
	p, err := s.PreviewMetadataBatch(ctx, r.ID, input)
	check(t, err)
	if len(p.Items) != 2 || p.Items[0].TrackID != a.ID || p.Items[1].TrackID != b.ID || len(p.Token) != 64 {
		t.Fatal("目标范围或顺序", p)
	}
	if !p.Items[0].Before.Inherited || string(p.Items[0].Before.Value) != "[\"Folk\"]" || p.Items[1].Before.Mode != "cleared" || string(p.Items[1].Before.Managed) != "[\"Rock\"]" {
		t.Fatal("预览旧值", p)
	}
	for _, v := range p.Items {
		if v.After.Inherited || v.After.Mode != "default" || v.After.Origin != "manual" || string(v.After.Value) != "[\"Jazz\",\"Folk\"]" || v.After.ChangeID != 0 {
			t.Fatal("预览新值", v)
		}
	}
	input.TrackIDs = []int64{a.ID, b.ID}
	input.Value = json.RawMessage("[ \"Jazz\", \"Folk\" ]")
	repeat, err := s.PreviewMetadataBatch(ctx, r.ID, input)
	check(t, err)
	if !reflect.DeepEqual(p, repeat) {
		t.Fatal("规范化不稳定")
	}
	if n, m := counts(); n != fieldCount || m != modeCount {
		t.Fatal("只读预览写入历史", n, m)
	}
	check(t, s.SetMetadataFields(ctx, "release", r.ID, MetadataFields{Genres: []string{"Jazz"}}))
	changed, err := s.PreviewMetadataBatch(ctx, r.ID, input)
	check(t, err)
	if changed.Token == p.Token {
		t.Fatal("父级依赖变化未绑定")
	}
	check(t, s.SetMetadataFields(ctx, "release", r.ID, MetadataFields{Genres: []string{"Folk"}}))
	changed, err = s.PreviewMetadataBatch(ctx, r.ID, input)
	check(t, err)
	if changed.Token == p.Token {
		t.Fatal("父级往返编辑历史未绑定")
	}
	check(t, s.SetMetadataMode(ctx, "track", b.ID, MetadataModeRequest{Field: "genres", Mode: "default"}))
	check(t, s.SetMetadataMode(ctx, "track", b.ID, MetadataModeRequest{Field: "genres", Mode: "cleared"}))
	modeChanged, err := s.PreviewMetadataBatch(ctx, r.ID, input)
	check(t, err)
	if modeChanged.Token == changed.Token {
		t.Fatal("本地模式往返历史未绑定")
	}
	inherit, err := s.PreviewMetadataBatch(ctx, r.ID, MetadataBatchRequest{TrackIDs: []int64{b.ID}, Field: "genres", Operation: "inherit"})
	check(t, err)
	if v := inherit.Items[0].After; !v.Inherited || v.Mode != "inherit" || string(v.Managed) != "[\"Rock\"]" || string(v.Value) != "[\"Folk\"]" {
		t.Fatal("显式继承预览", v)
	}
	same, err := s.PreviewMetadataBatch(ctx, r.ID, MetadataBatchRequest{TrackIDs: []int64{b.ID}, Field: "genres", Operation: "set", Value: json.RawMessage("[\"Rock\"]")})
	check(t, err)
	if !reflect.DeepEqual(same.Items[0].Before, same.Items[0].After) {
		t.Fatal("未改值不应取消清除", same)
	}
	for _, raw := range []string{"null", "[]"} {
		v, err := s.PreviewMetadataBatch(ctx, r.ID, MetadataBatchRequest{TrackIDs: []int64{b.ID}, Field: "genres", Operation: "set", Value: json.RawMessage(raw)})
		check(t, err)
		if string(v.Items[0].After.Managed) != raw || v.Items[0].After.Inherited != (raw == "null") {
			t.Fatal("未知与空列表混淆", v)
		}
	}
	for _, bad := range []MetadataBatchRequest{
		{TrackIDs: []int64{a.ID, a.ID}, Field: "comment", Operation: "cleared"},
		{TrackIDs: make([]int64, 101), Field: "comment", Operation: "cleared"},
		{TrackIDs: []int64{a.ID}, Field: "comment", Operation: "inherit"},
		{TrackIDs: []int64{a.ID}, Field: "genres", Operation: "set", Value: json.RawMessage("[null]")},
		{TrackIDs: []int64{a.ID}, Field: "comment", Operation: "set"},
	} {
		if _, err = s.PreviewMetadataBatch(ctx, r.ID, bad); !errors.Is(err, ErrInvalidReleaseData) {
			t.Fatal("接受无效输入", bad, err)
		}
	}
	if _, err = s.PreviewMetadataBatch(ctx, r.ID, MetadataBatchRequest{TrackIDs: []int64{a.ID, foreign.ID}, Field: "comment", Operation: "cleared"}); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("接受跨发行曲目", err)
	}
	for _, id := range []int64{a.ID, unselected.ID, foreign.ID} {
		f, err := s.MetadataFields(ctx, "track", id)
		check(t, err)
		if f.Genres != nil {
			t.Fatal("预览实际修改管理值", id, f)
		}
	}
}

package archive

import (
	"context"
	"reflect"
	"testing"
)

func TestMetadataFields(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s, err := Open(ctx, dir)
	check(t, err)
	defer func() { s.Close() }()
	r, err := s.CreateRelease(ctx, Release{Title: "album"})
	check(t, err)
	other, err := s.CreateRelease(ctx, Release{Title: "album"})
	check(t, err)
	one, two, three := int64(1), int64(2), int64(3)
	d, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID, Number: &two})
	check(t, err)
	track, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID, Number: &two})
	check(t, err)
	unknown, err := s.MetadataFields(ctx, "release", r.ID)
	check(t, err)
	if !reflect.DeepEqual(unknown, MetadataFields{}) {
		t.Fatal("旧资料默认值不应补造", unknown)
	}
	comment := "保留原始编号"
	v := MetadataFields{DeclaredTotal: &two, Genres: []string{"Folk", "Rock", "Folk"}, Composers: []string{"A", "B"}, Comment: &comment}
	check(t, s.SetMetadataFields(ctx, "release", r.ID, v))
	check(t, s.SetMetadataFields(ctx, "release", r.ID, v))
	history, err := s.MetadataChanges(ctx, "release", r.ID, 0, 100)
	check(t, err)
	if len(history) != 4 || history[0].Field != "declared_total" || string(history[0].Previous) != "null" || string(history[0].Value) != "2" {
		t.Fatal("字段历史或幂等错误", history)
	}
	bad := v
	bad.DeclaredTotal = &one
	bad.Genres = []string{"不应提交"}
	if err = s.SetMetadataFields(ctx, "release", r.ID, bad); err == nil {
		t.Fatal("接受小于已知碟号的总数")
	}
	if _, err = s.CreateDisc(ctx, Disc{ReleaseID: r.ID, Number: &three}); err == nil {
		t.Fatal("原创建路径绕过总数约束")
	}
	d.Number = &three
	if err = s.UpdateDisc(ctx, d); err == nil {
		t.Fatal("原编辑路径绕过总数约束")
	}
	check(t, s.SetMetadataFields(ctx, "disc", d.ID, MetadataFields{DeclaredTotal: &two}))
	track.Number = &three
	if err = s.UpdateReleaseTrack(ctx, track); err == nil {
		t.Fatal("接受超出声明总数的轨号")
	}
	if err = s.SetMetadataFields(ctx, "disc", d.ID, MetadataFields{Genres: []string{}}); err == nil {
		t.Fatal("错误的字段归属")
	}
	if err = s.SetMetadataFields(ctx, "track", track.ID, MetadataFields{Genres: []string{" "}}); err == nil {
		t.Fatal("接受空白值")
	}
	check(t, s.SetMetadataFields(ctx, "track", track.ID, MetadataFields{Genres: []string{}}))
	// 旧编号接口失败时不残留字段历史；合法修改及重复提交复用同一审计。
	discHistory, err := s.MetadataChanges(ctx, "disc", d.ID, 0, 100)
	check(t, err)
	if len(discHistory) != 1 || discHistory[0].Field != "declared_total" {
		t.Fatal("失败碟号修改残留历史", discHistory)
	}
	d.Number = &one
	rawDisc := "01"
	d.RawNumber = &rawDisc
	check(t, s.UpdateDisc(ctx, d))
	check(t, s.UpdateDisc(ctx, d))
	discHistory, err = s.MetadataChanges(ctx, "disc", d.ID, 0, 100)
	check(t, err)
	if len(discHistory) != 3 || discHistory[1].Field != "number" || discHistory[2].Field != "raw_number" {
		t.Fatal("碟片审计错误", discHistory)
	}
	trackHistory, err := s.MetadataChanges(ctx, "track", track.ID, 0, 100)
	check(t, err)
	if len(trackHistory) != 1 || trackHistory[0].Field != "genres" {
		t.Fatal("失败轨号修改残留历史", trackHistory)
	}
	track.Number = &one
	rawTrack, title := "01/2", "track"
	track.RawNumber, track.Title = &rawTrack, &title
	check(t, s.UpdateReleaseTrack(ctx, track))
	check(t, s.UpdateReleaseTrack(ctx, track))
	trackHistory, err = s.MetadataChanges(ctx, "track", track.ID, 0, 100)
	check(t, err)
	if len(trackHistory) != 4 || trackHistory[1].Field != "number" || trackHistory[2].Field != "raw_number" || trackHistory[3].Field != "title" {
		t.Fatal("曲目审计错误", trackHistory)
	}
	r.Title = "corrected"
	check(t, s.UpdateRelease(ctx, r))
	check(t, s.UpdateRelease(ctx, r))
	check(t, s.Close())
	s, err = Open(ctx, dir)
	check(t, err)
	got, err := s.MetadataFields(ctx, "release", r.ID)
	check(t, err)
	if !reflect.DeepEqual(got, v) {
		t.Fatal("回滚、既有接口或重启破坏元数据", got)
	}
	got, err = s.MetadataFields(ctx, "release", other.ID)
	check(t, err)
	if !reflect.DeepEqual(got, MetadataFields{}) {
		t.Fatal("跨发行版修改", got)
	}
	got, err = s.MetadataFields(ctx, "track", track.ID)
	check(t, err)
	if got.Genres == nil || len(got.Genres) != 0 {
		t.Fatal("明确空列表与未知混淆", got)
	}
	history, err = s.MetadataChanges(ctx, "release", r.ID, 0, 100)
	check(t, err)
	if len(history) != 5 || history[4].Field != "title" || string(history[4].Previous) != "\"album\"" || string(history[4].Value) != "\"corrected\"" {
		t.Fatal("失败事务留下历史或核心修改未审计", history)
	}
}

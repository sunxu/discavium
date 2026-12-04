package archive

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
)

func TestParentImpactPreview(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	r, err := s.CreateRelease(ctx, Release{Title: "album"})
	check(t, err)
	foreign, err := s.CreateRelease(ctx, Release{Title: "album"})
	check(t, err)
	one, two := int64(1), int64(2)
	d, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID, Number: &one})
	check(t, err)
	e, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID, Number: &two})
	check(t, err)
	other, err := s.CreateDisc(ctx, Disc{ReleaseID: foreign.ID})
	check(t, err)
	a, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID, Number: &two})
	check(t, err)
	b, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: e.ID})
	check(t, err)
	c, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: e.ID})
	check(t, err)
	check(t, s.SetMetadataFields(ctx, "release", r.ID, MetadataFields{Genres: []string{"Folk"}, DeclaredTotal: &two}))
	check(t, s.SetMetadataFields(ctx, "track", b.ID, MetadataFields{Genres: []string{"Rock"}}))
	check(t, s.SetMetadataMode(ctx, "track", c.ID, MetadataModeRequest{Field: "genres", Mode: "cleared"}))
	req := ParentImpactRequest{Kind: "release", ParentID: r.ID, Field: "genres", Operation: "set", Value: json.RawMessage("[\"Jazz\"]")}
	preview := func(req ParentImpactRequest) ParentImpactPreview {
		t.Helper()
		v, err := s.PreviewParentImpact(ctx, r.ID, req)
		check(t, err)
		return v
	}
	find := func(v ParentImpactPreview, kind string, id int64) ParentImpactItem {
		t.Helper()
		for _, item := range v.Items {
			if item.Kind == kind && item.ID == id {
				return item
			}
		}
		t.Fatal("缺少影响对象", kind, id)
		return ParentImpactItem{}
	}
	counts := func() [4]int {
		var n [4]int
		for i, table := range []string{"metadata_change", "metadata_mode_change", "cover_change", "track_artist_credit"} {
			check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&n[i]))
		}
		return n
	}
	before := counts()
	p := preview(req)
	if len(p.Items) != 6 || len(p.Token) != 64 || len(p.Conflicts) != 0 {
		t.Fatal("完整影响范围", p)
	}
	if item := find(p, "track", a.ID); !item.Changed || !item.Before[0].Inherited || string(item.Before[0].Value) != "[\"Folk\"]" || string(item.After[0].Value) != "[\"Jazz\"]" {
		t.Fatal("继承影响", item)
	}
	for _, id := range []int64{b.ID, c.ID} {
		item := find(p, "track", id)
		if item.Changed || !reflect.DeepEqual(item.Before, item.After) {
			t.Fatal("覆盖或清除不应受影响", item)
		}
	}
	if counts() != before {
		t.Fatal("只读预览新增历史")
	}
	if !reflect.DeepEqual(p, preview(req)) {
		t.Fatal("预览不稳定")
	}
	check(t, s.SetMetadataMode(ctx, "track", c.ID, MetadataModeRequest{Field: "genres", Mode: "default"}))
	check(t, s.SetMetadataMode(ctx, "track", c.ID, MetadataModeRequest{Field: "genres", Mode: "cleared"}))
	if preview(req).Token == p.Token {
		t.Fatal("隐藏子级状态往返变化未绑定")
	}
	check(t, s.SetMetadataFields(ctx, "release", r.ID, MetadataFields{Genres: []string{"Jazz"}, DeclaredTotal: &two}))
	effective, err := s.EffectiveMetadata(ctx, "track", a.ID)
	check(t, err)
	if got := effectiveByField(t, effective, "genres"); !reflect.DeepEqual(got.Value, find(p, "track", a.ID).After[0].Value) {
		t.Fatal("预览与实际生效值不符", got)
	}
	title := preview(ParentImpactRequest{Kind: "release", ParentID: r.ID, Field: "title", Operation: "set", Value: json.RawMessage("\"New\"")})
	for _, item := range title.Items {
		if !item.Changed || item.After[0].Field != "album_title" || string(item.After[0].Value) != "\"New\"" {
			t.Fatal("专辑标题影响", item)
		}
	}
	total := preview(ParentImpactRequest{Kind: "disc", ParentID: d.ID, Field: "declared_total", Operation: "set", Value: json.RawMessage("1")})
	if len(total.Items) != 2 || !reflect.DeepEqual(total.Conflicts, []string{"below_existing_number"}) {
		t.Fatal("碟片总数冲突", total)
	}
	number := preview(ParentImpactRequest{Kind: "disc", ParentID: d.ID, Field: "number", Operation: "set", Value: json.RawMessage("2")})
	if !reflect.DeepEqual(number.Conflicts, []string{"number_occupied"}) {
		t.Fatal("重复碟号冲突", number)
	}
	number = preview(ParentImpactRequest{Kind: "disc", ParentID: d.ID, Field: "number", Operation: "set", Value: json.RawMessage("3")})
	if !reflect.DeepEqual(number.Conflicts, []string{"exceeds_declared_total"}) {
		t.Fatal("碟号超过声明总数", number)
	}
	artist, err := s.CreateArtist(ctx, Artist{Name: "Artist"})
	check(t, err)
	check(t, s.SetMetadataMode(ctx, "track", a.ID, MetadataModeRequest{Field: "credits", Mode: "inherit"}))
	credits, err := json.Marshal([]ArtistCredit{{ArtistID: artist.ID, CreditedName: "Artist"}})
	check(t, err)
	credit := preview(ParentImpactRequest{Kind: "release", ParentID: r.ID, Field: "credits", Operation: "set", Value: credits})
	if item := find(credit, "track", a.ID); len(item.After) != 2 || !item.After[1].Inherited || string(item.After[1].Value) != string(credits) {
		t.Fatal("显式继承署名影响", item)
	}
	if item := find(credit, "track", b.ID); !item.Changed || item.After[1].Inherited || string(item.After[1].Value) != "null" {
		t.Fatal("专辑署名不应自动成为曲目署名", item)
	}
	_, err = s.UploadCover(ctx, "release", r.ID, coverFixture(t, "png"))
	check(t, err)
	_, err = s.UploadCover(ctx, "track", b.ID, coverFixture(t, "jpeg"))
	check(t, err)
	cover := preview(ParentImpactRequest{Kind: "release", ParentID: r.ID, Field: "cover", Operation: "cleared"})
	if item := find(cover, "track", a.ID); !item.Changed || item.CoverAfter.Effective.Image != nil || !item.CoverAfter.Inherited {
		t.Fatal("封面继承影响", item)
	}
	if item := find(cover, "track", b.ID); item.Changed {
		t.Fatal("独立封面不受影响", item)
	}
	if _, err = s.PreviewParentImpact(ctx, r.ID, ParentImpactRequest{Kind: "disc", ParentID: other.ID, Field: "number", Operation: "cleared"}); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("跨发行父级", err)
	}
	for _, invalid := range []ParentImpactRequest{
		{Kind: "release", ParentID: r.ID, Field: "title", Operation: "set", Value: json.RawMessage("null")},
		{Kind: "release", ParentID: r.ID, Field: "release_date", Operation: "set", Value: json.RawMessage("\"not a date\"")},
		{Kind: "disc", ParentID: d.ID, Field: "credits", Operation: "cleared"},
	} {
		if _, err = s.PreviewParentImpact(ctx, r.ID, invalid); !errors.Is(err, ErrInvalidReleaseData) {
			t.Fatal("非法父级字段", invalid, err)
		}
	}
	for i := 3; i <= MaxMetadataBatchTracks; i++ {
		_, err = s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID})
		check(t, err)
	}
	if _, err = s.PreviewParentImpact(ctx, r.ID, req); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("超限父级影响不可截断", err)
	}
}

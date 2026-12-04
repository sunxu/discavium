package archive

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
)

func TestParentImpactConfirmRestore(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s, err := Open(ctx, dir)
	check(t, err)
	defer func() { s.Close() }()
	r, err := s.CreateRelease(ctx, Release{Title: "album"})
	check(t, err)
	other, err := s.CreateRelease(ctx, Release{Title: "album"})
	check(t, err)
	one, two := int64(1), int64(2)
	d, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID, Number: &one})
	check(t, err)
	a, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID, Number: &one})
	check(t, err)
	b, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID})
	check(t, err)
	check(t, s.SetMetadataFields(ctx, "release", r.ID, MetadataFields{Genres: []string{"Folk"}}))
	check(t, s.SetMetadataFields(ctx, "track", b.ID, MetadataFields{Genres: []string{"Rock"}}))
	preview := func(req ParentImpactRequest) ParentImpactPreview {
		t.Helper()
		v, err := s.PreviewParentImpact(ctx, r.ID, req)
		check(t, err)
		return v
	}
	confirm := func(key string, p ParentImpactPreview) (MetadataBatchReceipt, error) {
		return s.ConfirmParentImpact(ctx, r.ID, ParentImpactConfirm{RequestKey: key, Token: p.Token, Request: p.Request})
	}
	req := ParentImpactRequest{Kind: "release", ParentID: r.ID, Field: "genres", Operation: "set", Value: json.RawMessage("[\"Jazz\"]")}
	p := preview(req)
	c, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID})
	check(t, err)
	if _, err = confirm("parent-confirm-test-001", p); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("新增子级未拒绝过期预览", err)
	}
	p = preview(req)
	_, err = s.db.ExecContext(ctx, "CREATE TRIGGER reject_parent_receipt BEFORE INSERT ON metadata_batch_parent BEGIN SELECT RAISE(ABORT,'receipt rollback'); END")
	check(t, err)
	if _, err = confirm("parent-confirm-test-001", p); err == nil {
		t.Fatal("凭据失败未回滚")
	}
	f, err := s.MetadataFields(ctx, "release", r.ID)
	check(t, err)
	if !reflect.DeepEqual(f.Genres, []string{"Folk"}) {
		t.Fatal("父值未回滚", f)
	}
	var count int
	check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM metadata_batch").Scan(&count))
	if count != 0 || !reflect.DeepEqual(p, preview(req)) {
		t.Fatal("残留批次头或历史", count)
	}
	_, err = s.db.ExecContext(ctx, "DROP TRIGGER reject_parent_receipt")
	check(t, err)
	batch, err := confirm("parent-confirm-test-001", p)
	check(t, err)
	if batch.Parent == nil || !batch.Parent.Changed || batch.Parent.BeforeValueID == nil || batch.Parent.AfterValueID == nil || len(batch.Parent.Impact) != 5 || len(batch.Items) != 0 {
		t.Fatal("父级凭据或子级范围", batch)
	}
	for _, id := range []int64{a.ID, c.ID} {
		v, err := s.EffectiveMetadata(ctx, "track", id)
		check(t, err)
		if got := effectiveByField(t, v, "genres"); !got.Inherited || string(got.Value) != "[\"Jazz\"]" || string(got.Managed) != "null" {
			t.Fatal("子级不应复制父值", got)
		}
	}
	repeat, err := confirm("parent-confirm-test-001", p)
	check(t, err)
	if !reflect.DeepEqual(repeat, batch) {
		t.Fatal("父级确认不幂等", repeat)
	}
	trackReq := MetadataBatchRequest{TrackIDs: []int64{a.ID}, Field: "genres", Operation: "cleared"}
	tp, err := s.PreviewMetadataBatch(ctx, r.ID, trackReq)
	check(t, err)
	if _, err = s.ConfirmMetadataBatch(ctx, r.ID, MetadataBatchConfirm{RequestKey: batch.RequestKey, Token: tp.Token, Request: trackReq}); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("同键跨批次类型", err)
	}
	if _, err = s.MetadataBatchReceipt(ctx, other.ID, batch.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("跨发行读取父级凭据", err)
	}
	if _, err = s.RestoreMetadataBatch(ctx, other.ID, batch.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("跨发行恢复父级", err)
	}
	check(t, s.SetMetadataFields(ctx, "track", a.ID, MetadataFields{Genres: []string{"Later"}}))
	restored, err := s.RestoreMetadataBatch(ctx, r.ID, batch.ID)
	check(t, err)
	if restored.RestoredAt == nil || restored.Parent.RestoreValueID == nil {
		t.Fatal("恢复凭据", restored)
	}
	f, err = s.MetadataFields(ctx, "track", a.ID)
	check(t, err)
	if !reflect.DeepEqual(f.Genres, []string{"Later"}) {
		t.Fatal("覆盖了后续子级独立修改", f)
	}
	v, err := s.EffectiveMetadata(ctx, "track", c.ID)
	check(t, err)
	if got := effectiveByField(t, v, "genres"); !got.Inherited || string(got.Value) != "[\"Folk\"]" {
		t.Fatal("仍继承的子级未重新投影", got)
	}
	mode, err := confirm("parent-mode-test-001", preview(ParentImpactRequest{Kind: "release", ParentID: r.ID, Field: "genres", Operation: "cleared"}))
	check(t, err)
	check(t, s.SetMetadataMode(ctx, "release", r.ID, MetadataModeRequest{Field: "genres", Mode: "default"}))
	check(t, s.SetMetadataMode(ctx, "release", r.ID, MetadataModeRequest{Field: "genres", Mode: "cleared"}))
	if _, err = s.RestoreMetadataBatch(ctx, r.ID, mode.ID); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("父级后续模式往返编辑未保护", err)
	}
	check(t, s.SetMetadataFields(ctx, "disc", d.ID, MetadataFields{DeclaredTotal: &one}))
	total, err := confirm("parent-total-test-001", preview(ParentImpactRequest{Kind: "disc", ParentID: d.ID, Field: "declared_total", Operation: "set", Value: json.RawMessage("2")}))
	check(t, err)
	b.Number = &two
	check(t, s.UpdateReleaseTrack(ctx, b))
	if _, err = s.RestoreMetadataBatch(ctx, r.ID, total.ID); err == nil {
		t.Fatal("恢复违反当前编号约束")
	}
	f, err = s.MetadataFields(ctx, "disc", d.ID)
	check(t, err)
	if f.DeclaredTotal == nil || *f.DeclaredTotal != two {
		t.Fatal("冲突恢复未回滚", f)
	}
	saved, err := s.MetadataBatchReceipt(ctx, r.ID, total.ID)
	check(t, err)
	if !reflect.DeepEqual(saved, total) {
		t.Fatal("恢复冲突残留凭据", saved)
	}
	b.Number = nil
	check(t, s.UpdateReleaseTrack(ctx, b))
	_, err = s.RestoreMetadataBatch(ctx, r.ID, total.ID)
	check(t, err)
	invalid := preview(ParentImpactRequest{Kind: "disc", ParentID: d.ID, Field: "number", Operation: "set", Value: json.RawMessage("2")})
	check(t, s.SetMetadataFields(ctx, "release", r.ID, MetadataFields{Genres: []string{"Folk"}, DeclaredTotal: &one}))
	if _, err = confirm("parent-number-stale-01", invalid); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("父级碟号依赖未拒绝", err)
	}
	invalid = preview(invalid.Request)
	if _, err = confirm("parent-number-stale-01", invalid); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("有冲突仍确认", err)
	}
	artist, err := s.CreateArtist(ctx, Artist{Name: "Artist"})
	check(t, err)
	credits := []ArtistCredit{{ArtistID: artist.ID, CreditedName: "Artist"}}
	raw, err := json.Marshal(credits)
	check(t, err)
	credit, err := confirm("parent-credit-test-001", preview(ParentImpactRequest{Kind: "release", ParentID: r.ID, Field: "credits", Operation: "set", Value: raw}))
	check(t, err)
	if credit.Parent.AfterCredits == nil || len(credit.Parent.AfterCredits.ActiveIDs) != 1 {
		t.Fatal("署名历史引用", credit)
	}
	_, err = s.RestoreMetadataBatch(ctx, r.ID, credit.ID)
	check(t, err)
	got, err := s.ReleaseCredits(ctx, r.ID)
	check(t, err)
	if len(got) != 0 {
		t.Fatal("空署名基线恢复", got)
	}
	parent, err := s.UploadCover(ctx, "release", r.ID, coverFixture(t, "png"))
	check(t, err)
	cover, err := confirm("parent-cover-test-001", preview(ParentImpactRequest{Kind: "release", ParentID: r.ID, Field: "cover", Operation: "cleared"}))
	check(t, err)
	if cover.Parent.BeforeCoverID == nil || *cover.Parent.BeforeCoverID != parent.Current.ID {
		t.Fatal("封面历史引用", cover)
	}
	_, err = s.RestoreMetadataBatch(ctx, r.ID, cover.ID)
	check(t, err)
	cv, err := s.Cover(ctx, "release", r.ID)
	check(t, err)
	if cv.Current.Image.ID != parent.Current.Image.ID || cv.Current.RestoredFromID == nil || *cv.Current.RestoredFromID != parent.Current.ID {
		t.Fatal("父级封面恢复", cv)
	}
	check(t, s.Close())
	s, err = Open(ctx, dir)
	check(t, err)
	repeat, err = s.RestoreMetadataBatch(ctx, r.ID, batch.ID)
	check(t, err)
	if !reflect.DeepEqual(restored, repeat) {
		t.Fatal("重启后恢复重试", repeat)
	}
}

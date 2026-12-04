package archive

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestMetadataBatchCredits(t *testing.T) {
	ctx := context.Background()
	data, root := t.TempDir(), t.TempDir()
	path := filepath.Join(root, "track.flac")
	check(t, os.WriteFile(path, tagFixture(t, []string{"ALBUM=album", "ARTIST=Solo"}), 0600))
	s, err := Open(ctx, data)
	check(t, err)
	defer func() { s.Close() }()
	_, err = s.Scan(ctx, root, false)
	check(t, err)
	files, err := s.List(ctx, 0, 100)
	check(t, err)
	g, err := s.CreateGroup(ctx, "archive")
	check(t, err)
	check(t, s.AddMember(ctx, g.ID, files[0].OriginalFileID))
	members, err := s.Members(ctx, g.ID, 0, 100)
	check(t, err)
	tag := TagSource{MemberID: members[0].ID, VersionID: files[0].VersionID}
	id, err := s.ConfirmTagRelease(ctx, g.ID, ReviewedTagRelease{RequestKey: "batch-credit-fixture-001", Release: Release{Title: "album"}, Discs: []ReviewedTagDisc{{Tracks: []ReviewedTagTrack{{Source: tag}}}}})
	check(t, err)
	receipt, err := s.TagImportReceipt(ctx, id)
	check(t, err)
	firstID := receipt.Sources[0].TrackID
	first, err := s.ReleaseTrack(ctx, firstID)
	check(t, err)
	second, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: first.DiscID})
	check(t, err)
	third, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: first.DiscID})
	check(t, err)
	solo, err := s.CreateArtist(ctx, Artist{Name: "Solo"})
	check(t, err)
	band, err := s.CreateArtist(ctx, Artist{Name: "Band"})
	check(t, err)
	role := "voice"
	old := ArtistCredit{ArtistID: solo.ID, CreditedName: "Solo", Role: &role}
	parent := []ArtistCredit{{ArtistID: band.ID, CreditedName: "Band"}}
	requested := []ArtistCredit{{ArtistID: band.ID, CreditedName: "Band", JoinPhrase: " & "}, old}
	adopt := CreditAdoption{Position: 1, Credit: old, Source: MetadataAdoptionSource{MetadataRawSource: MetadataRawSource{TrackID: firstID, TagSource: tag}, Selections: []MetadataRawSelection{{Position: 1, Comment: "ARTIST=Solo"}}}}
	check(t, s.AdoptCredit(ctx, "track", firstID, adopt))
	check(t, s.SetReleaseCredits(ctx, id, parent))
	check(t, s.SetMetadataMode(ctx, "track", firstID, MetadataModeRequest{Field: "credits", Mode: "inherit"}))
	check(t, s.SetTrackCredits(ctx, third.ID, requested))
	raw, err := json.Marshal(requested)
	check(t, err)
	req := MetadataBatchRequest{TrackIDs: []int64{firstID, second.ID, third.ID}, Field: "credits", Operation: "set", Value: raw}
	preview := func(req MetadataBatchRequest) MetadataBatchPreview {
		t.Helper()
		v, err := s.PreviewMetadataBatch(ctx, id, req)
		check(t, err)
		return v
	}
	confirm := func(key string, p MetadataBatchPreview) (MetadataBatchReceipt, error) {
		return s.ConfirmMetadataBatch(ctx, id, MetadataBatchConfirm{RequestKey: key, Token: p.Token, Request: p.Request})
	}
	p := preview(req)
	if !p.Items[0].Before.Inherited || p.Items[0].Before.OwnerID != id || len(p.Items[0].CreditState.ActiveIDs) != 1 || p.Items[0].After.Inherited || p.Items[0].After.Mode != "default" || string(p.Items[0].After.Value) != string(raw) || p.Items[0].After.Origin != "manual" {
		t.Fatal("署名预览或隐藏本地依赖错误", p.Items[0])
	}
	oldHistory, err := s.CreditHistory(ctx, "track", firstID, 0, 100)
	check(t, err)
	if len(oldHistory) != 1 || oldHistory[0].EndedAt != nil {
		t.Fatal("预览写入署名历史", oldHistory)
	}
	check(t, s.SetReleaseCredits(ctx, id, []ArtistCredit{}))
	check(t, s.SetReleaseCredits(ctx, id, parent))
	if _, err = confirm("credits-stale-parent-001", p); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("父级署名往返修改未拒绝", err)
	}
	p = preview(req)
	_, err = s.db.ExecContext(ctx, fmt.Sprintf("CREATE TRIGGER reject_credit_second BEFORE INSERT ON track_artist_credit WHEN NEW.track_id=%d BEGIN SELECT RAISE(ABORT,'credit rollback'); END", second.ID))
	check(t, err)
	if _, err = confirm("credits-batch-confirm-01", p); err == nil {
		t.Fatal("第二条署名失败未回滚")
	}
	h, err := s.CreditHistory(ctx, "track", firstID, 0, 100)
	check(t, err)
	if !reflect.DeepEqual(h, oldHistory) {
		t.Fatal("第一条署名历史未回滚", h)
	}
	_, err = s.db.ExecContext(ctx, "DROP TRIGGER reject_credit_second")
	check(t, err)
	batch, err := confirm("credits-batch-confirm-01", p)
	check(t, err)
	if !batch.Items[0].Changed || !batch.Items[1].Changed || batch.Items[2].Changed || len(batch.Items[0].AfterCredits.ActiveIDs) != 2 {
		t.Fatal("署名批次历史引用", batch)
	}
	repeat, err := confirm("credits-batch-confirm-01", p)
	check(t, err)
	if !reflect.DeepEqual(repeat, batch) {
		t.Fatal("确认重试", repeat)
	}
	check(t, s.SetTrackCredits(ctx, third.ID, []ArtistCredit{old}))
	check(t, os.Remove(path))
	restored, err := s.RestoreMetadataBatch(ctx, id, batch.ID)
	check(t, err)
	if restored.RestoredAt == nil || restored.Items[0].RestoredCredits == nil || len(restored.Items[1].RestoredCredits.ActiveIDs) != 0 || restored.Items[2].RestoredCredits != nil {
		t.Fatal("恢复凭据或未改变项", restored)
	}
	h, err = s.CreditHistory(ctx, "track", firstID, 0, 100)
	check(t, err)
	last := h[len(h)-1]
	if last.EndedAt != nil || !reflect.DeepEqual(last.ArtistCredit, old) || !reflect.DeepEqual(last.Source, &adopt.Source) || last.RestoredFromID == nil || *last.RestoredFromID != oldHistory[0].ID {
		t.Fatal("旧署名来源未恢复", last)
	}
	v, err := s.EffectiveMetadata(ctx, "track", firstID)
	check(t, err)
	if field := effectiveByField(t, v, "track_credits"); !field.Inherited || field.Mode != "inherit" {
		t.Fatal("继承模式未恢复", field)
	}
	got, err := s.TrackCredits(ctx, third.ID)
	check(t, err)
	if !equalCredits(got, []ArtistCredit{old}) {
		t.Fatal("无变化项后续编辑被覆盖", got)
	}
	p = preview(MetadataBatchRequest{TrackIDs: []int64{firstID, second.ID}, Field: "credits", Operation: "cleared"})
	modeBatch, err := confirm("credits-mode-batch-001", p)
	check(t, err)
	// 第二条活动列表为空；添加再解除并恢复同一模式，仍有新历史，禁止恢复。
	check(t, s.SetTrackCredits(ctx, second.ID, []ArtistCredit{old}))
	check(t, s.SetTrackCredits(ctx, second.ID, []ArtistCredit{}))
	check(t, s.SetMetadataMode(ctx, "track", second.ID, MetadataModeRequest{Field: "credits", Mode: "cleared"}))
	if _, err = s.RestoreMetadataBatch(ctx, id, modeBatch.ID); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("空列表往返变更未拒绝", err)
	}
	v, err = s.EffectiveMetadata(ctx, "track", firstID)
	check(t, err)
	if effectiveByField(t, v, "track_credits").Mode != "cleared" {
		t.Fatal("冲突恢复部分写入")
	}
	for _, raw := range []string{"null", "[null]", "[{\"artist_id\":1,\"credited_name\":\"a\",\"unknown\":1}]"} {
		_, err = s.PreviewMetadataBatch(ctx, id, MetadataBatchRequest{TrackIDs: []int64{firstID}, Field: "credits", Operation: "set", Value: json.RawMessage(raw)})
		if !errors.Is(err, ErrInvalidReleaseData) {
			t.Fatal("接受非法署名", raw, err)
		}
	}
	_, err = s.PreviewMetadataBatch(ctx, id, MetadataBatchRequest{TrackIDs: []int64{firstID}, Field: "credits", Operation: "set", Value: json.RawMessage("[{\"artist_id\":999999,\"credited_name\":\"a\"}]")})
	if !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("接受不存在艺术家", err)
	}
	check(t, s.Close())
	s, err = Open(ctx, data)
	check(t, err)
	repeat, err = s.RestoreMetadataBatch(ctx, id, batch.ID)
	check(t, err)
	if !reflect.DeepEqual(restored, repeat) {
		t.Fatal("重启恢复重试", repeat)
	}
}

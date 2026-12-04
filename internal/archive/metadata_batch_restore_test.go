package archive

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestMetadataBatchRestore(t *testing.T) {
	ctx := context.Background()
	dir, root := t.TempDir(), t.TempDir()
	check(t, os.WriteFile(filepath.Join(root, "track.flac"), tagFixture(t, []string{"ALBUM=album", "GENRE=Folk"}), 0600))
	s, err := Open(ctx, dir)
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
	id, err := s.ConfirmTagRelease(ctx, g.ID, ReviewedTagRelease{RequestKey: "batch-restore-fixture-001", Release: Release{Title: "album"}, Discs: []ReviewedTagDisc{{Tracks: []ReviewedTagTrack{{Source: tag}}}}})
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
	other, err := s.CreateRelease(ctx, Release{Title: "other"})
	check(t, err)
	adopt := MetadataAdoption{Field: "genres", Source: MetadataAdoptionSource{MetadataRawSource: MetadataRawSource{TrackID: firstID, TagSource: tag}, Selections: []MetadataRawSelection{{Position: 1, Comment: "GENRE=Folk"}}}}
	check(t, s.AdoptMetadata(ctx, "track", firstID, adopt))
	check(t, s.SetMetadataMode(ctx, "track", firstID, MetadataModeRequest{Field: "genres", Mode: "cleared"}))
	check(t, s.SetMetadataFields(ctx, "track", third.ID, MetadataFields{Genres: []string{"Jazz"}}))
	confirm := func(key string, req MetadataBatchRequest) MetadataBatchReceipt {
		t.Helper()
		p, err := s.PreviewMetadataBatch(ctx, id, req)
		check(t, err)
		v, err := s.ConfirmMetadataBatch(ctx, id, MetadataBatchConfirm{RequestKey: key, Token: p.Token, Request: req})
		check(t, err)
		return v
	}
	req := MetadataBatchRequest{TrackIDs: []int64{firstID, second.ID, third.ID}, Field: "genres", Operation: "set", Value: json.RawMessage("[\"Jazz\"]")}
	batch := confirm("batch-restore-first-001", req)
	if batch.Items[2].Changed {
		t.Fatal("无变化项", batch)
	}
	check(t, s.SetMetadataFields(ctx, "track", third.ID, MetadataFields{Genres: []string{"Later"}}))
	note := "unrelated"
	check(t, s.SetMetadataFields(ctx, "track", second.ID, MetadataFields{Genres: []string{"Jazz"}, Comment: &note}))
	check(t, s.SetMetadataFields(ctx, "release", id, MetadataFields{Genres: []string{"Parent"}}))
	check(t, os.Remove(filepath.Join(root, "track.flac")))
	if _, err = s.RestoreMetadataBatch(ctx, other.ID, batch.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("跨发行恢复", err)
	}
	// 注入第二项失败；第一项的值、来源、模式及恢复凭据必须一起回滚。
	_, err = s.db.ExecContext(ctx, fmt.Sprintf("CREATE TRIGGER reject_restore_second BEFORE UPDATE OF genres_json ON release_track WHEN NEW.id=%d BEGIN SELECT RAISE(ABORT,'restore rollback'); END", second.ID))
	check(t, err)
	if _, err = s.RestoreMetadataBatch(ctx, id, batch.ID); err == nil {
		t.Fatal("恢复失败未传播")
	}
	saved, err := s.MetadataBatchReceipt(ctx, id, batch.ID)
	check(t, err)
	if !reflect.DeepEqual(saved, batch) {
		t.Fatal("失败恢复残留凭据", saved)
	}
	f, err := s.MetadataFields(ctx, "track", firstID)
	check(t, err)
	if !reflect.DeepEqual(f.Genres, []string{"Jazz"}) {
		t.Fatal("第一项未回滚", f)
	}
	_, err = s.db.ExecContext(ctx, "DROP TRIGGER reject_restore_second")
	check(t, err)
	restored, err := s.RestoreMetadataBatch(ctx, id, batch.ID)
	check(t, err)
	if restored.RestoredAt == nil || restored.Items[0].RestoreValueID == nil || restored.Items[0].RestoreModeID == nil || restored.Items[1].RestoreValueID == nil || restored.Items[2].RestoreValueID != nil {
		t.Fatal("恢复历史引用", restored)
	}
	f, err = s.MetadataFields(ctx, "track", firstID)
	check(t, err)
	if !reflect.DeepEqual(f.Genres, []string{"Folk"}) {
		t.Fatal("旧值恢复", f)
	}
	changes, err := s.MetadataCurrentChanges(ctx, "track", firstID)
	check(t, err)
	if len(changes) != 1 || !reflect.DeepEqual(changes[0].Source, &adopt.Source) {
		t.Fatal("旧来源未恢复", changes)
	}
	view, err := s.EffectiveMetadata(ctx, "track", firstID)
	check(t, err)
	if effectiveByField(t, view, "genres").Mode != "cleared" {
		t.Fatal("旧模式未恢复", view)
	}
	f, err = s.MetadataFields(ctx, "track", second.ID)
	check(t, err)
	if f.Genres != nil || f.Comment == nil || *f.Comment != note {
		t.Fatal("基线或无关编辑丢失", f)
	}
	view, err = s.EffectiveMetadata(ctx, "track", second.ID)
	check(t, err)
	if got := effectiveByField(t, view, "genres"); !got.Inherited || string(got.Value) != "[\"Parent\"]" {
		t.Fatal("恢复继承不应冻结旧父级", got)
	}
	f, err = s.MetadataFields(ctx, "track", third.ID)
	check(t, err)
	if !reflect.DeepEqual(f.Genres, []string{"Later"}) {
		t.Fatal("无变化项被覆盖", f)
	}
	// 恢复后的独立修改不能被旧恢复请求重放。
	check(t, s.SetMetadataMode(ctx, "track", firstID, MetadataModeRequest{Field: "genres", Mode: "inherit"}))
	repeat, err := s.RestoreMetadataBatch(ctx, id, batch.ID)
	check(t, err)
	if !reflect.DeepEqual(restored, repeat) {
		t.Fatal("恢复重试不幂等", repeat)
	}
	modeBatch := confirm("batch-restore-mode-001", MetadataBatchRequest{TrackIDs: []int64{firstID, second.ID}, Field: "genres", Operation: "cleared"})
	check(t, s.SetMetadataMode(ctx, "track", second.ID, MetadataModeRequest{Field: "genres", Mode: "default"}))
	check(t, s.SetMetadataMode(ctx, "track", second.ID, MetadataModeRequest{Field: "genres", Mode: "cleared"}))
	if _, err = s.RestoreMetadataBatch(ctx, id, modeBatch.ID); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("模式往返修改未拒绝", err)
	}
	view, err = s.EffectiveMetadata(ctx, "track", firstID)
	check(t, err)
	if effectiveByField(t, view, "genres").Mode != "cleared" {
		t.Fatal("冲突恢复部分写入")
	}
	valueBatch := confirm("batch-restore-value-001", MetadataBatchRequest{TrackIDs: []int64{firstID, second.ID}, Field: "comment", Operation: "set", Value: json.RawMessage("\"batch\"")})
	newNote := "later"
	check(t, s.SetMetadataFields(ctx, "track", second.ID, MetadataFields{Comment: &newNote}))
	if _, err = s.RestoreMetadataBatch(ctx, id, valueBatch.ID); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("后续值修改未拒绝", err)
	}
	onlyMode := confirm("batch-restore-only-mode-001", MetadataBatchRequest{TrackIDs: []int64{firstID}, Field: "genres", Operation: "inherit"})
	modeRestored, err := s.RestoreMetadataBatch(ctx, id, onlyMode.ID)
	check(t, err)
	if modeRestored.Items[0].RestoreValueID != nil || modeRestored.Items[0].RestoreModeID == nil {
		t.Fatal("仅模式恢复产生值历史", modeRestored)
	}
	check(t, s.Close())
	s, err = Open(ctx, dir)
	check(t, err)
	repeat, err = s.RestoreMetadataBatch(ctx, id, batch.ID)
	check(t, err)
	if !reflect.DeepEqual(restored, repeat) {
		t.Fatal("重启后恢复凭据不一致", repeat)
	}
}

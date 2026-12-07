package archive

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/sunxu/discavium/internal/musicbrainz"
)

func TestReviewedMusicBrainzBinding(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	local, err := s.CreateRelease(ctx, Release{Title: "Manual", Date: mbTestPtr("2020")})
	check(t, err)
	other, err := s.CreateRelease(ctx, Release{Title: "Manual"})
	check(t, err)
	source := musicbrainz.SourceResult[musicbrainz.Release]{
		FetchedAt: "2026-01-01T00:00:00Z",
		Value: musicbrainz.Release{ID: "11111111-1111-4111-8111-111111111111", Title: "External", Date: mbTestPtr("2020-04"),
			Media: []musicbrainz.Medium{{Position: mbTestPtr(1), TrackCount: mbTestPtr(1), Tracks: []musicbrainz.Track{
				{ID: "22222222-2222-4222-8222-222222222222", Position: mbTestPtr(1), Recording: &musicbrainz.Recording{ID: "33333333-3333-4333-8333-333333333333", Title: "Track"}},
			}}},
		},
	}
	p, err := s.PreviewMusicBrainzBinding(ctx, local.ID, source)
	check(t, err)
	input := ReviewedMusicBrainzBinding{RequestKey: "mb-binding-test-first", ReleaseMBID: source.Value.ID, Token: p.Token}
	if _, err := s.PreviewMusicBrainzFields(ctx, local.ID, source); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("未绑定发行版可采用字段", err)
	}
	local.Title = "Changed"
	check(t, s.UpdateRelease(ctx, local))
	if _, err := s.ConfirmMusicBrainzBinding(ctx, local.ID, input, &source); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("陈旧本地证据通过", err)
	}
	local.Title = "Manual"
	check(t, s.UpdateRelease(ctx, local))
	p, err = s.PreviewMusicBrainzBinding(ctx, local.ID, source)
	check(t, err)
	if p.Token == input.Token {
		t.Fatal("往返人工修改未绑定历史")
	}
	input.Token = p.Token
	changed := source
	changed.Value.Title = "Changed source"
	if _, err := s.ConfirmMusicBrainzBinding(ctx, local.ID, input, &changed); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("陈旧外部证据通过", err)
	}
	bound, err := s.ConfirmMusicBrainzBinding(ctx, local.ID, input, &source)
	check(t, err)
	current, err := s.Release(ctx, local.ID)
	check(t, err)
	if !reflect.DeepEqual(current, local) {
		t.Fatal("绑定改变了管理资料", current)
	}
	if _, err := s.PreviewMusicBrainzBinding(ctx, other.ID, source); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("重复精确身份未拒绝", err)
	}
	importPreview, err := BuildMusicBrainzImportPreview(source)
	check(t, err)
	if _, err := s.ConfirmMusicBrainzImport(ctx, ReviewedMusicBrainzImport{RequestKey: "mb-binding-import-clash", ReleaseMBID: source.Value.ID, EvidenceKey: importPreview.EvidenceKey}, &source); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("绑定后重复导入未拒绝", err)
	}
	for _, table := range []string{"disc", "release_track", "audio_asset", "archive_release_link", "track_asset_link"} {
		var n int
		check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&n))
		if n != 0 {
			t.Fatal("绑定创建了其他业务事实", table, n)
		}
	}
	field, err := s.PreviewMusicBrainzFields(ctx, local.ID, source)
	check(t, err)
	if field.BindingID != bound.ID {
		t.Fatal("未绑定当前映射修订", field)
	}
	adoption := ReviewedMusicBrainzFields{RequestKey: "mb-binding-adopt-first", ReleaseMBID: source.Value.ID, Token: field.Token, Fields: []string{"release_date"}}
	clash := adoption
	clash.RequestKey = input.RequestKey
	if _, err := s.ConfirmMusicBrainzFields(ctx, local.ID, clash, &source); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("不同外部确认操作复用同一请求键", err)
	}
	adopted, err := s.ConfirmMusicBrainzFields(ctx, local.ID, adoption, &source)
	check(t, err)
	if _, err := s.db.ExecContext(ctx, "UPDATE metadata_change SET external_request_key=? WHERE id=?", input.RequestKey, adopted.Adopted[0].ValueHistoryID); err == nil {
		t.Fatal("字段历史接受非采用凭据")
	}
	check(t, s.EndMusicBrainzBinding(ctx, local.ID, bound.ID))
	replay, err := s.ConfirmMusicBrainzBinding(ctx, local.ID, input, nil)
	check(t, err)
	if !reflect.DeepEqual(replay, bound) {
		t.Fatal("历史重放不一致")
	}
	if _, err := s.PreviewMusicBrainzFields(ctx, local.ID, source); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("解除后仍可采用", err)
	}
	history, err := s.MusicBrainzBindingHistory(ctx, local.ID, 0, 10)
	check(t, err)
	if len(history) != 1 || history[0].EndedAt == nil {
		t.Fatal(history)
	}
	p, err = s.PreviewMusicBrainzBinding(ctx, local.ID, source)
	check(t, err)
	input.RequestKey = "mb-binding-test-second"
	input.Token = p.Token
	second, err := s.ConfirmMusicBrainzBinding(ctx, local.ID, input, &source)
	check(t, err)
	if second.ID == bound.ID {
		t.Fatal("复活旧绑定")
	}
	adoption.RequestKey = "mb-binding-stale-adopt"
	if _, err := s.ConfirmMusicBrainzFields(ctx, local.ID, adoption, &source); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("重新绑定后接受旧字段令牌", err)
	}
	saved, err := s.MusicBrainzFieldAdoptionReceipt(ctx, local.ID, adopted.RequestKey)
	check(t, err)
	if !reflect.DeepEqual(adopted, saved) {
		t.Fatal("解除破坏已采用凭据", saved)
	}
	backup, _, err := s.CreateBackup(ctx)
	check(t, err)
	restored, err := RestoreBackup(ctx, backup, t.TempDir())
	check(t, err)
	rs, err := Open(ctx, restored)
	check(t, err)
	defer rs.Close()
	active, err := rs.MusicBrainzActiveBinding(ctx, local.ID)
	check(t, err)
	old, err := rs.MusicBrainzBindingEvidence(ctx, local.ID, bound.ID)
	check(t, err)
	if !reflect.DeepEqual(active, second) || !reflect.DeepEqual(old.Receipt, bound) || old.EndedAt == nil {
		t.Fatal("恢复丢失绑定历史", active, old)
	}
	t.Log("N03_BINDING_CORE_PASS explicit=true stale_rejected=true duplicate_rejected=true metadata_unchanged=true no_derived_links=true end_history=true offline_replay=true adoption_scoped=true backup=true")
}

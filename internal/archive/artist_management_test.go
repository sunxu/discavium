package archive

import (
	"errors"
	"reflect"
	"testing"
)

func TestArtistManagementSharedScopeAndLocalIdentity(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	s, err := Open(ctx, dir)
	check(t, err)
	var startEpoch int64
	check(t, s.db.QueryRowContext(ctx, "SELECT generation FROM virtual_projection_epoch WHERE singleton=1").Scan(&startEpoch))
	profiles, err := s.CollectionScopeProfiles(ctx)
	check(t, err)
	if len(profiles.Profiles) != 1 || profiles.DefaultProfileID != profiles.Profiles[0].ID ||
		profiles.Profiles[0].Name != "正式录音室专辑" || len(profiles.Profiles[0].Types) != 1 || profiles.Profiles[0].Types[0] != "studio" {
		t.Fatal("初始共享范围不符合合同", profiles)
	}
	first, err := s.CreateLocalManagedArtist(ctx, LocalManagedArtistRequest{Name: "同名艺术家", ProfileID: profiles.DefaultProfileID})
	check(t, err)
	second, err := s.CreateLocalManagedArtist(ctx, LocalManagedArtistRequest{Name: "同名艺术家", ProfileID: profiles.DefaultProfileID})
	check(t, err)
	if first.ID == second.ID || first.DynamicEnabled || second.DynamicEnabled || first.DirectoryState != "unknown" {
		t.Fatal("同名合并、隐式动态意愿或虚构目录", first, second)
	}
	if _, err := s.CreateLocalManagedArtist(ctx, LocalManagedArtistRequest{Name: "无效配置", ProfileID: 99999}); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("无效配置未拒绝", err)
	}
	other, err := s.CreateArtist(ctx, Artist{Name: "导入路径创建的身份"})
	check(t, err)
	current, err := s.ArtistManagement(ctx, other.ID)
	check(t, err)
	if current.ProfileID != profiles.DefaultProfileID || current.DynamicEnabled {
		t.Fatal("既有创建入口未使用共享默认配置", current)
	}
	summary, err := s.CollectionSummary(ctx)
	check(t, err)
	if summary.RegisteredArtists != 3 || summary.RegisteredReleases != 0 || summary.RegisteredArchives != 0 || summary.HeldAssociatedReleases != 0 {
		t.Fatal("无效创建留下记录或创建艺术家产生收藏事实", summary)
	}
	var endEpoch int64
	check(t, s.db.QueryRowContext(ctx, "SELECT generation FROM virtual_projection_epoch WHERE singleton=1").Scan(&endEpoch))
	if endEpoch != startEpoch {
		t.Fatal("纯新增艺术家无须音频投影失效", startEpoch, endEpoch)
	}
	check(t, s.Close())
	s, err = Open(ctx, dir)
	check(t, err)
	defer s.Close()
	reopened, err := s.ArtistManagement(ctx, first.ID)
	check(t, err)
	if !reflect.DeepEqual(reopened, first) {
		t.Fatal("重启后明确身份或默认引用变化", first, reopened)
	}
}

func TestArtistManagementDefaultReferenceNotCopied(t *testing.T) {
	s, err := Open(t.Context(), t.TempDir())
	check(t, err)
	defer s.Close()
	ctx := t.Context()
	first, err := s.CreateArtist(ctx, Artist{Name: "先建立"})
	check(t, err)
	defaults, err := s.CollectionScopeProfiles(ctx)
	check(t, err)
	next, err := s.CreateCollectionScopeProfile(ctx, "EP 与单曲", []string{"ep", "single"})
	check(t, err)
	check(t, s.SetDefaultCollectionScopeProfile(ctx, next.ID, defaults.DefaultProfileID))
	second, err := s.CreateArtist(ctx, Artist{Name: "后建立"})
	check(t, err)
	explicit, err := s.CreateLocalManagedArtist(ctx, LocalManagedArtistRequest{Name: "主动换选", ProfileID: defaults.DefaultProfileID})
	check(t, err)
	oldState, err := s.ArtistManagement(ctx, first.ID)
	check(t, err)
	newState, err := s.ArtistManagement(ctx, second.ID)
	check(t, err)
	if oldState.ProfileID != defaults.DefaultProfileID || newState.ProfileID != next.ID || explicit.ProfileID != defaults.DefaultProfileID {
		t.Fatal("更改默认指针迁移了既有引用或未尊重明确选择", oldState, newState, explicit)
	}
	if _, err := s.CreateCollectionScopeProfile(ctx, " EP 与单曲 ", nil); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("重复名称未拒绝", err)
	}
	empty, err := s.CreateCollectionScopeProfile(ctx, "空范围", nil)
	check(t, err)
	if len(empty.Types) != 0 || empty.Types == nil {
		t.Fatal("空配置未正确保留", empty)
	}
	if err := s.DeleteCollectionScopeProfile(ctx, defaults.DefaultProfileID); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("不能删除仍有引用的配置", err)
	}
	if err := s.DeleteCollectionScopeProfile(ctx, next.ID); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("不能删除默认配置", err)
	}
	if err := s.SetDefaultCollectionScopeProfile(ctx, empty.ID, defaults.DefaultProfileID); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("陈旧默认指针修改未拒绝", err)
	}
	check(t, s.DeleteCollectionScopeProfile(ctx, empty.ID))
	latest, err := s.CollectionScopeProfiles(ctx)
	check(t, err)
	if len(latest.Profiles) != 2 || latest.DefaultProfileID != next.ID || latest.Profiles[0].ReferencedArtists != 2 || latest.Profiles[1].ReferencedArtists != 1 {
		t.Fatal("共享引用计数或默认配置变化", latest)
	}
	if _, err := s.CreateCollectionScopeProfile(ctx, "无效类型", []string{"unknown"}); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("未知类型可被自动纳入", err)
	}
}

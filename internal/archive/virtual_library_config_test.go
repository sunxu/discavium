package archive

import (
	"errors"
	"reflect"
	"testing"

	"github.com/sunxu/discavium/internal/virtualname"
)

func TestVirtualLibraryConfigLifecycle(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	s, err := Open(ctx, dir)
	check(t, err)
	defer func() { s.Close() }()
	initial, err := s.VirtualLibraryConfigs(ctx, 0, 100)
	check(t, err)
	if len(initial) != 1 || initial[0].Settings != DefaultVirtualLibrarySettings() {
		t.Fatal("默认配置错误", initial)
	}
	path, err := s.LastVirtualLibraryMountPath(ctx)
	check(t, err)
	if path != "" {
		t.Fatal("空库伪造成功路径", path)
	}
	r, err := s.CreateRelease(ctx, Release{Title: "Release"})
	check(t, err)
	epoch := readProjectionTestEpoch(t, s.db, r.ID)
	bad := VirtualLibraryConfig{Name: "invalid", Settings: DefaultVirtualLibrarySettings()}
	bad.Settings.Naming.TrackTemplate = "{release.unknown}.flac"
	if _, err = s.SaveVirtualLibraryConfig(ctx, bad); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("空范围仍接受非法模板", err)
	}
	cfg, err := s.SaveVirtualLibraryConfig(ctx, VirtualLibraryConfig{Name: "  Café  ", Settings: DefaultVirtualLibrarySettings()})
	check(t, err)
	if cfg.Name != "Café" || cfg.ID <= initial[0].ID || cfg.Revision != 1 {
		t.Fatal(cfg)
	}
	for _, name := range []string{"CAFE\u0301", "   ", "Bad\x00"} {
		if _, err = s.SaveVirtualLibraryConfig(ctx, VirtualLibraryConfig{Name: name, Settings: cfg.Settings}); err == nil {
			t.Fatal("接受无效或等价名称", name)
		}
	}
	copy1, err := s.CopyVirtualLibraryConfig(ctx, cfg.ID, cfg.Revision)
	check(t, err)
	copy2, err := s.CopyVirtualLibraryConfig(ctx, cfg.ID, cfg.Revision)
	check(t, err)
	if copy1.Name == copy2.Name || copy1.ID == copy2.ID || copy1.Settings != cfg.Settings {
		t.Fatal("复制不独立", copy1, copy2)
	}
	old := cfg
	cfg.Name = "Daily"
	cfg, err = s.SaveVirtualLibraryConfig(ctx, cfg)
	check(t, err)
	if cfg.Revision != old.Revision+1 || cfg.Settings != old.Settings {
		t.Fatal(cfg)
	}
	if _, err = s.SaveVirtualLibraryConfig(ctx, old); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("过时保存未拒绝", err)
	}
	again, err := s.SaveVirtualLibraryConfig(ctx, cfg)
	check(t, err)
	if again != cfg {
		t.Fatal("无变化保存制造修订")
	}
	if err = s.DeleteVirtualLibraryConfig(ctx, cfg.ID, cfg.Revision, cfg.ID); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("实际挂载配置可删除", err)
	}
	check(t, s.DeleteVirtualLibraryConfig(ctx, copy2.ID, copy2.Revision, cfg.ID))
	path, err = s.LastVirtualLibraryMountPath(ctx)
	check(t, err)
	if path != "" || readProjectionTestEpoch(t, s.db, r.ID) != epoch {
		t.Fatal("配置管理产生挂载路径或失效共享音频")
	}
	// 控制器只有在实际挂载成功时调用此路径记忆；这里验证存储合同。
	check(t, s.RememberVirtualLibraryMountPath(ctx, "successful-test-path"))
	check(t, s.Close())
	s, err = Open(ctx, dir)
	check(t, err)
	current, err := s.VirtualLibraryConfig(ctx, cfg.ID)
	check(t, err)
	path, err = s.LastVirtualLibraryMountPath(ctx)
	check(t, err)
	if current != cfg || path != "successful-test-path" {
		t.Fatal("重启丢失配置或路径", current, path)
	}
	backup, _, err := s.CreateBackup(ctx)
	check(t, err)
	target, err := RestoreBackup(ctx, backup, t.TempDir())
	check(t, err)
	restored, err := Open(ctx, target)
	check(t, err)
	defer restored.Close()
	current, err = restored.VirtualLibraryConfig(ctx, cfg.ID)
	check(t, err)
	if current != cfg {
		t.Fatal("恢复丢失配置", current)
	}
}

func TestVirtualLibraryScopeIdentityAndPreferenceOrder(t *testing.T) {
	ctx := t.Context()
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	g, err := s.CreateReleaseGroup(ctx, ReleaseGroup{Title: "Same"})
	check(t, err)
	a, err := s.CreateRelease(ctx, Release{GroupID: &g.ID, Title: "Same"})
	check(t, err)
	b, err := s.CreateRelease(ctx, Release{GroupID: &g.ID, Title: "Same"})
	check(t, err)
	c, err := s.CreateRelease(ctx, Release{Title: "Same"})
	check(t, err)
	artist, err := s.CreateArtist(ctx, Artist{Name: "Same artist"})
	check(t, err)
	other, err := s.CreateArtist(ctx, Artist{Name: "Same artist"})
	check(t, err)
	for _, r := range []Release{a, b} {
		check(t, s.SetReleaseCredits(ctx, r.ID, []ArtistCredit{{ArtistID: artist.ID, CreditedName: artist.Name}}))
	}
	check(t, s.SetReleaseCredits(ctx, c.ID, []ArtistCredit{{ArtistID: other.ID, CreditedName: other.Name}}))
	for i, r := range []Release{a, b, c} {
		ar, err := s.CreateGroup(ctx, "Holding")
		check(t, err)
		_, err = s.ConfirmArchiveRelease(ctx, ar.ID, r.ID, "partial")
		check(t, err)
		state := "held"
		if i == 1 {
			state = "former"
		}
		zero := int64(0)
		_, err = s.SetArchiveCollection(ctx, ar.ID, CollectionUpdate{SourceKind: "rip", CollectionState: state, ExpectedRevision: &zero})
		check(t, err)
	}
	p, err := s.ChangeReleasePreference(ctx, g.ID, 0, &b.ID)
	check(t, err)
	settings := DefaultVirtualLibrarySettings()
	settings.Strategy = "preferred"
	settings.ArtistID, settings.AlbumKind, settings.AlbumID, settings.Holding = artist.ID, "group", g.ID, "held"
	scope, err := s.VirtualLibraryScope(ctx, settings)
	check(t, err)
	if len(scope.Candidates) != 1 || scope.Candidates[0].ReleaseID != a.ID || scope.Candidates[0].AvailabilityKnown || scope.Preferences[g.ID] != b.ID {
		t.Fatal("范围未先行或伪造可用性", scope)
	}
	selected, err := SelectVirtualReleaseScope(scope.Candidates, scope.Preferences, settings.Strategy, settings.Unset)
	check(t, err)
	if !reflect.DeepEqual(selected.ReleaseIDs, []int64{a.ID}) || len(selected.Issues) != 1 || selected.Issues[0].ExcludedPreferenceID != b.ID {
		t.Fatal("筛除首选后处理错误", selected)
	}
	current, err := s.ReleasePreference(ctx, g.ID)
	check(t, err)
	if current.Revision != p.Revision || *current.ReleaseID != b.ID {
		t.Fatal("筛选修改全局偏好")
	}
	settings.ReleaseID = b.ID
	scope, err = s.VirtualLibraryScope(ctx, settings)
	check(t, err)
	if len(scope.Candidates) != 0 {
		t.Fatal("四类筛选未 AND", scope)
	}
	settings.ArtistID, settings.AlbumKind, settings.AlbumID, settings.ReleaseID = other.ID, "release", c.ID, c.ID
	scope, err = s.VirtualLibraryScope(ctx, settings)
	check(t, err)
	if len(scope.Candidates) != 1 || scope.Candidates[0].ReleaseID != c.ID || scope.Candidates[0].GroupID != 0 {
		t.Fatal("未归组同名身份错误", scope)
	}
	settings.ReleaseID = a.ID
	if _, err = s.SaveVirtualLibraryConfig(ctx, VirtualLibraryConfig{Name: "Incompatible", Settings: settings}); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("接受不相容下级身份", err)
	}
	settings = DefaultVirtualLibrarySettings()
	settings.Naming, err = virtualname.Preset("year")
	check(t, err)
	_, err = s.SaveVirtualLibraryConfig(ctx, VirtualLibraryConfig{Name: "Year", Settings: settings})
	check(t, err)
}

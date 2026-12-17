package archive

import (
	"errors"
	"fmt"
	"reflect"
	"runtime"
	"testing"
	"time"

	"github.com/sunxu/discavium/internal/musicbrainz"
)

// 真实管理 Store/API 合同下的大目录（合成外部元数据），不生成任何音频文件。
// 与历史十万物理容量报告严格分开，不外推为实际音乐库容量通过。
func TestManagedArtistLargeDirectoryBoundary(t *testing.T) {
	ctx := t.Context()
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	const studio, epGroups = 1000, 200
	stamp := time.Now().UTC().Format(time.RFC3339Nano)
	aMB, bMB := "11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222"
	aCredit := musicbrainz.Credit{Artist: musicbrainz.Artist{ID: aMB, Name: "Café"}}
	bCredit := musicbrainz.Credit{Artist: musicbrainz.Artist{ID: bMB, Name: "Café"}}
	groups := make([]musicbrainz.CatalogReleaseGroup, studio+epGroups)
	date := "2020"
	for i := range groups {
		typ := "Album"
		if i >= studio {
			typ = "EP"
		}
		groups[i] = musicbrainz.CatalogReleaseGroup{
			ReleaseGroup: musicbrainz.ReleaseGroup{ID: fmt.Sprintf("33333333-3333-4333-8333-%012d", i+1), Title: fmt.Sprintf("作品 %04d", i+1), PrimaryType: &typ, SecondaryTypes: []string{}},
			ArtistCredit: []musicbrainz.Credit{aCredit}, FirstReleaseDate: &date, OfficialEvidence: true,
		}
	}
	groups[0].ArtistCredit = append(groups[0].ArtistCredit, bCredit)
	start := time.Now()
	populate := func(mbid string, catalog []musicbrainz.CatalogReleaseGroup) int64 {
		t.Helper()
		src := musicbrainz.SourceResult[musicbrainz.CatalogArtist]{Value: musicbrainz.CatalogArtist{ID: mbid, Name: "Café"}, FetchedAt: stamp}
		p, err := s.PreviewCatalogArtist(ctx, src)
		check(t, err)
		a, err := s.ConfirmCatalogArtist(ctx, src, ConfirmCatalogArtistRequest{MBID: mbid, EvidenceKey: p.EvidenceKey, ProfileID: 1, DynamicEnabled: true})
		check(t, err)
		dir := musicbrainz.SourceResult[musicbrainz.ArtistDirectory]{Value: musicbrainz.ArtistDirectory{ArtistID: mbid, Groups: catalog}, FetchedAt: stamp}
		draft, err := s.PreviewArtistDirectory(ctx, a.Artist.ID, dir)
		check(t, err)
		check(t, s.ConfirmArtistDirectory(ctx, a.Artist.ID, dir, draft.EvidenceKey))
		return a.Artist.ID
	}
	a := populate(aMB, groups)
	b := populate(bMB, groups[:1])
	seedMS := time.Since(start).Milliseconds()
	filter := ArtistWorkspaceFilter{State: "not_held", Scope: "inside", Type: "studio", Sort: "name"}
	keys := []string{}
	var coldMS, warmMaxMS int64
	for i, offset := range []int{0, 499, 999} {
		start = time.Now()
		page, err := s.FilteredArtistWorkspace(ctx, a, filter, offset, 1)
		check(t, err)
		ms := time.Since(start).Milliseconds()
		if i == 0 {
			coldMS = ms
		} else {
			warmMaxMS = max(warmMaxMS, ms)
		}
		if page.Denominator == nil || *page.Denominator != studio || page.Total != studio || len(page.Items) != 1 || page.Items[0].Title != fmt.Sprintf("作品 %04d", offset+1) || page.Counts["pending"] != studio || page.Counts["outside"] != epGroups {
			t.Fatalf("目录全局计数或跨页身份错误: %+v", page)
		}
		keys = append(keys, page.Items[0].Key)
	}
	search := filter
	search.Query = "作品 １０００"
	page, err := s.FilteredArtistWorkspace(ctx, a, search, 0, 20)
	check(t, err)
	if page.Total != 1 || page.Items[0].Key != keys[2] || *page.Denominator != studio {
		t.Fatal(page)
	}
	start = time.Now()
	all, err := s.CollectionTargets(ctx, "pending", "", 0, 0, 1)
	check(t, err)
	targetMS := time.Since(start).Milliseconds()
	if all.Total != studio || all.Counts["wanted"] != studio || len(all.Items) != 1 || len(all.Items[0].DynamicSources) != 2 || all.Items[0].Key != keys[0] {
		t.Fatal(all)
	}
	yes := true
	change := ManualTargetChange{Keys: keys, Enable: &yes}
	preview, err := s.PreviewManualTargets(ctx, change)
	check(t, err)
	if len(preview.Items) != len(keys) {
		t.Fatal(preview)
	}
	for _, k := range keys {
		v, err := s.CollectionTarget(ctx, k)
		check(t, err)
		if v.Manual {
			t.Fatal("预览写意愿", k)
		}
	}
	confirmed, err := s.ConfirmManualTargets(ctx, change, preview.EvidenceKey, "large-directory-fixed-keys")
	check(t, err)
	repeat, err := s.ConfirmManualTargets(ctx, change, preview.EvidenceKey, "large-directory-fixed-keys")
	check(t, err)
	if !reflect.DeepEqual(confirmed, repeat) {
		t.Fatal("冻结回执不一致")
	}
	page, err = s.FilteredArtistWorkspace(ctx, a, filter, 0, 2)
	check(t, err)
	if len(page.Items) != 2 || !page.Items[0].TargetManual || page.Items[1].TargetManual || page.Items[0].TargetStatus != "wanted" || page.Items[0].RegisteredVersions != 0 || page.Items[0].HeldVersions != 0 {
		t.Fatal("可见目录目标和已登记版本口径", page)
	}
	var manualCount int
	check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM collection_manual_target WHERE active=1").Scan(&manualCount))
	if manualCount != 3 {
		t.Fatal("跨页选择扩大", manualCount)
	}
	// 共享配置影响必须保持艺术家与全库两个不同口径，陈旧预览拒绝写入。
	types := []string{"ep"}
	scope := CollectionScopeChange{Mode: "edit_profile", ProfileID: 1, Name: "共享 EP", Types: &types}
	start = time.Now()
	sp, err := s.PreviewCollectionScopeChange(ctx, scope)
	check(t, err)
	previewMS := time.Since(start).Milliseconds()
	if len(sp.Artists) != 2 || sp.RemovedSources != studio+1 || sp.AddedSources != epGroups || sp.RemovedTargets != studio-3 || sp.AddedTargets != epGroups {
		t.Fatalf("共享影响错误: removed_sources=%d added_sources=%d removed_targets=%d added_targets=%d artists=%d", sp.RemovedSources, sp.AddedSources, sp.RemovedTargets, sp.AddedTargets, len(sp.Artists))
	}
	_, err = s.CreateLocalManagedArtist(ctx, LocalManagedArtistRequest{Name: "新引用", ProfileID: 1})
	check(t, err)
	_, err = s.ConfirmCollectionScopeChange(ctx, scope, sp.EvidenceKey, "large-directory-stale-scope")
	if !errors.Is(err, ErrReleaseConflict) {
		t.Fatalf("陈旧冻结集合未拒绝: %v", err)
	}
	sp, err = s.PreviewCollectionScopeChange(ctx, scope)
	check(t, err)
	start = time.Now()
	_, err = s.ConfirmCollectionScopeChange(ctx, scope, sp.EvidenceKey, "large-directory-fresh-scope")
	check(t, err)
	writeMS := time.Since(start).Milliseconds()
	all, err = s.CollectionTargets(ctx, "pending", "", 0, 0, 1)
	check(t, err)
	if all.Total != epGroups+3 {
		t.Fatal(all.Total)
	}
	// 未覆盖的历史“登记发行版数量”全库排序仍可使用，分页不能局部排序。
	for _, artist := range []int64{a, b, b} {
		r, err := s.CreateRelease(ctx, Release{Title: "本地登记"})
		check(t, err)
		check(t, s.SetReleaseCredits(ctx, r.ID, []ArtistCredit{{ArtistID: artist, CreditedName: "Café"}}))
	}
	first, err := s.ManagedArtistList(ctx, "ＣＡＦＥ\u0301", "all", "count", 0, 1)
	check(t, err)
	second, err := s.ManagedArtistList(ctx, "ＣＡＦＥ\u0301", "all", "count", b, 1)
	check(t, err)
	if len(first) != 1 || first[0].ID != b || first[0].RegisteredReleases != 2 || len(second) != 1 || second[0].ID != a || second[0].RegisteredReleases != 1 {
		t.Fatal(first, second)
	}
	// Same-generation backup restores shared references, the independent default
	// pointer, active/manual target history and exactly the prior intent receipt.
	next, err := s.CreateCollectionScopeProfile(ctx, "默认单曲", []string{"single"})
	check(t, err)
	check(t, s.SetDefaultCollectionScopeProfile(ctx, next.ID, 1))
	profiles, err := s.CollectionScopeProfiles(ctx)
	check(t, err)
	target, err := s.CollectionTarget(ctx, keys[0])
	check(t, err)
	history, err := s.CollectionTargetHistory(ctx, keys[0])
	check(t, err)
	dir, manifest, err := s.CreateBackup(ctx)
	check(t, err)
	restored, err := RestoreBackup(ctx, dir, t.TempDir())
	check(t, err)
	other, err := Open(ctx, restored)
	check(t, err)
	defer other.Close()
	recoveredProfiles, err := other.CollectionScopeProfiles(ctx)
	check(t, err)
	recoveredTarget, err := other.CollectionTarget(ctx, keys[0])
	check(t, err)
	recoveredHistory, err := other.CollectionTargetHistory(ctx, keys[0])
	check(t, err)
	recoveredReceipt, err := other.ConfirmManualTargets(ctx, change, preview.EvidenceKey, "large-directory-fixed-keys")
	check(t, err)
	if !reflect.DeepEqual(profiles, recoveredProfiles) || !reflect.DeepEqual(target, recoveredTarget) || !reflect.DeepEqual(history, recoveredHistory) || !reflect.DeepEqual(recoveredReceipt, confirmed) || recoveredProfiles.DefaultProfileID != next.ID {
		t.Fatal("同代恢复改变共享引用、默认配置、目标或历史回执")
	}
	verified, err := VerifyBackup(ctx, dir)
	check(t, err)
	if verified != manifest {
		t.Fatal("恢复修改备份")
	}
	t.Log("V090_SCOPE_TARGET_BACKUP_RESTORE_PASS default_pointer=true shared_references=true manual_history=true frozen_receipt=true backup_unchanged=true")
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	t.Logf("V090_LARGE_DIRECTORY_BOUNDARY_PASS groups=%d studio=%d ep=%d shared=1 artists=3 seed_ms=%d first_page_ms=%d warm_max_page_ms=%d target_page_ms=%d scope_preview_ms=%d scope_commit_ms=%d heap_bytes=%d selected=3 stale_rejected=true global_count_sort=true audio_generated=false store_only=true", len(groups), studio, epGroups, seedMS, coldMS, warmMaxMS, targetMS, previewMS, writeMS, mem.HeapAlloc)
}

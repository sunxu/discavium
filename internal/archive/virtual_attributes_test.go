package archive

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/sunxu/discavium/internal/flac"
)

func TestVirtualAttributeCache(t *testing.T) {
	ctx := context.Background()
	root, data := t.TempDir(), t.TempDir()
	path := filepath.Join(root, "track.flac")
	original := tagFixture(t, []string{"TITLE=old", "ALBUM=raw"})
	check(t, os.WriteFile(path, original, 0600))
	s, err := Open(ctx, data)
	check(t, err)
	defer func() { s.Close() }()
	scan, err := s.Scan(ctx, root, false)
	check(t, err)
	files, err := s.List(ctx, 0, 100)
	check(t, err)
	g, err := s.CreateGroup(ctx, "archive")
	check(t, err)
	check(t, s.AddMember(ctx, g.ID, files[0].OriginalFileID))
	members, err := s.Members(ctx, g.ID, 0, 100)
	check(t, err)
	r, err := s.CreateRelease(ctx, Release{Title: "album"})
	check(t, err)
	d, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID})
	check(t, err)
	a, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID})
	check(t, err)
	b, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID})
	check(t, err)
	ar, err := s.ConfirmArchiveRelease(ctx, g.ID, r.ID, "partial")
	check(t, err)
	for _, id := range []int64{a.ID, b.ID} {
		_, err = s.ConfirmTrackAsset(ctx, id, ar, members[0].ID, files[0].VersionID)
		check(t, err)
	}
	check(t, s.SetMetadataFields(ctx, "release", r.ID, MetadataFields{Genres: []string{"Folk"}}))
	check(t, s.SetMetadataFields(ctx, "track", b.ID, MetadataFields{Genres: []string{"Rock"}}))
	_, err = s.UploadCover(ctx, "release", r.ID, coverFixture(t, "png"))
	check(t, err)
	attr := func(id int64, reused bool) VirtualAttributes {
		t.Helper()
		v, err := s.VirtualTrackAttributes(ctx, id)
		check(t, err)
		if v.Reused != reused || len(v.Dependency) != 64 {
			t.Fatal("派生属性复用状态不符", v)
		}
		f, err := s.OpenVirtualTrack(ctx, id)
		check(t, err)
		defer f.Close()
		if v.Layout.Size != f.Size() || v.Layout.HeaderSize != f.HeaderSize() || v.Source != f.Source() {
			t.Fatal("持久属性与实际合成不符", v)
		}
		return v
	}
	first, second := attr(a.ID, false), attr(b.ID, false)
	if attr(a.ID, true).Dependency != first.Dependency || attr(b.ID, true).Dependency != second.Dependency {
		t.Fatal("未变化依赖未复用")
	}
	// 重复扫描只更新观察时间/扫描号，内容与实际依赖未变。
	_, err = s.ScanRegistered(ctx, scan.StorageID, false)
	check(t, err)
	if attr(a.ID, true).Dependency != first.Dependency || attr(b.ID, true).Dependency != second.Dependency {
		t.Fatal("重复扫描导致无关失效")
	}
	check(t, s.SetMetadataFields(ctx, "release", r.ID, MetadataFields{Genres: []string{"Jazz"}}))
	changed := attr(a.ID, false)
	if changed.Dependency == first.Dependency || attr(b.ID, true).Dependency != second.Dependency {
		t.Fatal("父级变化未精准失效")
	}
	_, err = s.SetCover(ctx, "track", b.ID, CoverRequest{Mode: "cleared"})
	check(t, err)
	coverChanged := attr(b.ID, false)
	if coverChanged.Dependency == second.Dependency || coverChanged.Layout.Size >= second.Layout.Size || attr(a.ID, true).Dependency != changed.Dependency {
		t.Fatal("独立封面变化影响其他曲目或大小不符")
	}
	check(t, s.Close())
	s, err = Open(ctx, data)
	check(t, err)
	if attr(a.ID, true).Dependency != changed.Dependency || attr(b.ID, true).Dependency != coverChanged.Dependency {
		t.Fatal("重启后未复用精确持久属性")
	}
	_, err = s.db.ExecContext(ctx, "DELETE FROM virtual_track_attribute WHERE track_id=?", a.ID)
	check(t, err)
	if attr(a.ID, false).Dependency != changed.Dependency {
		t.Fatal("属性丢失不能重建")
	}
	// 不可变快照共享图片、固定旧新打开和精确派生属性。
	_, err = s.SetCover(ctx, "track", b.ID, CoverRequest{Mode: "default"})
	check(t, err)
	snap, err := s.PrepareVirtualSnapshot(ctx, []int64{r.ID})
	check(t, err)
	check(t, snap.Validate(ctx))
	assertCachedPlans := func() {
		t.Helper()
		tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
		check(t, err)
		defer tx.Rollback()
		var parents effectiveParents
		for _, id := range []int64{a.ID, b.ID, a.ID} {
			want, err := readVirtualTrackPlan(ctx, tx, id)
			check(t, err)
			got, err := readVirtualTrackPlanWithParents(ctx, tx, id, &parents)
			check(t, err)
			if !reflect.DeepEqual(got, want) {
				t.Fatal("事务内父级复用改变完整曲目计划")
			}
		}
		check(t, tx.Commit())
	}
	assertCachedPlans()
	assertBatchPlans := func() {
		t.Helper()
		ids := []int64{a.ID, b.ID, a.ID}
		plans, err := s.virtualPlanBatch(ctx, ids)
		check(t, err)
		if len(plans) != len(ids) {
			t.Fatal("计划批次长度不符")
		}
		for i, id := range ids {
			want, err := s.virtualPlan(ctx, id)
			check(t, err)
			check(t, plans[i].err)
			if !reflect.DeepEqual(plans[i].plan, want) {
				t.Fatal("批量计划改变完整单轨计划")
			}
		}
	}
	assertBatchPlans()
	if _, err := s.virtualPlanBatch(ctx, make([]int64, virtualPlanBatchSize+1)); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("未拒绝超限计划批次", err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.virtualPlanBatch(canceled, []int64{a.ID}); !errors.Is(err, context.Canceled) {
		t.Fatal("取消未停止批量计划", err)
	}
	if snap.Stats().Tracks != 2 || snap.Stats().Ready != 2 || snap.Stats().Reused != 1 || snap.Stats().Recomputed != 1 {
		t.Fatal("快照计数或复用不符", snap.Stats())
	}
	filesInView := snap.Files()
	if len(filesInView) != 2 || filesInView[0].Path == filesInView[1].Path {
		t.Fatal("同名曲目路径冲突", filesInView)
	}
	paths := make(map[int64]string)
	for _, f := range filesInView {
		paths[f.TrackID] = f.Path
	}
	filesInView[0].Path = "mutated"
	if _, ok := snap.Lookup("mutated"); ok {
		t.Fatal("外部修改污染快照索引")
	}
	firstHandle, err := snap.Open(ctx, paths[a.ID])
	check(t, err)
	secondHandle, err := snap.Open(ctx, paths[b.ID])
	check(t, err)
	resource := snap.ResourceStats()
	if resource.ActiveHandles != 2 || resource.ImageCount != 1 || resource.ImageBytes <= 0 || resource.HeaderBytes != firstHandle.HeaderSize()+secondHandle.HeaderSize()-2*resource.ImageBytes {
		t.Fatal("共享图片或资源记账不符", resource)
	}
	check(t, firstHandle.Close())
	check(t, secondHandle.Close())
	if snap.ResourceStats().ActiveHandles != 0 || snap.ResourceStats().HeaderBytes != 0 {
		t.Fatal("关闭未释放资源", snap.ResourceStats())
	}
	snap.resources.maxHandles = 1
	firstHandle, err = snap.Open(ctx, paths[a.ID])
	check(t, err)
	if _, err = snap.Open(ctx, paths[b.ID]); !errors.Is(err, ErrVirtualResourceLimit) {
		t.Fatal("句柄预算未限制", err)
	}
	check(t, firstHandle.Close())
	secondHandle, err = snap.Open(ctx, paths[b.ID])
	check(t, err)
	check(t, secondHandle.Close())
	snap.resources.maxHandles = virtualHandleBudget
	check(t, s.SetMetadataFields(ctx, "release", r.ID, MetadataFields{Genres: []string{"Next Genre"}}))
	assertCachedPlans()
	assertBatchPlans()
	if err = snap.Validate(ctx); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("过期快照仍允许发布", err)
	}
	newSnap, err := s.PrepareVirtualSnapshot(ctx, []int64{r.ID})
	check(t, err)
	if newSnap.ID() == snap.ID() || newSnap.Stats().Reused != 1 || newSnap.Stats().Recomputed != 1 {
		t.Fatal("新快照局部失效不符", newSnap.Stats())
	}
	// 管理编辑后新打开旧快照也保持原字节；不是仅已有句柄保持旧值。
	firstHandle, err = snap.Open(ctx, paths[a.ID])
	check(t, err)
	m, err := flac.Parse(firstHandle, firstHandle.Size())
	check(t, err)
	check(t, firstHandle.Close())
	if !containsTag(m.Comments, "GENRE=Jazz") || containsTag(m.Comments, "GENRE=Next Genre") {
		t.Fatal("旧快照新打开受污染")
	}
	firstHandle, err = newSnap.Open(ctx, paths[a.ID])
	check(t, err)
	m, err = flac.Parse(firstHandle, firstHandle.Size())
	check(t, err)
	check(t, firstHandle.Close())
	if !containsTag(m.Comments, "GENRE=Next Genre") {
		t.Fatal("新快照未发布新值")
	}
	if _, err = snap.Open(ctx, "../track.flac"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("快照接受任意路径", err)
	}
	// 配置与命名只在独立 Store 启动时改变，旧快照仍冻结原路径。
	number := int64(7)
	track, err := s.ReleaseTrack(ctx, a.ID)
	check(t, err)
	track.Number = &number
	check(t, s.UpdateReleaseTrack(ctx, track))
	numbered, err := s.PrepareVirtualSnapshot(ctx, []int64{r.ID})
	check(t, err)
	config := DefaultVirtualConfig()
	config.Naming, config.MaxHandles, config.Builders = "title-only", 1, 1
	config.ImageMiB, config.HeaderMiB = 8, 1
	configured, err := OpenConfigured(ctx, data, config)
	check(t, err)
	defer configured.Close()
	alternate, err := configured.PrepareVirtualSnapshot(ctx, []int64{r.ID})
	check(t, err)
	var beforePath, afterPath string
	for _, f := range numbered.Files() {
		if f.TrackID == a.ID {
			beforePath = f.Path
		}
	}
	for _, f := range alternate.Files() {
		if f.TrackID == a.ID {
			afterPath = f.Path
		}
	}
	if !strings.Contains(beforePath, "/07 - ") || strings.Contains(afterPath, "/07 - ") || beforePath == afterPath || numbered.ID() == alternate.ID() {
		t.Fatal("命名配置未独立冻结", beforePath, afterPath)
	}
	if alternate.resources.maxHandles != 1 || alternate.resources.maxImages != 8<<20 || alternate.resources.maxHeaders != 1<<20 || cap(alternate.resources.builders) != 1 {
		t.Fatal("配置预算未应用")
	}
	held, err := alternate.Open(ctx, afterPath)
	check(t, err)
	if _, err = alternate.Open(ctx, afterPath); !errors.Is(err, ErrVirtualResourceLimit) {
		t.Fatal("配置句柄预算未执行", err)
	}
	check(t, held.Close())
	if alternate.ResourceStats().ActiveHandles != 0 || alternate.ResourceStats().HeaderBytes != 0 {
		t.Fatal("配置会话关闭后未释放")
	}
	unlinked, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID})
	check(t, err)
	if err = numbered.Validate(ctx); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("新增对象未使快照过期", err)
	}
	withIssue, err := s.PrepareVirtualSnapshot(ctx, []int64{r.ID})
	check(t, err)
	issues := withIssue.Issues()
	if len(issues) != 1 || issues[0].TrackID != unlinked.ID || issues[0].Reason != "missing_asset_link" || withIssue.Stats().Ready != 2 {
		t.Fatal("无来源音轨未明确列出", issues)
	}
	check(t, os.WriteFile(path, append(original, 7), 0600))
	if _, err = snap.Open(ctx, paths[a.ID]); !errors.Is(err, ErrVirtualSourceUnavailable) {
		t.Fatal("旧快照新打开变化源", err)
	}
	if _, err = s.VirtualTrackAttributes(ctx, a.ID); !errors.Is(err, ErrVirtualSourceUnavailable) && !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("缓存命中时接受实际源变化", err)
	}
}

func containsTag(tags []string, want string) bool {
	for _, tag := range tags {
		if tag == want {
			return true
		}
	}
	return false
}

func TestVirtualPathComponents(t *testing.T) {
	if got := virtualName("  ../A:B\\C?*  ", "Release"); got != "_A_B_C__" {
		t.Fatal("非法路径字符处理", got)
	}
	if got := virtualName(" ... ", "Track"); got != "Track" {
		t.Fatal("空组件回退", got)
	}
}

func TestVirtualPathWindowsDeviceNames(t *testing.T) {
	for _, v := range []struct {
		name string
		want string
	}{
		{"NUL.demo [r1]", "_NUL.demo [r1]"},
		{"con.txt [t2].flac", "_con.txt [t2].flac"},
		{"AUX.tar.gz [r3]", "_AUX.tar.gz [r3]"},
		{"PRN .demo [r4]", "_PRN .demo [r4]"},
		{"COM1.demo [r5]", "_COM1.demo [r5]"},
		{"lpt9.demo [r6]", "_lpt9.demo [r6]"},
		{"COM¹.demo [r7]", "_COM¹.demo [r7]"},
		{"LPT².demo [r8]", "_LPT².demo [r8]"},
		{"COM³.demo [r9]", "_COM³.demo [r9]"},
		{"CON [r1]", "CON [r1]"},
		{"07 - CON.demo [t3].flac", "07 - CON.demo [t3].flac"},
		{"COM10.demo [r1]", "COM10.demo [r1]"},
		{"ordinary.album [r1]", "ordinary.album [r1]"},
	} {
		if got := portableVirtualComponent(v.name); got != v.want {
			t.Errorf("虚拟组件 %q: got %q, want %q", v.name, got, v.want)
		}
	}
	p := virtualTrackPlan{
		ref: VirtualTrackSource{TrackID: 3},
		metadata: EffectiveMetadata{Fields: []EffectiveField{
			{Field: "album_title", OwnerID: 1, Value: []byte(`"NUL.demo"`)},
			{Field: "disc_number", OwnerID: 2, Value: []byte("1")},
			{Field: "track_title", OwnerID: 3, Value: []byte(`"COM¹.song"`)},
			{Field: "track_number", OwnerID: 3, Value: []byte("7")},
		}},
	}
	for _, v := range []struct {
		naming string
		want   string
	}{
		{"title-only", "_NUL.demo [r1]/Disc 01 [d2]/_COM¹.song [t3].flac"},
		{"number-title", "_NUL.demo [r1]/Disc 01 [d2]/07 - COM¹.song [t3].flac"},
	} {
		got, err := virtualPath(p, v.naming)
		if err != nil || got != v.want {
			t.Fatalf("命名模式 %s: got %q, want %q, err=%v", v.naming, got, v.want, err)
		}
	}
}

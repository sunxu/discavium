package archive

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/sunxu/discavium/internal/musicbrainz"
)

func TestCollectionScopeDateAndType(t *testing.T) {
	today := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	for date, want := range map[string]string{"": "unknown", "2026": "unknown", "2027": "future", "2025": "released", "2026-12": "unknown", "2026-11": "released", "2026-12-16": "released", "2026-12-17": "future", "2026-02-29": "unknown", "2026-13": "unknown"} {
		if got := datePosition(date, today); got != want {
			t.Fatal(date, got, want)
		}
	}
	album := "Album"
	for _, test := range []struct {
		types []string
		want  string
	}{{[]string{}, "studio"}, {nil, ""}, {[]string{"Live"}, "live"}, {[]string{"Compilation"}, "compilation"}, {[]string{"Soundtrack"}, "other"}, {[]string{"Live", "Compilation"}, ""}, {[]string{"New Unknown Type"}, ""}} {
		if got := catalogScopeType(musicbrainz.CatalogReleaseGroup{ReleaseGroup: musicbrainz.ReleaseGroup{PrimaryType: &album, SecondaryTypes: test.types}}); got != test.want {
			t.Fatal(test, got)
		}
	}
}

func TestCollectionScopeFrozenSharedImpact(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	s, err := Open(ctx, dir)
	check(t, err)
	defer func() { s.Close() }()
	created, err := s.CreateCollectionScopeProfile(ctx, "第二配置", []string{"studio"})
	check(t, err)
	now := time.Now().UTC().Format(time.RFC3339Nano)
	populate := func(id, name string, profileID int64, groups []musicbrainz.CatalogReleaseGroup) int64 {
		a := musicbrainz.SourceResult[musicbrainz.CatalogArtist]{Value: musicbrainz.CatalogArtist{ID: id, Name: name}, FetchedAt: now}
		p, e := s.PreviewCatalogArtist(ctx, a)
		check(t, e)
		v, e := s.ConfirmCatalogArtist(ctx, a, ConfirmCatalogArtistRequest{MBID: id, EvidenceKey: p.EvidenceKey, ProfileID: profileID, DynamicEnabled: true})
		check(t, e)
		d := musicbrainz.SourceResult[musicbrainz.ArtistDirectory]{Value: musicbrainz.ArtistDirectory{ArtistID: id, Groups: groups}, FetchedAt: now}
		draft, e := s.PreviewArtistDirectory(ctx, v.Artist.ID, d)
		check(t, e)
		check(t, s.ConfirmArtistDirectory(ctx, v.Artist.ID, d, draft.EvidenceKey))
		return v.Artist.ID
	}
	aID, bID := "11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222"
	album, ep, date := "Album", "EP", "2020"
	credits := []musicbrainz.Credit{{Artist: musicbrainz.Artist{ID: aID, Name: "同名"}}, {Artist: musicbrainz.Artist{ID: bID, Name: "同名"}}}
	group := func(id, title, typ string, official bool) musicbrainz.CatalogReleaseGroup {
		return musicbrainz.CatalogReleaseGroup{ReleaseGroup: musicbrainz.ReleaseGroup{ID: id, Title: title, PrimaryType: &typ, SecondaryTypes: []string{}}, ArtistCredit: credits, FirstReleaseDate: &date, OfficialEvidence: official}
	}
	common := group("33333333-3333-4333-8333-333333333333", "共同正式专辑", album, true)
	first := populate(aID, "同名", 1, []musicbrainz.CatalogReleaseGroup{common, group("44444444-4444-4444-8444-444444444444", "EP", ep, true), group("55555555-5555-4555-8555-555555555555", "正式性未知", album, false)})
	second := populate(bID, "同名", created.ID, []musicbrainz.CatalogReleaseGroup{common})
	local, err := s.CreateLocalManagedArtist(ctx, LocalManagedArtistRequest{Name: "无目录", ProfileID: 1})
	check(t, err)
	var epoch int64
	check(t, s.db.QueryRowContext(ctx, "SELECT generation FROM virtual_projection_epoch").Scan(&epoch))
	newTypes := []string{"ep"}
	change := CollectionScopeChange{Mode: "edit_profile", ProfileID: 1, Name: "EP范围", Types: &newTypes}
	p, err := s.PreviewCollectionScopeChange(ctx, change)
	check(t, err)
	if len(p.Artists) != 2 || p.UnknownDirectories != 1 || p.Artists[0].ArtistID != first || *p.Artists[0].BeforeReleased != 1 || *p.Artists[0].AfterReleased != 1 || p.Artists[0].BeforeUnknown != 1 || p.AddedSources != 1 || p.RemovedSources != 1 || p.AddedTargets != 1 || p.RemovedTargets != 0 || p.Artists[1].ArtistID != local.ID || p.Artists[1].BeforeReleased != nil {
		t.Fatalf("共享影响不符: %+v", p)
	}
	// 预览没有写入；新增引用导致冻结对象集合变化，拒绝旧预览。
	original, err := s.ArtistManagement(ctx, first)
	check(t, err)
	if original.ProfileName != "正式录音室专辑" {
		t.Fatal(original)
	}
	late, err := s.CreateLocalManagedArtist(ctx, LocalManagedArtistRequest{Name: "后加入", ProfileID: 1})
	check(t, err)
	if _, err = s.ConfirmCollectionScopeChange(ctx, change, p.EvidenceKey, "scope-stale-fixed-key"); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("旧预览错误纳入新对象", err)
	}
	p, err = s.PreviewCollectionScopeChange(ctx, change)
	check(t, err)
	out, err := s.ConfirmCollectionScopeChange(ctx, change, p.EvidenceKey, "scope-edit-fixed-key")
	check(t, err)
	if len(out.Artists) != 3 {
		t.Fatal(out)
	}
	repeat, err := s.ConfirmCollectionScopeChange(ctx, change, p.EvidenceKey, "scope-edit-fixed-key")
	check(t, err)
	if repeat.EvidenceKey != out.EvidenceKey {
		t.Fatal(repeat)
	}
	for _, id := range []int64{first, local.ID, late.ID} {
		a, e := s.ArtistManagement(ctx, id)
		check(t, e)
		if a.ProfileName != "EP范围" {
			t.Fatal(a)
		}
	}
	b, err := s.ArtistManagement(ctx, second)
	check(t, err)
	if b.ProfileID != created.ID || b.ProfileName != "第二配置" {
		t.Fatal(b)
	}
	// 暂停者仍保存配置和动态设置；引用切换不恢复来源。
	on := true
	apply := func(c CollectionScopeChange, n int) CollectionScopePreview {
		p, e := s.PreviewCollectionScopeChange(ctx, c)
		check(t, e)
		p, e = s.ConfirmCollectionScopeChange(ctx, c, p.EvidenceKey, fmt.Sprintf("scope-fixed-key-%d", n))
		check(t, e)
		return p
	}
	pause := apply(CollectionScopeChange{Mode: "set_paused", ArtistIDs: []int64{first}, Enabled: &on}, 1)
	if pause.RemovedSources != 1 || pause.RemovedTargets != 1 {
		t.Fatal(pause)
	}
	switchScope := apply(CollectionScopeChange{Mode: "switch_profile", ProfileID: created.ID, ArtistIDs: []int64{first}}, 2)
	if switchScope.AddedSources != 0 || switchScope.Artists[0].AfterPaused != true {
		t.Fatal(switchScope)
	}
	off := false
	resume := apply(CollectionScopeChange{Mode: "set_paused", ArtistIDs: []int64{first}, Enabled: &off}, 3)
	if resume.AddedSources != 1 || resume.AddedTargets != 0 {
		t.Fatal(resume)
	}
	pg, err := s.ArtistDirectory(ctx, first, 0, 100)
	check(t, err)
	var gid int64
	for _, g := range pg.Items {
		if g.Source.ID == common.ID {
			gid = g.GroupID
		}
	}
	excluded := apply(CollectionScopeChange{Mode: "set_exception", ArtistIDs: []int64{first}, GroupID: gid, Enabled: &on}, 4)
	if excluded.RemovedSources != 1 || excluded.RemovedTargets != 0 {
		t.Fatal(excluded)
	}
	var end int64
	check(t, s.db.QueryRowContext(ctx, "SELECT generation FROM virtual_projection_epoch").Scan(&end))
	if epoch != end {
		t.Fatal("收藏意愿影响投影", epoch, end)
	}
	check(t, s.Close())
	s, err = Open(ctx, dir)
	check(t, err)
	a, err := s.ArtistManagement(ctx, first)
	check(t, err)
	if a.ProfileID != created.ID || a.Paused || !a.DynamicEnabled {
		t.Fatal(a)
	}
	t.Log("V090_SCOPE_SHARED_IMPACT_PASS stale=true same_name=true unknown=true dedup=true pause=true exception=true replay=true reopen=true projection_neutral=true")
}

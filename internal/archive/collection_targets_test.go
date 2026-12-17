package archive

import (
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/sunxu/discavium/internal/musicbrainz"
)

func TestCollectionManualTargetsFrozen(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	s, e := Open(ctx, dir)
	check(t, e)
	defer func() { s.Close() }()
	now := time.Now().UTC().Format(time.RFC3339Nano)
	album, date := "Album", "2020"
	group := musicbrainz.CatalogReleaseGroup{ReleaseGroup: musicbrainz.ReleaseGroup{ID: "33333333-3333-4333-8333-333333333333", Title: "共同作品", PrimaryType: &album, SecondaryTypes: []string{}}, FirstReleaseDate: &date, OfficialEvidence: true}
	ids := []int64{}
	for i, mbid := range []string{"11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222"} {
		group.ArtistCredit = append(group.ArtistCredit, musicbrainz.Credit{Artist: musicbrainz.Artist{ID: mbid, Name: "同名"}})
		src := musicbrainz.SourceResult[musicbrainz.CatalogArtist]{Value: musicbrainz.CatalogArtist{ID: mbid, Name: "同名"}, FetchedAt: now}
		p, e := s.PreviewCatalogArtist(ctx, src)
		check(t, e)
		a, e := s.ConfirmCatalogArtist(ctx, src, ConfirmCatalogArtistRequest{MBID: mbid, EvidenceKey: p.EvidenceKey, ProfileID: 1, DynamicEnabled: true})
		check(t, e)
		ids = append(ids, a.Artist.ID)
		srcd := musicbrainz.SourceResult[musicbrainz.ArtistDirectory]{Value: musicbrainz.ArtistDirectory{ArtistID: mbid, Groups: []musicbrainz.CatalogReleaseGroup{group}}, FetchedAt: now}
		p2, e := s.PreviewArtistDirectory(ctx, ids[i], srcd)
		check(t, e)
		check(t, s.ConfirmArtistDirectory(ctx, ids[i], srcd, p2.EvidenceKey))
	}
	dp, e := s.ArtistDirectory(ctx, ids[0], 0, 20)
	check(t, e)
	gid := dp.Items[0].GroupID
	gkey := fmt.Sprintf("g:%d", gid)
	edition := "版本 A"
	r, e := s.CreateRelease(ctx, Release{Title: "共同作品", GroupID: &gid, Edition: &edition, Date: &date})
	check(t, e)
	rkey := fmt.Sprintf("r:%d", r.ID)
	var epoch int64
	check(t, s.db.QueryRowContext(ctx, "SELECT generation FROM virtual_projection_epoch").Scan(&epoch))
	work, e := s.ArtistWorkspace(ctx, ids[0], "not_held", "", 0, 20)
	check(t, e)
	if work.Denominator == nil || *work.Denominator != 1 || work.Counts["not_held"] != 1 || work.Counts["pending"] != 1 || work.Total != 1 || work.Items[0].Key != gkey {
		t.Fatal(work)
	}
	inside, e := s.FilteredArtistWorkspace(ctx, ids[0], ArtistWorkspaceFilter{State: "not_held", Scope: "inside", Type: "studio", Sort: "date_desc", Query: "共同"}, 0, 1)
	check(t, e)
	if inside.Total != 1 || len(inside.Items) != 1 || inside.Items[0].Key != gkey || !reflect.DeepEqual(work.Counts, inside.Counts) || *work.Denominator != *inside.Denominator {
		t.Fatal(inside)
	}
	outside, e := s.FilteredArtistWorkspace(ctx, ids[0], ArtistWorkspaceFilter{Scope: "outside", Type: "studio", Sort: "date_asc"}, 0, 1)
	check(t, e)
	if outside.Total != 0 || !reflect.DeepEqual(outside.Counts, work.Counts) || *outside.Denominator != *work.Denominator {
		t.Fatal(outside)
	}
	if _, e = s.FilteredArtistWorkspace(ctx, ids[0], ArtistWorkspaceFilter{Sort: "invalid"}, 0, 1); !errors.Is(e, ErrInvalidReleaseData) {
		t.Fatal(e)
	}
	unknown, e := s.CreateLocalManagedArtist(ctx, LocalManagedArtistRequest{Name: "未知目录", ProfileID: 1})
	check(t, e)
	work, e = s.ArtistWorkspace(ctx, unknown.ID, "all", "", 0, 20)
	check(t, e)
	if work.Known || work.Denominator != nil || work.Total != 0 {
		t.Fatal(work)
	}
	management, e := s.ManagedArtistList(ctx, "", "pending", "pending", 0, 1)
	check(t, e)
	if len(management) != 1 || management[0].ID != ids[0] || management[0].Denominator == nil || *management[0].Denominator != 1 || management[0].Counts["pending"] != 1 || !management[0].HasGoal {
		t.Fatal(management)
	}
	second, e := s.ManagedArtistList(ctx, "", "pending", "pending", management[0].ID, 1)
	check(t, e)
	if len(second) != 1 || second[0].ID != ids[1] {
		t.Fatal(second)
	}
	onlyUnknown, e := s.ManagedArtistList(ctx, "", "not_updated", "name", 0, 20)
	check(t, e)
	if len(onlyUnknown) != 1 || onlyUnknown[0].ID != unknown.ID || onlyUnknown[0].HasGoal || onlyUnknown[0].Denominator != nil {
		t.Fatal(onlyUnknown)
	}
	list, e := s.CollectionTargets(ctx, "pending", "", 0, 0, 20)
	check(t, e)
	if list.Total != 1 || len(list.Items[0].DynamicSources) != 2 || list.Items[0].Status != "wanted" {
		t.Fatal(list)
	}
	yes, no := true, false
	add := ManualTargetChange{Keys: []string{gkey, "g:999999"}, Enable: &yes}
	p, e := s.PreviewManualTargets(ctx, add)
	check(t, e)
	if p.Items[0].Disposition != "add" || p.Items[1].Disposition != "not_applicable" {
		t.Fatal(p)
	}
	v, e := s.CollectionTarget(ctx, gkey)
	check(t, e)
	if v.Manual {
		t.Fatal("preview mutated")
	}
	result, e := s.ConfirmManualTargets(ctx, add, p.EvidenceKey, "manual-collection-add-key")
	check(t, e)
	replay, e := s.ConfirmManualTargets(ctx, add, p.EvidenceKey, "manual-collection-add-key")
	check(t, e)
	if !reflect.DeepEqual(result, replay) {
		t.Fatal(replay, result)
	}
	p, e = s.PreviewManualTargets(ctx, ManualTargetChange{Keys: []string{rkey}, Enable: &yes})
	check(t, e)
	_, e = s.ConfirmManualTargets(ctx, p.Change, p.EvidenceKey, "manual-specified-version")
	check(t, e)
	list, e = s.CollectionTargets(ctx, "all", "", 0, 0, 20)
	check(t, e)
	if list.Total != 2 {
		t.Fatal(list)
	}
	remove := ManualTargetChange{Keys: []string{gkey, rkey}, Enable: &no}
	p, e = s.PreviewManualTargets(ctx, remove)
	check(t, e)
	scope := CollectionScopeChange{Mode: "set_dynamic", ArtistIDs: []int64{ids[0]}, Enabled: &no}
	sp, e := s.PreviewCollectionScopeChange(ctx, scope)
	check(t, e)
	_, e = s.ConfirmCollectionScopeChange(ctx, scope, sp.EvidenceKey, "manual-other-source-change")
	check(t, e)
	if _, e = s.ConfirmManualTargets(ctx, remove, p.EvidenceKey, "manual-stale-remove-key"); !errors.Is(e, ErrReleaseConflict) {
		t.Fatal("stale preview accepted", e)
	}
	p, e = s.PreviewManualTargets(ctx, remove)
	check(t, e)
	_, e = s.ConfirmManualTargets(ctx, remove, p.EvidenceKey, "manual-remove-fixed-key")
	check(t, e)
	v, e = s.CollectionTarget(ctx, gkey)
	check(t, e)
	if v.Manual || len(v.DynamicSources) != 1 || v.DynamicSources[0].ArtistID != ids[1] || v.Status != "wanted" {
		t.Fatal(v)
	}
	v, e = s.CollectionTarget(ctx, rkey)
	check(t, e)
	if v.Status != "cancelled" || v.Manual || v.Edition == nil || *v.Edition != edition {
		t.Fatal(v)
	}
	list, e = s.CollectionTargets(ctx, "pending", "", 0, 0, 1)
	check(t, e)
	if list.Total != 1 || list.Items[0].Key != gkey {
		t.Fatal(list)
	}
	hist, e := s.CollectionTargetHistory(ctx, gkey)
	check(t, e)
	if len(hist) != 5 || hist[0].Active {
		t.Fatal(hist)
	}
	var after int64
	check(t, s.db.QueryRowContext(ctx, "SELECT generation FROM virtual_projection_epoch").Scan(&after))
	if after != epoch {
		t.Fatal("愿望改变投影代次", epoch, after)
	}
	check(t, s.Close())
	s, e = Open(ctx, dir)
	check(t, e)
	v, e = s.CollectionTarget(ctx, gkey)
	check(t, e)
	if len(v.DynamicSources) != 1 || v.Manual {
		t.Fatal(v)
	}
}

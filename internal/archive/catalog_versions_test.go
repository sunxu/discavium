package archive

import (
	"errors"
	"fmt"
	"testing"

	"github.com/sunxu/discavium/internal/musicbrainz"
)

func TestCatalogVersionImportIdentityAndIntent(t *testing.T) {
	ctx := t.Context()
	s, e := Open(ctx, t.TempDir())
	check(t, e)
	defer s.Close()
	const aid = "11111111-1111-4111-8111-111111111111"
	const gid = "22222222-2222-4222-8222-222222222222"
	const rid = "33333333-3333-4333-8333-333333333333"
	const now = "2026-12-16T01:00:00Z"
	artist := musicbrainz.SourceResult[musicbrainz.CatalogArtist]{Value: musicbrainz.CatalogArtist{ID: aid, Name: "艺术家"}, FetchedAt: now}
	ap, e := s.PreviewCatalogArtist(ctx, artist)
	check(t, e)
	a, e := s.ConfirmCatalogArtist(ctx, artist, ConfirmCatalogArtistRequest{MBID: aid, EvidenceKey: ap.EvidenceKey, ProfileID: 1, DynamicEnabled: true})
	check(t, e)
	credits := []musicbrainz.Credit{{Name: mbTestPtr("艺术家"), JoinPhrase: mbTestPtr(""), Artist: musicbrainz.Artist{ID: aid, Name: "艺术家"}}}
	g := musicbrainz.ReleaseGroup{ID: gid, Title: "同名专辑", PrimaryType: mbTestPtr("Album"), SecondaryTypes: []string{}}
	directory := musicbrainz.SourceResult[musicbrainz.ArtistDirectory]{Value: musicbrainz.ArtistDirectory{ArtistID: aid, Groups: []musicbrainz.CatalogReleaseGroup{{ReleaseGroup: g, ArtistCredit: credits, FirstReleaseDate: mbTestPtr("2020"), OfficialEvidence: true}}}, FetchedAt: now}
	dp, e := s.PreviewArtistDirectory(ctx, a.Artist.ID, directory)
	check(t, e)
	check(t, s.ConfirmArtistDirectory(ctx, a.Artist.ID, directory, dp.EvidenceKey))
	page, e := s.ArtistDirectory(ctx, a.Artist.ID, 0, 20)
	check(t, e)
	groupID := page.Items[0].GroupID
	ident, e := s.GroupCatalogIdentity(ctx, groupID)
	check(t, e)
	if ident.MBID != gid || ident.State != "confirmed" {
		t.Fatal(ident)
	}
	other, e := s.CreateReleaseGroup(ctx, ReleaseGroup{Title: g.Title})
	check(t, e)
	source := musicbrainz.Release{ID: rid, Title: "数字版", ReleaseGroup: &g, Date: mbTestPtr("2025"), Country: mbTestPtr("JP"), ArtistCredit: credits, Media: []musicbrainz.Medium{{Position: mbTestPtr(1), Format: mbTestPtr("Digital Media"), TrackCount: mbTestPtr(1), Tracks: []musicbrainz.Track{{ID: "44444444-4444-4444-8444-444444444444", Position: mbTestPtr(1), Number: mbTestPtr("1"), Title: mbTestPtr("曲目"), Recording: &musicbrainz.Recording{ID: "55555555-5555-4555-8555-555555555555", Title: "曲目"}}}}}}
	snap := musicbrainz.SourceResult[musicbrainz.Release]{Value: source, FetchedAt: now}
	search := musicbrainz.SourceResult[musicbrainz.SearchResult]{Value: musicbrainz.SearchResult{Count: mbTestPtr(1), Offset: mbTestPtr(0), Releases: []musicbrainz.SearchRelease{{Release: source}}}, FetchedAt: now}
	versions, e := s.CatalogVersions(ctx, groupID, gid, search)
	check(t, e)
	if versions.Count != 1 || versions.Items[0].LocalReleaseID != nil {
		t.Fatal(versions)
	}
	p, e := s.PreviewCatalogVersion(ctx, groupID, snap)
	check(t, e)
	if _, e = s.PreviewCatalogVersion(ctx, other.ID, snap); !errors.Is(e, ErrReleaseConflict) {
		t.Fatal(e)
	}
	vFields := []string{"release_date", "region", "medium"}
	input := ReviewedMusicBrainzImport{RequestKey: "catalog-version-review-key", ReleaseMBID: rid, EvidenceKey: p.Import.EvidenceKey, ExpectedGroupID: other.ID, EditionFields: &vFields}
	if _, e = s.ConfirmMusicBrainzImport(ctx, input, &snap); !errors.Is(e, ErrReleaseConflict) {
		t.Fatal("wrong group", e)
	}
	input.ExpectedGroupID = groupID
	receipt, e := s.ConfirmMusicBrainzImport(ctx, input, &snap)
	check(t, e)
	if receipt.Release.GroupID == nil || *receipt.Release.GroupID != groupID || receipt.EditionDetails == nil || *receipt.EditionDetails.Medium != "Digital Media" || *receipt.EditionDetails.Region != "JP" {
		t.Fatal(receipt)
	}
	again, e := s.ConfirmMusicBrainzImport(ctx, input, nil)
	check(t, e)
	if again.Release.ID != receipt.Release.ID {
		t.Fatal(again)
	}
	versions, e = s.CatalogVersions(ctx, groupID, gid, search)
	check(t, e)
	if versions.Items[0].LocalReleaseID == nil || *versions.Items[0].LocalReleaseID != receipt.Release.ID {
		t.Fatal(versions)
	}
	state, e := s.CollectionTarget(ctx, fmt.Sprintf("r:%d", receipt.Release.ID))
	check(t, e)
	if state.Manual || state.CollectionState != "not_held" || len(state.DynamicSources) != 0 {
		t.Fatal(state)
	}
	group, e := s.CollectionTarget(ctx, fmt.Sprintf("g:%d", groupID))
	check(t, e)
	if group.Manual || len(group.DynamicSources) != 1 || group.CollectionState != "not_held" {
		t.Fatal(group)
	}
}

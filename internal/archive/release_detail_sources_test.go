package archive

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReleaseDetailSourcePage(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	for _, name := range []string{"a.flac", "b.flac"} {
		check(t, os.WriteFile(filepath.Join(root, name), tagFixture(t, []string{"TITLE=" + name}), 0600))
	}
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	scan, err := s.Scan(ctx, root, false)
	check(t, err)
	files, err := s.List(ctx, 0, 10)
	check(t, err)
	if len(files) != 2 {
		t.Fatal(files)
	}
	release, err := s.CreateRelease(ctx, Release{Title: "Detail source"})
	check(t, err)
	disc, err := s.CreateDisc(ctx, Disc{ReleaseID: release.ID})
	check(t, err)
	track, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: disc.ID})
	check(t, err)
	var ids, links []int64
	for i, f := range files {
		g, err := s.CreateGroup(ctx, "同名档案")
		check(t, err)
		ids = append(ids, g.ID)
		check(t, s.AddMember(ctx, g.ID, f.OriginalFileID))
		ar, err := s.ConfirmArchiveRelease(ctx, g.ID, release.ID, "partial")
		check(t, err)
		links = append(links, ar)
		if i == 0 {
			zero := int64(0)
			_, err = s.SetArchiveCollection(ctx, g.ID, CollectionUpdate{SourceKind: "rip", CollectionState: "held", ExpectedRevision: &zero})
			check(t, err)
			m, err := s.Members(ctx, g.ID, 0, 10)
			check(t, err)
			_, err = s.ConfirmTrackAsset(ctx, track.ID, ar, m[0].ID, f.VersionID)
			check(t, err)
		}
	}
	assertSources := func(attention bool) {
		t.Helper()
		v, err := s.ReleaseDetailSourcePage(ctx, release.ID, 0, 10)
		check(t, err)
		if len(v) != 2 || v[0].ArchiveID != ids[0] || v[1].ArchiveID != ids[1] || v[0].ArchiveName != v[1].ArchiveName ||
			v[0].CollectionState != "held" || v[0].AssociatedTracks != 1 || v[0].CoveredTracks != 1 || v[0].AdditionalSource || v[0].NeedsObservation != attention ||
			v[1].CollectionState != "unknown" || v[1].AssociatedTracks != 0 || !v[1].AdditionalSource {
			t.Fatal(v)
		}
	}
	assertSources(false)
	p, err := s.ReleaseDetailSourcePage(ctx, release.ID, ids[0], 1)
	check(t, err)
	if len(p) != 1 || p[0].ArchiveID != ids[1] {
		t.Fatal(p)
	}
	locations, err := s.ReleaseDetailSourceLocations(ctx, links[0], 0, 10)
	check(t, err)
	if len(locations) != 1 || locations[0].VersionID != files[0].VersionID || locations[0].LocationID != files[0].ID {
		t.Fatal(locations)
	}
	none, err := s.ReleaseDetailSourceLocations(ctx, links[1], 0, 10)
	check(t, err)
	if len(none) != 0 {
		t.Fatal("未固定档案不能冒充固定来源", none)
	}
	check(t, os.Remove(filepath.Join(root, filepath.Base(files[0].Path))))
	_, err = s.ScanRegistered(ctx, scan.StorageID, false)
	check(t, err)
	assertSources(true)
	check(t, s.EndArchiveRelease(ctx, links[1]))
	p, err = s.ReleaseDetailSourcePage(ctx, release.ID, 0, 10)
	check(t, err)
	if len(p) != 1 || p[0].ArchiveID != ids[0] {
		t.Fatal(p)
	}
	t.Log("P301_DETAIL_SOURCE_PAGE_PASS same_name=true nonheld=true additional=true fixed_location=true observation_separate=true ended_excluded=true")
}

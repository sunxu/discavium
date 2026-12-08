package archive

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTrackEvidenceMultipleSources(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	for _, name := range []string{"a.flac", "b.flac"} {
		check(t, os.WriteFile(filepath.Join(root, name), tagFixture(t, []string{"TITLE=" + name}), 0600))
	}
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	_, err = s.Scan(ctx, root, false)
	check(t, err)
	files, err := s.List(ctx, 0, 10)
	check(t, err)
	if len(files) != 2 {
		t.Fatal(files)
	}
	r, err := s.CreateRelease(ctx, Release{Title: "multiple sources"})
	check(t, err)
	d, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID})
	check(t, err)
	track, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID})
	check(t, err)
	var links []int64
	for _, f := range files {
		g, err := s.CreateGroup(ctx, f.Path)
		check(t, err)
		check(t, s.AddMember(ctx, g.ID, f.OriginalFileID))
		members, err := s.Members(ctx, g.ID, 0, 10)
		check(t, err)
		ar, err := s.ConfirmArchiveRelease(ctx, g.ID, r.ID, "unknown")
		check(t, err)
		link, err := s.ConfirmTrackAsset(ctx, track.ID, ar, members[0].ID, f.VersionID)
		check(t, err)
		links = append(links, link)
	}
	assertDuration := func(state string) {
		t.Helper()
		epoch := readProjectionTestEpoch(t, s.db, r.ID)
		rows, err := s.DiscTrackEvidencePage(ctx, d.ID, 0, 1)
		check(t, err)
		if len(rows) != 1 || rows[0].SourceState != "registered_covered" || rows[0].DurationState != state {
			t.Fatal(rows)
		}
		if state == "ambiguous" && (rows[0].Samples != nil || rows[0].Rate != nil) || state == "fixed" && (rows[0].Samples == nil || rows[0].Rate == nil) {
			t.Fatal(rows)
		}
		if epoch != readProjectionTestEpoch(t, s.db, r.ID) {
			t.Fatal("时长读取改变投影代际")
		}
	}
	assertDuration("ambiguous")
	check(t, s.EndTrackAsset(ctx, links[1]))
	assertDuration("fixed")
	t.Log("V050_TRACK_DURATION_AMBIGUITY_PASS multiple_unknown=true explicit_end=true read_only=true")
}

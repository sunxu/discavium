package archive

import (
	"fmt"
	"testing"
)

func TestReleaseDetailOrderedPagesAndSearch(t *testing.T) {
	ctx := t.Context()
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	r, err := s.CreateRelease(ctx, Release{Title: "Release detail"})
	check(t, err)
	other, err := s.CreateRelease(ctx, Release{Title: "Release detail"})
	check(t, err)
	one, two := int64(1), int64(2)
	second, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID, Number: &two})
	check(t, err)
	first, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID, Number: &one})
	check(t, err)
	foreign, err := s.CreateDisc(ctx, Disc{ReleaseID: other.ID, Number: &one})
	check(t, err)
	unknown, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID})
	check(t, err)
	for i := int64(120); i >= 1; i-- {
		n := i
		title := fmt.Sprintf("Track %03d", i)
		_, err = s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: first.ID, Number: &n, Title: &title})
		check(t, err)
	}
	title := "Édith"
	_, err = s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: second.ID, Number: &one, Title: &title})
	check(t, err)
	_, err = s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: foreign.ID, Number: &one, Title: &title})
	check(t, err)
	summary, err := s.ReleaseDetailSummary(ctx, r.ID)
	check(t, err)
	if summary.DiscCount != 3 || summary.TrackCount != 121 || summary.UnassociatedTracks != 121 {
		t.Fatal(summary)
	}
	d, err := s.ReleaseDetailDiscPage(ctx, r.ID, 0, 1, "", false)
	check(t, err)
	if len(d) != 1 || d[0].ID != first.ID || d[0].TrackCount != 120 {
		t.Fatal(d)
	}
	d, err = s.ReleaseDetailDiscPage(ctx, r.ID, first.ID, 2, "", false)
	check(t, err)
	if len(d) != 2 || d[0].ID != second.ID || d[1].ID != unknown.ID {
		t.Fatal(d)
	}
	if _, err = s.ReleaseDetailDiscPage(ctx, r.ID, foreign.ID, 2, "", false); err == nil {
		t.Fatal("接受其他发行游标")
	}
	after := int64(0)
	want := int64(1)
	for page := 0; page < 3; page++ {
		v, err := s.DetailDiscTrackEvidencePage(ctx, first.ID, after, 50, "", false)
		check(t, err)
		expected := 50
		if page == 2 {
			expected = 20
		}
		if len(v) != expected {
			t.Fatal(len(v))
		}
		for _, track := range v {
			if track.Number == nil || *track.Number != want || track.SourceState != "unassociated" || track.DurationState != "unknown" {
				t.Fatal(track, want)
			}
			want++
			after = track.ID
		}
	}
	v, err := s.DetailDiscTrackEvidencePage(ctx, first.ID, 0, 50, "Track 115", true)
	check(t, err)
	if len(v) != 1 || *v[0].Number != 115 {
		t.Fatal(v)
	}
	d, err = s.ReleaseDetailDiscPage(ctx, r.ID, 0, 10, "E\u0301DITH", true)
	check(t, err)
	if len(d) != 1 || d[0].ID != second.ID || d[0].MatchedTracks != 1 {
		t.Fatal(d)
	}
	v, err = s.DiscTrackEvidencePage(ctx, first.ID, 0, 1)
	check(t, err)
	if len(v) != 1 || *v[0].Number != 120 {
		t.Fatal("旧游标行为改变", v)
	}
	t.Log("P301_DETAIL_ORDERED_QUERY_PASS tracks=121 disc_order=true track_order=true whole_release_search=true legacy=true")
}

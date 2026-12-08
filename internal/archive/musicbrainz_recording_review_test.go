package archive

import (
	"errors"
	"testing"

	"github.com/sunxu/discavium/internal/musicbrainz"
)

func TestMusicBrainzRecordingReview(t *testing.T) {
	ctx := t.Context()
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	r, err := s.CreateRelease(ctx, Release{Title: "Local edition"})
	check(t, err)
	d, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID, Number: mbTestPtr(int64(1))})
	check(t, err)
	a, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID, Number: mbTestPtr(int64(1)), Title: mbTestPtr("Track A")})
	check(t, err)
	b, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID, Number: mbTestPtr(int64(2)), Title: mbTestPtr("Track B")})
	check(t, err)
	recording := musicbrainz.Recording{ID: "33333333-3333-4333-8333-333333333333", Title: "Shared recording"}
	source := musicbrainz.SourceResult[musicbrainz.Release]{
		FetchedAt: "2026-01-01T00:00:00Z",
		Value: musicbrainz.Release{ID: "11111111-1111-4111-8111-111111111111", Title: "External edition",
			Media: []musicbrainz.Medium{{Position: mbTestPtr(1), TrackCount: mbTestPtr(2), Tracks: []musicbrainz.Track{
				{ID: "22222222-2222-4222-8222-222222222222", Position: mbTestPtr(1), Title: mbTestPtr("Source A"), Recording: &recording},
				{ID: "44444444-4444-4444-8444-444444444444", Position: mbTestPtr(2), Title: mbTestPtr("Source B"), Recording: &recording},
			}}}},
	}
	bp, err := s.PreviewMusicBrainzBinding(ctx, r.ID, source)
	check(t, err)
	bind, err := s.ConfirmMusicBrainzBinding(ctx, r.ID, ReviewedMusicBrainzBinding{RequestKey: "recording-review-bind", ReleaseMBID: source.Value.ID, Token: bp.Token}, &source)
	check(t, err)
	bp, err = s.PreviewMusicBrainzBoundTracks(ctx, r.ID, bind.ID, source)
	check(t, err)
	_, err = s.ConfirmMusicBrainzTrackMapping(ctx, r.ID, ReviewedMusicBrainzTrackMapping{
		RequestKey: "recording-review-map", ReleaseMBID: source.Value.ID, BindingID: bind.ID, Token: bp.Token,
		Pairs: []MusicBrainzTrackPair{{TrackID: a.ID, MBID: source.Value.Media[0].Tracks[0].ID}, {TrackID: b.ID, MBID: source.Value.Media[0].Tracks[1].ID}},
	}, &source)
	check(t, err)
	p, err := s.PreviewMusicBrainzRecordings(ctx, r.ID, source)
	check(t, err)
	if len(p.Candidates) != 2 || p.Candidates[0].TrackID == p.Candidates[1].TrackID || p.Candidates[0].TrackMBID == p.Candidates[1].TrackMBID {
		t.Fatal("重复收录被折叠", p)
	}
	for _, v := range p.Candidates {
		if v.State != "new_recording" || !v.Selectable || v.Source.ID != recording.ID || v.MappingIdentityID <= 0 {
			t.Fatal("新录音候选错误", v)
		}
	}
	for _, table := range []string{"recording", "track_recording_link", "track_asset_link", "archive_release_link"} {
		var count int
		check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&count))
		if count != 0 {
			t.Fatal("只读审核写入", table, count)
		}
	}
	manual, err := s.CreateRecording(ctx, Recording{Title: recording.Title})
	check(t, err)
	link, err := s.ConfirmTrackRecording(ctx, a.ID, manual.ID, 1)
	check(t, err)
	next, err := s.PreviewMusicBrainzRecordings(ctx, r.ID, source)
	check(t, err)
	if next.Token == p.Token || next.Candidates[0].State != "local_recording_conflict" || next.Candidates[0].Selectable || next.Candidates[1].State != "new_recording" {
		t.Fatal("同名人工录音被自动匹配", next)
	}
	check(t, s.EndTrackRecording(ctx, link))
	artist := musicbrainz.Credit{Artist: musicbrainz.Artist{ID: "55555555-5555-4555-8555-555555555555", Name: "Artist"}, Name: mbTestPtr("Artist"), JoinPhrase: mbTestPtr("")}
	fixture := musicbrainz.SourceResult[musicbrainz.Release]{FetchedAt: source.FetchedAt, Value: musicbrainz.Release{
		ID: "66666666-6666-4666-8666-666666666666", Title: "Different edition", ArtistCredit: []musicbrainz.Credit{artist},
		Media: []musicbrainz.Medium{{Position: mbTestPtr(1), TrackCount: mbTestPtr(1), Tracks: []musicbrainz.Track{
			{ID: "77777777-7777-4777-8777-777777777777", Position: mbTestPtr(1), Title: mbTestPtr("Other track"), ArtistCredit: []musicbrainz.Credit{artist}, Recording: &recording},
		}}},
	}}
	ip, err := BuildMusicBrainzImportPreview(fixture)
	check(t, err)
	imported, err := s.ConfirmMusicBrainzImport(ctx, ReviewedMusicBrainzImport{RequestKey: "recording-review-import", ReleaseMBID: fixture.Value.ID, EvidenceKey: ip.EvidenceKey}, &fixture)
	check(t, err)
	known, err := s.PreviewMusicBrainzRecordings(ctx, r.ID, source)
	check(t, err)
	if known.Token == next.Token || len(known.Candidates) != 2 {
		t.Fatal("录音身份变化没有反映在审核", known)
	}
	for _, v := range known.Candidates {
		if v.State != "reuse_exact_recording" || !v.Selectable || v.Existing == nil || v.Existing.ID == manual.ID {
			t.Fatal("未按精确身份复用录音", v)
		}
	}
	if known.Candidates[0].Existing.ID != known.Candidates[1].Existing.ID {
		t.Fatal("共享录音被重复登记")
	}
	already, err := s.PreviewMusicBrainzRecordings(ctx, imported.Release.ID, fixture)
	check(t, err)
	if len(already.Candidates) != 1 || already.Candidates[0].State != "already_linked" || already.Candidates[0].Selectable {
		t.Fatal("已有精确录音关系可重复确认", already)
	}
	if _, err = s.PreviewMusicBrainzRecordings(ctx, imported.Release.ID, source); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("跨发行审核通过", err)
	}
	check(t, s.EndMusicBrainzBinding(ctx, r.ID, bind.ID))
	if _, err = s.PreviewMusicBrainzRecordings(ctx, r.ID, source); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("解除后的对应仍可审核", err)
	}
	t.Log("V050_MB_RECORDING_REVIEW_PASS explicit_track=true shared_recording=true read_only=true same_name_rejected=true exact_reuse=true existing_protected=true ended_rejected=true")
}

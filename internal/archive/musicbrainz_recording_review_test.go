package archive

import (
	"errors"
	"reflect"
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
	input := ReviewedMusicBrainzRecordings{RequestKey: "recording-review-confirm", ReleaseMBID: source.Value.ID, Token: p.Token, TrackIDs: []int64{a.ID, b.ID}}
	if _, err = s.ConfirmMusicBrainzRecordings(ctx, r.ID, input, &source); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("陈旧审核通过", err)
	}
	input.Token = next.Token
	if _, err = s.ConfirmMusicBrainzRecordings(ctx, r.ID, input, &source); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("已有人工关系的批次通过", err)
	}
	bLinks, err := s.TrackRecordingLinks(ctx, b.ID, 0, 10)
	check(t, err)
	if len(bLinks) != 0 {
		t.Fatal("冲突批次部分写入", bLinks)
	}
	check(t, s.EndTrackRecording(ctx, link))
	p, err = s.PreviewMusicBrainzRecordings(ctx, r.ID, source)
	check(t, err)
	input.Token = p.Token
	confirmed, err := s.ConfirmMusicBrainzRecordings(ctx, r.ID, input, &source)
	check(t, err)
	if len(confirmed.Applied) != 2 || !confirmed.Applied[0].Created || confirmed.Applied[1].Created ||
		confirmed.Applied[0].RecordingID != confirmed.Applied[1].RecordingID || confirmed.Applied[0].RecordingID == manual.ID {
		t.Fatal("相同精确录音未一次创建后复用", confirmed)
	}
	for _, item := range confirmed.Applied {
		rows, err := s.TrackRecordingLinks(ctx, item.TrackID, 0, 10)
		check(t, err)
		last := rows[len(rows)-1]
		if last.ID != item.LinkID || last.ExternalRequestKey == nil || *last.ExternalRequestKey != input.RequestKey || last.EndedAt != nil {
			t.Fatal("录音关系来源错误", rows)
		}
		check(t, s.EndTrackRecording(ctx, item.LinkID))
	}
	replay := input
	replay.TrackIDs = []int64{b.ID, a.ID}
	replayed, err := s.ConfirmMusicBrainzRecordings(ctx, r.ID, replay, nil)
	check(t, err)
	if !reflect.DeepEqual(replayed, confirmed) {
		t.Fatal("录音确认重放不一致")
	}
	if _, err = s.db.ExecContext(ctx, "UPDATE track_recording_link SET ended_at=NULL WHERE id=?", confirmed.Applied[0].LinkID); err == nil {
		t.Fatal("历史录音关系可被复活")
	}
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
	reuse := ReviewedMusicBrainzRecordings{RequestKey: "recording-review-reuse", ReleaseMBID: source.Value.ID, Token: known.Token, TrackIDs: []int64{a.ID}}
	adopted, err := s.ConfirmMusicBrainzRecordings(ctx, r.ID, reuse, &source)
	check(t, err)
	if len(adopted.Applied) != 1 || adopted.Applied[0].Created || adopted.Applied[0].RecordingID != confirmed.Applied[0].RecordingID {
		t.Fatal("已知录音复用错误", adopted)
	}
	if _, err = s.db.ExecContext(ctx, "INSERT INTO track_recording_link(track_id,recording_id,position,confirmed_at,external_request_key) VALUES(?,?,1,'now',?)", b.ID, adopted.Applied[0].RecordingID, reuse.RequestKey); err == nil {
		t.Fatal("未选曲目可引用录音凭据")
	}
	for _, table := range []string{"track_asset_link", "archive_release_link"} {
		var count int
		check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&count))
		if count != 0 {
			t.Fatal("录音确认推导音频或归属", table)
		}
	}
	check(t, s.EndMusicBrainzBinding(ctx, r.ID, bind.ID))
	rows, err := s.TrackRecordingLinks(ctx, a.ID, 0, 10)
	check(t, err)
	if rows[len(rows)-1].EndedAt != nil {
		t.Fatal("解除发行对应删除独立确认关系", rows)
	}
	check(t, s.EndTrackRecording(ctx, adopted.Applied[0].LinkID))
	saved, err := s.ConfirmMusicBrainzRecordings(ctx, r.ID, reuse, nil)
	check(t, err)
	if !reflect.DeepEqual(saved, adopted) {
		t.Fatal("解除后的离线重放错误")
	}
	rows, err = s.TrackRecordingLinks(ctx, a.ID, 0, 10)
	check(t, err)
	if rows[len(rows)-1].EndedAt == nil {
		t.Fatal("重放复活已结束录音关系")
	}
	backup, _, err := s.CreateBackup(ctx)
	check(t, err)
	dir, err := RestoreBackup(ctx, backup, t.TempDir())
	check(t, err)
	restored, err := Open(ctx, dir)
	check(t, err)
	defer restored.Close()
	saved, err = restored.MusicBrainzRecordingReceipt(ctx, r.ID, reuse.RequestKey)
	check(t, err)
	if !reflect.DeepEqual(saved, adopted) {
		t.Fatal("备份丢失录音凭据")
	}
	t.Log("V050_MB_RECORDING_CONFIRM_PASS explicit=true atomic=true shared=true stale=true conflict=true provenance=true ended_replay=true backup=true no_audio_link=true")
	if _, err = s.PreviewMusicBrainzRecordings(ctx, r.ID, source); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("解除后的对应仍可审核", err)
	}
	t.Log("V050_MB_RECORDING_REVIEW_PASS explicit_track=true shared_recording=true read_only=true same_name_rejected=true exact_reuse=true existing_protected=true ended_rejected=true")
}

package archive

import (
	"errors"
	"reflect"
	"strconv"
	"testing"

	"github.com/sunxu/discavium/internal/musicbrainz"
)

func TestReviewedMusicBrainzTrackMapping(t *testing.T) {
	ctx := t.Context()
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	local, err := s.CreateRelease(ctx, Release{Title: "Local edition"})
	check(t, err)
	disc, err := s.CreateDisc(ctx, Disc{ReleaseID: local.ID, Number: mbTestPtr(int64(1))})
	check(t, err)
	first, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: disc.ID, Number: mbTestPtr(int64(1)), Title: mbTestPtr("Local first")})
	check(t, err)
	second, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: disc.ID, Number: mbTestPtr(int64(2)), Title: mbTestPtr("Local second")})
	check(t, err)
	// 独立导入提供已确认 Artist 身份，不允许人工对应按同名创建 Artist。
	artist := musicbrainz.Credit{Artist: musicbrainz.Artist{ID: "77777777-7777-4777-8777-777777777777", Name: "Artist"}, Name: mbTestPtr("Credited artist"), JoinPhrase: mbTestPtr("")}
	artistSource := musicbrainz.SourceResult[musicbrainz.Release]{FetchedAt: "2026-01-01T00:00:00Z", Value: musicbrainz.Release{
		ID: "88888888-8888-4888-8888-888888888888", Title: "Artist fixture", ArtistCredit: []musicbrainz.Credit{artist},
		Media: []musicbrainz.Medium{{Position: mbTestPtr(1), TrackCount: mbTestPtr(1), Tracks: []musicbrainz.Track{
			{ID: "99999999-9999-4999-8999-999999999999", Position: mbTestPtr(1), Title: mbTestPtr("Fixture"), ArtistCredit: []musicbrainz.Credit{artist}, Recording: &musicbrainz.Recording{ID: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", Title: "Fixture"}},
		}}},
	}}
	const firstMBID = "22222222-2222-4222-8222-222222222222"
	const secondMBID = "33333333-3333-4333-8333-333333333333"
	source := musicbrainz.SourceResult[musicbrainz.Release]{
		FetchedAt: "2026-01-01T00:00:00Z",
		Value: musicbrainz.Release{ID: "11111111-1111-4111-8111-111111111111", Title: "External edition",
			Media: []musicbrainz.Medium{{Position: mbTestPtr(1), TrackCount: mbTestPtr(2), Tracks: []musicbrainz.Track{
				{ID: firstMBID, Position: mbTestPtr(1), Title: mbTestPtr("External first"), Length: mbTestPtr(int64(1234)), ArtistCredit: []musicbrainz.Credit{artist}, Recording: &musicbrainz.Recording{ID: "44444444-4444-4444-8444-444444444444", Title: "First"}},
				{ID: secondMBID, Position: mbTestPtr(2), Title: mbTestPtr("External second"), Recording: &musicbrainz.Recording{ID: "55555555-5555-4555-8555-555555555555", Title: "Second"}},
			}}},
		},
	}
	initial, err := s.PreviewMusicBrainzBinding(ctx, local.ID, source)
	check(t, err)
	binding, err := s.ConfirmMusicBrainzBinding(ctx, local.ID, ReviewedMusicBrainzBinding{RequestKey: "track-map-parent", ReleaseMBID: source.Value.ID, Token: initial.Token}, &source)
	check(t, err)
	p, err := s.PreviewMusicBrainzBoundTracks(ctx, local.ID, binding.ID, source)
	check(t, err)
	input := ReviewedMusicBrainzTrackMapping{RequestKey: "track-mapping-first", ReleaseMBID: source.Value.ID, BindingID: binding.ID, Token: p.Token, Pairs: []MusicBrainzTrackPair{{TrackID: first.ID, MBID: firstMBID}}}
	count := func(operation string, active bool) int {
		t.Helper()
		query := "SELECT count(*) FROM external_identity WHERE operation=?"
		if active {
			query += " AND ended_at IS NULL"
		}
		var n int
		check(t, s.db.QueryRowContext(ctx, query, operation).Scan(&n))
		return n
	}
	if count("map", false) != 0 || len(p.Candidates) != 2 {
		t.Fatal("只读审核创建对应或遗漏候选", p.Candidates)
	}
	bad := input
	bad.Pairs = nil
	if _, err = s.ConfirmMusicBrainzTrackMapping(ctx, local.ID, bad, &source); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("空选择通过", err)
	}
	bad.Pairs = []MusicBrainzTrackPair{{TrackID: first.ID, MBID: firstMBID}, {TrackID: second.ID, MBID: firstMBID}}
	if _, err = s.ConfirmMusicBrainzTrackMapping(ctx, local.ID, bad, &source); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("重复外部身份通过", err)
	}
	bad.Pairs = []MusicBrainzTrackPair{{TrackID: first.ID, MBID: firstMBID}, {TrackID: second.ID, MBID: firstMBID}}
	bad.Pairs[1].MBID = "66666666-6666-4666-8666-666666666666"
	if _, err = s.ConfirmMusicBrainzTrackMapping(ctx, local.ID, bad, &source); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("不存在的外部轨通过", err)
	}
	if count("map", false) != 0 {
		t.Fatal("失败选择部分写入")
	}
	bad.Pairs = []MusicBrainzTrackPair{{TrackID: first.ID, MBID: secondMBID}}
	if _, err = s.ConfirmMusicBrainzTrackMapping(ctx, local.ID, bad, &source); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("位置冲突通过", err)
	}
	first.Title = mbTestPtr("Updated local first")
	check(t, s.UpdateReleaseTrack(ctx, first))
	if _, err = s.ConfirmMusicBrainzTrackMapping(ctx, local.ID, input, &source); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("陈旧预览通过", err)
	}
	p, err = s.PreviewMusicBrainzBoundTracks(ctx, local.ID, binding.ID, source)
	check(t, err)
	input.Token = p.Token
	receipt, err := s.ConfirmMusicBrainzTrackMapping(ctx, local.ID, input, &source)
	check(t, err)
	if len(receipt.Pairs) != 1 || count("map", true) != 1 {
		t.Fatal("明确对应写入错误", receipt)
	}
	evidence, err := s.DiscTrackEvidencePage(ctx, disc.ID, 0, 2)
	check(t, err)
	if len(evidence) != 2 || evidence[0].ID != first.ID || evidence[0].MusicBrainzDuration == nil || evidence[0].MusicBrainzDuration.Milliseconds == nil || *evidence[0].MusicBrainzDuration.Milliseconds != 1234 || evidence[0].MusicBrainzDuration.FetchedAt != source.FetchedAt || evidence[0].Samples != nil || evidence[1].MusicBrainzDuration != nil {
		t.Fatal("外部声明与本地采样混淆或未映射曲目误采用", evidence)
	}
	got, err := s.ReleaseTrack(ctx, first.ID)
	check(t, err)
	if !reflect.DeepEqual(got, first) {
		t.Fatal("对应改变管理值", got)
	}
	for _, table := range []string{"recording", "track_recording_link", "audio_asset", "track_asset_link", "archive_release_link"} {
		var n int
		check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&n))
		if n != 0 {
			t.Fatal("对应自动建立其他关系", table, n)
		}
	}
	artistPreview, err := BuildMusicBrainzImportPreview(artistSource)
	check(t, err)
	_, err = s.ConfirmMusicBrainzImport(ctx, ReviewedMusicBrainzImport{RequestKey: "mapped-artist-fixture", ReleaseMBID: artistSource.Value.ID, EvidenceKey: artistPreview.EvidenceKey}, &artistSource)
	check(t, err)
	titleField := "track_title:" + strconv.FormatInt(first.ID, 10)
	creditField := "track_credits:" + strconv.FormatInt(first.ID, 10)
	find := func(preview MusicBrainzFieldPreview, field string) MusicBrainzFieldDifference {
		t.Helper()
		for _, row := range preview.Fields {
			if row.Field == field {
				return row
			}
		}
		t.Fatal("缺少已对应字段", field)
		return MusicBrainzFieldDifference{}
	}
	fp, err := s.PreviewMusicBrainzFields(ctx, local.ID, source)
	check(t, err)
	if row := find(fp, titleField); !row.Selectable || row.MappingIdentityID <= 0 || fp.BindingID != binding.ID {
		t.Fatal("未固定明确曲目对应", row)
	}
	if row := find(fp, creditField); !row.Selectable || row.MappingIdentityID != find(fp, titleField).MappingIdentityID {
		t.Fatal("署名来源不一致", row)
	}
	for _, row := range fp.Fields {
		if row.TrackID == second.ID {
			t.Fatal("未对应曲目进入审核", row)
		}
	}
	partial := source
	partial.Value.Media = append([]musicbrainz.Medium(nil), source.Value.Media...)
	partial.Value.Media[0].TrackCount = mbTestPtr(3)
	partialPreview, err := s.PreviewMusicBrainzFields(ctx, local.ID, partial)
	check(t, err)
	if row := find(partialPreview, titleField); row.Selectable || row.State != "source_structure_incomplete" {
		t.Fatal("不完整来源可采用", row)
	}
	if row := find(partialPreview, creditField); row.Selectable || row.State != "source_structure_incomplete" {
		t.Fatal("不完整来源署名可采用", row)
	}
	adopt := ReviewedMusicBrainzFields{RequestKey: "mapped-track-adoption", ReleaseMBID: source.Value.ID, Token: fp.Token, Fields: []string{titleField, creditField}}
	first.Title = mbTestPtr("Manual before adopt")
	check(t, s.UpdateReleaseTrack(ctx, first))
	if _, err = s.ConfirmMusicBrainzFields(ctx, local.ID, adopt, &source); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("陈旧采用审核通过", err)
	}
	fp, err = s.PreviewMusicBrainzFields(ctx, local.ID, source)
	check(t, err)
	adopt.Token = fp.Token
	adopted, err := s.ConfirmMusicBrainzFields(ctx, local.ID, adopt, &source)
	check(t, err)
	var titleHistory int64
	var creditHistory []int64
	for _, v := range adopted.Adopted {
		if v.Field == titleField {
			titleHistory = v.ValueHistoryID
		} else if v.Field == creditField {
			creditHistory = v.CreditHistoryIDs
		}
	}
	if titleHistory <= 0 || len(creditHistory) != 1 {
		t.Fatal("采用历史缺失", adopted)
	}
	got, err = s.ReleaseTrack(ctx, first.ID)
	check(t, err)
	credits, err := s.TrackCredits(ctx, first.ID)
	check(t, err)
	if got.Title == nil || *got.Title != "External first" || len(credits) != 1 || credits[0].CreditedName != "Credited artist" {
		t.Fatal("明确采用未生效", got, credits)
	}
	// SQL 层也拒绝将本次明确选择的凭据附到另一未对应曲目。
	if _, err = s.db.ExecContext(ctx, "INSERT INTO track_artist_credit(track_id,artist_id,position,credited_name,join_phrase,confirmed_at,external_request_key) VALUES(?,?,1,'Artist','','now',?)", second.ID, credits[0].ArtistID, adopt.RequestKey); err == nil {
		t.Fatal("未对应曲目可引用采用凭据")
	}
	if _, err = s.db.ExecContext(ctx, "INSERT INTO metadata_change(track_id,field,previous_json,value_json,changed_at,external_request_key) VALUES(?,'title','null','null','now',?)", second.ID, adopt.RequestKey); err == nil {
		t.Fatal("未对应曲目可引用标题采用凭据")
	}
	// 对应解除后不再允许新采用，但旧来源及管理值不丢失。
	history, err := s.MusicBrainzTrackMappingHistory(ctx, local.ID, 0, 10)
	check(t, err)
	if len(history) != 1 || history[0].TrackID != first.ID || history[0].EndedAt != nil {
		t.Fatal("活动对应历史错误", history)
	}
	bad = input
	bad.RequestKey = "duplicate-track-map"
	if _, err = s.ConfirmMusicBrainzTrackMapping(ctx, local.ID, bad, &source); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("重复活动对应通过", err)
	}
	check(t, s.EndMusicBrainzBinding(ctx, local.ID, binding.ID))
	evidence, err = s.DiscTrackEvidencePage(ctx, disc.ID, 0, 2)
	check(t, err)
	if len(evidence) != 2 || evidence[0].MusicBrainzDuration != nil || evidence[1].MusicBrainzDuration != nil {
		t.Fatal("解除对应后仍显示活动外部声明", evidence)
	}
	t.Log("V050_EXTERNAL_TRACK_DURATION_MAP_PASS active_exact_track=true unselected_unknown=true ended_excluded=true local_independent=true")
	if _, err = s.PreviewMusicBrainzFields(ctx, local.ID, source); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("已解除绑定仍可新审核", err)
	}
	first.Title = mbTestPtr("Manual after end")
	check(t, s.UpdateReleaseTrack(ctx, first))
	check(t, s.SetTrackCredits(ctx, first.ID, []ArtistCredit{}))
	replayedAdoption, err := s.ConfirmMusicBrainzFields(ctx, local.ID, adopt, nil)
	check(t, err)
	got, err = s.ReleaseTrack(ctx, first.ID)
	check(t, err)
	if !reflect.DeepEqual(replayedAdoption, adopted) || got.Title == nil || *got.Title != "Manual after end" {
		t.Fatal("历史重放改写管理值", got)
	}
	check(t, s.RestoreMetadata(ctx, "track", first.ID, MetadataRestoreRequest{HistoryID: titleHistory, Side: "value"}))
	check(t, s.RestoreCredits(ctx, "track", first.ID, CreditRestoreRequest{HistoryIDs: creditHistory}))
	got, err = s.ReleaseTrack(ctx, first.ID)
	check(t, err)
	restoredCredits, err := s.TrackCredits(ctx, first.ID)
	check(t, err)
	if got.Title == nil || *got.Title != "External first" || !reflect.DeepEqual(restoredCredits, credits) {
		t.Fatal("解除后恢复丢失资料", got, restoredCredits)
	}
	if count("map", true) != 0 || count("map", false) != 1 {
		t.Fatal("解除未保留并终止对应历史")
	}
	history, err = s.MusicBrainzTrackMappingHistory(ctx, local.ID, 0, 10)
	check(t, err)
	if len(history) != 1 || history[0].EndedAt == nil {
		t.Fatal("已终止对应历史错误", history)
	}
	replayed, err := s.ConfirmMusicBrainzTrackMapping(ctx, local.ID, input, nil)
	check(t, err)
	if !reflect.DeepEqual(replayed, receipt) || count("map", true) != 0 {
		t.Fatal("历史重放复活对应", replayed)
	}
	if _, err = s.db.ExecContext(ctx, "UPDATE external_identity SET ended_at=NULL WHERE operation='map'"); err == nil {
		t.Fatal("数据库允许复活已终止对应")
	}
	initial, err = s.PreviewMusicBrainzBinding(ctx, local.ID, source)
	check(t, err)
	next, err := s.ConfirmMusicBrainzBinding(ctx, local.ID, ReviewedMusicBrainzBinding{RequestKey: "track-map-parent-next", ReleaseMBID: source.Value.ID, Token: initial.Token}, &source)
	check(t, err)
	bad = input
	bad.RequestKey = "old-parent-track-map"
	if _, err = s.ConfirmMusicBrainzTrackMapping(ctx, local.ID, bad, &source); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("旧父绑定可继续对应", err)
	}
	p, err = s.PreviewMusicBrainzBoundTracks(ctx, local.ID, next.ID, source)
	check(t, err)
	bad.BindingID, bad.Token, bad.RequestKey = next.ID, p.Token, "new-parent-track-map"
	newReceipt, err := s.ConfirmMusicBrainzTrackMapping(ctx, local.ID, bad, &source)
	check(t, err)
	if newReceipt.ID == receipt.ID || count("map", true) != 1 || count("map", false) != 2 {
		t.Fatal("重新明确对应未独立保留历史")
	}
	backup, _, err := s.CreateBackup(ctx)
	check(t, err)
	dir, err := RestoreBackup(ctx, backup, t.TempDir())
	check(t, err)
	restored, err := Open(ctx, dir)
	check(t, err)
	defer restored.Close()
	saved, err := restored.ConfirmMusicBrainzTrackMapping(ctx, local.ID, input, nil)
	check(t, err)
	savedNew, err := restored.ConfirmMusicBrainzTrackMapping(ctx, local.ID, bad, nil)
	check(t, err)
	if !reflect.DeepEqual(saved, receipt) || !reflect.DeepEqual(savedNew, newReceipt) {
		t.Fatal("独立恢复丢失对应凭据")
	}
	savedAdoption, err := restored.ConfirmMusicBrainzFields(ctx, local.ID, adopt, nil)
	check(t, err)
	if !reflect.DeepEqual(savedAdoption, adopted) {
		t.Fatal("独立恢复丢失手工对应采用凭据", savedAdoption)
	}
	t.Log("V050_MB_MAPPED_FIELDS_PASS explicit=true title=true credits=true stale=true unmapped_excluded=true ended_restore=true replay=true backup=true")
	t.Log("V050_MB_TRACK_MAPPING_PASS explicit=true atomic=true stale=true no_derived_links=true end_history=true offline_replay=true rebind=true backup=true")
}

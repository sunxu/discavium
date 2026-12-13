package archive

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/sunxu/discavium/internal/musicbrainz"
)

func mbTestPtr[T any](v T) *T { return &v }

func TestReviewedMusicBrainzImport(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	manual, err := s.CreateArtist(ctx, Artist{Name: "Artist"})
	check(t, err)
	manualRelease, err := s.CreateRelease(ctx, Release{Title: "同名专辑"})
	check(t, err)
	artist := musicbrainz.Credit{Name: mbTestPtr("Artist"), JoinPhrase: mbTestPtr(""), Artist: musicbrainz.Artist{ID: "11111111-1111-4111-8111-111111111111", Name: "Artist"}}
	recording := musicbrainz.Recording{ID: "22222222-2222-4222-8222-222222222222", Title: "Recording", Length: mbTestPtr(int64(1000))}
	source := musicbrainz.Release{
		ID: "33333333-3333-4333-8333-333333333333", Title: "同名专辑", Date: mbTestPtr("2020-02"), Country: mbTestPtr("JP"),
		ArtistCredit: []musicbrainz.Credit{artist}, ReleaseGroup: &musicbrainz.ReleaseGroup{ID: "44444444-4444-4444-8444-444444444444", Title: "Group"},
		LabelInfo: []musicbrainz.LabelInfo{{CatalogNumber: mbTestPtr("A01")}, {CatalogNumber: mbTestPtr("B02")}},
		Media: []musicbrainz.Medium{{Position: mbTestPtr(1), TrackCount: mbTestPtr(1), Tracks: []musicbrainz.Track{
			{ID: "55555555-5555-4555-8555-555555555555", Position: mbTestPtr(1), Number: mbTestPtr("A1"), Title: mbTestPtr("Track"), Recording: &recording},
		}}},
	}
	snapshot := musicbrainz.SourceResult[musicbrainz.Release]{Value: source, FetchedAt: "2026-01-01T00:00:00Z"}
	preview, err := BuildMusicBrainzImportPreview(snapshot)
	check(t, err)
	if preview.Release.CatalogNumber != nil || preview.Release.Date == nil || *preview.Release.Date != "2020-02" || len(preview.Source.LabelInfo) != 2 {
		t.Fatal("来源字段被折叠或丢失", preview)
	}
	input := ReviewedMusicBrainzImport{RequestKey: "musicbrainz-import-first", ReleaseMBID: source.ID, EvidenceKey: preview.EvidenceKey}
	bad := input
	bad.EvidenceKey = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	if _, err := s.ConfirmMusicBrainzImport(ctx, bad, &snapshot); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("接受未审核证据", err)
	}
	// 连续导入的外层事务失败时，发行、来源身份及回执必须共同回滚。
	tx, err := s.db.BeginTx(ctx, nil)
	check(t, err)
	staged, err := confirmMusicBrainzImportTx(ctx, tx, input, &snapshot)
	check(t, err)
	if staged.Release.ID <= 0 || len(staged.Identities) == 0 {
		t.Fatal("事务内未创建真实身份", staged)
	}
	check(t, tx.Rollback())
	for _, table := range []string{"external_confirmation", "external_identity", "recording", "release_track", "disc", "release_group"} {
		var n int
		check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&n))
		if n != 0 {
			t.Fatal("外层回滚后残留外部导入事实", table, n)
		}
	}
	before, err := s.Releases(ctx, 0, 10)
	check(t, err)
	if len(before) != 1 || before[0].ID != manualRelease.ID {
		t.Fatal("外层回滚影响已有发行或残留新发行", before)
	}
	t.Log("V070_MB_OUTER_ROLLBACK_PASS external_identity=true receipt=true existing_preserved=true")
	r, err := s.ConfirmMusicBrainzImport(ctx, input, &snapshot)
	check(t, err)
	if r.Release.ID == manualRelease.ID || len(r.Discs) != 1 || len(r.Discs[0].Tracks) != 1 || *r.Discs[0].Tracks[0].RawNumber != "A1" || r.Namespace != "musicbrainz" || r.License != "CC0-1.0" {
		t.Fatal(r)
	}
	identity, err := s.MusicBrainzReleaseIdentity(ctx, r.Release.ID)
	check(t, err)
	if identity.State != "imported" || identity.MBID != source.ID || identity.HistoryCount != 0 {
		t.Fatal(identity)
	}
	evidence, err := s.DiscTrackEvidencePage(ctx, r.Discs[0].Disc.ID, 0, 1)
	check(t, err)
	if len(evidence) != 1 || evidence[0].MusicBrainzDuration == nil || evidence[0].MusicBrainzDuration.Milliseconds != nil || evidence[0].Samples != nil {
		t.Fatal("缺少 Track.Length 不得使用 Recording.Length 或推断本地时长", evidence)
	}
	t.Log("V050_EXTERNAL_TRACK_DURATION_IMPORT_PASS recording_not_track=true unknown_preserved=true")
	credits, err := s.ReleaseCredits(ctx, r.Release.ID)
	check(t, err)
	if len(credits) != 1 || credits[0].ArtistID == manual.ID {
		t.Fatal("按同名合并了艺术家", credits)
	}
	recordings, err := s.TrackRecordingLinks(ctx, r.Discs[0].Tracks[0].ID, 0, 10)
	check(t, err)
	if len(recordings) != 1 {
		t.Fatal(recordings)
	}
	// 缓存消失也能恢复同一请求；新键重复来源不得创建第二个内部发行。
	replay, err := s.ConfirmMusicBrainzImport(ctx, input, nil)
	check(t, err)
	if !reflect.DeepEqual(r, replay) {
		t.Fatal("持久重放不一致", replay)
	}
	bad = input
	bad.RequestKey = "musicbrainz-duplicate-key"
	if _, err := s.ConfirmMusicBrainzImport(ctx, bad, &snapshot); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("重复来源创建", err)
	}
	// 新发行版同组同录音；先用已映射 Track ID 触发短事务回滚。
	second := source
	second.ID = "66666666-6666-4666-8666-666666666666"
	secondSnapshot := snapshot
	secondSnapshot.Value = second
	secondPreview, err := BuildMusicBrainzImportPreview(secondSnapshot)
	check(t, err)
	secondInput := ReviewedMusicBrainzImport{RequestKey: "musicbrainz-import-second", ReleaseMBID: second.ID, EvidenceKey: secondPreview.EvidenceKey}
	if _, err := s.ConfirmMusicBrainzImport(ctx, secondInput, &secondSnapshot); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("跨发行版重用 Track 身份", err)
	}
	releases, err := s.Releases(ctx, 0, 10)
	check(t, err)
	if len(releases) != 2 {
		t.Fatal("失败留下部分发行", releases)
	}
	second.Media = append([]musicbrainz.Medium(nil), source.Media...)
	second.Media[0].Tracks = append([]musicbrainz.Track(nil), source.Media[0].Tracks...)
	second.Media[0].Tracks[0].ID = "77777777-7777-4777-8777-777777777777"
	secondSnapshot.Value = second
	secondPreview, err = BuildMusicBrainzImportPreview(secondSnapshot)
	check(t, err)
	secondInput.EvidenceKey = secondPreview.EvidenceKey
	r2, err := s.ConfirmMusicBrainzImport(ctx, secondInput, &secondSnapshot)
	check(t, err)
	secondRecordings, err := s.TrackRecordingLinks(ctx, r2.Discs[0].Tracks[0].ID, 0, 10)
	check(t, err)
	if r2.Release.ID == r.Release.ID || *r2.Release.GroupID != *r.Release.GroupID || r2.Discs[0].Tracks[0].ID == r.Discs[0].Tracks[0].ID || len(secondRecordings) != 1 || secondRecordings[0].RecordingID != recordings[0].RecordingID {
		t.Fatal("发行/曲目/录音身份错误", r2, secondRecordings)
	}
	// 旧人工值不被重放改写；外部变化也不覆盖已有内部对象。
	edited := r.Release
	edited.Title = "Owner edit"
	check(t, s.UpdateRelease(ctx, edited))
	replay, err = s.ConfirmMusicBrainzImport(ctx, input, nil)
	check(t, err)
	current, err := s.Release(ctx, r.Release.ID)
	check(t, err)
	if replay.Release.Title != r.Release.Title || current.Title != edited.Title {
		t.Fatal("重放覆盖人工值", current)
	}
	third := second
	third.ID = "88888888-8888-4888-8888-888888888888"
	third.ArtistCredit = append([]musicbrainz.Credit(nil), second.ArtistCredit...)
	third.ArtistCredit[0].Artist.Name = "Changed by source"
	thirdSnapshot := snapshot
	thirdSnapshot.Value = third
	thirdPreview, err := BuildMusicBrainzImportPreview(thirdSnapshot)
	check(t, err)
	if _, err := s.ConfirmMusicBrainzImport(ctx, ReviewedMusicBrainzImport{RequestKey: "musicbrainz-import-third", ReleaseMBID: third.ID, EvidenceKey: thirdPreview.EvidenceKey}, &thirdSnapshot); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("未拒绝来源变更", err)
	}
	partial := snapshot
	partial.Value.Media = nil
	if _, err := BuildMusicBrainzImportPreview(partial); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("部分结构被作为完整导入", err)
	}
	for _, table := range []string{"archive", "archive_release_link", "track_asset_link", "audio_asset"} {
		var n int
		check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&n))
		if n != 0 {
			t.Fatal("外部导入建立本地持有或音频事实", table, n)
		}
	}
	backup, _, err := s.CreateBackup(ctx)
	check(t, err)
	restored, err := RestoreBackup(ctx, backup, t.TempDir())
	check(t, err)
	rs, err := Open(ctx, restored)
	check(t, err)
	defer rs.Close()
	saved, err := rs.MusicBrainzImportReceipt(ctx, r.Release.ID)
	check(t, err)
	if !reflect.DeepEqual(saved, r) {
		t.Fatal("恢复丢失来源凭据", saved)
	}
	current, err = rs.Release(ctx, r.Release.ID)
	check(t, err)
	if current.Title != edited.Title {
		t.Fatal("恢复覆盖人工值", current)
	}
	t.Log("N03_IMPORT_CORE_PASS explicit_evidence=true separate_ids=true shared_recording=true multiple_labels_preserved=true stale_rejected=true rollback=true replay_offline=true manual_protected=true backup=true unauthorized_audio_links=0")
}

package archive

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestMetadataRawScope(t *testing.T) {
	ctx := context.Background()
	root, data := t.TempDir(), t.TempDir()
	tags := []string{"ALBUM=original", "genre=Folk", "GENRE=Folk", "CUSTOM=001", "TITLE=track", "ALBUMARTIST=Actual", "albumartist=Actual", "ARTIST=Solo"}
	original := tagFixture(t, tags)
	file := filepath.Join(root, "track.flac")
	check(t, os.WriteFile(file, original, 0600))
	s, err := Open(ctx, data)
	check(t, err)
	defer func() { s.Close() }()
	scan, err := s.Scan(ctx, root, false)
	check(t, err)
	files, err := s.List(ctx, 0, 100)
	check(t, err)
	g, err := s.CreateGroup(ctx, "archive")
	check(t, err)
	check(t, s.AddMember(ctx, g.ID, files[0].OriginalFileID))
	members, err := s.Members(ctx, g.ID, 0, 100)
	check(t, err)
	source := TagSource{MemberID: members[0].ID, VersionID: files[0].VersionID}
	id, err := s.ConfirmTagRelease(ctx, g.ID, ReviewedTagRelease{RequestKey: "metadata-raw-scope-test", Release: Release{Title: "reviewed"}, Discs: []ReviewedTagDisc{{Tracks: []ReviewedTagTrack{{Source: source}}}}})
	check(t, err)
	receipt, err := s.TagImportReceipt(ctx, id)
	check(t, err)
	trackID := receipt.Sources[0].TrackID
	track, err := s.ReleaseTrack(ctx, trackID)
	check(t, err)
	rawSource := MetadataRawSource{TrackID: trackID, TagSource: source}
	for _, target := range []struct {
		kind string
		id   int64
	}{{"release", id}, {"disc", track.DiscID}, {"track", trackID}} {
		got, err := s.MetadataRawTags(ctx, target.kind, target.id, rawSource)
		check(t, err)
		if !reflect.DeepEqual(got.Comments, tags) || got.Observation != "observed_unverified" {
			t.Fatal("原始标签或观察状态改变", got)
		}
	}
	adopt := MetadataAdoption{Field: "genres", Source: MetadataAdoptionSource{MetadataRawSource: rawSource, Selections: []MetadataRawSelection{{Position: 2, Comment: tags[2]}, {Position: 1, Comment: tags[1]}}}}
	check(t, s.AdoptMetadata(ctx, "release", id, adopt))
	check(t, s.AdoptMetadata(ctx, "release", id, adopt))
	fields, err := s.MetadataFields(ctx, "release", id)
	check(t, err)
	if !reflect.DeepEqual(fields.Genres, []string{"Folk", "Folk"}) {
		t.Fatal("多值采用未保留顺序及重复", fields)
	}
	history, err := s.MetadataChanges(ctx, "release", id, 0, 100)
	check(t, err)
	if len(history) != 1 || !reflect.DeepEqual(history[0].Source, &adopt.Source) {
		t.Fatal("来源记录或重试错误", history)
	}
	adopt.Source.Selections[0], adopt.Source.Selections[1] = adopt.Source.Selections[1], adopt.Source.Selections[0]
	check(t, s.AdoptMetadata(ctx, "release", id, adopt))
	check(t, s.AdoptMetadata(ctx, "release", id, adopt))
	history, err = s.MetadataChanges(ctx, "release", id, 0, 100)
	check(t, err)
	if len(history) != 2 || string(history[1].Previous) != string(history[1].Value) || !reflect.DeepEqual(history[1].Source, &adopt.Source) {
		t.Fatal("相同值的来源变更未记录", history)
	}
	check(t, s.SetMetadataFields(ctx, "release", id, fields))
	current, err := s.MetadataCurrentChanges(ctx, "release", id)
	check(t, err)
	if len(current) != 1 || current[0].Source == nil {
		t.Fatal("未改变的普通编辑丢失来源", current)
	}
	fields.Genres = []string{"Manual"}
	check(t, s.SetMetadataFields(ctx, "release", id, fields))
	current, err = s.MetadataCurrentChanges(ctx, "release", id)
	check(t, err)
	if len(current) != 1 || current[0].Source != nil {
		t.Fatal("人工覆盖仍标记旧来源", current)
	}
	adopt.Source.Selections = []MetadataRawSelection{{Position: 1, Comment: "GENRE=wrong"}}
	if err = s.AdoptMetadata(ctx, "release", id, adopt); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("接受错误原始内容", err)
	}
	adopt.Source.Selections = []MetadataRawSelection{{Position: 3, Comment: tags[3]}}
	if err = s.AdoptMetadata(ctx, "release", id, adopt); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("采用非白名单标签", err)
	}
	adopt.Field = "title"
	adopt.Source.Selections = []MetadataRawSelection{{Position: 0, Comment: tags[0]}}
	check(t, s.AdoptMetadata(ctx, "release", id, adopt))
	check(t, s.AdoptMetadata(ctx, "release", id, adopt))
	release, err := s.Release(ctx, id)
	check(t, err)
	if release.Title != "original" {
		t.Fatal("未采用核心字段", release)
	}
	artist, err := s.CreateArtist(ctx, Artist{Name: "Canonical"})
	check(t, err)
	another, err := s.CreateArtist(ctx, Artist{Name: "Canonical"})
	check(t, err)
	credit := CreditAdoption{Position: 1, Credit: ArtistCredit{ArtistID: artist.ID, CreditedName: "Actual"}, Source: MetadataAdoptionSource{MetadataRawSource: rawSource, Selections: []MetadataRawSelection{{Position: 5, Comment: tags[5]}}}}
	check(t, s.AdoptCredit(ctx, "release", id, credit))
	check(t, s.AdoptCredit(ctx, "release", id, credit))
	creditHistory, err := s.CreditHistory(ctx, "release", id, 0, 100)
	check(t, err)
	if len(creditHistory) != 1 || creditHistory[0].ArtistID != artist.ID || !reflect.DeepEqual(creditHistory[0].Source, &credit.Source) {
		t.Fatal("署名来源或幂等错误", creditHistory)
	}
	credit.Source.Selections = []MetadataRawSelection{{Position: 6, Comment: tags[6]}}
	check(t, s.AdoptCredit(ctx, "release", id, credit))
	check(t, s.AdoptCredit(ctx, "release", id, credit))
	creditHistory, err = s.CreditHistory(ctx, "release", id, 0, 100)
	check(t, err)
	if len(creditHistory) != 2 || creditHistory[0].EndedAt == nil || creditHistory[0].Source.Selections[0].Position != 5 || creditHistory[1].EndedAt != nil || !reflect.DeepEqual(creditHistory[1].Source, &credit.Source) {
		t.Fatal("相同署名不同来源未保留历史", creditHistory)
	}
	activeID := creditHistory[1].ID
	check(t, s.SetReleaseCredits(ctx, id, []ArtistCredit{credit.Credit, {ArtistID: another.ID, CreditedName: "Other"}}))
	creditHistory, err = s.CreditHistory(ctx, "release", id, 0, 100)
	check(t, err)
	if len(creditHistory) != 3 || creditHistory[1].ID != activeID || creditHistory[1].EndedAt != nil || creditHistory[1].Source == nil || creditHistory[2].Source != nil {
		t.Fatal("普通编辑破坏未改动署名来源", creditHistory)
	}
	invalid := credit
	invalid.Credit.ArtistID = 999999
	if err = s.AdoptCredit(ctx, "release", id, invalid); err == nil {
		t.Fatal("接受不存在的艺术家")
	}
	invalid = credit
	invalid.Credit.CreditedName = "different"
	if err = s.AdoptCredit(ctx, "release", id, invalid); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("接受错误署名文字", err)
	}
	invalid = credit
	invalid.Position = 4
	if err = s.AdoptCredit(ctx, "release", id, invalid); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("接受非连续署名位置", err)
	}
	trackCredit := CreditAdoption{Position: 1, Credit: ArtistCredit{ArtistID: another.ID, CreditedName: "Solo"}, Source: MetadataAdoptionSource{MetadataRawSource: rawSource, Selections: []MetadataRawSelection{{Position: 7, Comment: tags[7]}}}}
	check(t, s.AdoptCredit(ctx, "track", trackID, trackCredit))
	if err = s.AdoptCredit(ctx, "release", id, trackCredit); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("曲目署名误作发行版署名", err)
	}
	check(t, s.SetReleaseCredits(ctx, id, []ArtistCredit{{ArtistID: artist.ID, CreditedName: "Manual"}, {ArtistID: another.ID, CreditedName: "Other"}}))
	creditHistory, err = s.CreditHistory(ctx, "release", id, 0, 100)
	check(t, err)
	if len(creditHistory) != 4 || creditHistory[1].EndedAt == nil || creditHistory[1].Source == nil || creditHistory[2].EndedAt != nil || creditHistory[3].Source != nil {
		t.Fatal("人工修改或失败事务污染历史", creditHistory)
	}
	check(t, s.SetMetadataMode(ctx, "release", id, MetadataModeRequest{Field: "title", Mode: "cleared"}))
	check(t, s.AdoptMetadata(ctx, "release", id, adopt))
	check(t, s.SetMetadataMode(ctx, "track", trackID, MetadataModeRequest{Field: "credits", Mode: "cleared"}))
	check(t, s.AdoptCredit(ctx, "track", trackID, trackCredit))
	preview, err := s.EffectiveMetadata(ctx, "track", trackID)
	check(t, err)
	projected := effectiveByField(t, preview, "album_title")
	if !projected.Inherited || projected.OwnerID != id || projected.Origin != "raw_tag" || !reflect.DeepEqual(projected.Source, &adopt.Source) {
		t.Fatal("原始采用来源未投影", projected)
	}
	projectedCredit := effectiveByField(t, preview, "track_credits")
	if projectedCredit.Inherited || len(projectedCredit.CreditEvidence) != 1 || !reflect.DeepEqual(projectedCredit.CreditEvidence[0].Source, &trackCredit.Source) {
		t.Fatal("曲目署名来源未投影", projectedCredit)
	}
	other, err := s.CreateRelease(ctx, Release{Title: "reviewed"})
	check(t, err)
	if _, err = s.MetadataRawTags(ctx, "release", other.ID, rawSource); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("跨发行版借用凭据", err)
	}
	if err = s.AdoptMetadata(ctx, "release", other.ID, adopt); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("跨发行采用来源", err)
	}
	if err = s.AdoptCredit(ctx, "release", other.ID, credit); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("跨发行采用署名", err)
	}
	// 独立发行只有明确关联后才可读取同一版本，不继承其他发行的来源凭据。
	otherDisc, err := s.CreateDisc(ctx, Disc{ReleaseID: other.ID})
	check(t, err)
	otherTrack, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: otherDisc.ID})
	check(t, err)
	otherSource := MetadataRawSource{TrackID: otherTrack.ID, TagSource: source}
	if _, err = s.MetadataRawTags(ctx, "release", other.ID, otherSource); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("无确认来源仍可读取", err)
	}
	link, err := s.ConfirmArchiveRelease(ctx, g.ID, other.ID, "partial")
	check(t, err)
	_, err = s.ConfirmTrackAsset(ctx, otherTrack.ID, link, source.MemberID, source.VersionID)
	check(t, err)
	linked, err := s.MetadataRawTags(ctx, "release", other.ID, otherSource)
	check(t, err)
	if !reflect.DeepEqual(linked.Comments, tags) {
		t.Fatal("有效人工关系未提供原始候选", linked)
	}
	check(t, s.EndArchiveRelease(ctx, link))
	if _, err = s.MetadataRawTags(ctx, "release", other.ID, otherSource); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("已解除归属仍作为新候选来源", err)
	}
	bad := rawSource
	bad.MemberID++
	if _, err = s.MetadataRawTags(ctx, "track", trackID, bad); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("接受错误成员", err)
	}
	body, err := os.ReadFile(file)
	check(t, err)
	if !bytes.Equal(original, body) {
		t.Fatal("原件改变")
	}
	check(t, os.WriteFile(file, append(append([]byte(nil), original...), 1), 0600))
	_, err = s.ScanRegistered(ctx, scan.StorageID, false)
	check(t, err)
	got, err := s.MetadataRawTags(ctx, "track", trackID, rawSource)
	check(t, err)
	if err = s.AdoptMetadata(ctx, "release", id, adopt); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("历史版本仍可新采用", err)
	}
	release, err = s.Release(ctx, id)
	check(t, err)
	if release.Title != "original" {
		t.Fatal("扫描改变已采用值", release)
	}
	if got.Observation == "observed_unverified" || !reflect.DeepEqual(got.Comments, tags) {
		t.Fatal("历史观察或原始标签改变", got)
	}
	oldFields, err := s.MetadataChanges(ctx, "release", id, 0, 100)
	check(t, err)
	var adoptedID int64
	for _, h := range oldFields {
		if h.Field == "title" && h.Source != nil {
			adoptedID = h.ID
		}
	}
	if adoptedID == 0 {
		t.Fatal("缺少历史采用")
	}
	release.Title = "manual after scan"
	check(t, s.UpdateRelease(ctx, release))
	check(t, s.RestoreMetadata(ctx, "release", id, MetadataRestoreRequest{HistoryID: adoptedID, Side: "value"}))
	restored, err := s.EffectiveMetadata(ctx, "release", id)
	check(t, err)
	if field := effectiveByField(t, restored, "album_title"); string(field.Value) != "\"original\"" || !reflect.DeepEqual(field.Source, &adopt.Source) {
		t.Fatal("历史版本恢复丢失原来源", field)
	}
	if err = s.AdoptCredit(ctx, "track", trackID, trackCredit); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("旧版本仍可新采用署名", err)
	}
	check(t, s.Close())
	s, err = Open(ctx, data)
	check(t, err)
	persisted, err := s.CreditHistory(ctx, "release", id, 0, 100)
	check(t, err)
	if !reflect.DeepEqual(persisted, creditHistory) {
		t.Fatal("重启丢失署名历史", persisted)
	}
	trackHistory, err := s.CreditHistory(ctx, "track", trackID, 0, 100)
	check(t, err)
	if len(trackHistory) != 1 || !reflect.DeepEqual(trackHistory[0].Source, &trackCredit.Source) || trackHistory[0].ArtistID != another.ID {
		t.Fatal("重启丢失独立曲目署名来源", trackHistory)
	}
	// 固定历史记录恢复不要求旧来源仍在线；同时验证顺序、同值异源、跨对象及幂等。
	input := CreditRestoreRequest{HistoryIDs: []int64{persisted[2].ID, persisted[0].ID}}
	if err = s.RestoreCredits(ctx, "release", other.ID, input); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("跨发行恢复署名", err)
	}
	check(t, s.SetMetadataMode(ctx, "release", id, MetadataModeRequest{Field: "credits", Mode: "cleared"}))
	check(t, s.RestoreCredits(ctx, "release", id, input))
	check(t, s.RestoreCredits(ctx, "release", id, input))
	afterRestore, err := s.CreditHistory(ctx, "release", id, 0, 100)
	check(t, err)
	if len(afterRestore) != len(persisted)+2 || afterRestore[len(persisted)].RestoredFromID == nil || *afterRestore[len(persisted)].RestoredFromID != persisted[2].ID || !reflect.DeepEqual(afterRestore[len(persisted)+1].Source, persisted[0].Source) {
		t.Fatal("完整顺序恢复或来源错误", afterRestore)
	}
	view, err := s.EffectiveMetadata(ctx, "release", id)
	check(t, err)
	effective := effectiveByField(t, view, "album_credits")
	if effective.Mode != "default" || len(effective.CreditEvidence) != 2 || effective.CreditEvidence[0].ArtistID != another.ID || effective.CreditEvidence[1].ArtistID != artist.ID {
		t.Fatal("恢复未恢复默认投影或顺序", effective)
	}
	invalidRestore := CreditRestoreRequest{HistoryIDs: []int64{persisted[0].ID, persisted[0].ID}}
	if err = s.RestoreCredits(ctx, "release", id, invalidRestore); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("重复历史 ID", err)
	}
	check(t, s.RestoreCredits(ctx, "track", trackID, CreditRestoreRequest{HistoryIDs: []int64{}}))
	check(t, s.RestoreCredits(ctx, "track", trackID, CreditRestoreRequest{HistoryIDs: []int64{trackHistory[0].ID}}))
	trackAfter, err := s.CreditHistory(ctx, "track", trackID, 0, 100)
	check(t, err)
	if len(trackAfter) != 2 || trackAfter[0].EndedAt == nil || trackAfter[1].RestoredFromID == nil || *trackAfter[1].RestoredFromID != trackHistory[0].ID || !reflect.DeepEqual(trackAfter[1].Source, trackHistory[0].Source) {
		t.Fatal("空列表解除及离线恢复失败", trackAfter)
	}
	check(t, s.Close())
	s, err = Open(ctx, data)
	check(t, err)
	reopened, err := s.CreditHistory(ctx, "release", id, 0, 100)
	check(t, err)
	if !reflect.DeepEqual(reopened, afterRestore) {
		t.Fatal("重启丢失恢复记录", reopened)
	}
}

func TestMetadataAdoptNumber(t *testing.T) {
	tags := []string{"DISCNUMBER=02/3", "TRACKNUMBER=08/12", "TOTALTRACKS=12", "TRACKNUMBER=A1", "GENRE=Folk", "GENRE=Rock"}
	for _, tc := range []struct {
		kind, field string
		pos         int
		want        any
	}{
		{"release", "declared_total", 0, int64(3)},
		{"disc", "number", 0, int64(2)},
		{"disc", "raw_number", 0, "02/3"},
		{"disc", "declared_total", 1, int64(12)},
		{"disc", "declared_total", 2, int64(12)},
		{"track", "number", 1, int64(8)},
		{"track", "raw_number", 3, "A1"},
	} {
		got, err := adoptedValue(tc.kind, tc.field, tags, []MetadataRawSelection{{Position: tc.pos, Comment: tags[tc.pos]}})
		check(t, err)
		if !reflect.DeepEqual(got, tc.want) {
			t.Fatal(tc, got)
		}
	}
	if _, err := adoptedValue("track", "number", tags, []MetadataRawSelection{{Position: 3, Comment: tags[3]}}); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("无规范编号仍采用", err)
	}
	got, err := adoptedValue("release", "genres", tags, []MetadataRawSelection{{Position: 5, Comment: tags[5]}, {Position: 4, Comment: tags[4]}})
	check(t, err)
	if !reflect.DeepEqual(got, []string{"Rock", "Folk"}) {
		t.Fatal("选择顺序丢失", got)
	}
}

package archive

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/sunxu/discavium/internal/cue"
)

func TestCUEInitialPerformerEvidence(t *testing.T) {
	ctx := t.Context()
	sheet := "TITLE \"Album\"\nPERFORMER \"Same\"\nPERFORMER \"Same\"\nFILE \"A.flac\" WAVE\nTRACK 01 AUDIO\nPERFORMER \"Alias\"\nINDEX 01 00:00:00\nTRACK 02 AUDIO\nPERFORMER \"Conflict A\"\nPERFORMER \"Conflict B\"\nINDEX 01 00:00:01\n"
	s, req, root, _, audio, raw := cueAuthorizedFixtureText(t, cue.EncodingUTF8, sheet)
	first, err := s.CreateArtist(ctx, Artist{Name: "Same"})
	check(t, err)
	second, err := s.CreateArtist(ctx, Artist{Name: "Same"})
	check(t, err)
	if first.ID == second.ID {
		t.Fatal("同名 Artist 未保持独立")
	}
	p, err := s.PreviewCUERegistration(ctx, req)
	check(t, err)
	want := []CUEPerformerCandidate{{0, "Same", []int{2, 3}}, {1, "Alias", []int{6}}}
	if !reflect.DeepEqual(p.InitialCredits, want) {
		t.Fatal("署名候选歧义/重复不符", p.InitialCredits)
	}
	reg := CUERegistrationInput{NewRelease: p.DraftRelease, NewDisc: p.DraftDisc, Additions: []ReleaseTrack{*p.Tracks[0].Draft, *p.Tracks[1].Draft}}
	input := ReviewedCUE{RequestKey: "v050-cue-performer-01", Preview: req, Token: p.Preview.Token, Coverage: "partial", Registration: &reg}
	epoch := readProjectionTestEpoch(t, s.db, 0)
	for _, bad := range [][]CUEPerformerSelection{
		{{CUEPerformerCandidate{0, "Same", []int{2}}, first.ID, nil}},
		{{CUEPerformerCandidate{1, "Wrong", []int{6}}, first.ID, nil}},
		{{CUEPerformerCandidate{2, "Conflict A", []int{9}}, first.ID, nil}},
		{{want[0], 999999, nil}},
		{{want[0], first.ID, nil}, {want[0], second.ID, nil}},
	} {
		reg.AdoptedCredits = bad
		if _, err := s.ConfirmCUE(ctx, input); !errors.Is(err, ErrReleaseConflict) && !errors.Is(err, ErrInvalidReleaseData) {
			t.Fatal("伪造或重复署名未拒绝", bad, err)
		}
	}
	for _, table := range []string{"release", "disc", "release_track", "release_artist_credit", "track_artist_credit", "cue_confirmation", "track_asset_link"} {
		var n int
		check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&n))
		if n != 0 {
			t.Fatal("失败事务残留", table, n)
		}
	}
	if readProjectionTestEpoch(t, s.db, 0) != epoch {
		t.Fatal("拒绝后代际变化")
	}
	reg.AdoptedCredits = []CUEPerformerSelection{{want[0], second.ID, nil}, {want[1], first.ID, nil}}
	out, err := s.ConfirmCUE(ctx, input)
	check(t, err)
	id, t1, t2 := out.Registration.Target.Release.ID, out.Registration.AddedTrackIDs[0], out.Registration.AddedTrackIDs[1]
	if len(out.Registration.InitialCredits) != 2 || out.Registration.InitialCredits[1].TargetID != t1 {
		t.Fatal("收据未绑定真实目标", out.Registration)
	}
	assertSource := func(store *Store, kind string, target, artist int64, name string, lines []int) CreditHistory {
		t.Helper()
		rows, err := store.CreditHistory(ctx, kind, target, 0, 50)
		check(t, err)
		for _, row := range rows {
			if row.EndedAt != nil {
				continue
			}
			if row.ArtistID != artist || row.CreditedName != name || row.Role != nil || row.JoinPhrase != "" || row.Source != nil || row.CUEInitial == nil || row.CUEInitial.RequestKey != input.RequestKey || row.CUEInitial.CUEVersionID != req.CUE.VersionID || row.CUEInitial.CUESHA256 != out.Preview.CUESHA256 {
				t.Fatal("署名来源不符", row)
			}
			var actual []int
			for _, field := range row.CUEInitial.Fields {
				actual = append(actual, field.Line)
			}
			if !reflect.DeepEqual(actual, lines) {
				t.Fatal("原始行不符", actual, lines)
			}
			return row
		}
		t.Fatal("缺少活动署名")
		return CreditHistory{}
	}
	assertSource(s, "release", id, second.ID, "Same", []int{2, 3})
	initial := assertSource(s, "track", t1, first.ID, "Alias", []int{6})
	unselected, err := s.TrackCredits(ctx, t2)
	check(t, err)
	if len(unselected) != 0 {
		t.Fatal("未采用署名被自动写入", unselected)
	}
	check(t, s.SetTrackCredits(ctx, t1, []ArtistCredit{{ArtistID: second.ID, CreditedName: "Alias"}}))
	rows, err := s.CreditHistory(ctx, "track", t1, 0, 50)
	check(t, err)
	if len(rows) != 2 || rows[1].CUEInitial != nil || rows[0].EndedAt == nil {
		t.Fatal("人工编辑篡改原历史", rows)
	}
	check(t, s.RestoreCredits(ctx, "track", t1, CreditRestoreRequest{HistoryIDs: []int64{initial.ID}}))
	restored := assertSource(s, "track", t1, first.ID, "Alias", []int{6})
	if restored.RestoredFromID == nil || *restored.RestoredFromID != initial.ID {
		t.Fatal("恢复链丢失", restored)
	}
	// 同一确认重放不得重写后来管理历史。
	again, err := s.ConfirmCUE(ctx, input)
	check(t, err)
	if !reflect.DeepEqual(out, again) {
		t.Fatal("重放收据变化")
	}
	if got := assertSource(s, "track", t1, first.ID, "Alias", []int{6}); got.ID != restored.ID {
		t.Fatal("重放改变历史")
	}
	for name, want := range map[string][]byte{"A.flac": audio, "A.cue": raw} {
		got, err := os.ReadFile(filepath.Join(root, name))
		check(t, err)
		if !bytes.Equal(got, want) {
			t.Fatal("原件变化", name)
		}
	}
	backup, _, err := s.CreateBackup(ctx)
	check(t, err)
	dir, err := RestoreBackup(ctx, backup, t.TempDir())
	check(t, err)
	rs, err := Open(ctx, dir)
	check(t, err)
	defer rs.Close()
	assertSource(rs, "release", id, second.ID, "Same", []int{2, 3})
	assertSource(rs, "track", t1, first.ID, "Alias", []int{6})
	t.Log("V050_CUE_PERFORMER_PASS explicit=true same_name_distinct=true ambiguity=true rollback=true history=true restore=true replay=true backup=true source_unchanged=true")
}

func TestCUEAtomicNewArtistDrafts(t *testing.T) {
	ctx := t.Context()
	sheet := "TITLE \"Album\"\nPERFORMER \"Same\"\nFILE \"A.flac\" WAVE\nTRACK 01 AUDIO\nPERFORMER \"Alias\"\nINDEX 01 00:00:00\nTRACK 02 AUDIO\nPERFORMER \"Same\"\nINDEX 01 00:00:01\n"
	s, req, root, _, audio, raw := cueAuthorizedFixtureText(t, cue.EncodingUTF8, sheet)
	existing, err := s.CreateArtist(ctx, Artist{Name: "Same"})
	check(t, err)
	p, err := s.PreviewCUERegistration(ctx, req)
	check(t, err)
	if len(p.InitialCredits) != 3 {
		t.Fatal("候选不完整", p.InitialCredits)
	}
	reg := CUERegistrationInput{NewRelease: p.DraftRelease, NewDisc: p.DraftDisc, Additions: []ReleaseTrack{*p.Tracks[0].Draft, *p.Tracks[1].Draft}}
	input := ReviewedCUE{RequestKey: "v050-cue-new-artist-01", Preview: req, Token: p.Preview.Token, Coverage: "partial", Registration: &reg}
	draft := func(i, key int, name string) CUEPerformerSelection {
		return CUEPerformerSelection{CUEPerformerCandidate: p.InitialCredits[i], NewArtist: &CUEArtistDraft{Key: key, Name: name}}
	}
	epoch := readProjectionTestEpoch(t, s.db, 0)
	assertUnchanged := func() {
		t.Helper()
		artists, err := s.Artists(ctx, 0, 50)
		check(t, err)
		if len(artists) != 1 || artists[0] != existing || readProjectionTestEpoch(t, s.db, 0) != epoch {
			t.Fatal("失败后残留身份或代际", artists)
		}
		for _, table := range []string{"release", "disc", "release_track", "release_artist_credit", "track_artist_credit", "cue_confirmation", "track_asset_link"} {
			var n int
			check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&n))
			if n != 0 {
				t.Fatal("失败后残留", table, n)
			}
		}
	}
	both := draft(0, 1, "Same")
	both.ArtistID = existing.ID
	for _, bad := range [][]CUEPerformerSelection{
		{draft(0, 1, "Same"), draft(1, 1, "Different")},
		{draft(0, 1, "Same"), {CUEPerformerCandidate: p.InitialCredits[1], ArtistID: existing.ID + 1}},
		{draft(0, 1, "Same"), draft(1, 0, "Same")},
		{draft(0, 1, "Same"), draft(1, 2, " ")},
		{both},
	} {
		reg.AdoptedCredits = bad
		if _, err := s.ConfirmCUE(ctx, input); !errors.Is(err, ErrReleaseConflict) && !errors.Is(err, ErrInvalidReleaseData) {
			t.Fatal("不一致草案未拒绝", bad, err)
		}
		assertUnchanged()
	}
	reg.AdoptedCredits = []CUEPerformerSelection{draft(0, 1, "Same"), draft(1, 1, "Same"), draft(2, 2, "Same")}
	out, err := s.ConfirmCUE(ctx, input)
	check(t, err)
	got := out.Registration.InitialCredits
	if len(got) != 3 || got[0].ArtistID == existing.ID || got[0].ArtistID != got[1].ArtistID || got[2].ArtistID == got[0].ArtistID || got[2].ArtistID == existing.ID {
		t.Fatal("草案复用或同名隔离错误", got)
	}
	artists, err := s.Artists(ctx, 0, 50)
	check(t, err)
	if len(artists) != 3 {
		t.Fatal("新建身份数量错误", artists)
	}
	for _, v := range got {
		kind := "track"
		if v.TrackNumber == 0 {
			kind = "release"
		}
		rows, err := s.CreditHistory(ctx, kind, v.TargetID, 0, 50)
		check(t, err)
		if len(rows) != 1 || rows[0].ArtistID != v.ArtistID || rows[0].CreditedName != v.Value || rows[0].CUEInitial == nil || rows[0].CUEInitial.RequestKey != input.RequestKey {
			t.Fatal("新建身份与原署名证据丢失", rows)
		}
	}
	again, err := s.ConfirmCUE(ctx, input)
	check(t, err)
	if !reflect.DeepEqual(out, again) {
		t.Fatal("重放改变收据")
	}
	artistsAgain, err := s.Artists(ctx, 0, 50)
	check(t, err)
	if !reflect.DeepEqual(artists, artistsAgain) {
		t.Fatal("重放创建重复 Artist")
	}
	reg.AdoptedCredits[2].NewArtist.Name = "changed"
	if _, err := s.ConfirmCUE(ctx, input); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("同请求键更换草案未拒绝", err)
	}
	for name, want := range map[string][]byte{"A.flac": audio, "A.cue": raw} {
		data, err := os.ReadFile(filepath.Join(root, name))
		check(t, err)
		if !bytes.Equal(data, want) {
			t.Fatal("原件变化", name)
		}
	}
	t.Log("V050_CUE_NEW_ARTIST_PASS shared_explicit=true same_name_distinct=true rollback=true replay=true provenance=true source_unchanged=true")
}

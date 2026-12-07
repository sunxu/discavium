package archive

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/sunxu/discavium/internal/cue"
)

func TestCUEInitialREMAdoption(t *testing.T) {
	ctx := t.Context()
	sheet := "TITLE \"Album\"\nREM GENRE Art Pop\nREM GENRE Folk\nREM COMMENT Album note\nREM COMMENT Album note\nFILE \"A.flac\" WAVE\nTRACK 01 AUDIO\nTITLE \"One\"\nREM GENRE Jazz\nREM GENRE Jazz\nREM COMMENT Track note\nINDEX 01 00:00:00\nTRACK 02 AUDIO\nTITLE \"Two\"\nREM COMMENT Conflict A\nREM COMMENT Conflict B\nINDEX 01 00:00:01\n"
	s, req, root, _, audio, raw := cueAuthorizedFixtureText(t, cue.EncodingUTF8, sheet)
	p, err := s.PreviewCUERegistration(ctx, req)
	check(t, err)
	var selected []CUEInitialSelection
	for _, v := range p.InitialFields {
		if v.Field == "genres" || v.Field == "comment" {
			selected = append(selected, v.CUEInitialSelection)
		}
	}
	want := []CUEInitialSelection{
		{0, "genres", []int{2, 3}, []string{"Art Pop", "Folk"}},
		{0, "comment", []int{4, 5}, []string{"Album note"}},
		{1, "genres", []int{9, 10}, []string{"Jazz", "Jazz"}},
		{1, "comment", []int{11}, []string{"Track note"}},
	}
	if !reflect.DeepEqual(selected, want) {
		t.Fatal("多值顺序、重复声明或单值冲突错误", selected)
	}
	reg := CUERegistrationInput{NewRelease: p.DraftRelease, NewDisc: p.DraftDisc, Additions: []ReleaseTrack{*p.Tracks[0].Draft, *p.Tracks[1].Draft}}
	in := ReviewedCUE{RequestKey: "v050-cue-rem-01", Preview: req, Token: p.Preview.Token, Coverage: "partial", Registration: &reg}
	epoch := readProjectionTestEpoch(t, s.db, 0)
	for _, bad := range [][]CUEInitialSelection{
		{{0, "genres", []int{2, 3}, []string{"Folk", "Art Pop"}}},
		{{0, "genres", []int{2}, []string{"Art Pop"}}},
		{{0, "comment", []int{4, 5}, []string{"Other"}}},
		{{2, "comment", []int{15}, []string{"Conflict A"}}},
		{want[0], want[0]},
	} {
		reg.AdoptedFields = bad
		if _, err := s.ConfirmCUE(ctx, in); !errors.Is(err, ErrReleaseConflict) && !errors.Is(err, ErrInvalidReleaseData) {
			t.Fatal("伪造或冲突未拒绝", bad, err)
		}
	}
	all := reg.Additions
	reg.Additions = all[1:]
	reg.AdoptedFields = []CUEInitialSelection{want[2]}
	if _, err := s.ConfirmCUE(ctx, in); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("未选择新轨被采用", err)
	}
	reg.Additions = all
	for _, table := range []string{"release", "disc", "release_track", "cue_confirmation", "metadata_change", "track_asset_link"} {
		var n int
		check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&n))
		if n != 0 {
			t.Fatal("失败后残留", table, n)
		}
	}
	if readProjectionTestEpoch(t, s.db, 0) != epoch {
		t.Fatal("失败后代际变化")
	}
	reg.AdoptedFields = selected
	out, err := s.ConfirmCUE(ctx, in)
	check(t, err)
	id, t1, t2 := out.Registration.Target.Release.ID, out.Registration.AddedTrackIDs[0], out.Registration.AddedTrackIDs[1]
	if len(out.Registration.InitialAdoptions) != len(want) {
		t.Fatal("收据丢失", out)
	}
	assertFields := func(store *Store, kind string, id int64, genres []string, comment *string) {
		t.Helper()
		v, err := store.MetadataFields(ctx, kind, id)
		check(t, err)
		if !reflect.DeepEqual(v.Genres, genres) || !reflect.DeepEqual(v.Comment, comment) || v.Composers != nil || v.DeclaredTotal != nil {
			t.Fatal("管理字段不符", v)
		}
		history, err := store.MetadataChanges(ctx, kind, id, 0, 50)
		check(t, err)
		if len(history) != 0 {
			t.Fatal("初始登记伪造修改历史", history)
		}
	}
	album, track := "Album note", "Track note"
	assertFields(s, "release", id, want[0].Values, &album)
	assertFields(s, "track", t1, want[2].Values, &track)
	assertFields(s, "track", t2, nil, nil)
	assertSource := func(kind string, target int64, field string, expected []int, inherited bool) {
		t.Helper()
		v, err := s.EffectiveMetadata(ctx, kind, target)
		check(t, err)
		for _, f := range v.Fields {
			if f.Field != field {
				continue
			}
			if f.Origin != "cue_initial" || f.CUEInitial == nil || f.Inherited != inherited || f.CUEInitial.RequestKey != in.RequestKey {
				t.Fatal("来源不符", f)
			}
			var lines []int
			for _, raw := range f.CUEInitial.Fields {
				lines = append(lines, raw.Line)
			}
			if !reflect.DeepEqual(lines, expected) {
				t.Fatal("原始行不符", lines, expected)
			}
			return
		}
		t.Fatal("生效字段缺失", field)
	}
	assertSource("release", id, "genres", want[0].Lines, false)
	assertSource("release", id, "comment", want[1].Lines, false)
	assertSource("track", t1, "genres", want[2].Lines, false)
	assertSource("track", t1, "comment", want[3].Lines, false)
	assertSource("track", t2, "genres", want[0].Lines, true)
	preview, err := s.PreviewParentImpact(ctx, id, ParentImpactRequest{Kind: "release", ParentID: id, Field: "genres", Operation: "set", Value: json.RawMessage(`["Other"]`)})
	check(t, err)
	for _, item := range preview.Items {
		if len(item.Before) == 0 {
			continue
		}
		if len(item.After) != 1 || item.Before[0].CUEInitial == nil {
			t.Fatal("预览丢失真实来源", item)
		}
		if item.Kind == "track" && item.ID == t1 {
			if item.Changed || item.After[0].CUEInitial == nil {
				t.Fatal("独立曲目被错误覆盖", item)
			}
		} else if !item.Changed || item.After[0].CUEInitial != nil {
			t.Fatal("未提交的值伪造原始来源", item)
		}
	}
	v, err := s.MetadataFields(ctx, "release", id)
	check(t, err)
	v.Genres = []string{"Other"}
	check(t, s.SetMetadataFields(ctx, "release", id, v))
	preview, err = s.PreviewParentImpact(ctx, id, ParentImpactRequest{Kind: "release", ParentID: id, Field: "genres", Operation: "set", Value: json.RawMessage(`["Art Pop","Folk"]`)})
	check(t, err)
	if preview.Items[0].After[0].CUEInitial != nil {
		t.Fatal("人工同值预览伪造来源")
	}
	v.Genres = want[0].Values
	check(t, s.SetMetadataFields(ctx, "release", id, v))
	effective, err := s.EffectiveMetadata(ctx, "release", id)
	check(t, err)
	for _, f := range effective.Fields {
		if f.Field == "genres" && (f.Origin != "manual" || f.CUEInitial != nil) {
			t.Fatal("人工同值伪造来源", f)
		}
	}
	history, err := s.MetadataChanges(ctx, "release", id, 0, 50)
	check(t, err)
	if len(history) != 2 {
		t.Fatal("修改历史数量不符", history)
	}
	check(t, s.RestoreMetadata(ctx, "release", id, MetadataRestoreRequest{HistoryID: history[0].ID, Side: "baseline"}))
	assertSource("release", id, "genres", want[0].Lines, false)
	assertSource("track", t2, "genres", want[0].Lines, true)
	t.Log("V050_CUE_REM_PROVENANCE_PASS inherited=true parent_preview=true manual_same_value=true restore=true")
	replay, err := s.ConfirmCUE(ctx, in)
	check(t, err)
	if !reflect.DeepEqual(out, replay) {
		t.Fatal("重放改变收据")
	}
	for name, want := range map[string][]byte{"A.cue": raw, "A.flac": audio} {
		got, err := os.ReadFile(filepath.Join(root, name))
		check(t, err)
		if !bytes.Equal(got, want) {
			t.Fatal("原件变化", name)
		}
	}
	t.Log("V050_CUE_REM_ADOPTION_PASS ordered=true duplicate=true conflict=true explicit=true rollback=true replay=true no_fake_history=true source_unchanged=true")
}

func TestCUEInitialREMBounds(t *testing.T) {
	sheet := "TITLE Album\n" + strings.Repeat("REM GENRE Folk\n", 33) + "REM COMMENT A\nREM COMMENT B\nFILE \"A.flac\" WAVE\nTRACK 01 AUDIO\nINDEX 01 00:00:00\n"
	doc, err := cue.ParseDocument(sheet)
	check(t, err)
	p, err := proposeCUERegistration(CUEPreview{Tracks: []CUETrackPreview{{Number: 1, Confirmable: true}}}, doc)
	check(t, err)
	for _, f := range p.InitialFields {
		if f.Field == "genres" || f.Field == "comment" {
			t.Fatal("超限或冲突被截断", f)
		}
	}
	t.Log("V050_CUE_REM_BOUNDS_PASS overflow_rejected=true conflict_unknown=true")
}

package archive

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/sunxu/discavium/internal/cue"
)

func TestCUEInitialExtraMetadata(t *testing.T) {
	ctx := t.Context()
	sheet := "TITLE \"Album\"\nREM COMMENT Album note\nREM COMMENT Album note\nREM GENRE Rock\nREM GENRE Pop\nREM GENRE Rock\nFILE \"A.flac\" WAVE\nTRACK 01 AUDIO\nTITLE \"One\"\nREM COMMENT Track note\nREM GENRE Jazz\nINDEX 01 00:00:00\nTRACK 02 AUDIO\nTITLE \"Two\"\nREM COMMENT Conflict A\nREM COMMENT Conflict B\nINDEX 01 00:00:01\n"
	s, req, root, _, audio, raw := cueAuthorizedFixtureText(t, cue.EncodingUTF8, sheet)
	p, err := s.PreviewCUERegistration(ctx, req)
	check(t, err)
	find := func(n int, field string) CUEInitialSelection {
		t.Helper()
		for _, v := range p.InitialFields {
			if v.TrackNumber == n && v.Field == field {
				return v.CUEInitialSelection
			}
		}
		t.Fatal("缺少候选", n, field)
		return CUEInitialSelection{}
	}
	for _, v := range p.InitialFields {
		if v.TrackNumber == 2 && v.Field == "comment" {
			t.Fatal("冲突备注不应成为候选", v)
		}
	}
	album := find(0, "comment")
	track := find(1, "comment")
	if !reflect.DeepEqual(album.Values, []string{"Album note", "Album note"}) || !reflect.DeepEqual(album.Lines, []int{2, 3}) {
		t.Fatal("重复原始证据丢失", album)
	}
	reg := CUERegistrationInput{NewRelease: p.DraftRelease, NewDisc: p.DraftDisc, Additions: []ReleaseTrack{*p.Tracks[0].Draft, *p.Tracks[1].Draft}}
	input := ReviewedCUE{RequestKey: "v050-cue-extra-fields", Preview: req, Token: p.Preview.Token, Coverage: "partial", Registration: &reg}
	epoch := readProjectionTestEpoch(t, s.db, 0)
	forged := album
	forged.Values = []string{"Wrong", "Album note"}
	reg.AdoptedFields = []CUEInitialSelection{forged}
	if _, err = s.ConfirmCUE(ctx, input); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("伪造值未拒绝", err)
	}
	if readProjectionTestEpoch(t, s.db, 0) != epoch {
		t.Fatal("拒绝后代际变化")
	}
	genre := find(0, "genres")
	localGenre := find(1, "genres")
	if !reflect.DeepEqual(genre.Values, []string{"Rock", "Pop", "Rock"}) {
		t.Fatal("多值原始证据丢失", genre)
	}
	forged = genre
	forged.Values = []string{"Pop", "Rock", "Rock"}
	reg.AdoptedFields = []CUEInitialSelection{forged}
	if _, err = s.ConfirmCUE(ctx, input); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("调换多值顺序未拒绝", err)
	}
	reg.AdoptedFields = []CUEInitialSelection{album, track, genre, localGenre}
	out, err := s.ConfirmCUE(ctx, input)
	check(t, err)
	id := out.Registration.Target.Release.ID
	t1, t2 := out.Registration.AddedTrackIDs[0], out.Registration.AddedTrackIDs[1]
	assertField := func(store *Store, kind string, id int64, field, value, origin string, lines int) {
		t.Helper()
		v, err := store.EffectiveMetadata(ctx, kind, id)
		check(t, err)
		for _, f := range v.Fields {
			if f.Field != field {
				continue
			}
			if string(f.Value) != value || f.Origin != origin {
				t.Fatal(field, string(f.Value), f.Origin, value, origin)
			}
			if lines > 0 && (f.CUEInitial == nil || len(f.CUEInitial.Fields) != lines || f.CUEInitial.RequestKey != input.RequestKey) {
				t.Fatal("来源不完整", f)
			}
			if lines == 0 && f.CUEInitial != nil {
				t.Fatal("伪造来源", f)
			}
			return
		}
		t.Fatal("缺少字段", field)
	}
	assertField(s, "release", id, "comment", `"Album note"`, "cue_initial", 2)
	assertField(s, "track", t1, "comment", `"Track note"`, "cue_initial", 1)
	assertField(s, "track", t2, "comment", "null", "unknown", 0)
	assertField(s, "release", id, "genres", `["Rock","Pop","Rock"]`, "cue_initial", 3)
	assertField(s, "track", t1, "genres", `["Jazz"]`, "cue_initial", 1)
	assertField(s, "track", t2, "genres", `["Rock","Pop","Rock"]`, "cue_initial", 3)
	history, err := s.MetadataChanges(ctx, "release", id, 0, 50)
	check(t, err)
	if len(history) != 0 {
		t.Fatal("伪造初始编辑历史", history)
	}
	change, err := s.MetadataFields(ctx, "release", id)
	check(t, err)
	manual := "Manual"
	change.Comment = &manual
	check(t, s.SetMetadataFields(ctx, "release", id, change))
	manual = "Album note"
	check(t, s.SetMetadataFields(ctx, "release", id, change))
	assertField(s, "release", id, "comment", `"Album note"`, "manual", 0)
	history, err = s.MetadataChanges(ctx, "release", id, 0, 50)
	check(t, err)
	check(t, s.RestoreMetadata(ctx, "release", id, MetadataRestoreRequest{HistoryID: history[0].ID, Side: "baseline"}))
	assertField(s, "release", id, "comment", `"Album note"`, "cue_initial", 2)
	batchReq := ParentImpactRequest{Kind: "release", ParentID: id, Field: "comment", Operation: "set", Value: json.RawMessage(`"Changed"`)}
	batch, err := s.PreviewParentImpact(ctx, id, batchReq)
	check(t, err)
	if batch.Items[0].Before[0].CUEInitial == nil || batch.Items[0].After[0].CUEInitial != nil {
		t.Fatal("批次来源不符")
	}
	done, err := s.ConfirmParentImpact(ctx, id, ParentImpactConfirm{RequestKey: "v050-cue-comment-batch", Token: batch.Token, Request: batchReq})
	check(t, err)
	_, err = s.RestoreMetadataBatch(ctx, id, done.ID)
	check(t, err)
	assertField(s, "release", id, "comment", `"Album note"`, "cue_initial", 2)
	genreReq := ParentImpactRequest{Kind: "release", ParentID: id, Field: "genres", Operation: "set", Value: json.RawMessage(`["Changed"]`)}
	genreBatch, err := s.PreviewParentImpact(ctx, id, genreReq)
	check(t, err)
	for _, item := range genreBatch.Items {
		if item.Kind == "disc" {
			continue
		}
		if len(item.Before) != 1 || item.Before[0].CUEInitial == nil {
			t.Fatal("多值来源丢失", item)
		}
		if item.ID == t1 && item.Kind == "track" {
			if item.After[0].CUEInitial == nil || item.Changed {
				t.Fatal("局部流派不应受父层编辑影响", item)
			}
		} else if item.After[0].CUEInitial != nil {
			t.Fatal("父层拟编辑值伪造来源", item)
		}
	}
	genreDone, err := s.ConfirmParentImpact(ctx, id, ParentImpactConfirm{RequestKey: "v050-cue-genre-batch", Token: genreBatch.Token, Request: genreReq})
	check(t, err)
	assertField(s, "track", t2, "genres", `["Changed"]`, "manual", 0)
	_, err = s.RestoreMetadataBatch(ctx, id, genreDone.ID)
	check(t, err)
	assertField(s, "track", t2, "genres", `["Rock","Pop","Rock"]`, "cue_initial", 3)
	again, err := s.ConfirmCUE(ctx, input)
	check(t, err)
	if !reflect.DeepEqual(out, again) {
		t.Fatal("重放收据变化")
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
	restored, err := RestoreBackup(ctx, backup, t.TempDir())
	check(t, err)
	rs, err := Open(ctx, restored)
	check(t, err)
	defer rs.Close()
	assertField(rs, "release", id, "comment", `"Album note"`, "cue_initial", 2)
	assertField(rs, "track", t2, "genres", `["Rock","Pop","Rock"]`, "cue_initial", 3)
	t.Log("V050_CUE_GENRE_PASS ordered=true duplicate=true forged_order_rejected=true local_override=true inherited=true parent_restore=true backup=true source_unchanged=true")
	t.Log("V050_CUE_COMMENT_PASS explicit=true conflict_rejected=true provenance=true restore=true batch_restore=true replay=true backup=true source_unchanged=true")
}

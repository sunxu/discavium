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

func TestCUEInitialFieldEvidence(t *testing.T) {
	ctx := t.Context()
	sheet := "TITLE \"原始专辑\"\nTITLE \"原始专辑\"\nREM DATE 2020-04\nCATALOG 1234567890123\nFILE \"A.flac\" WAVE\nTRACK 01 AUDIO\nTITLE \"原始一\"\nINDEX 01 00:00:00\nTRACK 02 AUDIO\nTITLE \"原始二\"\nINDEX 01 00:00:01\n"
	s, req, root, _, audio, raw := cueAuthorizedFixtureText(t, cue.EncodingUTF8, sheet)
	p, err := s.PreviewCUERegistration(ctx, req)
	check(t, err)
	want := []CUEInitialField{
		{CUEInitialSelection{0, "title", []int{1, 2}, nil}, "原始专辑"},
		{CUEInitialSelection{0, "release_date", []int{3}, nil}, "2020-04"},
		{CUEInitialSelection{1, "title", []int{7}, nil}, "原始一"},
		{CUEInitialSelection{2, "title", []int{10}, nil}, "原始二"},
	}
	if !reflect.DeepEqual(p.InitialFields, want) || p.DraftRelease.Date != nil || p.DraftRelease.CatalogNumber != nil {
		t.Fatal("候选或未选字段不符", p.InitialFields, p.DraftRelease)
	}
	r := *p.DraftRelease
	date := "2020-04"
	r.Date = &date
	reg := CUERegistrationInput{NewRelease: &r, NewDisc: p.DraftDisc, Additions: []ReleaseTrack{*p.Tracks[0].Draft, *p.Tracks[1].Draft}}
	input := ReviewedCUE{RequestKey: "v050-cue-initial-fields-01", Preview: req, Token: p.Preview.Token, Coverage: "partial", Registration: &reg}
	epoch := readProjectionTestEpoch(t, s.db, 0)
	for _, invalid := range [][]CUEInitialSelection{
		{{0, "title", []int{1}, nil}},
		{{0, "release_date", []int{4}, nil}},
		{{0, "catalog_number", []int{4}, nil}},
		{{2, "title", []int{7}, nil}},
		{want[0].CUEInitialSelection, want[0].CUEInitialSelection},
	} {
		bad := reg
		bad.AdoptedFields = invalid
		req := input
		req.Registration = &bad
		if _, err := s.ConfirmCUE(ctx, req); !errors.Is(err, ErrReleaseConflict) && !errors.Is(err, ErrInvalidReleaseData) {
			t.Fatal("伪造或重复来源未拒绝", invalid, err)
		}
	}
	bad := reg
	different := r
	different.Title = "人工修改"
	bad.NewRelease = &different
	bad.AdoptedFields = []CUEInitialSelection{want[0].CUEInitialSelection}
	badInput := input
	badInput.Registration = &bad
	if _, err := s.ConfirmCUE(ctx, badInput); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("人工值冒充采用", err)
	}
	for _, table := range []string{"release", "disc", "release_track", "cue_confirmation", "track_asset_link"} {
		var n int
		check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&n))
		if n != 0 {
			t.Fatal("拒绝后残留写入", table, n)
		}
	}
	if readProjectionTestEpoch(t, s.db, 0) != epoch {
		t.Fatal("拒绝后代际变化")
	}
	reg.AdoptedFields = []CUEInitialSelection{want[0].CUEInitialSelection, want[1].CUEInitialSelection, want[2].CUEInitialSelection}
	out, err := s.ConfirmCUE(ctx, input)
	check(t, err)
	id := out.Registration.Target.Release.ID
	t1, t2 := out.Registration.AddedTrackIDs[0], out.Registration.AddedTrackIDs[1]
	if len(out.Registration.InitialAdoptions) != 3 || out.Registration.InitialAdoptions[2].TargetID != t1 {
		t.Fatal("收据不符", out.Registration)
	}
	assertOrigin := func(store *Store, kind string, target int64, field, origin string) {
		t.Helper()
		m, err := store.EffectiveMetadata(ctx, kind, target)
		check(t, err)
		for _, row := range m.Fields {
			if row.Field != field {
				continue
			}
			if row.Origin != origin {
				t.Fatal(field, row.Origin, origin)
			}
			if origin == "cue_initial" {
				if row.CUEInitial == nil || row.CUEInitial.RequestKey != input.RequestKey || row.CUEInitial.CUEVersionID != req.CUE.VersionID || len(row.CUEInitial.Fields) == 0 || row.CUEInitial.CUESHA256 != out.Preview.CUESHA256 {
					t.Fatal("来源不完整", row)
				}
			} else if row.CUEInitial != nil {
				t.Fatal("伪造来源", row)
			}
			return
		}
		t.Fatal("缺少字段", field)
	}
	assertOrigin(s, "track", t1, "album_title", "cue_initial")
	assertOrigin(s, "track", t1, "release_date", "cue_initial")
	assertOrigin(s, "track", t1, "track_title", "cue_initial")
	assertOrigin(s, "track", t2, "track_title", "registered")
	history, err := s.MetadataChanges(ctx, "release", id, 0, 50)
	check(t, err)
	if len(history) != 0 {
		t.Fatal("补造初始修改历史", history)
	}
	current, err := s.Release(ctx, id)
	check(t, err)
	current.Title = "后来人工"
	check(t, s.UpdateRelease(ctx, current))
	current.Title = r.Title
	check(t, s.UpdateRelease(ctx, current))
	assertOrigin(s, "release", id, "album_title", "manual")
	history, err = s.MetadataChanges(ctx, "release", id, 0, 50)
	check(t, err)
	check(t, s.RestoreMetadata(ctx, "release", id, MetadataRestoreRequest{HistoryID: history[0].ID, Side: "baseline"}))
	assertOrigin(s, "release", id, "album_title", "cue_initial")
	history, err = s.MetadataChanges(ctx, "release", id, 0, 50)
	check(t, err)
	if len(history) != 3 || history[1].CUEInitial != nil || history[2].CUEInitial == nil {
		t.Fatal("恢复来源历史不符", history)
	}
	batchReq := ReleaseBatchRequest{ReleaseIDs: []int64{id}, Field: "release_date", Operation: "set", Value: json.RawMessage(`"2022"`)}
	batch, err := s.PreviewReleaseBatch(ctx, batchReq)
	check(t, err)
	for _, item := range batch.Items[0].Impact.Items {
		if item.Before[0].CUEInitial == nil || item.Before[0].Origin != "cue_initial" || item.After[0].CUEInitial != nil {
			t.Fatal("批次预览丢失或伪造来源", item)
		}
	}
	done, err := s.ConfirmReleaseBatch(ctx, ReleaseBatchConfirm{RequestKey: "v050-cue-initial-batch", Token: batch.Token, Request: batchReq})
	check(t, err)
	assertOrigin(s, "release", id, "release_date", "manual")
	_, err = s.RestoreReleaseBatch(ctx, done.ID)
	check(t, err)
	assertOrigin(s, "release", id, "release_date", "cue_initial")
	check(t, s.EndTrackAsset(ctx, out.Mappings[0].LinkID))
	again, err := s.ConfirmCUE(ctx, input)
	check(t, err)
	if !reflect.DeepEqual(out, again) {
		t.Fatal("重放收据改变")
	}
	assertOrigin(s, "track", t1, "track_title", "cue_initial")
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
	assertOrigin(rs, "track", t1, "track_title", "cue_initial")
	assertOrigin(rs, "track", t2, "track_title", "registered")
	t.Log("V050_CUE_INITIAL_FIELDS_PASS explicit=true duplicate_equal=true forged_rejected=true manual_same_text=true restore=true batch_restore=true ended_history=true backup=true source_unchanged=true")
}

func TestCUEInitialFieldAmbiguity(t *testing.T) {
	doc, err := cue.ParseDocument("TITLE \"A\"\nTITLE \"B\"\nREM DATE 2020-13\nFILE \"A.flac\" WAVE\nTRACK 01 AUDIO\nTITLE \"x\"\nTITLE \"y\"\nINDEX 01 00:00:00\n")
	check(t, err)
	p, err := proposeCUERegistration(CUEPreview{Tracks: []CUETrackPreview{{Number: 1, Confirmable: true}}}, doc)
	check(t, err)
	if len(p.InitialFields) != 0 {
		t.Fatal("歧义或无效日期被采用候选接受", p.InitialFields)
	}
	t.Log("V050_CUE_INITIAL_AMBIGUITY_PASS conflict=true invalid_date=true")
}

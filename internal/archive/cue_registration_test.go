package archive

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/sunxu/discavium/internal/cue"
)

func TestCUERegistrationProposal(t *testing.T) {
	ctx := t.Context()
	sheet := "TITLE \"原始专辑\"\nPERFORMER \"原始艺术家\"\nCATALOG 1234567890123\nFILE \"A.flac\" WAVE\nTRACK 01 AUDIO\nTITLE \"原始第一首\"\nINDEX 01 00:00:00\nTRACK 02 AUDIO\nTITLE \"原始第二首\"\nINDEX 01 00:00:01\n"
	s, req, root, _, audio, raw := cueAuthorizedFixtureText(t, cue.EncodingUTF8, sheet)
	epoch := readProjectionTestEpoch(t, s.db, 0)
	p, err := s.PreviewCUERegistration(ctx, req)
	check(t, err)
	if p.Preview.Target != nil || p.DraftRelease == nil || p.DraftRelease.ID != 0 || p.DraftRelease.Title != "原始专辑" || p.DraftRelease.CatalogNumber == nil || *p.DraftRelease.CatalogNumber != "1234567890123" || p.DraftDisc == nil || p.DraftDisc.Number != nil || len(p.Tracks) != 2 {
		t.Fatal("新建草案不符", p)
	}
	if p.Tracks[0].State != "new" || p.Tracks[0].Draft == nil || p.Tracks[0].Draft.Title == nil || *p.Tracks[0].Draft.Title != "原始第一首" || *p.Tracks[0].Draft.RawNumber != "01" || p.Tracks[1].State != "new" || p.Tracks[0].Draft.ID != 0 {
		t.Fatal("原始轨道草案不符", p.Tracks)
	}
	again, err := s.PreviewCUERegistration(ctx, req)
	check(t, err)
	if !reflect.DeepEqual(p, again) || epoch != readProjectionTestEpoch(t, s.db, 0) {
		t.Fatal("只读草案改变代际或不确定")
	}
	for _, table := range []string{"release", "disc", "release_track", "audio_asset", "archive_release_link", "track_asset_link", "cue_confirmation"} {
		var count int
		check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&count))
		if count != 0 {
			t.Fatal("草案写入", table, count)
		}
	}
	r, err := s.CreateRelease(ctx, Release{Title: "人工专辑"})
	check(t, err)
	d, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID})
	check(t, err)
	req.TargetDiscID = d.ID
	empty, err := s.PreviewCUERegistration(ctx, req)
	check(t, err)
	if empty.Preview.Target == nil || empty.Preview.Target.Tracks == nil || len(empty.Preview.Target.Tracks) != 0 || empty.Tracks[0].State != "missing" || empty.DraftRelease != nil {
		t.Fatal("空目标碟候选不符", empty)
	}
	n, title := int64(1), "人工第一首"
	first, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID, Number: &n, Title: &title})
	check(t, err)
	epoch = readProjectionTestEpoch(t, s.db, r.ID)
	partial, err := s.PreviewCUERegistration(ctx, req)
	check(t, err)
	if partial.Preview.Token == empty.Preview.Token || partial.Tracks[0].State != "existing" || partial.Tracks[0].Draft != nil || len(partial.Tracks[0].Existing) != 1 || partial.Tracks[0].Existing[0].Track.ID != first.ID || *partial.Tracks[0].Existing[0].Track.Title != title || partial.Tracks[1].State != "missing" || partial.Tracks[1].Draft.DiscID != d.ID || epoch != readProjectionTestEpoch(t, s.db, r.ID) {
		t.Fatal("部分目标未保护既有资料", partial)
	}
	_, err = s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID})
	check(t, err)
	unknown, err := s.PreviewCUERegistration(ctx, req)
	check(t, err)
	if unknown.Tracks[1].State != "unknown_existing_number" || unknown.Tracks[1].Draft != nil {
		t.Fatal("未知编号被误认为缺失", unknown)
	}
	for name, want := range map[string][]byte{"A.flac": audio, "A.cue": raw} {
		got, e := os.ReadFile(filepath.Join(root, name))
		check(t, e)
		if !bytes.Equal(got, want) {
			t.Fatal("原件变化", name)
		}
	}
	t.Log("V040_CUE_REGISTRATION_PROPOSAL_PASS no_target=true empty_disc=true partial=true unknown_number=true existing_protected=true token_changes=true read_only=true source_unchanged=true")
}

func TestCUERegistrationProposalAmbiguous(t *testing.T) {
	one := int64(1)
	p := CUEPreview{Tracks: []CUETrackPreview{{Number: 1, Confirmable: true}, {Number: 2, Confirmable: true}, {Number: 3, Confirmable: false}}}
	doc := cue.Document{Fields: []cue.DocumentField{{Key: "TITLE", Value: "A"}, {Key: "TITLE", Value: "B"}}, Tracks: []cue.DocumentTrack{{Number: 1, RawNumber: "01"}, {Number: 2, RawNumber: "02"}, {Number: 3, RawNumber: "03"}}}
	newPlan, err := proposeCUERegistration(p, doc)
	check(t, err)
	if newPlan.DraftRelease.Title != "" || newPlan.Tracks[2].Draft != nil || newPlan.Tracks[2].State != "unsupported" {
		t.Fatal("原始歧义或不支持被擅自采用", newPlan)
	}
	two := int64(2)
	p.Target = &CUETarget{Tracks: []CUETargetTrack{{Track: ReleaseTrack{ID: 1, Number: &one}}, {Track: ReleaseTrack{ID: 2, Number: &one}}, {Track: ReleaseTrack{ID: 3, Number: &two}, ActiveLinks: 1}}}
	existing, err := proposeCUERegistration(p, doc)
	check(t, err)
	if existing.Tracks[0].State != "ambiguous" || len(existing.Tracks[0].Existing) != 2 || existing.Tracks[0].Draft != nil || existing.Tracks[1].State != "occupied" || existing.Tracks[1].Draft != nil {
		t.Fatal("候选歧义或占用未保护", existing)
	}
	t.Log("V040_CUE_REGISTRATION_AMBIGUITY_PASS title_conflict=true duplicate_number=true occupied=true unsupported=true no_auto_mapping=true")
}

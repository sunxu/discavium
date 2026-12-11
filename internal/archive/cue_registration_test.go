package archive

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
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
	if p.Preview.Target != nil || p.DraftRelease == nil || p.DraftRelease.ID != 0 || p.DraftRelease.Title != "原始专辑" || p.DraftRelease.CatalogNumber != nil || uniqueCUEField(p.Document.Fields, "CATALOG") == nil || *uniqueCUEField(p.Document.Fields, "CATALOG") != "1234567890123" || p.DraftDisc == nil || p.DraftDisc.Number != nil || len(p.Tracks) != 2 {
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

func TestCUERegistrationNewAtomic(t *testing.T) {
	ctx := t.Context()
	sheet := "TITLE \"原始专辑\"\nFILE \"A.flac\" WAVE\nTRACK 01 AUDIO\nTITLE \"原始第一首\"\nINDEX 01 00:00:00\nTRACK 02 AUDIO\nTITLE \"原始第二首\"\nINDEX 01 00:00:01\n"
	s, req, root, _, audio, raw := cueAuthorizedFixtureText(t, cue.EncodingUTF8, sheet)
	p, err := s.PreviewCUERegistration(ctx, req)
	check(t, err)
	r := *p.DraftRelease
	r.Title = "审核后专辑"
	d := *p.DraftDisc
	a := *p.Tracks[0].Draft
	title := "审核后第一首"
	a.Title = &title
	input := ReviewedCUE{RequestKey: "cue-registration-new-0001", Preview: req, Token: p.Preview.Token, Coverage: "partial", Registration: &CUERegistrationInput{NewRelease: &r, NewDisc: &d, Additions: []ReleaseTrack{a, *p.Tracks[1].Draft}}}
	epoch := readProjectionTestEpoch(t, s.db, 0)
	bad := input
	bad.Token = strings.Repeat("0", 64)
	if _, err := s.ConfirmCUE(ctx, bad); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("陈旧建档令牌未拒绝", err)
	}
	zero := int64(0)
	invalidDisc := Disc{Number: &zero}
	invalid := *input.Registration
	invalid.NewDisc = &invalidDisc
	bad = input
	bad.Registration = &invalid
	if _, err := s.ConfirmCUE(ctx, bad); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("创建发行后无效碟未拒绝", err)
	}
	for _, table := range []string{"release", "disc", "release_track", "audio_asset", "archive_release_link", "track_asset_link", "cue_confirmation", "cue_confirmation_track"} {
		var count int
		check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&count))
		if count != 0 {
			t.Fatal("失败建档泄漏", table, count)
		}
	}
	if epoch != readProjectionTestEpoch(t, s.db, 0) {
		t.Fatal("失败建档改变代际")
	}
	out, err := s.ConfirmCUE(ctx, input)
	check(t, err)
	if out.Registration == nil || !out.Registration.CreatedRelease || out.Preview.Target != nil || out.Preview.Token != input.Token || out.Registration.Target.Release.Title != r.Title || len(out.Registration.AddedTrackIDs) != 2 || len(out.Mappings) != 2 || out.Registration.Document.Fields[0].Value != "原始专辑" || *out.Registration.Target.Tracks[0].Track.Title != title {
		t.Fatal("原子新建与原始资料分离不符", out)
	}
	id := out.Registration.Target.Release.ID
	snap, err := s.PrepareVirtualSnapshot(ctx, []int64{id})
	check(t, err)
	if snap.Stats().Ready != 2 {
		t.Fatal("新建关系不能准备虚拟曲库", snap.Stats(), snap.Issues())
	}
	retry, err := s.ConfirmCUE(ctx, input)
	check(t, err)
	if !reflect.DeepEqual(retry, out) {
		t.Fatal("幂等收据不符")
	}
	changed := input
	changedRegistration := *input.Registration
	changedRelease := r
	changedRelease.Title = "不同请求"
	changedRegistration.NewRelease = &changedRelease
	changed.Registration = &changedRegistration
	if _, err = s.ConfirmCUE(ctx, changed); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("同键不同登记未拒绝", err)
	}
	check(t, s.EndTrackAsset(ctx, out.Mappings[0].LinkID))
	epoch = readProjectionTestEpoch(t, s.db, id)
	retry, err = s.ConfirmCUE(ctx, input)
	check(t, err)
	if !reflect.DeepEqual(retry, out) || epoch != readProjectionTestEpoch(t, s.db, id) {
		t.Fatal("历史重放恢复关系或改变代际")
	}
	snap, err = s.PrepareVirtualSnapshot(ctx, []int64{id})
	check(t, err)
	if snap.Stats().Ready != 1 {
		t.Fatal("历史关系被恢复", snap.Stats())
	}
	for name, want := range map[string][]byte{"A.flac": audio, "A.cue": raw} {
		got, e := os.ReadFile(filepath.Join(root, name))
		check(t, e)
		if !bytes.Equal(got, want) {
			t.Fatal("原件变化", name)
		}
	}
	t.Log("V040_CUE_REGISTRATION_ATOMIC_PASS new_release=true new_disc=true tracks=2 stale_rejected=true rollback=true raw_separate=true snapshot=true replay=true historical_no_restore=true source_unchanged=true")
}

func TestCUERegistrationPartialComposite(t *testing.T) {
	ctx := t.Context()
	sheet := "TITLE \"原始专辑\"\nFILE \"A.flac\" WAVE\nTRACK 01 AUDIO\nTITLE \"补齐曲目\"\nINDEX 01 00:00:00\nFILE \"B.flac\" WAVE\nTRACK 02 AUDIO\nINDEX 00 00:00:00\nINDEX 01 00:00:01\n"
	s, req, root, _, a, raw := cueAuthorizedFixtureText(t, cue.EncodingUTF8, sheet)
	b := append(bytes.Clone(a[:42]), []byte{0x81, 0, 0, 1, 0}...)
	b[4] = 0
	b = append(b, a[42:]...)
	check(t, os.WriteFile(filepath.Join(root, "B.flac"), b, 0600))
	_, err := s.Scan(ctx, root, false)
	check(t, err)
	files, err := s.List(ctx, 0, 100)
	check(t, err)
	for _, f := range files {
		if f.Path != "B.flac" {
			continue
		}
		check(t, s.AddMember(ctx, req.ArchiveID, f.OriginalFileID))
		members, e := s.Members(ctx, req.ArchiveID, 0, 100)
		check(t, e)
		for _, m := range members {
			if m.OriginalFileID == f.OriginalFileID {
				req.AdditionalAudio = []CUEBinding{{m.ID, f.ID, f.VersionID}}
			}
		}
	}
	r, err := s.CreateRelease(ctx, Release{Title: "保留人工发行"})
	check(t, err)
	d, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID})
	check(t, err)
	n, title := int64(2), "保留人工曲目"
	existing, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID, Number: &n, Title: &title})
	check(t, err)
	cover, err := s.UploadCover(ctx, "release", r.ID, coverFixture(t, "png"))
	check(t, err)
	req.TargetDiscID = d.ID
	p, err := s.PreviewCUERegistration(ctx, req)
	check(t, err)
	if p.Tracks[0].State != "missing" || p.Tracks[1].State != "existing" || p.Preview.Tracks[0].Samples != 2352 {
		t.Fatal("复合补齐草案不符", p)
	}
	input := ReviewedCUE{RequestKey: "cue-registration-partial-0001", Preview: req, Token: p.Preview.Token, Coverage: "partial", Mappings: []CUETrackMapping{{Number: 2, TrackID: existing.ID}}, Registration: &CUERegistrationInput{Additions: []ReleaseTrack{*p.Tracks[0].Draft}}}
	epoch := readProjectionTestEpoch(t, s.db, r.ID)
	bad := input
	bad.Mappings = []CUETrackMapping{{Number: 2, TrackID: existing.ID + 100000}}
	if _, err = s.ConfirmCUE(ctx, bad); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("新建曲目后错误映射未回滚", err)
	}
	after, err := s.PreviewCUERegistration(ctx, req)
	check(t, err)
	if after.Preview.Token != p.Preview.Token || epoch != readProjectionTestEpoch(t, s.db, r.ID) {
		t.Fatal("复合补齐失败改变结构或代际")
	}
	out, err := s.ConfirmCUE(ctx, input)
	check(t, err)
	if out.Registration == nil || out.Registration.CreatedRelease || out.Registration.Target.Release.ID != r.ID || len(out.Registration.AddedTrackIDs) != 1 || len(out.Mappings) != 2 || out.Mappings[0].TrackID != existing.ID || len(out.Mappings[1].AdditionalLinkIDs) != 1 {
		t.Fatal("复合补齐收据不符", out)
	}
	current, err := s.ReleaseTrack(ctx, existing.ID)
	check(t, err)
	if !reflect.DeepEqual(current, existing) {
		t.Fatal("既有人工曲目被覆盖", current)
	}
	view, err := s.Cover(ctx, "track", out.Registration.AddedTrackIDs[0])
	check(t, err)
	if !view.Inherited || view.Effective.Image.ID != cover.Effective.Image.ID {
		t.Fatal("新曲目未使用既有封面继承")
	}
	snap, err := s.PrepareVirtualSnapshot(ctx, []int64{r.ID})
	check(t, err)
	if snap.Stats().Ready != 2 {
		t.Fatal("复合补齐后虚拟曲库不可准备", snap.Stats(), snap.Issues())
	}
	retry, err := s.ConfirmCUE(ctx, input)
	check(t, err)
	if !reflect.DeepEqual(retry, out) {
		t.Fatal("补齐历史重放不符")
	}
	for name, want := range map[string][]byte{"A.flac": a, "B.flac": b, "A.cue": raw} {
		got, e := os.ReadFile(filepath.Join(root, name))
		check(t, e)
		if !bytes.Equal(got, want) {
			t.Fatal("原件变化", name)
		}
	}
	t.Log("V040_CUE_REGISTRATION_COMPOSITE_PASS existing_protected=true missing_only=true rollback=true transaction_cover=true composite_preflight=true snapshot=true replay=true source_unchanged=true")
}

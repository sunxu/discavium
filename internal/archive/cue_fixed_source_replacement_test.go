package archive

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/sunxu/discavium/internal/cue"
	"github.com/sunxu/discavium/internal/flac"
)

func TestCUEFixedSourceReplacement(t *testing.T) {
	ctx := t.Context()
	s, req, root, _, a, sheet := cueAuthorizedFixtureText(t, cue.EncodingUTF8, "FILE \"A.flac\" WAVE\nTRACK 01 AUDIO\nINDEX 01 00:00:00\nFILE \"B.flac\" WAVE\nTRACK 02 AUDIO\nINDEX 00 00:00:00\nINDEX 01 00:00:01\n")
	b := append(bytes.Clone(a[:42]), []byte{0x81, 0, 0, 1, 0}...)
	b[4] = 0
	b = append(b, a[42:]...)
	ordinary := tagFixture(t, []string{"ALBUM=Replacement", "TITLE=First", "DISCNUMBER=1", "TRACKNUMBER=1"})
	check(t, os.WriteFile(filepath.Join(root, "B.flac"), b, 0600))
	check(t, os.WriteFile(filepath.Join(root, "ordinary.flac"), ordinary, 0600))
	_, err := s.Scan(ctx, root, false)
	check(t, err)
	entries, err := s.List(ctx, 0, 100)
	check(t, err)
	byName := map[string]Entry{}
	for _, f := range entries {
		byName[f.Path] = f
	}
	g, err := s.CreateGroup(ctx, "普通来源")
	check(t, err)
	add := func(archiveID int64, name string) CUEBinding {
		t.Helper()
		f := byName[name]
		if f.ID <= 0 {
			t.Fatal("缺少原件", name)
		}
		check(t, s.AddMember(ctx, archiveID, f.OriginalFileID))
		members, err := s.Members(ctx, archiveID, 0, 100)
		check(t, err)
		for _, m := range members {
			if m.OriginalFileID == f.OriginalFileID {
				return CUEBinding{MemberID: m.ID, LocationID: f.ID, VersionID: f.VersionID}
			}
		}
		t.Fatal("缺少成员", name)
		return CUEBinding{}
	}
	req.AdditionalAudio = []CUEBinding{add(req.ArchiveID, "B.flac")}
	local := add(g.ID, "ordinary.flac")
	r, err := s.CreateRelease(ctx, Release{Title: "Replacement"})
	check(t, err)
	one := int64(1)
	d, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID, Number: &one})
	check(t, err)
	track, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID, Number: &one})
	check(t, err)
	req.TargetDiscID = d.ID
	localLink, err := s.ConfirmArchiveRelease(ctx, g.ID, r.ID, "partial")
	check(t, err)
	originalID, err := s.ConfirmTrackAsset(ctx, track.ID, localLink, local.MemberID, local.VersionID)
	check(t, err)
	cueLink, err := s.ConfirmArchiveRelease(ctx, req.ArchiveID, r.ID, "partial")
	check(t, err)
	mappings := []CUETrackMapping{{Number: 1, TrackID: track.ID}}
	makeReview := func(mode cue.GapMode, key string) ReviewedCUE {
		t.Helper()
		req.Mode = mode
		p, err := s.PreviewCUE(ctx, req)
		check(t, err)
		return ReviewedCUE{RequestKey: key, Preview: req, Token: p.Token, Coverage: "partial", Mappings: mappings,
			ExpectedArchiveLinkID: &cueLink, ExpectedReleaseID: r.ID}
	}
	active := func() []TrackAssetLink {
		t.Helper()
		all, err := s.TrackAssetLinks(ctx, track.ID, 0, 100)
		check(t, err)
		var out []TrackAssetLink
		for _, link := range all {
			if link.EndedAt == nil {
				out = append(out, link)
			}
		}
		return out
	}
	snapshot := func(samples uint64) (*VirtualTrack, []byte) {
		t.Helper()
		v, err := s.PrepareVirtualSnapshot(ctx, []int64{r.ID})
		check(t, err)
		if len(v.Files()) != 1 || len(v.Issues()) != 0 {
			t.Fatal("输出异常", v.Files(), v.Issues())
		}
		f, err := v.Open(ctx, v.Files()[0].Path)
		check(t, err)
		body, err := io.ReadAll(io.NewSectionReader(f, 0, f.Size()))
		check(t, err)
		if samples != 0 {
			meta, err := flac.Parse(bytes.NewReader(body), int64(len(body)))
			check(t, err)
			if meta.TotalSamples != samples {
				t.Fatal("采样数错误", meta.TotalSamples, samples)
			}
		}
		return f, body
	}
	old, oldBytes := snapshot(0)
	defer old.Close()
	input := makeReview(cue.PrependGap, "replace-ordinary-cue-0001")
	p, err := s.PreviewCUEFixedSourceReplacement(ctx, input)
	check(t, err)
	if len(p.Previous) != 1 || p.Previous[0].Parts[0].LinkID != originalID {
		t.Fatal("普通旧关系未绑定", p)
	}
	request := CUEFixedSourceReplacementRequest{Review: input, PreviewToken: p.Token}
	if _, err = s.ConfirmCUEFixedSourceReplacement(ctx, request); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("未确认请求未拒绝", err)
	}
	if _, err = s.ConfirmCUE(ctx, input); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("普通 CUE 入口解除固定保护", err)
	}
	request.Acknowledged = true
	first, err := s.ConfirmCUEFixedSourceReplacement(ctx, request)
	check(t, err)
	if len(first.Replaced) != 1 || len(first.Mappings) != 1 || len(first.Mappings[0].AdditionalLinkIDs) != 0 || len(active()) != 1 {
		t.Fatal("普通到单区间替换不符", first)
	}
	single, singleBytes := snapshot(1764)
	defer single.Close()
	// 单区间 -> 复合，第二物理关系写入失败必须完整回滚。
	input = makeReview(cue.AppendGap, "replace-cue-composite-0001")
	p, err = s.PreviewCUEFixedSourceReplacement(ctx, input)
	check(t, err)
	request = CUEFixedSourceReplacementRequest{Review: input, PreviewToken: p.Token, Acknowledged: true}
	epoch := readProjectionTestEpoch(t, s.db, r.ID)
	_, err = s.db.ExecContext(ctx, "CREATE TRIGGER replacement_fail_second BEFORE INSERT ON track_asset_link WHEN (SELECT content_version_id FROM audio_asset WHERE id=NEW.asset_id)= "+fmt.Sprint(req.AdditionalAudio[0].VersionID)+" BEGIN SELECT RAISE(ABORT,'injected'); END")
	check(t, err)
	if _, err = s.ConfirmCUEFixedSourceReplacement(ctx, request); err == nil {
		t.Fatal("第二物理区间失败仍提交")
	}
	if rows := active(); len(rows) != 1 || rows[0].ID != first.Mappings[0].LinkID || readProjectionTestEpoch(t, s.db, r.ID) != epoch {
		t.Fatal("复合失败改变旧关系或投影", rows)
	}
	_, err = s.db.ExecContext(ctx, "DROP TRIGGER replacement_fail_second")
	check(t, err)
	composite, err := s.ConfirmCUEFixedSourceReplacement(ctx, request)
	check(t, err)
	if len(composite.Mappings) != 1 || len(composite.Mappings[0].AdditionalLinkIDs) != 1 || len(active()) != 2 {
		t.Fatal("复合关系不完整", composite)
	}
	compositeHandle, complexBytes := snapshot(2352)
	defer compositeHandle.Close()
	// 复合 -> 普通，所有旧物理关系一起结束。
	src := TagSource{MemberID: local.MemberID, VersionID: local.VersionID}
	candidates, err := s.LocalReleaseCandidates(ctx, g.ID, []TagSource{src}, "Replacement")
	check(t, err)
	if len(candidates.Candidates) != 1 {
		t.Fatal(candidates)
	}
	match := ReviewedLocalMatch{RequestKey: "replace-composite-local-0001", ReleaseID: r.ID, EvidenceKey: candidates.Candidates[0].EvidenceKey,
		Coverage: "partial", Sources: []TagSource{src}, Mappings: []ReviewedLocalTrack{{TagSource: src, TrackID: track.ID}}, ExpectedArchiveLinkID: &localLink}
	lp, err := s.PreviewLocalFixedSourceReplacement(ctx, g.ID, match)
	check(t, err)
	if len(lp.Previous) != 1 || len(lp.Previous[0].Parts) != 2 {
		t.Fatal("复合旧关系未完整绑定", lp)
	}
	lr := LocalFixedSourceReplacementRequest{Match: match, PreviewToken: lp.Token, Acknowledged: true}
	result, err := s.ConfirmLocalFixedSourceReplacement(ctx, g.ID, lr)
	check(t, err)
	rows := active()
	if len(rows) != 1 || rows[0].ID != result.Mappings[0].LinkID || rows[0].ContentVersionID != local.VersionID {
		t.Fatal("复合到普通替换不符", rows)
	}
	epoch = readProjectionTestEpoch(t, s.db, r.ID)
	retry, err := s.ConfirmCUEFixedSourceReplacement(ctx, request)
	check(t, err)
	if retry.Mappings[0].LinkID != composite.Mappings[0].LinkID || readProjectionTestEpoch(t, s.db, r.ID) != epoch {
		t.Fatal("历史重放重新激活复合关系")
	}
	for _, v := range []struct {
		handle *VirtualTrack
		want   []byte
	}{{old, oldBytes}, {single, singleBytes}, {compositeHandle, complexBytes}} {
		body, err := io.ReadAll(io.NewSectionReader(v.handle, 0, v.handle.Size()))
		check(t, err)
		if !bytes.Equal(body, v.want) {
			t.Fatal("替换改变已打开旧快照")
		}
	}
	for name, want := range map[string][]byte{"A.flac": a, "B.flac": b, "A.cue": sheet, "ordinary.flac": ordinary} {
		got, err := os.ReadFile(filepath.Join(root, name))
		check(t, err)
		if !bytes.Equal(got, want) {
			t.Fatal("原件变化", name)
		}
	}
}

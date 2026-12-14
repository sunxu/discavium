package archive

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestLocalFixedSourceReplacement(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	originals := map[string][]byte{
		"a.flac": tagFixture(t, []string{"ALBUM=Album", "TITLE=First", "DISCNUMBER=1", "TRACKNUMBER=1"}),
		"b.flac": tagFixture(t, []string{"ALBUM=Album", "TITLE=First", "DISCNUMBER=1", "TRACKNUMBER=1", "COMMENT=Second source"}),
		"c.flac": tagFixture(t, []string{"ALBUM=Album", "TITLE=Second", "DISCNUMBER=1", "TRACKNUMBER=2"}),
	}
	for name, raw := range originals {
		check(t, os.WriteFile(filepath.Join(root, name), raw, 0600))
	}
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	_, err = s.Scan(ctx, root, false)
	check(t, err)
	entries, err := s.List(ctx, 0, 10)
	check(t, err)
	byName := map[string]Entry{}
	for _, e := range entries {
		byName[e.Path] = e
	}
	if len(byName) != 3 {
		t.Fatal("测试原件不足", entries)
	}
	r, err := s.CreateRelease(ctx, Release{Title: "Album"})
	check(t, err)
	one, two := int64(1), int64(2)
	d, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID, Number: &one})
	check(t, err)
	a, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID, Number: &one})
	check(t, err)
	c, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID, Number: &two})
	check(t, err)
	attach := func(name, file string) (int64, int64, TagSource) {
		t.Helper()
		g, err := s.CreateGroup(ctx, name)
		check(t, err)
		e := byName[file]
		check(t, s.AddMember(ctx, g.ID, e.OriginalFileID))
		members, err := s.Members(ctx, g.ID, 0, 10)
		check(t, err)
		link, err := s.ConfirmArchiveRelease(ctx, g.ID, r.ID, "partial")
		check(t, err)
		return g.ID, link, TagSource{MemberID: members[0].ID, VersionID: e.VersionID}
	}
	_, oldArchiveLink, oldSource := attach("旧档案", "a.flac")
	oldID, err := s.ConfirmTrackAsset(ctx, a.ID, oldArchiveLink, oldSource.MemberID, oldSource.VersionID)
	check(t, err)
	_, untouchedArchiveLink, untouchedSource := attach("未选档案", "c.flac")
	untouchedID, err := s.ConfirmTrackAsset(ctx, c.ID, untouchedArchiveLink, untouchedSource.MemberID, untouchedSource.VersionID)
	check(t, err)
	newArchive, newArchiveLink, newSource := attach("新档案", "b.flac")
	matchInput := func() ReviewedLocalMatch {
		t.Helper()
		p, err := s.LocalReleaseCandidates(ctx, newArchive, []TagSource{newSource}, "Album")
		check(t, err)
		if len(p.Candidates) != 1 {
			t.Fatal(p)
		}
		return ReviewedLocalMatch{RequestKey: "fixed-replace-request-0001", ReleaseID: r.ID, EvidenceKey: p.Candidates[0].EvidenceKey,
			Coverage: "partial", Sources: []TagSource{newSource}, Mappings: []ReviewedLocalTrack{{TagSource: newSource, TrackID: a.ID}},
			ExpectedArchiveLinkID: &newArchiveLink}
	}
	input := matchInput()
	p, err := s.PreviewLocalFixedSourceReplacement(ctx, newArchive, input)
	check(t, err)
	if len(p.Previous) != 1 || len(p.Previous[0].Parts) != 1 || p.Previous[0].Parts[0].LinkID != oldID || len(p.Token) != 64 {
		t.Fatal("预览未绑定实际旧来源", p)
	}
	if len(p.NewRanges) != 1 || p.NewRanges[0].TrackID != a.ID || p.NewRanges[0].Start != 0 || p.NewRanges[0].End <= 0 {
		t.Fatal("预览未绑定新来源完整采样范围", p.NewRanges)
	}
	if _, err = s.ConfirmLocalMatch(ctx, newArchive, input); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("原普通入口解除固定保护", err)
	}
	request := LocalFixedSourceReplacementRequest{Match: input, PreviewToken: p.Token}
	if _, err = s.ConfirmLocalFixedSourceReplacement(ctx, newArchive, request); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("未确认请求未拒绝", err)
	}
	request.Acknowledged = true
	// 同轨同版本重新固定后旧关系身份变化，即使旧候选摘要相同也必须重新预览。
	check(t, s.EndTrackAsset(ctx, oldID))
	oldID, err = s.ConfirmTrackAsset(ctx, a.ID, oldArchiveLink, oldSource.MemberID, oldSource.VersionID)
	check(t, err)
	epoch := readProjectionTestEpoch(t, s.db, r.ID)
	if _, err = s.ConfirmLocalFixedSourceReplacement(ctx, newArchive, request); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("过时固定关系未拒绝", err)
	}
	if readProjectionTestEpoch(t, s.db, r.ID) != epoch {
		t.Fatal("过时请求改变投影")
	}
	input = matchInput()
	p, err = s.PreviewLocalFixedSourceReplacement(ctx, newArchive, input)
	check(t, err)
	request.Match, request.PreviewToken = input, p.Token
	before, err := s.PrepareVirtualSnapshot(ctx, []int64{r.ID})
	check(t, err)
	var oldPath string
	for _, f := range before.Files() {
		if f.TrackID == a.ID {
			oldPath = f.Path
		}
	}
	old, err := before.Open(ctx, oldPath)
	check(t, err)
	defer old.Close()
	oldBody, err := io.ReadAll(io.NewSectionReader(old, 0, old.Size()))
	check(t, err)
	_, err = s.db.ExecContext(ctx, "CREATE TRIGGER test_replacement_fail BEFORE INSERT ON track_asset_link BEGIN SELECT RAISE(ABORT,'injected replacement failure'); END")
	check(t, err)
	epoch = readProjectionTestEpoch(t, s.db, r.ID)
	if _, err = s.ConfirmLocalFixedSourceReplacement(ctx, newArchive, request); err == nil {
		t.Fatal("注入失败仍提交")
	}
	var active int64
	check(t, s.db.QueryRowContext(ctx, "SELECT id FROM track_asset_link WHERE track_id=? AND ended_at IS NULL", a.ID).Scan(&active))
	if active != oldID || readProjectionTestEpoch(t, s.db, r.ID) != epoch {
		t.Fatal("失败后旧关系或代次变化", active)
	}
	_, err = s.db.ExecContext(ctx, "DROP TRIGGER test_replacement_fail")
	check(t, err)
	receipt, err := s.ConfirmLocalFixedSourceReplacement(ctx, newArchive, request)
	check(t, err)
	if len(receipt.Replaced) != 1 || receipt.Replaced[0].Parts[0].LinkID != oldID || len(receipt.Mappings) != 1 || receipt.Mappings[0].LinkID == oldID {
		t.Fatal("替换回执错误", receipt)
	}
	epoch = readProjectionTestEpoch(t, s.db, r.ID)
	again, err := s.ConfirmLocalFixedSourceReplacement(ctx, newArchive, request)
	check(t, err)
	if again.Mappings[0].LinkID != receipt.Mappings[0].LinkID || readProjectionTestEpoch(t, s.db, r.ID) != epoch {
		t.Fatal("幂等重放改变关系或代次")
	}
	check(t, s.db.QueryRowContext(ctx, "SELECT id FROM track_asset_link WHERE track_id=? AND ended_at IS NULL", c.ID).Scan(&active))
	if active != untouchedID {
		t.Fatal("未选轨位被改变")
	}
	after, err := s.PrepareVirtualSnapshot(ctx, []int64{r.ID})
	check(t, err)
	found := false
	for _, f := range after.Files() {
		if f.TrackID == a.ID {
			found = f.Source.LinkID == receipt.Mappings[0].LinkID
		}
	}
	if !found {
		t.Fatal("新准备未使用新来源", after.Files(), after.Issues())
	}
	body, err := io.ReadAll(io.NewSectionReader(old, 0, old.Size()))
	check(t, err)
	if !bytes.Equal(body, oldBody) {
		t.Fatal("旧打开句柄改变")
	}
	for name, raw := range originals {
		got, err := os.ReadFile(filepath.Join(root, name))
		check(t, err)
		if !bytes.Equal(got, raw) {
			t.Fatal("原件改变", name)
		}
	}
}

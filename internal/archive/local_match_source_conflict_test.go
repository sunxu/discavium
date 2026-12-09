package archive

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestReviewedLocalMatchSourceConflict(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	raw := tagFixture(t, []string{"ALBUM=Album", "TITLE=First", "DISCNUMBER=1", "TRACKNUMBER=1"})
	path := filepath.Join(root, "one.flac")
	check(t, os.WriteFile(path, raw, 0600))
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	_, err = s.Scan(ctx, root, false)
	check(t, err)
	files, err := s.List(ctx, 0, 10)
	check(t, err)
	g, err := s.CreateGroup(ctx, "独立档案")
	check(t, err)
	check(t, s.AddMember(ctx, g.ID, files[0].OriginalFileID))
	m, err := s.Members(ctx, g.ID, 0, 10)
	check(t, err)
	src := TagSource{MemberID: m[0].ID, VersionID: files[0].VersionID}
	r, err := s.CreateRelease(ctx, Release{Title: "Album"})
	check(t, err)
	one, two := int64(1), int64(2)
	d, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID, Number: &one})
	check(t, err)
	a, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID, Number: &one})
	check(t, err)
	b, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID, Number: &two})
	check(t, err)
	preview := func(archiveID int64, source TagSource) string {
		p, e := s.LocalReleaseCandidates(ctx, archiveID, []TagSource{source}, "Album")
		check(t, e)
		if len(p.Candidates) != 1 || len(p.Candidates[0].EvidenceKey) != 64 {
			t.Fatal(p)
		}
		return p.Candidates[0].EvidenceKey
	}
	input := ReviewedLocalMatch{RequestKey: "source-conflict-first-0001", ReleaseID: r.ID, EvidenceKey: preview(g.ID, src), Coverage: "partial", Sources: []TagSource{src}, Mappings: []ReviewedLocalTrack{{TagSource: src, TrackID: a.ID}}}
	first, err := s.ConfirmLocalMatch(ctx, g.ID, input)
	check(t, err)
	// 新键但仍是原目标，已有活动关系必须复用。
	same := input
	same.RequestKey = "source-conflict-same-0001"
	same.EvidenceKey = preview(g.ID, src)
	again, err := s.ConfirmLocalMatch(ctx, g.ID, same)
	check(t, err)
	if again.Mappings[0].LinkID != first.Mappings[0].LinkID {
		t.Fatal("重复建立相同关系")
	}
	epoch := readProjectionTestEpoch(t, s.db, r.ID)
	second := input
	second.RequestKey = "source-conflict-second-0001"
	second.EvidenceKey = preview(g.ID, src)
	second.Mappings = []ReviewedLocalTrack{{TagSource: src, TrackID: b.ID}}
	if _, err = s.ConfirmLocalMatch(ctx, g.ID, second); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("同源不同目标未拒绝", err)
	}
	var count int
	check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM track_asset_link WHERE archive_release_link_id=? AND ended_at IS NULL", first.LinkID).Scan(&count))
	if count != 1 || epoch != readProjectionTestEpoch(t, s.db, r.ID) {
		t.Fatal("拒绝后留下关系或代际变化", count)
	}
	// 另一个独立档案不是同一归属内重复分配。
	other, err := s.CreateGroup(ctx, "另一档案")
	check(t, err)
	check(t, s.AddMember(ctx, other.ID, files[0].OriginalFileID))
	otherMembers, err := s.Members(ctx, other.ID, 0, 10)
	check(t, err)
	otherSource := TagSource{MemberID: otherMembers[0].ID, VersionID: src.VersionID}
	independent := second
	independent.RequestKey = "source-conflict-independent-0001"
	independent.Sources = []TagSource{otherSource}
	independent.Mappings = []ReviewedLocalTrack{{TagSource: otherSource, TrackID: b.ID}}
	independent.EvidenceKey = preview(other.ID, otherSource)
	out, err := s.ConfirmLocalMatch(ctx, other.ID, independent)
	check(t, err)
	if out.LinkID == first.LinkID {
		t.Fatal("独立归属被合并")
	}
	check(t, s.EndTrackAsset(ctx, first.Mappings[0].LinkID))
	epoch = readProjectionTestEpoch(t, s.db, r.ID)
	again, err = s.ConfirmLocalMatch(ctx, g.ID, input)
	check(t, err)
	if again.Mappings[0].LinkID != first.Mappings[0].LinkID || epoch != readProjectionTestEpoch(t, s.db, r.ID) {
		t.Fatal("旧回执重放改变关系或代际")
	}
	got, err := os.ReadFile(path)
	check(t, err)
	if !bytes.Equal(raw, got) {
		t.Fatal("原件改变")
	}
	t.Log("V040_LOCAL_SOURCE_CONFLICT_PASS rejected=true independent=true idempotent=true rollback=true history=true source_unchanged=true")
}

func TestReviewedLocalMatchExistingSourceGuard(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	firstRaw := tagFixture(t, []string{"ALBUM=Album", "TITLE=First", "DISCNUMBER=1", "TRACKNUMBER=1"})
	secondRaw := tagFixture(t, []string{"ALBUM=Album", "TITLE=First", "DISCNUMBER=1", "TRACKNUMBER=1", "COMMENT=Independent archive"})
	check(t, os.WriteFile(filepath.Join(root, "first.flac"), firstRaw, 0600))
	check(t, os.WriteFile(filepath.Join(root, "second.flac"), secondRaw, 0600))
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	_, err = s.Scan(ctx, root, false)
	check(t, err)
	files, err := s.List(ctx, 0, 10)
	check(t, err)
	if len(files) != 2 || files[0].OriginalFileID == files[1].OriginalFileID {
		t.Fatal("独立来源夹具错误", files)
	}
	r, err := s.CreateRelease(ctx, Release{Title: "Album"})
	check(t, err)
	one := int64(1)
	d, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID, Number: &one})
	check(t, err)
	track, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID, Number: &one})
	check(t, err)
	makeInput := func(f Entry, key string) (int64, ReviewedLocalMatch) {
		receipt, err := s.ConfirmUngroupedArchive(ctx, ReviewedArchive{RequestKey: key + "-archive", Name: f.Path, Sources: []UngroupedSource{{LocationID: f.ID, OriginalFileID: f.OriginalFileID, VersionID: f.VersionID}}})
		check(t, err)
		src := TagSource{MemberID: receipt.Sources[0].MemberID, VersionID: f.VersionID}
		p, err := s.LocalReleaseCandidates(ctx, receipt.Archive.ID, []TagSource{src}, "Album")
		check(t, err)
		if len(p.Candidates) != 1 || len(p.Candidates[0].EvidenceKey) != 64 {
			t.Fatal("缺少本地候选", p)
		}
		if key == "active-source-second-0001" {
			active := p.Candidates[0].ActiveTracks
			if len(active) != 1 || active[0].TrackID != track.ID || active[0].ReusableSource != nil {
				t.Fatal("另一档案的活动音源未明确阻止", active)
			}
		}
		return receipt.Archive.ID, ReviewedLocalMatch{RequestKey: key, ReleaseID: r.ID, Coverage: "whole", EvidenceKey: p.Candidates[0].EvidenceKey, Sources: []TagSource{src}, Mappings: []ReviewedLocalTrack{{TagSource: src, TrackID: track.ID}}}
	}
	a, first := makeInput(files[0], "active-source-first-0001")
	receipt, err := s.ConfirmLocalMatch(ctx, a, first)
	check(t, err)
	before, err := s.PrepareVirtualSnapshot(ctx, []int64{r.ID})
	check(t, err)
	beforeFiles := before.Files()
	if len(beforeFiles) != 1 || len(before.Issues()) != 0 {
		t.Fatal("初始固定输出不可用", beforeFiles, before.Issues())
	}
	old, err := before.Open(ctx, beforeFiles[0].Path)
	check(t, err)
	defer old.Close()
	body, err := io.ReadAll(io.NewSectionReader(old, 0, old.Size()))
	check(t, err)
	b, second := makeInput(files[1], "active-source-second-0001")
	epoch := readProjectionTestEpoch(t, s.db, r.ID)
	if _, err := s.ConfirmLocalMatch(ctx, b, second); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("不同归属的第二活动来源未拒绝", err)
	}
	links, err := s.ArchiveReleaseLinks(ctx, r.ID, 0, 10)
	check(t, err)
	if len(links) != 1 || epoch != readProjectionTestEpoch(t, s.db, r.ID) {
		t.Fatal("拒绝后产生归属或投影变化", links)
	}
	second.Mappings = nil
	attached, err := s.ConfirmLocalMatch(ctx, b, second)
	check(t, err)
	if attached.LinkID == receipt.LinkID || len(attached.Mappings) != 0 {
		t.Fatal("仅归属确认错误", attached)
	}
	replayed, err := s.ConfirmLocalMatch(ctx, b, second)
	check(t, err)
	if replayed.LinkID != attached.LinkID {
		t.Fatal("回执重放错误", replayed)
	}
	second.Mappings = []ReviewedLocalTrack{{TagSource: second.Sources[0], TrackID: track.ID}}
	if _, err := s.ConfirmLocalMatch(ctx, b, second); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("同键异内容未拒绝", err)
	}
	var n int
	check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM track_asset_link WHERE track_id=? AND ended_at IS NULL", track.ID).Scan(&n))
	if n != 1 {
		t.Fatal("既有活动关系被污染", n)
	}
	var id int64
	check(t, s.db.QueryRowContext(ctx, "SELECT id FROM track_asset_link WHERE track_id=? AND ended_at IS NULL", track.ID).Scan(&id))
	if id != receipt.Mappings[0].LinkID {
		t.Fatal("既有固定来源改变", id)
	}
	after, err := s.PrepareVirtualSnapshot(ctx, []int64{r.ID})
	check(t, err)
	afterFiles := after.Files()
	if len(afterFiles) != 1 || len(after.Issues()) != 0 || afterFiles[0].Path != beforeFiles[0].Path || afterFiles[0].Size != beforeFiles[0].Size || afterFiles[0].Source.LinkID != receipt.Mappings[0].LinkID {
		t.Fatal("附加档案使重新准备输出退化", afterFiles, after.Issues())
	}
	current, err := after.Open(ctx, afterFiles[0].Path)
	check(t, err)
	defer current.Close()
	afterBody, err := io.ReadAll(io.NewSectionReader(current, 0, current.Size()))
	check(t, err)
	oldBody, err := io.ReadAll(io.NewSectionReader(old, 0, old.Size()))
	check(t, err)
	if !bytes.Equal(body, afterBody) || !bytes.Equal(body, oldBody) {
		t.Fatal("附加档案改变新旧输出字节")
	}
	for name, want := range map[string][]byte{"first.flac": firstRaw, "second.flac": secondRaw} {
		got, err := os.ReadFile(filepath.Join(root, name))
		check(t, err)
		if !bytes.Equal(got, want) {
			t.Fatal("原件变化", name)
		}
	}
	t.Log("V070_LOCAL_ADDITIONAL_SOURCE_GUARD_PASS independent_archive=true rollback=true attach_only=true replay=true changed_payload_rejected=true active_source_unchanged=true reprepare=true path_size_bytes_unchanged=true old_handle=true original_unchanged=true")
}

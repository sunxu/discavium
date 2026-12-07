package archive

import (
	"bytes"
	"errors"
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

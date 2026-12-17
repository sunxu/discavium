package archive

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestIndependentGroupCandidateLifecycle(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	for i := 0; i < 3; i++ {
		check(t, os.WriteFile(filepath.Join(root, fmt.Sprintf("%d.flac", i)), tagFixture(t, []string{fmt.Sprintf("TITLE=%d", i)}), 0600))
	}
	before, size, err := sampleSnapshot(root)
	check(t, err)
	dir := t.TempDir()
	s, err := Open(ctx, dir)
	check(t, err)
	defer func() { s.Close() }()
	_, err = s.Scan(ctx, root, true)
	check(t, err)
	files, err := s.List(ctx, 0, 20)
	check(t, err)
	g, err := s.CreateReleaseGroup(ctx, ReleaseGroup{Title: "共同专辑"})
	check(t, err)
	r, err := s.CreateRelease(ctx, Release{Title: "具体发行版", GroupID: &g.ID})
	check(t, err)
	n := int64(1)
	disc, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID, Number: &n})
	check(t, err)
	track, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: disc.ID, Number: &n})
	check(t, err)
	archives := []Group{}
	for _, f := range files {
		a, e := s.CreateGroup(ctx, "独立档案")
		check(t, e)
		check(t, s.AddMember(ctx, a.ID, f.OriginalFileID))
		archives = append(archives, a)
	}
	var epoch int64
	check(t, s.db.QueryRowContext(ctx, "SELECT generation FROM virtual_projection_epoch").Scan(&epoch))
	apply := func(in GroupCandidateChange, key string) GroupCandidatePreview {
		p, e := s.PreviewGroupCandidate(ctx, in)
		check(t, e)
		v, e := s.ConfirmGroupCandidate(ctx, in, p.EvidenceKey, key)
		check(t, e)
		replay, e := s.ConfirmGroupCandidate(ctx, in, p.EvidenceKey, key)
		check(t, e)
		if !reflect.DeepEqual(v, replay) {
			t.Fatal(v, replay)
		}
		return v
	}
	p := apply(GroupCandidateChange{GroupID: g.ID, ArchiveID: archives[0].ID, Action: "register"}, "group-register-one")
	apply(GroupCandidateChange{GroupID: g.ID, ArchiveID: archives[1].ID, Action: "register"}, "group-register-two")
	var afterEpoch int64
	check(t, s.db.QueryRowContext(ctx, "SELECT generation FROM virtual_projection_epoch").Scan(&afterEpoch))
	if epoch != afterEpoch {
		t.Fatal("候选影响投影")
	}
	list, err := s.GroupCandidates(ctx, g.ID, 0, 10)
	check(t, err)
	if len(list) != 2 || list[0].State != "pending" || list[1].State != "pending" || p.Before.ID != 0 {
		t.Fatal(list, p)
	}
	wish, err := s.CollectionTarget(ctx, fmt.Sprintf("g:%d", g.ID))
	check(t, err)
	if wish.CollectionState != "needs_review" || wish.ReviewEvidence != 2 {
		t.Fatal(wish)
	}
	a := archives[2]
	al, err := s.ConfirmArchiveRelease(ctx, a.ID, r.ID, "partial")
	check(t, err)
	members, err := s.Members(ctx, a.ID, 0, 10)
	check(t, err)
	_, err = s.ConfirmTrackAsset(ctx, track.ID, al, members[0].ID, files[2].VersionID)
	check(t, err)
	zero := int64(0)
	_, err = s.SetArchiveCollection(ctx, a.ID, CollectionUpdate{SourceKind: "rip", CollectionState: "held", ExpectedRevision: &zero})
	check(t, err)
	ref, err := s.PreviewCollectionReference(ctx, r.ID)
	check(t, err)
	_, err = s.ConfirmCollectionReference(ctx, r.ID, CollectionReferenceRequest{RequestKey: "group-candidate-reference", Token: ref.Token, Confirmed: true})
	check(t, err)
	target, err := s.CollectionTarget(ctx, fmt.Sprintf("g:%d", g.ID))
	check(t, err)
	if target.CollectionState != "complete" || target.ReviewEvidence != 2 {
		t.Fatal(target)
	}
	one, two := list[0], list[1]
	ex := GroupCandidateChange{GroupID: g.ID, ArchiveID: one.ArchiveID, CandidateID: one.ID, Action: "exclude"}
	stale, err := s.PreviewGroupCandidate(ctx, ex)
	check(t, err)
	apply(ex, "group-exclude-first")
	if _, err = s.ConfirmGroupCandidate(ctx, ex, stale.EvidenceKey, "group-exclude-stale"); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal(err)
	}
	resolved, err := s.ConfirmArchiveRelease(ctx, two.ArchiveID, r.ID, "partial")
	check(t, err)
	apply(GroupCandidateChange{GroupID: g.ID, ArchiveID: two.ArchiveID, CandidateID: two.ID, Action: "resolve", LinkID: resolved}, "group-resolve-second")
	list, err = s.GroupCandidates(ctx, g.ID, 0, 10)
	check(t, err)
	if list[0].State != "rejected" || list[1].State != "resolved" {
		t.Fatal(list)
	}
	check(t, s.EndArchiveRelease(ctx, resolved))
	list, err = s.GroupCandidates(ctx, g.ID, 0, 10)
	check(t, err)
	if list[0].State != "rejected" || list[1].State != "pending" {
		t.Fatal(list)
	}
	apply(GroupCandidateChange{GroupID: g.ID, ArchiveID: one.ArchiveID, CandidateID: one.ID, Action: "reopen"}, "group-reopen-first")
	hist, err := s.GroupCandidateHistory(ctx, one.ID)
	check(t, err)
	if len(hist) != 3 || hist[0].Preview.Change.Action != "reopen" {
		t.Fatal(hist)
	}
	check(t, s.Close())
	s, err = Open(ctx, dir)
	check(t, err)
	list, err = s.GroupCandidates(ctx, g.ID, 0, 10)
	check(t, err)
	if list[0].State != "pending" || list[1].State != "pending" {
		t.Fatal(list)
	}
	target, err = s.CollectionTarget(ctx, fmt.Sprintf("g:%d", g.ID))
	check(t, err)
	if target.CollectionState != "complete" || target.ReviewEvidence != 2 {
		t.Fatal(target)
	}
	actual, actualSize, err := sampleSnapshot(root)
	check(t, err)
	if !reflect.DeepEqual(before, actual) || size != actualSize {
		t.Fatal("原件变化")
	}
}

// 已有归属不能成为整个档案只能关联一个专辑的隐式约束。
func TestGroupCandidateDoesNotRestrictArchiveReleaseMultiplicity(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	check(t, os.WriteFile(filepath.Join(root, "box.flac"), tagFixture(t, []string{"TITLE=box"}), 0600))
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	_, err = s.Scan(ctx, root, true)
	check(t, err)
	files, err := s.List(ctx, 0, 10)
	check(t, err)
	a, err := s.CreateGroup(ctx, "共享档案")
	check(t, err)
	check(t, s.AddMember(ctx, a.ID, files[0].OriginalFileID))
	g1, err := s.CreateReleaseGroup(ctx, ReleaseGroup{Title: "专辑一"})
	check(t, err)
	g2, err := s.CreateReleaseGroup(ctx, ReleaseGroup{Title: "专辑二"})
	check(t, err)
	r, err := s.CreateRelease(ctx, Release{Title: "已归属版本", GroupID: &g1.ID})
	check(t, err)
	link, err := s.ConfirmArchiveRelease(ctx, a.ID, r.ID, "partial")
	check(t, err)
	for i, g := range []ReleaseGroup{g1, g2} {
		change := GroupCandidateChange{GroupID: g.ID, ArchiveID: a.ID, Action: "register"}
		preview, e := s.PreviewGroupCandidate(ctx, change)
		check(t, e)
		if i == 0 && (len(preview.Before.Links) != 1 || preview.Before.Links[0].ID != link) {
			t.Fatal("已有归属未呈现", preview)
		}
		_, e = s.ConfirmGroupCandidate(ctx, change, preview.EvidenceKey, fmt.Sprintf("multi-group-candidate-%d", i))
		check(t, e)
		result, e := s.GroupCandidates(ctx, g.ID, 0, 10)
		check(t, e)
		if len(result) != 1 || result[0].State != "pending" {
			t.Fatal(result)
		}
	}
	existing, err := s.ArchiveReleaseLinks(ctx, r.ID, 0, 10)
	check(t, err)
	if len(existing) != 1 || existing[0].ID != link {
		t.Fatal("候选改动现有归属", existing)
	}
}

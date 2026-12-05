package archive

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestLocalReleaseCandidates(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	original := tagFixture(t, []string{"ALBUM=同名专辑", "ALBUMARTIST=Artist", "TITLE=First", "DISCNUMBER=1", "TRACKNUMBER=1", "CATALOGNUMBER=CD001"})
	check(t, os.WriteFile(filepath.Join(root, "a.flac"), original, 0600))
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	_, err = s.Scan(ctx, root, false)
	check(t, err)
	files, err := s.List(ctx, 0, 10)
	check(t, err)
	if len(files) != 1 {
		t.Fatal(files)
	}
	g, err := s.CreateGroup(ctx, "archive")
	check(t, err)
	check(t, s.AddMember(ctx, g.ID, files[0].OriginalFileID))
	members, err := s.Members(ctx, g.ID, 0, 10)
	check(t, err)
	sources := []TagSource{{MemberID: members[0].ID, VersionID: files[0].VersionID}}
	number := int64(1)
	wrongCatalog, rightCatalog := "CD002", "CD001"
	wrongTitle, rightTitle := "Other", "First"
	wrong, err := s.CreateRelease(ctx, Release{Title: "同名专辑", CatalogNumber: &wrongCatalog})
	check(t, err)
	right, err := s.CreateRelease(ctx, Release{Title: "同名专辑", CatalogNumber: &rightCatalog})
	check(t, err)
	for _, entry := range []struct {
		release Release
		title   *string
	}{{wrong, &wrongTitle}, {right, &rightTitle}} {
		d, err := s.CreateDisc(ctx, Disc{ReleaseID: entry.release.ID, Number: &number})
		check(t, err)
		_, err = s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID, Number: &number, Title: entry.title})
		check(t, err)
		if entry.release.ID == wrong.ID {
			_, err = s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID})
			check(t, err)
		}
	}
	p, err := s.LocalReleaseCandidates(ctx, g.ID, sources, "同名专辑")
	check(t, err)
	if len(p.Candidates) != 2 || p.Candidates[0].Release.ID != right.ID || p.Candidates[1].Release.ID != wrong.ID {
		t.Fatal(p)
	}
	a, b := p.Candidates[0], p.Candidates[1]
	if a.StructureState != "positions_equal" || a.MatchedTracks != 1 || a.Tracks[0].Title != "equal" || a.Fields[4].State != "equal" || a.Fields[1].State != "unknown" {
		t.Fatal(a)
	}
	if b.StructureState != "partial_or_unknown" || b.KnownTracks != 2 || b.Tracks[0].Title != "different" || b.Fields[4].State != "different" {
		t.Fatal(b)
	}
	if len(a.EvidenceKey) != 64 || len(b.EvidenceKey) != 64 || a.EvidenceKey == b.EvidenceKey {
		t.Fatal("证据摘要未区分发行版", a.EvidenceKey, b.EvidenceKey)
	}
	same, err := s.LocalReleaseCandidates(ctx, g.ID, sources, "同名专辑")
	check(t, err)
	if same.Candidates[0].EvidenceKey != a.EvidenceKey || same.Candidates[1].EvidenceKey != b.EvidenceKey {
		t.Fatal("同一证据重读不一致", same)
	}
	// 未匹配的未知轨号曲目变化也必须使该候选过期。
	discs, err := s.Discs(ctx, wrong.ID, 0, 10)
	check(t, err)
	tracks, err := s.ReleaseTracks(ctx, discs[0].ID, 0, 10)
	check(t, err)
	updated := tracks[1]
	updated.Title = &rightTitle
	check(t, s.UpdateReleaseTrack(ctx, updated))
	changed, err := s.LocalReleaseCandidates(ctx, g.ID, sources, "同名专辑")
	check(t, err)
	if changed.Candidates[0].EvidenceKey != a.EvidenceKey || changed.Candidates[1].EvidenceKey == b.EvidenceKey {
		t.Fatal("未匹配结构变更未正确隔离", changed)
	}
	empty, err := s.LocalReleaseCandidates(ctx, g.ID, sources, "not found")
	check(t, err)
	if len(empty.Candidates) != 0 {
		t.Fatal(empty)
	}
	if _, err := s.LocalReleaseCandidates(ctx, g.ID, sources, " "); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal(err)
	}
	for _, release := range []Release{right, wrong} {
		links, err := s.ArchiveReleaseLinks(ctx, release.ID, 0, 10)
		check(t, err)
		if len(links) != 0 {
			t.Fatal("只读比较创建了关系", links)
		}
	}
	check(t, s.EndMember(ctx, g.ID, members[0].ID))
	if _, err := s.LocalReleaseCandidates(ctx, g.ID, sources, "同名专辑"); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(root, "a.flac"))
	check(t, err)
	if !bytes.Equal(got, original) {
		t.Fatal("原件被修改")
	}
}

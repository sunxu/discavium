package archive

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestReviewedLocalMatch(t *testing.T) {
	ctx := context.Background()
	root, data := t.TempDir(), t.TempDir()
	original := map[string][]byte{
		"a.flac": tagFixture(t, []string{"ALBUM=Album", "TITLE=First", "DISCNUMBER=1", "TRACKNUMBER=1"}),
		"b.flac": tagFixture(t, []string{"ALBUM=Album", "TITLE=Second", "DISCNUMBER=1", "TRACKNUMBER=A2"}),
	}
	for name, raw := range original {
		check(t, os.WriteFile(filepath.Join(root, name), raw, 0600))
	}
	s, err := Open(ctx, data)
	check(t, err)
	defer func() { s.Close() }()
	_, err = s.Scan(ctx, root, false)
	check(t, err)
	files, err := s.List(ctx, 0, 10)
	check(t, err)
	g, err := s.CreateGroup(ctx, "archive")
	check(t, err)
	for _, file := range files {
		check(t, s.AddMember(ctx, g.ID, file.OriginalFileID))
	}
	members, err := s.Members(ctx, g.ID, 0, 10)
	check(t, err)
	sources := []TagSource{}
	for _, file := range files {
		for _, member := range members {
			if member.OriginalFileID == file.OriginalFileID {
				sources = append(sources, TagSource{MemberID: member.ID, VersionID: file.VersionID})
			}
		}
	}
	r, err := s.CreateRelease(ctx, Release{Title: "Album"})
	check(t, err)
	other, err := s.CreateRelease(ctx, Release{Title: "Other"})
	check(t, err)
	one, two := int64(1), int64(2)
	d, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID, Number: &one})
	check(t, err)
	d2, err := s.CreateDisc(ctx, Disc{ReleaseID: other.ID})
	check(t, err)
	firstTitle, secondTitle := "First", "Second"
	first, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID, Number: &one, Title: &firstTitle})
	check(t, err)
	second, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID, Number: &two, Title: &secondTitle})
	check(t, err)
	foreign, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d2.ID})
	check(t, err)
	getEvidence := func() string {
		t.Helper()
		p, err := s.LocalReleaseCandidates(ctx, g.ID, sources, "Album")
		check(t, err)
		if len(p.Candidates) != 1 || len(p.Candidates[0].EvidenceKey) != 64 {
			t.Fatal(p)
		}
		return p.Candidates[0].EvidenceKey
	}
	input := ReviewedLocalMatch{
		RequestKey: "test-reviewed-local-match", ReleaseID: r.ID, EvidenceKey: getEvidence(), Coverage: "partial", Sources: sources,
		Mappings: []ReviewedLocalTrack{{TagSource: sources[0], TrackID: first.ID}, {TagSource: sources[1], TrackID: second.ID}},
	}
	assertEmpty := func() {
		t.Helper()
		links, err := s.ArchiveReleaseLinks(ctx, r.ID, 0, 10)
		check(t, err)
		assets, err := s.TrackAssetLinks(ctx, first.ID, 0, 10)
		check(t, err)
		if len(links) != 0 || len(assets) != 0 {
			t.Fatal("失败留下关系", links, assets)
		}
	}
	// 目标字段变化须重新审核。
	edition := "Edited after preview"
	r.Edition = &edition
	check(t, s.UpdateRelease(ctx, r))
	if _, err = s.ConfirmLocalMatch(ctx, g.ID, input); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("接受陈旧证据", err)
	}
	assertEmpty()
	input.EvidenceKey = getEvidence()
	input.Mappings[1].TrackID = foreign.ID
	if _, err = s.ConfirmLocalMatch(ctx, g.ID, input); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("接受跨发行版曲目", err)
	}
	assertEmpty()
	input.Mappings[1].TrackID = second.ID
	receipt, err := s.ConfirmLocalMatch(ctx, g.ID, input)
	check(t, err)
	if len(receipt.Mappings) != 2 || receipt.LinkID <= 0 || receipt.Evidence.EvidenceKey != input.EvidenceKey {
		t.Fatal(receipt)
	}
	again, err := s.ConfirmLocalMatch(ctx, g.ID, input)
	check(t, err)
	if again.LinkID != receipt.LinkID || again.Mappings[0].LinkID != receipt.Mappings[0].LinkID {
		t.Fatal("重复关联", again)
	}
	// 不允许用同键修改声明，或新请求静默替换同一归属已有固定来源。
	changed := input
	changed.Coverage = "whole"
	if _, err = s.ConfirmLocalMatch(ctx, g.ID, changed); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("同键不同内容", err)
	}
	changed = input
	changed.RequestKey = "test-conflicting-source"
	changed.Mappings = []ReviewedLocalTrack{{TagSource: sources[1], TrackID: first.ID}}
	if _, err = s.ConfirmLocalMatch(ctx, g.ID, changed); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("替换固定来源", err)
	}
	check(t, s.EndTrackAsset(ctx, receipt.Mappings[0].LinkID))
	check(t, s.EndArchiveRelease(ctx, receipt.LinkID))
	check(t, s.Close())
	s, err = Open(ctx, data)
	check(t, err)
	again, err = s.ConfirmLocalMatch(ctx, g.ID, input)
	check(t, err)
	if again.LinkID != receipt.LinkID || again.Mappings[0].LinkID != receipt.Mappings[0].LinkID {
		t.Fatal("重启重放凭据不一致", again)
	}
	links, err := s.ArchiveReleaseLinks(ctx, r.ID, 0, 10)
	check(t, err)
	assets, err := s.TrackAssetLinks(ctx, first.ID, 0, 10)
	check(t, err)
	if len(links) != 1 || links[0].EndedAt == nil || len(assets) != 1 || assets[0].EndedAt == nil {
		t.Fatal("重放激活历史", links, assets)
	}
	history, err := s.LocalMatchHistory(ctx, receipt.LinkID, 0, 1)
	check(t, err)
	if len(history) != 1 || history[0].RequestKey != receipt.RequestKey {
		t.Fatal(history)
	}
	saved, err := s.LocalMatchReceipt(ctx, receipt.RequestKey)
	check(t, err)
	if !reflect.DeepEqual(receipt, saved) {
		t.Fatal("只读凭据与确认时不一致", saved)
	}
	backup, _, err := s.CreateBackup(ctx)
	check(t, err)
	restored, err := RestoreBackup(ctx, backup, t.TempDir())
	check(t, err)
	restoredStore, err := Open(ctx, restored)
	check(t, err)
	defer restoredStore.Close()
	saved, err = restoredStore.LocalMatchReceipt(ctx, receipt.RequestKey)
	check(t, err)
	if !reflect.DeepEqual(receipt, saved) {
		t.Fatal("隔离备份恢复后凭据变化", saved)
	}
	for name, want := range original {
		got, err := os.ReadFile(filepath.Join(root, name))
		check(t, err)
		if !bytes.Equal(got, want) {
			t.Fatal("原件被修改", name)
		}
	}
}

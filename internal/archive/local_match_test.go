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

func TestReviewedLocalTrackCompletion(t *testing.T) {
	ctx := context.Background()
	root, data := t.TempDir(), t.TempDir()
	original := map[string][]byte{
		"a.flac": tagFixture(t, []string{"ALBUM=Album", "TITLE=First", "DISCNUMBER=1", "TRACKNUMBER=01", "DATE=2021"}),
		"b.flac": tagFixture(t, []string{"ALBUM=Album", "TITLE=Second", "DISCNUMBER=1", "TRACKNUMBER=02", "DATE=2024"}),
		"c.flac": tagFixture(t, []string{"ALBUM=Album", "TITLE=Third", "DISCNUMBER=1", "TRACKNUMBER=03"}),
		"d.flac": tagFixture(t, []string{"ALBUM=Album", "TITLE=Other disc", "DISCNUMBER=2", "TRACKNUMBER=1"}),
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
	if len(sources) != 4 {
		t.Fatal(sources)
	}
	one, two, three := int64(1), int64(2), int64(3)
	title, date, rawNumber := "First", "2021", "01"
	releaseID, err := s.ConfirmTagRelease(ctx, g.ID, ReviewedTagRelease{
		RequestKey: "partial-tag-import",
		Release:    Release{Title: "Album", Date: &date},
		Discs: []ReviewedTagDisc{{
			Disc:   Disc{Number: &one},
			Tracks: []ReviewedTagTrack{{Track: ReleaseTrack{Number: &one, RawNumber: &rawNumber, Title: &title}, Source: sources[0]}},
		}},
	})
	check(t, err)
	beforeRelease, err := s.Release(ctx, releaseID)
	check(t, err)
	beforeImport, err := s.TagImportReceipt(ctx, releaseID)
	check(t, err)
	discs, err := s.Discs(ctx, releaseID, 0, 10)
	check(t, err)
	d := discs[0]
	beforeTracks, err := s.ReleaseTracks(ctx, d.ID, 0, 10)
	check(t, err)
	first := beforeTracks[0]
	getCandidate := func() LocalReleaseCandidate {
		t.Helper()
		p, err := s.LocalReleaseCandidates(ctx, g.ID, sources, "Album")
		check(t, err)
		if len(p.Candidates) != 1 {
			t.Fatal(p)
		}
		return p.Candidates[0]
	}
	assertUntouched := func() {
		t.Helper()
		tracks, err := s.ReleaseTracks(ctx, d.ID, 0, 10)
		check(t, err)
		links, err := s.ArchiveReleaseLinks(ctx, releaseID, 0, 10)
		check(t, err)
		if !reflect.DeepEqual(tracks, beforeTracks) || len(links) != 0 {
			t.Fatal("预览或拒绝后出现写入", tracks, links)
		}
	}
	candidate := getCandidate()
	if len(candidate.Additions) != 2 || candidate.Additions[0].TagSource != sources[1] || candidate.Additions[1].TagSource != sources[2] || candidate.AdditionKey == "" {
		t.Fatal(candidate)
	}
	assertUntouched()
	input := ReviewedLocalMatch{
		RequestKey: "test-complete-existing-release", ReleaseID: releaseID, EvidenceKey: candidate.EvidenceKey, AdditionKey: candidate.AdditionKey,
		Coverage: "partial", Sources: sources, Mappings: []ReviewedLocalTrack{{TagSource: sources[0], TrackID: first.ID}}, Additions: []TagSource{sources[1], sources[2]},
	}
	check(t, s.SetMetadataFields(ctx, "disc", d.ID, MetadataFields{DeclaredTotal: &two}))
	if _, err = s.ConfirmLocalMatch(ctx, g.ID, input); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("接受声明总数变化后的旧证据", err)
	}
	assertUntouched()
	if c := getCandidate(); len(c.Additions) != 1 || c.Additions[0].TagSource != sources[1] {
		t.Fatal("超出声明轨数仍建议新增", c)
	}
	check(t, s.SetMetadataFields(ctx, "disc", d.ID, MetadataFields{DeclaredTotal: &three}))
	candidate = getCandidate()
	input.EvidenceKey, input.AdditionKey = candidate.EvidenceKey, candidate.AdditionKey
	invalid := input
	invalid.Additions = []TagSource{sources[1], sources[3]}
	if _, err = s.ConfirmLocalMatch(ctx, g.ID, invalid); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("接受不存在碟内的新增", err)
	}
	assertUntouched()
	invalid = input
	invalid.Additions = []TagSource{sources[1], sources[1]}
	if _, err = s.ConfirmLocalMatch(ctx, g.ID, invalid); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("接受重复来源", err)
	}
	assertUntouched()
	// 新增后才发生固定关系失败，也必须回滚新增及归属。
	invalid = input
	invalid.Mappings = []ReviewedLocalTrack{{TagSource: sources[0], TrackID: 999999}}
	if _, err = s.ConfirmLocalMatch(ctx, g.ID, invalid); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("接受无效目标曲目", err)
	}
	assertUntouched()
	receipt, err := s.ConfirmLocalMatch(ctx, g.ID, input)
	check(t, err)
	if len(receipt.AddedTracks) != 2 || len(receipt.Mappings) != 3 || receipt.Mappings[0].TrackID != first.ID {
		t.Fatal(receipt)
	}
	after, err := s.ReleaseTracks(ctx, d.ID, 0, 10)
	check(t, err)
	if len(after) != 3 || !reflect.DeepEqual(after[0], first) || *after[1].Number != 2 || *after[1].RawNumber != "02" || *after[1].Title != "Second" || *after[2].Number != 3 {
		t.Fatal(after)
	}
	for _, mapping := range receipt.Mappings {
		links, err := s.TrackAssetLinks(ctx, mapping.TrackID, 0, 10)
		check(t, err)
		if len(links) != 1 || links[0].ContentVersionID != mapping.VersionID || links[0].ArchiveMemberID != mapping.MemberID {
			t.Fatal(links)
		}
	}
	afterRelease, err := s.Release(ctx, releaseID)
	check(t, err)
	afterImport, err := s.TagImportReceipt(ctx, releaseID)
	check(t, err)
	if !reflect.DeepEqual(afterRelease, beforeRelease) || !reflect.DeepEqual(afterImport, beforeImport) {
		t.Fatal("原有发行字段或初始录入凭据被修改")
	}
	again, err := s.ConfirmLocalMatch(ctx, g.ID, input)
	check(t, err)
	if !reflect.DeepEqual(again, receipt) {
		t.Fatal("同键重试不一致", again)
	}
	changed := input
	changed.RequestKey = "test-completion-stale-new-key"
	if _, err = s.ConfirmLocalMatch(ctx, g.ID, changed); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("新键重放旧补齐证据", err)
	}
	newTitle := "Later manual"
	edited := after[1]
	edited.Title = &newTitle
	check(t, s.UpdateReleaseTrack(ctx, edited))
	check(t, s.EndTrackAsset(ctx, receipt.Mappings[1].LinkID))
	check(t, s.Close())
	s, err = Open(ctx, data)
	check(t, err)
	again, err = s.ConfirmLocalMatch(ctx, g.ID, input)
	check(t, err)
	if !reflect.DeepEqual(again, receipt) {
		t.Fatal("重启后原凭据变化", again)
	}
	latest, err := s.ReleaseTrack(ctx, edited.ID)
	check(t, err)
	links, err := s.TrackAssetLinks(ctx, edited.ID, 0, 10)
	check(t, err)
	if !reflect.DeepEqual(latest, edited) || len(links) != 1 || links[0].EndedAt == nil {
		t.Fatal("重试覆盖人工编辑或重新激活历史", latest, links)
	}
	saved, err := s.LocalMatchReceipt(ctx, input.RequestKey)
	check(t, err)
	if !reflect.DeepEqual(saved, receipt) {
		t.Fatal(saved)
	}
	backup, _, err := s.CreateBackup(ctx)
	check(t, err)
	restored, err := RestoreBackup(ctx, backup, t.TempDir())
	check(t, err)
	restoredStore, err := Open(ctx, restored)
	check(t, err)
	defer restoredStore.Close()
	saved, err = restoredStore.LocalMatchReceipt(ctx, input.RequestKey)
	check(t, err)
	if !reflect.DeepEqual(saved, receipt) {
		t.Fatal("恢复副本凭据变化", saved)
	}
	for name, want := range original {
		got, err := os.ReadFile(filepath.Join(root, name))
		check(t, err)
		if !bytes.Equal(got, want) {
			t.Fatal("原件被修改", name)
		}
	}
	t.Log("BETA2_LOCAL_COMPLETION_PASS atomic=true stale=true declared_total=true exact_sources=true no_new_disc=true old_receipt=true replay=true later_edit=true backup=true source_unchanged=true")
}

func TestReleaseDetailStrictLocalMatch(t *testing.T) {
	ctx := t.Context()
	root, data := t.TempDir(), t.TempDir()
	raw := tagFixture(t, []string{"ALBUM=Album", "TITLE=First", "DISCNUMBER=1", "TRACKNUMBER=1"})
	check(t, os.WriteFile(filepath.Join(root, "a.flac"), raw, 0600))
	s, err := Open(ctx, data)
	check(t, err)
	defer func() { s.Close() }()
	_, err = s.Scan(ctx, root, false)
	check(t, err)
	files, err := s.List(ctx, 0, 10)
	check(t, err)
	g, err := s.CreateGroup(ctx, "source")
	check(t, err)
	check(t, s.AddMember(ctx, g.ID, files[0].OriginalFileID))
	members, err := s.Members(ctx, g.ID, 0, 10)
	check(t, err)
	source := TagSource{MemberID: members[0].ID, VersionID: files[0].VersionID}
	r, err := s.CreateRelease(ctx, Release{Title: "Album"})
	check(t, err)
	other, err := s.CreateRelease(ctx, Release{Title: "Album"})
	check(t, err)
	one := int64(1)
	d, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID, Number: &one})
	check(t, err)
	title := "First"
	track, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID, Number: &one, Title: &title})
	check(t, err)
	getEvidence := func() string {
		t.Helper()
		p, err := s.LocalReleaseCandidatesQuery(ctx, g.ID, []TagSource{source}, ReleaseQuery{ID: r.ID})
		check(t, err)
		if len(p.Candidates) != 1 || p.Candidates[0].Release.ID != r.ID || p.Candidates[0].EvidenceKey == "" {
			t.Fatal(p, other)
		}
		return p.Candidates[0].EvidenceKey
	}
	current, err := s.ReleaseDetailArchiveLink(ctx, r.ID, g.ID)
	check(t, err)
	if current != nil {
		t.Fatal("未归属档案返回活动关系", current)
	}
	zero := int64(0)
	// 零映射仅允许建立新的独立归属。
	input := ReviewedLocalMatch{RequestKey: "detail-attribution-only", ReleaseID: r.ID, EvidenceKey: getEvidence(), Coverage: "partial", Sources: []TagSource{source}, Mappings: []ReviewedLocalTrack{}, ExpectedArchiveLinkID: &zero}
	receipt, err := s.ConfirmLocalMatch(ctx, g.ID, input)
	check(t, err)
	if receipt.LinkID <= 0 || len(receipt.Mappings) != 0 {
		t.Fatal(receipt)
	}
	current, err = s.ReleaseDetailArchiveLink(ctx, r.ID, g.ID)
	check(t, err)
	if current == nil || current.ID != receipt.LinkID || current.Coverage != "partial" {
		t.Fatal(current)
	}
	again, err := s.ConfirmLocalMatch(ctx, g.ID, input)
	check(t, err)
	if !reflect.DeepEqual(again, receipt) {
		t.Fatal("重放改变归属凭据", again)
	}
	stale := input
	stale.RequestKey = "detail-stale-attribution"
	stale.EvidenceKey = getEvidence()
	stale.Mappings = []ReviewedLocalTrack{{TagSource: source, TrackID: track.ID}}
	if _, err = s.ConfirmLocalMatch(ctx, g.ID, stale); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("接受已变化的预览归属", err)
	}
	empty := stale
	empty.RequestKey = "detail-noop-attribution"
	empty.ExpectedArchiveLinkID = &receipt.LinkID
	empty.Mappings = []ReviewedLocalTrack{}
	if _, err = s.ConfirmLocalMatch(ctx, g.ID, empty); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("接受无实际变化的空操作", err)
	}
	stale.RequestKey = "detail-map-empty-position"
	stale.ExpectedArchiveLinkID = &receipt.LinkID
	fixed, err := s.ConfirmLocalMatch(ctx, g.ID, stale)
	check(t, err)
	if fixed.LinkID != receipt.LinkID || len(fixed.Mappings) != 1 || fixed.Mappings[0].TrackID != track.ID {
		t.Fatal(fixed)
	}
	repeat := stale
	repeat.RequestKey = "detail-repeat-fixed-position"
	repeat.EvidenceKey = getEvidence()
	if _, err = s.ConfirmLocalMatch(ctx, g.ID, repeat); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("重复固定已关联目标", err)
	}
	history, err := s.LocalMatchHistory(ctx, receipt.LinkID, 0, 10)
	check(t, err)
	if len(history) != 2 {
		t.Fatal("拒绝请求留下凭据", history)
	}
	check(t, s.Close())
	s, err = Open(ctx, data)
	check(t, err)
	again, err = s.ConfirmLocalMatch(ctx, g.ID, stale)
	check(t, err)
	if !reflect.DeepEqual(again, fixed) {
		t.Fatal("重启后不能重放严格确认", again)
	}
	got, err := os.ReadFile(filepath.Join(root, "a.flac"))
	check(t, err)
	if !bytes.Equal(got, raw) {
		t.Fatal("原件变化")
	}
	t.Log("P301_STRICT_LOCAL_MATCH_PASS exact_release=true attribution_only=true stale_link_rejected=true noop_rejected=true fixed_rejected=true restart_replay=true")
}

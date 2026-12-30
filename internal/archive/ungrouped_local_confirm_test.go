package archive

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestUngroupedLocalAtomicImport(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	data := tagFixture(t, []string{"ALBUM=Album", "TITLE=Track", "DISCNUMBER=1", "TRACKNUMBER=1"})
	check(t, os.WriteFile(filepath.Join(root, "a.flac"), data, 0600))
	check(t, os.WriteFile(filepath.Join(root, "b.flac"), data, 0600))
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	_, err = s.Scan(ctx, root, false)
	check(t, err)
	files, err := s.ListUngrouped(ctx, 0, "", 0, 10)
	check(t, err)
	if len(files) != 2 {
		t.Fatal(files)
	}
	a := UngroupedSource{LocationID: files[0].ID, OriginalFileID: files[0].OriginalFileID, VersionID: files[0].VersionID}
	b := UngroupedSource{LocationID: files[1].ID, OriginalFileID: files[1].OriginalFileID, VersionID: files[1].VersionID}
	release, err := s.CreateRelease(ctx, Release{Title: "Album"})
	check(t, err)
	number, title := int64(1), "Track"
	disc, err := s.CreateDisc(ctx, Disc{ReleaseID: release.ID, Number: &number})
	check(t, err)
	track, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: disc.ID, Number: &number, Title: &title})
	check(t, err)
	preview := func(source UngroupedSource) UngroupedLocalCandidate {
		t.Helper()
		p, err := s.UngroupedLocalCandidates(ctx, []UngroupedSource{source}, ReleaseQuery{Title: "Album"})
		check(t, err)
		if len(p.Candidates) != 1 || len(p.Candidates[0].ReviewKey) != 64 {
			t.Fatal(p)
		}
		return p.Candidates[0]
	}
	first := preview(a)
	input := ReviewedArchive{RequestKey: "atomic-import-first-1", Name: "first", Sources: []UngroupedSource{a}, Holding: "held", LocalMatch: &ReviewedUngroupedMatch{ReleaseID: release.ID, ReviewKey: first.ReviewKey, Coverage: "unknown", Mappings: []ReviewedUngroupedTrack{{UngroupedSource: a, TrackID: track.ID}}}}
	assertEmpty := func() {
		t.Helper()
		groups, err := s.Groups(ctx, 0, 10)
		check(t, err)
		links, err := s.ArchiveReleaseLinks(ctx, release.ID, 0, 10)
		check(t, err)
		if len(groups) != 0 || len(links) != 0 {
			t.Fatal("失败或只读操作写入关系", groups, links)
		}
	}
	assertEmpty()
	changed := track
	other := "Changed"
	changed.Title = &other
	check(t, s.UpdateReleaseTrack(ctx, changed))
	if _, err := s.ConfirmUngroupedArchive(ctx, input); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("过期目标未拒绝", err)
	}
	assertEmpty()
	check(t, s.UpdateReleaseTrack(ctx, track))
	input.LocalMatch.ReviewKey = preview(a).ReviewKey
	bad := *input.LocalMatch
	bad.Mappings = []ReviewedUngroupedTrack{{UngroupedSource: b, TrackID: track.ID}}
	invalid := input
	invalid.LocalMatch = &bad
	if _, err := s.ConfirmUngroupedArchive(ctx, invalid); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("范围外成员未拒绝", err)
	}
	assertEmpty()
	receipt, err := s.ConfirmUngroupedArchive(ctx, input)
	check(t, err)
	if receipt.LocalMatch == nil || receipt.LocalMatch.ReleaseID != release.ID || len(receipt.LocalMatch.Mappings) != 1 || receipt.LocalMatch.Mappings[0].TrackID != track.ID || receipt.Archive.CollectionState != "held" {
		t.Fatal(receipt)
	}
	history, err := s.LocalMatchHistory(ctx, receipt.LocalMatch.LinkID, 0, 10)
	check(t, err)
	if len(history) != 1 {
		t.Fatal(history)
	}
	changes, err := s.CollectionChanges(ctx, receipt.Archive.ID, 0, 10)
	check(t, err)
	if len(changes) != 1 || changes[0].CollectionState != "held" {
		t.Fatal(changes)
	}
	replay, err := s.ConfirmUngroupedArchive(ctx, input)
	check(t, err)
	want, _ := json.Marshal(receipt)
	got, _ := json.Marshal(replay)
	if !bytes.Equal(want, got) {
		t.Fatal("同键重放不一致")
	}
	second := preview(b)
	if len(second.ActiveTrackIDs) != 1 || second.ActiveTrackIDs[0] != track.ID {
		t.Fatal(second)
	}
	attach := ReviewedArchive{RequestKey: "atomic-import-second-1", Name: "second", Sources: []UngroupedSource{b}, LocalMatch: &ReviewedUngroupedMatch{ReleaseID: release.ID, ReviewKey: second.ReviewKey, Coverage: "unknown", Mappings: []ReviewedUngroupedTrack{{UngroupedSource: b, TrackID: track.ID}}}}
	if _, err := s.ConfirmUngroupedArchive(ctx, attach); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("第二活动音源未拒绝", err)
	}
	groups, err := s.Groups(ctx, 0, 10)
	check(t, err)
	if len(groups) != 1 {
		t.Fatal("失败后留下半成品", groups)
	}
	attach.LocalMatch.Mappings = nil
	additional, err := s.ConfirmUngroupedArchive(ctx, attach)
	check(t, err)
	if additional.LocalMatch == nil || len(additional.LocalMatch.Mappings) != 0 || additional.Archive.CollectionState != "unknown" {
		t.Fatal(additional)
	}
	links, err := s.ArchiveReleaseLinks(ctx, release.ID, 0, 10)
	check(t, err)
	if len(links) != 2 {
		t.Fatal(links)
	}
	for _, name := range []string{"a.flac", "b.flac"} {
		got, err := os.ReadFile(filepath.Join(root, name))
		check(t, err)
		if !bytes.Equal(data, got) {
			t.Fatal("原件被修改", name)
		}
	}
	t.Log("V070_ATOMIC_LOCAL_IMPORT_PASS stale_rejected=true scope_checked=true atomic=true explicit_holding=true replay=true occupied_blocked=true attach_only=true original_unchanged=true")
}

func TestUngroupedLocalMultiDiscImport(t *testing.T) {
	for _, count := range []int{60, 100} {
		t.Run(fmt.Sprint(count), func(t *testing.T) { testUngroupedLocalMultiDiscImport(t, count) })
	}
}

func testUngroupedLocalMultiDiscImport(t *testing.T, count int) {
	ctx := context.Background()
	root := t.TempDir()
	hashes := make(map[string][]byte)
	for n := 1; n <= count+1; n++ {
		disc, track := (n-1)/20+1, (n-1)%20+1
		name := filepath.Join(root, fmt.Sprintf("%03d.flac", n))
		data := tagFixture(t, []string{"ALBUM=Multi disc", "ALBUMARTIST=Artist", fmt.Sprintf("DISCNUMBER=%d", disc), fmt.Sprintf("TRACKNUMBER=%d", track), fmt.Sprintf("TITLE=Track %d", n)})
		check(t, os.WriteFile(name, data, 0600))
		hashes[name] = data
	}
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	_, err = s.Scan(ctx, root, false)
	check(t, err)
	files, err := s.ListUngrouped(ctx, 0, "", 0, 200)
	check(t, err)
	if len(files) != count+1 {
		t.Fatal(len(files))
	}
	sources := make([]UngroupedSource, 0, count)
	for _, f := range files {
		sources = append(sources, UngroupedSource{LocationID: f.ID, OriginalFileID: f.OriginalFileID, VersionID: f.VersionID})
	}
	release, err := s.CreateRelease(ctx, Release{Title: "Multi disc"})
	check(t, err)
	for n := int64(1); n <= int64(count/20); n++ {
		disc, err := s.CreateDisc(ctx, Disc{ReleaseID: release.ID, Number: &n})
		check(t, err)
		for k := int64(1); k <= 20; k++ {
			title := fmt.Sprintf("Track %d", (n-1)*20+k)
			_, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: disc.ID, Number: &k, Title: &title})
			check(t, err)
		}
	}
	if count == 100 {
		if _, err := s.UngroupedLocalCandidates(ctx, sources, ReleaseQuery{Title: "Multi disc"}); !errors.Is(err, ErrInvalidReleaseData) {
			t.Fatal("101 首未被拒绝", err)
		}
	}
	sources = sources[:count]
	preview, err := s.UngroupedLocalCandidates(ctx, sources, ReleaseQuery{Title: "Multi disc"})
	check(t, err)
	if preview.ComparedSources != count || len(preview.Candidates) != 1 {
		t.Fatal(preview)
	}
	c := preview.Candidates[0]
	if c.StructureState != "positions_equal" || len(c.TargetDiscs) != count/20 || len(c.Tracks) != count || c.ReviewKey == "" {
		t.Fatal(c)
	}
	mappings := make([]ReviewedUngroupedTrack, 0, count)
	for _, row := range c.Tracks {
		if row.TrackID == nil || row.Title != "equal" || row.State != "position_equal" {
			t.Fatal(row)
		}
		mappings = append(mappings, ReviewedUngroupedTrack{UngroupedSource: row.Source, TrackID: *row.TrackID})
	}
	groups, err := s.Groups(ctx, 0, 10)
	check(t, err)
	if len(groups) != 0 {
		t.Fatal("只读比较产生档案")
	}
	request := ReviewedArchive{RequestKey: "multi-disc-local-import-60", Name: "Multi disc", Sources: sources, LocalMatch: &ReviewedUngroupedMatch{ReleaseID: release.ID, ReviewKey: c.ReviewKey, Coverage: "unknown", Mappings: mappings}}
	receipt, err := s.ConfirmUngroupedArchive(ctx, request)
	check(t, err)
	if receipt.LocalMatch == nil || len(receipt.LocalMatch.Mappings) != count {
		t.Fatal("实际确认映射不完整")
	}
	replay, err := s.ConfirmUngroupedArchive(ctx, request)
	check(t, err)
	if !reflect.DeepEqual(receipt, replay) {
		t.Fatal("同键回执不一致")
	}
	for name, want := range hashes {
		got, err := os.ReadFile(name)
		check(t, err)
		if !bytes.Equal(got, want) {
			t.Fatal("原件被修改")
		}
	}
	t.Logf("V070_LARGE_LOCAL_IMPORT_PASS tracks=%d discs=%d actual_receipt=true replay=true originals_unchanged=true", count, count/20)
}

func TestUngroupedLocalDisjointSameRelease(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	for i := 1; i <= 3; i++ {
		disc := i
		if i == 3 {
			disc = 2
		}
		data := tagFixture(t, []string{"ALBUM=Two discs", "TITLE=Track", fmt.Sprintf("DISCNUMBER=%d", disc), "TRACKNUMBER=1"})
		check(t, os.WriteFile(filepath.Join(root, fmt.Sprintf("%d.flac", i)), data, 0600))
	}
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	_, err = s.Scan(ctx, root, false)
	check(t, err)
	files, err := s.ListUngrouped(ctx, 0, "", 0, 10)
	check(t, err)
	if len(files) != 3 {
		t.Fatal(files)
	}
	release, err := s.CreateRelease(ctx, Release{Title: "Two discs"})
	check(t, err)
	tracks := make([]ReleaseTrack, 2)
	one, title := int64(1), "Track"
	for i := range tracks {
		number := int64(i + 1)
		disc, err := s.CreateDisc(ctx, Disc{ReleaseID: release.ID, Number: &number})
		check(t, err)
		tracks[i], err = s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: disc.ID, Number: &one, Title: &title})
		check(t, err)
	}
	inputs := make([]ReviewedArchive, 3)
	for i, f := range files {
		source := UngroupedSource{LocationID: f.ID, OriginalFileID: f.OriginalFileID, VersionID: f.VersionID}
		p, err := s.UngroupedLocalCandidates(ctx, []UngroupedSource{source}, ReleaseQuery{Title: release.Title})
		check(t, err)
		if len(p.Candidates) != 1 || len(p.Candidates[0].ActiveTrackIDs) != 0 {
			t.Fatal(p)
		}
		target := tracks[0].ID
		if f.Path != "1.flac" {
			target = tracks[1].ID
		}
		inputs[i] = ReviewedArchive{RequestKey: fmt.Sprintf("disjoint-same-release-%d", i), Name: f.Path, Sources: []UngroupedSource{source}, LocalMatch: &ReviewedUngroupedMatch{ReleaseID: release.ID, ReviewKey: p.Candidates[0].ReviewKey, Coverage: "partial", Mappings: []ReviewedUngroupedTrack{{UngroupedSource: source, TrackID: target}}}}
	}
	for _, in := range inputs[:2] {
		receipt, err := s.ConfirmUngroupedArchive(ctx, in)
		check(t, err)
		if receipt.LocalMatch == nil || len(receipt.LocalMatch.Mappings) != 1 {
			t.Fatal(receipt)
		}
		replay, err := s.ConfirmUngroupedArchive(ctx, in)
		check(t, err)
		if !reflect.DeepEqual(receipt, replay) {
			t.Fatal("重放回执变化")
		}
	}
	if _, err := s.ConfirmUngroupedArchive(ctx, inputs[2]); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("活动目标竞争未被拒绝", err)
	}
	groups, err := s.Groups(ctx, 0, 10)
	check(t, err)
	if len(groups) != 2 {
		t.Fatal(groups)
	}
	for _, track := range tracks {
		links, err := s.TrackAssetLinks(ctx, track.ID, 0, 10)
		check(t, err)
		if len(links) != 1 {
			t.Fatal(links)
		}
	}
	t.Log("V070_DISJOINT_SAME_RELEASE_PASS pre_reviewed=true sequential=true same_target_rejected=true replay=true")
}

// TestMixedMemberSourceConfirmAtomicRejection 验证混合请求中含已归组成员来源时整体原子拒绝：
// 逐源核对在写事务内先于 LocalMatch 校验执行，成员来源经 readUngroupedSource 的
// NOT EXISTS archive_member 条件映射为 ErrReleaseConflict，延迟回滚使同请求的
// 非成员来源也不产生分组、关系或回执；移除成员来源后以同 ReviewKey 重试成功，
// 证明拒绝可归因于成员身份而非请求本身。
func TestMixedMemberSourceConfirmAtomicRejection(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	data := tagFixture(t, []string{"ALBUM=Album", "TITLE=Track", "DISCNUMBER=1", "TRACKNUMBER=1"})
	check(t, os.WriteFile(filepath.Join(root, "a.flac"), data, 0600))
	check(t, os.WriteFile(filepath.Join(root, "b.flac"), data, 0600))
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	_, err = s.Scan(ctx, root, false)
	check(t, err)
	files, err := s.ListUngrouped(ctx, 0, "", 0, 10)
	check(t, err)
	if len(files) != 2 {
		t.Fatal(files)
	}
	// 按路径定位来源，不依赖扫描顺序；相同字节不同路径不按内容合并。
	var a, b UngroupedSource
	for _, f := range files {
		source := UngroupedSource{LocationID: f.ID, OriginalFileID: f.OriginalFileID, VersionID: f.VersionID}
		switch f.Path {
		case "a.flac":
			a = source
		case "b.flac":
			b = source
		default:
			t.Fatal("意外来源", f.Path)
		}
	}
	if a.OriginalFileID == 0 || b.OriginalFileID == 0 || a.OriginalFileID == b.OriginalFileID {
		t.Fatal("夹具身份错误", a, b)
	}
	// 先裸确认 a 单独归档，使其成为活动成员。
	bare, err := s.ConfirmUngroupedArchive(ctx, ReviewedArchive{RequestKey: "g6-bare-member-a-0001", Name: "g6-member", Sources: []UngroupedSource{a}})
	check(t, err)
	if len(bare.Sources) != 1 || bare.Sources[0].MemberID == 0 {
		t.Fatal(bare)
	}
	remaining, err := s.ListUngrouped(ctx, 0, "", 0, 10)
	check(t, err)
	if len(remaining) != 1 || remaining[0].Path != "b.flac" {
		t.Fatal("成员未从未归组列表排除", remaining)
	}
	release, err := s.CreateRelease(ctx, Release{Title: "Album"})
	check(t, err)
	number, title := int64(1), "Track"
	disc, err := s.CreateDisc(ctx, Disc{ReleaseID: release.ID, Number: &number})
	check(t, err)
	track, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: disc.ID, Number: &number, Title: &title})
	check(t, err)
	// 仅预览非成员来源 b 取得有效 ReviewKey 与映射。
	p, err := s.UngroupedLocalCandidates(ctx, []UngroupedSource{b}, ReleaseQuery{Title: "Album"})
	check(t, err)
	if len(p.Candidates) != 1 || len(p.Candidates[0].ReviewKey) != 64 {
		t.Fatal(p)
	}
	groupsBefore, err := s.Groups(ctx, 0, 10)
	check(t, err)
	linksBefore, err := s.ArchiveReleaseLinks(ctx, release.ID, 0, 10)
	check(t, err)
	// 混合请求：Sources=[b, a]，其中 a 已是活动成员；LocalMatch 仅覆盖 b。
	mixed := ReviewedArchive{
		RequestKey: "g6-mixed-member-reject-0001",
		Name:       "g6-mixed",
		Sources:    []UngroupedSource{b, a},
		LocalMatch: &ReviewedUngroupedMatch{ReleaseID: release.ID, ReviewKey: p.Candidates[0].ReviewKey, Coverage: "unknown", Mappings: []ReviewedUngroupedTrack{{UngroupedSource: b, TrackID: track.ID}}},
	}
	rawA, err := os.ReadFile(filepath.Join(root, "a.flac"))
	check(t, err)
	rawB, err := os.ReadFile(filepath.Join(root, "b.flac"))
	check(t, err)
	if _, err := s.ConfirmUngroupedArchive(ctx, mixed); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("混合成员来源请求未被拒绝", err)
	}
	// 原子性：拒绝后分组与关系不变，b 仍未归组，a 仍是成员。
	groups, err := s.Groups(ctx, 0, 10)
	check(t, err)
	if len(groups) != len(groupsBefore) {
		t.Fatal("被拒请求产生分组", groups)
	}
	links, err := s.ArchiveReleaseLinks(ctx, release.ID, 0, 10)
	check(t, err)
	if len(links) != len(linksBefore) {
		t.Fatal("被拒请求产生归属关系", links)
	}
	remaining, err = s.ListUngrouped(ctx, 0, "", 0, 10)
	check(t, err)
	if len(remaining) != 1 || remaining[0].Path != "b.flac" {
		t.Fatal("拒绝后 b 应仍未归组", remaining)
	}
	// 被拒请求不得留下回执：同键同内容重试仍应走完整路径并再次拒绝。
	if _, err := s.ConfirmUngroupedArchive(ctx, mixed); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("被拒请求不得留下回执", err)
	}
	// 阳性对照：移除成员来源，新 RequestKey、同 ReviewKey 与映射应成功。
	retry := mixed
	retry.RequestKey = "g6-mixed-retry-without-member-0001"
	retry.Sources = []UngroupedSource{b}
	receipt, err := s.ConfirmUngroupedArchive(ctx, retry)
	check(t, err)
	if receipt.LocalMatch == nil || len(receipt.LocalMatch.Mappings) != 1 || receipt.Sources[0].MemberID == 0 {
		t.Fatal(receipt)
	}
	groups, err = s.Groups(ctx, 0, 10)
	check(t, err)
	if len(groups) != len(groupsBefore)+1 {
		t.Fatal("重试未产生预期分组", groups)
	}
	nowA, err := os.ReadFile(filepath.Join(root, "a.flac"))
	check(t, err)
	nowB, err := os.ReadFile(filepath.Join(root, "b.flac"))
	check(t, err)
	if !bytes.Equal(rawA, nowA) || !bytes.Equal(rawB, nowB) {
		t.Fatal("原件改变")
	}
	t.Log("G6_MIXED_MEMBER_ATOMIC_REJECTION_PASS rejected=true atomic=true no_receipt=true retry_success=true unchanged=true")
}

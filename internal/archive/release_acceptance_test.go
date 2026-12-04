package archive

import (
	"context"
	"reflect"
	"testing"
)

type sampleReleaseCheck struct {
	receipt TagImportReceipt
	input   ReviewedTagRelease
	discs   int
	links   map[int64]int64
}

// 使用实际登记标签和固定版本验证第二阶段。所有发行、分组及关联只是隔离数据库中的测试操作，
// 不代表对私人专辑的真实身份认定；不将标题、路径、原始标签或哈希值输出为验收记录。
func acceptSampleRelease(t *testing.T, ctx context.Context, s *Store, archiveID int64, files []Entry, members []Member) *sampleReleaseCheck {
	t.Helper()
	byFile := make(map[int64]int64)
	for _, member := range members {
		byFile[member.OriginalFileID] = member.ID
	}
	var sources []TagSource
	for _, file := range files {
		if file.Format != "flac" || file.ParseState != "metadata_parsed" {
			continue
		}
		v, err := s.VersionDetail(ctx, file.VersionID)
		check(t, err)
		if v.Metadata == nil || v.Metadata.TotalSamples == 0 {
			continue
		}
		sources = append(sources, TagSource{MemberID: byFile[file.OriginalFileID], VersionID: file.VersionID})
		if len(sources) == 50 {
			break
		}
	}
	if len(sources) == 0 {
		t.Fatal("第二阶段样本至少需要一个可确认完整采样范围的 FLAC")
	}
	preview, err := s.ArchiveTagSuggestions(ctx, archiveID, sources)
	check(t, err)
	if len(preview.Tracks) != len(sources) {
		t.Fatal("标签预览来源数量不符")
	}
	releases, err := s.Releases(ctx, 0, 100)
	check(t, err)
	if len(releases) != 0 {
		t.Fatal("只读预览创建了发行版")
	}
	input := ReviewedTagRelease{
		RequestKey: "local-release-acceptance-1",
		Release:    Release{Title: "临时验收发行版"},
	}
	knownDiscs := make(map[int64]int)
	positions := make(map[int]map[int64]bool)
	// 已知相同碟号为测试分组；未知不补造。重复轨号保留原始值、规范编号置空，
	// 明确作为测试审核决策，不用于实际自动识别或修改用户资料。
	single := func(field TagField) *string {
		if field.State == "single" && len(field.Values) == 1 {
			value := field.Values[0]
			if validReleaseText(value) {
				return &value
			}
		}
		return nil
	}
	for i, suggestion := range preview.Tracks {
		if suggestion.Source != sources[i] || suggestion.Observation != "observed_unverified" {
			t.Fatal("预览版本或登记观察不符")
		}
		index := len(input.Discs)
		if suggestion.Disc.Number != nil {
			if existing, ok := knownDiscs[*suggestion.Disc.Number]; ok {
				index = existing
			} else {
				knownDiscs[*suggestion.Disc.Number] = index
			}
		}
		if index == len(input.Discs) {
			input.Discs = append(input.Discs, ReviewedTagDisc{Disc: Disc{Number: suggestion.Disc.Number, RawNumber: single(suggestion.Disc.Raw)}})
			positions[index] = make(map[int64]bool)
		}
		number := suggestion.Track.Number
		if number != nil {
			if positions[index][*number] {
				number = nil
			} else {
				positions[index][*number] = true
			}
		}
		input.Discs[index].Tracks = append(input.Discs[index].Tracks, ReviewedTagTrack{
			Source: suggestion.Source,
			Track: ReleaseTrack{
				Number:    number,
				RawNumber: single(suggestion.Track.Raw),
				Title:     single(suggestion.Fields["TITLE"]),
			},
		})
	}
	id, err := s.ConfirmTagRelease(ctx, archiveID, input)
	check(t, err)
	again, err := s.ConfirmTagRelease(ctx, archiveID, input)
	check(t, err)
	if again != id {
		t.Fatal("重复确认创建新发行版")
	}
	receipt, err := s.TagImportReceipt(ctx, id)
	check(t, err)
	if len(receipt.Sources) != len(sources) || receipt.ArchiveID != archiveID || receipt.RequestKey != input.RequestKey {
		t.Fatal("来源凭据不符")
	}
	expected := make(map[TagSource]bool)
	for _, source := range sources {
		expected[source] = true
	}
	for _, source := range receipt.Sources {
		if !expected[source.TagSource] {
			t.Fatal("录入来源不在审核范围")
		}
		delete(expected, source.TagSource)
	}
	if len(expected) != 0 {
		t.Fatal("录入来源缺失")
	}
	discs, err := s.Discs(ctx, id, 0, 100)
	check(t, err)
	if len(discs) != len(input.Discs) {
		t.Fatal("碟片结构不符")
	}
	for i, disc := range discs {
		tracks, err := s.ReleaseTracks(ctx, disc.ID, 0, 100)
		check(t, err)
		if len(tracks) != len(input.Discs[i].Tracks) || !reflect.DeepEqual(disc.Number, input.Discs[i].Disc.Number) {
			t.Fatal("碟轨结构不符")
		}
		for j, track := range tracks {
			want := input.Discs[i].Tracks[j].Track
			if !reflect.DeepEqual(track.Number, want.Number) || !reflect.DeepEqual(track.RawNumber, want.RawNumber) || !reflect.DeepEqual(track.Title, want.Title) {
				t.Fatal("审核字段未保留")
			}
		}
	}
	links, err := s.ArchiveReleaseLinks(ctx, id, 0, 100)
	check(t, err)
	if len(links) != 0 {
		t.Fatal("标签录入自动建立档案归属")
	}
	archiveLink, err := s.ConfirmArchiveRelease(ctx, archiveID, id, "partial")
	check(t, err)
	result := &sampleReleaseCheck{receipt: receipt, input: input, discs: len(discs), links: make(map[int64]int64)}
	for _, source := range receipt.Sources {
		rows, err := s.TrackAssetLinks(ctx, source.TrackID, 0, 100)
		check(t, err)
		if len(rows) != 0 {
			t.Fatal("标签录入自动建立音频归属")
		}
		link, err := s.ConfirmTrackAsset(ctx, source.TrackID, archiveLink, source.MemberID, source.VersionID)
		check(t, err)
		again, err := s.ConfirmTrackAsset(ctx, source.TrackID, archiveLink, source.MemberID, source.VersionID)
		check(t, err)
		if again != link {
			t.Fatal("音频重复确认创建新关系")
		}
		rows, err = s.TrackAssetLinks(ctx, source.TrackID, 0, 100)
		check(t, err)
		version, err := s.VersionDetail(ctx, source.VersionID)
		check(t, err)
		if len(rows) != 1 || rows[0].ID != link || rows[0].ContentVersionID != source.VersionID || rows[0].ArchiveMemberID != source.MemberID || rows[0].StartFrame != 0 || rows[0].EndFrame != int64(version.Metadata.TotalSamples) || rows[0].ObservationState != "observed_unverified" {
			t.Fatal("固定版本音频关系不符")
		}
		result.links[source.TrackID] = link
	}
	check(t, s.EndArchiveRelease(ctx, archiveLink))
	for trackID, linkID := range result.links {
		rows, err := s.TrackAssetLinks(ctx, trackID, 0, 100)
		check(t, err)
		if len(rows) != 1 || rows[0].ID != linkID || rows[0].ObservationState != "archive_link_ended" || rows[0].EndedAt != nil {
			t.Fatal("依赖解除未正确失效")
		}
		check(t, s.EndTrackAsset(ctx, linkID))
	}
	result.verify(t, ctx, s)
	return result
}

func (v *sampleReleaseCheck) verify(t *testing.T, ctx context.Context, s *Store) {
	t.Helper()
	id, err := s.ConfirmTagRelease(ctx, v.receipt.ArchiveID, v.input)
	check(t, err)
	if id != v.receipt.ReleaseID {
		t.Fatal("重试发行 ID 变化")
	}
	releases, err := s.Releases(ctx, 0, 100)
	check(t, err)
	if len(releases) != 1 || releases[0].ID != id {
		t.Fatal("发行版重复或丢失")
	}
	receipt, err := s.TagImportReceipt(ctx, id)
	check(t, err)
	if !reflect.DeepEqual(receipt, v.receipt) {
		t.Fatal("录入凭据变化")
	}
	links, err := s.ArchiveReleaseLinks(ctx, id, 0, 100)
	check(t, err)
	if len(links) != 1 || links[0].EndedAt == nil {
		t.Fatal("档案关联解除历史丢失")
	}
	for trackID, linkID := range v.links {
		rows, err := s.TrackAssetLinks(ctx, trackID, 0, 100)
		check(t, err)
		if len(rows) != 1 || rows[0].ID != linkID || rows[0].EndedAt == nil || rows[0].ObservationState != "ended" {
			t.Fatal("音频关联解除历史丢失")
		}
	}
}

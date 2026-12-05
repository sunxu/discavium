package archive

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// S03/S04/S06/S07 的有限合成子集；真值在候选计算前固定，
// 同录音不合并发行身份，部分结构不证明整版持有。
func TestLocalCandidateFiniteAcceptance(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	original := map[string][]byte{}
	for i := 1; i <= 10; i++ {
		name := fmt.Sprintf("%02d.flac", i)
		original[name] = tagFixture(t, []string{"ALBUM=同名 Album", "CATALOGNUMBER=CN-10", "DISCNUMBER=01/1", fmt.Sprintf("TRACKNUMBER=%02d/10", i), fmt.Sprintf("TITLE=曲目 %02d", i)})
		check(t, os.WriteFile(filepath.Join(root, name), original[name], 0600))
	}
	original["unknown.flac"] = tagFixture(t, []string{"ALBUM=同名 Album", "DISCNUMBER=1", "TRACKNUMBER=A1", "TITLE=未知"})
	original["duplicate.flac"] = tagFixture(t, []string{"ALBUM=同名 Album", "DISCNUMBER=1", "TRACKNUMBER=1", "TITLE=重复"})
	for _, name := range []string{"unknown.flac", "duplicate.flac"} {
		check(t, os.WriteFile(filepath.Join(root, name), original[name], 0600))
	}
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	_, err = s.Scan(ctx, root, false)
	check(t, err)
	files, err := s.List(ctx, 0, 50)
	check(t, err)
	g, err := s.CreateGroup(ctx, "fixture")
	check(t, err)
	for _, f := range files {
		check(t, s.AddMember(ctx, g.ID, f.OriginalFileID))
	}
	members, err := s.Members(ctx, g.ID, 0, 50)
	check(t, err)
	byName := map[string]TagSource{}
	for _, f := range files {
		for _, m := range members {
			if m.OriginalFileID == f.OriginalFileID {
				byName[f.Path] = TagSource{MemberID: m.ID, VersionID: f.VersionID}
			}
		}
	}
	sources := []TagSource{}
	for i := 1; i <= 10; i++ {
		sources = append(sources, byName[fmt.Sprintf("%02d.flac", i)])
	}
	one := int64(1)
	recording, err := s.CreateRecording(ctx, Recording{Title: "曲目 01"})
	check(t, err)
	create := func(count int, catalog string) Release {
		t.Helper()
		r, err := s.CreateRelease(ctx, Release{Title: "同名 Album", CatalogNumber: &catalog})
		check(t, err)
		d, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID, Number: &one})
		check(t, err)
		for i := 1; i <= count; i++ {
			n, title := int64(i), fmt.Sprintf("曲目 %02d", i)
			track, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID, Number: &n, Title: &title})
			check(t, err)
			if i == 1 {
				_, err = s.ConfirmTrackRecording(ctx, track.ID, recording.ID, 1)
				check(t, err)
			}
		}
		return r
	}
	other := create(11, "CN-11")
	want := create(10, "CN-10")
	preview, err := s.LocalReleaseCandidates(ctx, g.ID, sources, "同名 Album")
	check(t, err)
	if len(preview.Candidates) != 2 || preview.Candidates[0].Release.ID != want.ID || preview.Candidates[1].Release.ID != other.ID {
		t.Fatal("独立真值发行未召回或目录号冲突排序错误", preview)
	}
	if preview.Candidates[0].StructureState != "positions_equal" || preview.Candidates[1].StructureState != "partial_or_unknown" || preview.Candidates[1].KnownTracks != 11 || preview.Candidates[1].MatchedTracks != 10 {
		t.Fatal("结构差异未保留", preview)
	}
	partial, err := s.LocalReleaseCandidates(ctx, g.ID, sources[:9], "同名 Album")
	check(t, err)
	if len(partial.Candidates) != 2 || partial.Candidates[0].StructureState != "partial_or_unknown" {
		t.Fatal("部分来源被误当全结构", partial)
	}
	ambiguousSources := []TagSource{sources[0], byName["duplicate.flac"], byName["unknown.flac"]}
	ambiguous, err := s.LocalReleaseCandidates(ctx, g.ID, ambiguousSources, "同名 Album")
	check(t, err)
	for _, c := range ambiguous.Candidates {
		if len(c.Tracks) != 3 || c.Tracks[0].State != "ambiguous" || c.Tracks[1].State != "ambiguous" || c.Tracks[2].State != "unknown" || c.MatchedTracks != 0 {
			t.Fatal("重复或未知轨号被猜测关联", c)
		}
	}
	// 候选超过上限必须整项拒绝，而非截断制造假召回率。
	for i := 0; i < 49; i++ {
		_, err := s.CreateRelease(ctx, Release{Title: "同名 Album"})
		check(t, err)
	}
	if _, err := s.LocalReleaseCandidates(ctx, g.ID, sources, "同名 Album"); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("候选超限未拒绝", err)
	}
	for _, table := range []string{"archive_release_link", "track_asset_link", "audio_asset"} {
		var count int
		check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&count))
		if count != 0 {
			t.Fatal("比较产生未授权关系", table, count)
		}
	}
	for name, raw := range original {
		got, err := os.ReadFile(filepath.Join(root, name))
		check(t, err)
		if !bytes.Equal(raw, got) {
			t.Fatal("原件变化", name)
		}
	}
	t.Log("N02_FINITE_ACCEPTANCE_PASS same_title_10_11=true known_truth_top5=1/1 partial=true unknown=true duplicate=true shared_recording=true overflow_rejected=true unauthorized_links=0 source_unchanged=true")
}

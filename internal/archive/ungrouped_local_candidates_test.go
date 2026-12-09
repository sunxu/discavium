package archive

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUngroupedLocalCandidatesReadOnly(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	original := tagFixture(t, []string{"ALBUM=同名专辑", "TITLE=First", "DISCNUMBER=1", "TRACKNUMBER=1", "CATALOGNUMBER=CD001"})
	check(t, os.WriteFile(filepath.Join(root, "a.flac"), original, 0600))
	check(t, os.WriteFile(filepath.Join(root, "rip.log"), []byte("log"), 0600))
	check(t, os.WriteFile(filepath.Join(root, "disc.cue"), []byte("FILE \"a.flac\" WAVE\n"), 0600))
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	_, err = s.Scan(ctx, root, false)
	check(t, err)
	files, err := s.ListUngrouped(ctx, 0, "", 0, 10)
	check(t, err)
	byPath := map[string]UngroupedSource{}
	for _, f := range files {
		byPath[f.Path] = UngroupedSource{LocationID: f.ID, OriginalFileID: f.OriginalFileID, VersionID: f.VersionID}
	}
	a := byPath["a.flac"]
	log := byPath["rip.log"]
	number := int64(1)
	for _, catalog := range []string{"CD002", "CD001"} {
		release, err := s.CreateRelease(ctx, Release{Title: "同名专辑", CatalogNumber: &catalog})
		check(t, err)
		d, err := s.CreateDisc(ctx, Disc{ReleaseID: release.ID, Number: &number})
		check(t, err)
		title := "Other"
		if catalog == "CD001" {
			title = "First"
		}
		_, err = s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID, Number: &number, Title: &title})
		check(t, err)
	}
	conditions := ReleaseQuery{Title: "同名专辑"}
	p, err := s.UngroupedLocalCandidates(ctx, []UngroupedSource{a, log}, conditions)
	check(t, err)
	if len(p.Candidates) != 2 || p.ComparedSources != 1 || p.IgnoredMembers != 1 {
		t.Fatal(p)
	}
	first, second := p.Candidates[0], p.Candidates[1]
	if first.Release.CatalogNumber == nil || *first.Release.CatalogNumber != "CD001" || first.Fields[4].State != "equal" || first.StructureState != "positions_equal" || len(first.Tracks) != 1 || first.Tracks[0].Source != a || first.Tracks[0].Title != "equal" || second.Tracks[0].Title != "different" {
		t.Fatal(p)
	}
	raw, err := json.Marshal(p)
	check(t, err)
	if bytes.Contains(raw, []byte("\"archive_member_id\"")) || bytes.Contains(raw, []byte("\"evidence_key\"")) {
		t.Fatal("未登记比较不应提供正式成员或确认摘要", string(raw))
	}
	for _, c := range p.Candidates {
		links, err := s.ArchiveReleaseLinks(ctx, c.Release.ID, 0, 10)
		check(t, err)
		if len(links) != 0 {
			t.Fatal("比较写入归属", links)
		}
	}
	groups, err := s.Groups(ctx, 0, 10)
	check(t, err)
	if len(groups) != 0 {
		t.Fatal("比较创建档案", groups)
	}
	for _, sources := range [][]UngroupedSource{{a, a}, {log}, {a, byPath["disc.cue"]}} {
		if _, err := s.UngroupedLocalCandidates(ctx, sources, conditions); !errors.Is(err, ErrInvalidReleaseData) {
			t.Fatal("错误来源未拒绝", sources, err)
		}
	}
	stale := a
	stale.VersionID++
	if _, err := s.UngroupedLocalCandidates(ctx, []UngroupedSource{stale}, conditions); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("错误版本未拒绝", err)
	}
	g, err := s.CreateGroup(ctx, "已有档案")
	check(t, err)
	check(t, s.AddMember(ctx, g.ID, a.OriginalFileID))
	if _, err := s.UngroupedLocalCandidates(ctx, []UngroupedSource{a}, conditions); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("已登记来源未拒绝", err)
	}
	got, err := os.ReadFile(filepath.Join(root, "a.flac"))
	check(t, err)
	if !bytes.Equal(got, original) {
		t.Fatal("原件被修改")
	}
	t.Log("V070_UNGROUPED_LOCAL_EVIDENCE_PASS two_editions=true real_source=true no_member_id=true no_write=true stale_rejected=true cue_separate=true")
}

func TestUngroupedLocalWithMultiFileCUEAttachment(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	var text strings.Builder
	text.WriteString("TITLE \"Separate FLAC\"\n")
	for n := 1; n <= 10; n++ {
		name := fmt.Sprintf("%02d.flac", n)
		tags := []string{"ALBUM=Separate FLAC", "ALBUMARTIST=Artist", "DISCNUMBER=1", fmt.Sprintf("TRACKNUMBER=%d", n), fmt.Sprintf("TITLE=Track %d", n)}
		check(t, os.WriteFile(filepath.Join(root, name), tagFixture(t, tags), 0600))
		fmt.Fprintf(&text, "FILE \"%s\" WAVE\nTRACK %02d AUDIO\nINDEX 01 00:00:00\n", name, n)
	}
	check(t, os.WriteFile(filepath.Join(root, "album.cue"), []byte(text.String()), 0600))
	check(t, os.WriteFile(filepath.Join(root, "other.wav"), []byte("RIFF fixture; not parsed"), 0600))
	check(t, os.WriteFile(filepath.Join(root, "rip.log"), []byte("original log"), 0600))
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	_, err = s.Scan(ctx, root, false)
	check(t, err)
	files, err := s.ListUngrouped(ctx, 0, "", 0, 20)
	check(t, err)
	var sources []UngroupedSource
	var cueSource, waveSource, logSource UngroupedSource
	for _, f := range files {
		source := UngroupedSource{LocationID: f.ID, OriginalFileID: f.OriginalFileID, VersionID: f.VersionID}
		if f.Path == "other.wav" {
			waveSource = source
			continue
		}
		if f.Path == "rip.log" {
			logSource = source
			continue
		}
		sources = append(sources, source)
		if f.Path == "album.cue" {
			cueSource = source
		}
	}
	release, err := s.CreateRelease(ctx, Release{Title: "Separate FLAC"})
	check(t, err)
	one := int64(1)
	disc, err := s.CreateDisc(ctx, Disc{ReleaseID: release.ID, Number: &one})
	check(t, err)
	for n := int64(1); n <= 10; n++ {
		title := fmt.Sprintf("Track %d", n)
		_, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: disc.ID, Number: &n, Title: &title})
		check(t, err)
	}
	if waveSource.LocationID == 0 || logSource.LocationID == 0 {
		t.Fatal("混合资料未登记")
	}
	mixed := append(append([]UngroupedSource{}, sources...), waveSource, logSource)
	if _, err := s.UngroupedLocalCandidates(ctx, mixed, ReleaseQuery{Title: "Separate FLAC"}); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("未解析 WAV 被当作普通附属资料", err)
	}
	t.Log("V070_MIXED_CUE_AUDIO_GUARD_PASS flac=true wav=true cue=true log=true ordinary_bypass_blocked=true")
	p, err := s.UngroupedLocalCandidates(ctx, sources, ReleaseQuery{Title: "Separate FLAC"})
	check(t, err)
	if p.ComparedSources != 10 || p.IgnoredMembers != 1 || len(p.Candidates) != 1 || len(p.Candidates[0].Tracks) != 10 {
		t.Fatal(p)
	}
	c := p.Candidates[0]
	var mappings []ReviewedUngroupedTrack
	for _, row := range c.Tracks {
		if row.TrackID == nil || row.Title != "equal" || row.Source == cueSource {
			t.Fatal(row)
		}
		mappings = append(mappings, ReviewedUngroupedTrack{UngroupedSource: row.Source, TrackID: *row.TrackID})
	}
	// 单音频含 CUE 仍不可使用普通分轨路径；无可用独立标签时也不能绕过采样审核。
	if _, err := s.UngroupedLocalCandidates(ctx, []UngroupedSource{mappings[0].UngroupedSource, cueSource}, ReleaseQuery{Title: "Separate FLAC"}); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("单音频含 CUE 未拒绝", err)
	}
	receipt, err := s.ConfirmUngroupedArchive(ctx, ReviewedArchive{RequestKey: "multi-file-cue-attachment-10", Name: "Separate FLAC", Sources: sources, LocalMatch: &ReviewedUngroupedMatch{ReleaseID: release.ID, ReviewKey: c.ReviewKey, Coverage: "unknown", Mappings: mappings}})
	check(t, err)
	if receipt.CUE != nil || receipt.LocalMatch == nil || len(receipt.LocalMatch.Mappings) != 10 || len(receipt.Sources) != 11 {
		t.Fatal(receipt)
	}
	got, err := os.ReadFile(filepath.Join(root, "album.cue"))
	check(t, err)
	if string(got) != text.String() {
		t.Fatal("原始 CUE 被修改")
	}
	t.Log("V070_ORDINARY_CUE_ATTACHMENT_PASS ten_flac=true cue_retained=true ordinary_mappings=true single_audio_blocked=true")
}

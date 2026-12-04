package archive

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestTagNumbers(t *testing.T) {
	for _, tc := range []struct {
		raw string
		num int64
	}{{"01/12", 1}, {"2", 2}, {"0", 0}, {"A1", 0}, {"2/1", 0}, {"+1", 0}, {"1/2/3", 0}} {
		got := suggestTagNumber(finishTagField(TagField{Values: []string{tc.raw}}))
		if (got.Number == nil) != (tc.num == 0) || got.Number != nil && *got.Number != tc.num || got.Raw.Values[0] != tc.raw {
			t.Fatal(tc, got)
		}
	}
}

func tagFixture(t *testing.T, comments []string) []byte {
	t.Helper()
	var stream [34]byte
	binary.BigEndian.PutUint64(stream[10:18], uint64(44100)<<44|1<<41|15<<36|44100)
	var tags bytes.Buffer
	put := func(v uint32) { check(t, binary.Write(&tags, binary.LittleEndian, v)) }
	put(0)
	put(uint32(len(comments)))
	for _, c := range comments {
		put(uint32(len(c)))
		tags.WriteString(c)
	}
	out := append([]byte("fLaC"), 0, 0, 0, 34)
	out = append(out, stream[:]...)
	n := tags.Len()
	out = append(out, 0x84, byte(n>>16), byte(n>>8), byte(n))
	out = append(out, tags.Bytes()...)
	return append(out, 0xff, 0xf8, 0)
}

func TestArchiveTagSuggestions(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	input := [][]string{
		{"album=Album A", "ARTIST=One", "ARTIST=Two", "ARTIST=One", "ALBUMARTIST=Group", "TITLE=First", "DISCNUMBER=01/2", "TRACKNUMBER=01/8", "DATE=2021", "ORGANIZATION=Label", "CATALOGNUMBER=CD001"},
		{"ALBUM=Album B", "TITLE=Second", "DISCNUMBER=1", "TRACKNUMBER=1"},
		{"ALBUM=Album A", "TITLE=Third", "DISCNUMBER=2", "TRACKNUMBER=1"},
		{"ALBUM=Album A", "TRACKNUMBER=A1"},
	}
	names := []string{"a.flac", "b.flac", "c.flac", "d.flac"}
	original := make(map[string][]byte)
	for i, name := range names {
		original[name] = tagFixture(t, input[i])
		check(t, os.WriteFile(filepath.Join(root, name), original[name], 0600))
	}
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	_, err = s.Scan(ctx, root, false)
	check(t, err)
	files, err := s.List(ctx, 0, 100)
	check(t, err)
	if len(files) != 4 {
		t.Fatal(files)
	}
	g, err := s.CreateGroup(ctx, "archive")
	check(t, err)
	for _, f := range files {
		check(t, s.AddMember(ctx, g.ID, f.OriginalFileID))
	}
	members, err := s.Members(ctx, g.ID, 0, 100)
	check(t, err)
	var sources []TagSource
	for _, name := range names {
		for _, f := range files {
			if f.Path != name {
				continue
			}
			for _, m := range members {
				if m.OriginalFileID == f.OriginalFileID {
					sources = append(sources, TagSource{MemberID: m.ID, VersionID: f.VersionID})
				}
			}
		}
	}
	if len(sources) != 4 {
		t.Fatal(sources)
	}
	p, err := s.ArchiveTagSuggestions(ctx, g.ID, sources)
	check(t, err)
	if p.Fields["ALBUM"].State != "multiple" || len(p.Fields["ALBUM"].Values) != 2 || p.Fields["LABEL"].Values[0] != "Label" {
		t.Fatal(p.Fields)
	}
	if !p.Tracks[0].Duplicate || !p.Tracks[1].Duplicate || p.Tracks[2].Duplicate || p.Tracks[3].Disc.Number != nil || p.Tracks[3].Track.Number != nil {
		t.Fatal(p.Tracks)
	}
	if got := p.Tracks[0].Fields["ARTIST"].Values; len(got) != 2 || got[0] != "One" || got[1] != "Two" {
		t.Fatal(got)
	}
	if _, err = s.ArchiveTagSuggestions(ctx, g.ID, []TagSource{sources[0], sources[0]}); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("重复成员", err)
	}
	if _, err = s.ArchiveTagSuggestions(ctx, g.ID, []TagSource{{MemberID: sources[0].MemberID, VersionID: sources[1].VersionID}}); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("错误来源", err)
	}
	releases, err := s.Releases(ctx, 0, 100)
	check(t, err)
	if len(releases) != 0 {
		t.Fatal("预览自动创建发行版", releases)
	}
	for name, want := range original {
		got, err := os.ReadFile(filepath.Join(root, name))
		check(t, err)
		if !bytes.Equal(got, want) {
			t.Fatal("原件被修改", name)
		}
	}
}

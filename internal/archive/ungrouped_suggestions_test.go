package archive

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestUngroupedSuggestions(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	original := map[string][]byte{
		"a.flac":  tagFixture(t, []string{"ALBUM=Album A", "DISCNUMBER=1/2", "TRACKNUMBER=01/8"}),
		"b.flac":  tagFixture(t, []string{"ALBUM=Album B", "DISCNUMBER=1", "TRACKNUMBER=1"}),
		"c.flac":  tagFixture(t, []string{"ALBUM=Album A", "DISCNUMBER=2", "TRACKNUMBER=1"}),
		"d.flac":  tagFixture(t, []string{"TRACKNUMBER=A1"}),
		"rip.log": []byte("log"),
	}
	for name, data := range original {
		check(t, os.WriteFile(filepath.Join(root, name), data, 0600))
	}
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	_, err = s.Scan(ctx, root, false)
	check(t, err)
	files, err := s.ListUngrouped(ctx, 0, "", 0, 100)
	check(t, err)
	if len(files) != len(original) {
		t.Fatal(files)
	}
	var sources []UngroupedSource
	for _, name := range []string{"a.flac", "b.flac", "c.flac", "d.flac", "rip.log"} {
		for _, f := range files {
			if f.Path == name {
				sources = append(sources, UngroupedSource{LocationID: f.ID, OriginalFileID: f.OriginalFileID, VersionID: f.VersionID})
			}
		}
	}
	rows, err := s.UngroupedSuggestions(ctx, sources)
	check(t, err)
	if len(rows) != 5 || !rows[0].Duplicate || !rows[1].Duplicate || rows[2].Duplicate || rows[3].Duplicate {
		t.Fatal(rows)
	}
	if rows[0].Fields["ALBUM"].Values[0] != "Album A" || rows[1].Fields["ALBUM"].Values[0] != "Album B" || rows[0].Track.Number == nil || *rows[0].Track.Number != 1 || rows[3].Track.Number != nil || rows[3].Fields["ALBUM"].State != "missing" || rows[4].TagState != "not_available" {
		t.Fatal(rows)
	}
	if _, err := s.UngroupedSuggestions(ctx, []UngroupedSource{sources[0], sources[0]}); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("接受重复成员", err)
	}
	stale := sources[0]
	stale.VersionID = sources[1].VersionID
	if _, err := s.UngroupedSuggestions(ctx, []UngroupedSource{stale}); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("接受错误版本", err)
	}
	groups, err := s.Groups(ctx, 0, 100)
	check(t, err)
	if len(groups) != 0 {
		t.Fatal("预览创建档案", groups)
	}
	g, err := s.CreateGroup(ctx, "confirmed")
	check(t, err)
	check(t, s.AddMember(ctx, g.ID, sources[0].OriginalFileID))
	if _, err := s.UngroupedSuggestions(ctx, sources); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("接受已归组成员", err)
	}
	for name, want := range original {
		got, err := os.ReadFile(filepath.Join(root, name))
		check(t, err)
		if !bytes.Equal(got, want) {
			t.Fatal("原件被修改", name)
		}
	}
}

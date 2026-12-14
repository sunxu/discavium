package archive

import (
	"strings"
	"testing"
)

func TestLibraryTimeDependencyAndDirectoryMembership(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	s, err := Open(ctx, dir)
	stampCheck(t, err)
	defer func() { s.Close() }()
	r, err := s.CreateRelease(ctx, Release{Title: "Album"})
	stampCheck(t, err)
	d, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID})
	stampCheck(t, err)
	a, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID})
	stampCheck(t, err)
	b, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID})
	stampCheck(t, err)
	configs, err := s.VirtualLibraryConfigs(ctx, 0, 10)
	stampCheck(t, err)
	cfg := configs[0]
	prepare := func(files ...VirtualFile) *VirtualSnapshot {
		t.Helper()
		v := &VirtualSnapshot{files: files, entries: map[string]frozenVirtualTrack{}}
		for _, f := range files {
			v.entries[f.Path] = frozenVirtualTrack{file: f}
		}
		tx, err := s.db.BeginTx(ctx, nil)
		stampCheck(t, err)
		defer tx.Rollback()
		stampCheck(t, assignLibraryTimesTx(ctx, tx, cfg.ID, v))
		stampCheck(t, tx.Commit())
		return v
	}
	f := VirtualFile{TrackID: a.ID, Dependency: strings.Repeat("a", 64), Size: 100, Path: "Artist/Album/01.flac"}
	first := prepare(f)
	initial := first.files[0].MtimeNS
	root := first.directoryTimes[""]
	album := first.directoryTimes["Artist/Album"]
	if initial <= 0 || initial > libraryTimestamp() || album <= 0 {
		t.Fatal("时间未设置", initial, album)
	}
	stampCheck(t, s.Close())
	s, err = Open(ctx, dir)
	stampCheck(t, err)
	restart := prepare(f)
	if restart.files[0].MtimeNS != initial || restart.directoryTimes["Artist/Album"] != album {
		t.Fatal("重启改变时间")
	}
	// 同大小内容依赖变化：文件时间必须变化；目录直接成员未变。
	f.Dependency = strings.Repeat("b", 64)
	content := prepare(f)
	changed := content.files[0].MtimeNS
	if changed <= initial || changed > libraryTimestamp() || content.directoryTimes["Artist/Album"] != album {
		t.Fatal("内容/目录时间混淆", changed)
	}
	f.Dependency = strings.Repeat("c", 64)
	rapid := prepare(f)
	if rapid.files[0].MtimeNS <= changed || rapid.directoryTimes["Artist/Album"] != album {
		t.Fatal("快速连续变化时间不符")
	}
	f.Path = "Artist/Album/renamed.flac"
	rename := prepare(f)
	if rename.files[0].MtimeNS != rapid.files[0].MtimeNS || rename.directoryTimes["Artist/Album"] <= album || rename.directoryTimes[""] != root {
		t.Fatal("纯路径变化错误改变文件时间或无关目录")
	}
	second := VirtualFile{TrackID: b.ID, Dependency: strings.Repeat("d", 64), Size: 100, Path: "Artist/Album/02.flac"}
	members := prepare(f, second)
	if members.directoryTimes["Artist/Album"] <= rename.directoryTimes["Artist/Album"] || members.files[0].MtimeNS != rename.files[0].MtimeNS {
		t.Fatal("成员变化影响错误")
	}
	// 失败事务不改变已保存的任何时间。
	tx, err := s.db.BeginTx(ctx, nil)
	stampCheck(t, err)
	bad := f
	bad.Dependency = strings.Repeat("e", 64)
	v := &VirtualSnapshot{files: []VirtualFile{bad}, entries: map[string]frozenVirtualTrack{bad.Path: {file: bad}}}
	stampCheck(t, assignLibraryTimesTx(ctx, tx, cfg.ID, v))
	stampCheck(t, tx.Rollback())
	after := prepare(f, second)
	if after.files[0].MtimeNS != members.files[0].MtimeNS || after.directoryTimes["Artist/Album"] != members.directoryTimes["Artist/Album"] {
		t.Fatal("失败事务改变时间")
	}
	var count int
	stampCheck(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM virtual_library_file_stamp").Scan(&count))
	if count != 2 {
		t.Fatal("非当前时间历史增长")
	}
	t.Log("V806_LIBRARY_MTIME_PASS same_size=true rapid=true restart=true pure_rename=true member_change=true rollback=true no_future=true")
}

func stampCheck(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

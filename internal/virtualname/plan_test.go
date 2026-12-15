package virtualname

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func namingEntry(r, d, t int64, album, edition, title string) Entry {
	return Entry{ReleaseID: r, DiscID: d, TrackID: t, Values: Values{
		"album_artist.name": "Artist", "album.title": album, "release.title": album,
		"release.edition": edition, "disc.number": int64(1), "disc.is_multi": false,
		"track.number": int64(1), "track.title": title, "track.is_hidden": false,
	}}
}

func TestPlanPathsSparseAndPublished(t *testing.T) {
	r, _ := Preset("simple")
	a := namingEntry(20, 21, 22, "Album", "First", "Song")
	b := namingEntry(10, 11, 12, "Album", "Second", "Song")
	only, err := PlanPaths(r, []Entry{a}, nil, nil)
	if err != nil || len(only.Reservations) != 0 || len(only.Files) != 1 || only.Files[0].Path != "Artist/Album/01 - Song.flac" {
		t.Fatal(only, err)
	}
	full, err := PlanPaths(r, []Entry{b, a}, nil, only.Assignments)
	if err != nil || len(full.Reservations) != 2 || len(full.Files) != 2 || full.Files[0].Path != "Artist/Album [Second]/01 - Song.flac" || full.Files[1].Path != only.Files[0].Path {
		t.Fatal(full, err)
	}
	// 筛掉原基础占位者仍保持后加入的消歧名称。
	filtered, err := PlanPaths(r, []Entry{b}, full.Reservations, nil)
	if err != nil || len(filtered.Reservations) != 2 || !reflect.DeepEqual(filtered.Files, full.Files[:1]) {
		t.Fatal(filtered, err)
	}
	again, err := PlanPaths(r, []Entry{a, b}, filtered.Reservations, nil)
	if err != nil || !reflect.DeepEqual(again.Files, full.Files) {
		t.Fatal(again, err)
	}
}

func TestPlanPathsFlatHiddenAndConflicts(t *testing.T) {
	r, _ := Preset("flat")
	a := namingEntry(1, 2, 3, "Album", "", "Song")
	b := namingEntry(1, 4, 5, "Album", "", "Song")
	b.Values["disc.number"] = int64(2)
	a.Values["disc.is_multi"], b.Values["disc.is_multi"] = true, true
	h := namingEntry(1, 2, 0, "Album", "", "unused")
	h.HiddenID = 99
	h.Values["disc.is_multi"], h.Values["track.is_hidden"] = true, true
	p, err := PlanPaths(r, []Entry{h, b, a}, nil, nil)
	if err != nil || len(p.Reservations) != 0 || len(p.Files) != 3 {
		t.Fatal(p, err)
	}
	if p.Files[0].HiddenID != 99 || p.Files[0].Path != "Artist/Album/00 - HTOA.flac" {
		t.Fatal("00规则错误", p.Files)
	}
	r.TrackTemplate = "{track.title}"
	p, err = PlanPaths(r, []Entry{b, a}, nil, nil)
	if err != nil || len(p.Reservations) != 2 || p.Files[0].Path == p.Files[1].Path {
		t.Fatal(p, err)
	}
	// 真实祖先冲突必须阻止发布，不能用错误路径掩盖。
	r.ReleaseTemplate = "{release.title}"
	a.Values["release.title"], b.Values["release.title"] = "A", "A"
	b.ReleaseID = 9
	// 字段斜杠不变成路径；这里通过字面模板中的可选目录构造祖先冲突。
	r.ReleaseTemplate = "{release.title}/{?release.edition}{release.edition}{/}"
	b.Values["release.edition"] = "B"
	if _, err := PlanPaths(r, []Entry{a, b}, nil, nil); err == nil {
		t.Fatal("接受独立发行祖先混合")
	}
}

func TestDynamicReleaseAncestorConflictDiagnostic(t *testing.T) {
	r, _ := Preset("simple")
	r.ReleaseTemplate = "{release.title}/{?release.edition}{release.edition}{/}"
	entries := []Entry{
		namingEntry(1, 1, 1, "A", "", "Song"),
		namingEntry(2, 2, 2, "A-foo", "", "Song"),
		namingEntry(3, 3, 3, "A", "B", "Song"),
	}
	for _, entry := range entries {
		p, err := PlanPaths(r, []Entry{entry}, nil, nil)
		if err != nil || len(p.Files) != 1 {
			t.Fatal("单独发行应合法", p, err)
		}
	}
	p, err := PlanPaths(r, entries, nil, nil)
	var rule *RuleError
	if !errors.As(err, &rule) || rule.Field != "release_template" ||
		!strings.Contains(rule.Error(), "独立发行目录相互嵌套或混合") ||
		!strings.Contains(rule.Error(), "A / A/B") || len(p.Files) != 0 {
		t.Fatal("全局冲突必须拒绝并定位命名字段", p, err)
	}
	r.ReleaseTemplate = "{release.title}{?release.edition} [{release.edition}]{/}"
	p, err = PlanPaths(r, entries, nil, nil)
	if err != nil || len(p.Files) != 3 {
		t.Fatal("修正表达式后应恢复完整计划", p, err)
	}
	t.Log("A080_01_PATH_DIAGNOSTIC_PASS ancestor_rejected=true field=true relative_paths=true controls=true recovery=true")
}

func TestPlanPathsLargeNoOrdinaryReservations(t *testing.T) {
	if testing.Short() {
		t.Skip("完整范围十万逻辑命名")
	}
	r, _ := Preset("simple")
	entries := make([]Entry, 0, 100000)
	for i := int64(1); i <= 100000; i++ {
		release := (i-1)/10 + 1
		e := namingEntry(release, release, i, fmt.Sprintf("Album %05d", release), "", fmt.Sprintf("Song %d", i))
		e.Values["track.number"] = (i-1)%10 + 1
		entries = append(entries, e)
	}
	p, err := PlanPaths(r, entries, nil, nil)
	if err != nil || len(p.Files) != len(entries) || len(p.Reservations) != 0 {
		t.Fatal("逻辑命名规模失败", len(p.Files), len(p.Reservations), err)
	}
	t.Log("V801_NAMING_PATH_PLAN_PASS files=100000 sparse=0 audio_io=0")
}

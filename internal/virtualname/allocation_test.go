package virtualname

import (
	"fmt"
	"reflect"
	"testing"
)

func TestSparseAllocation(t *testing.T) {
	a := Candidate{Base: r(2, "Artist/Album"), Suffixes: []string{" [2020]"}}
	b := Candidate{Base: r(1, "Artist/Album"), Suffixes: []string{" [2021]"}}
	only, e := AllocateLayer(ReleaseDirectory, []Candidate{a}, nil, nil, nil)
	if e != nil || len(only.Reservations) != 0 {
		t.Fatalf("普通对象不应持久分配：%v %v", only, e)
	}
	p := []Reservation{{a.Base, only.Claims[0]}}
	both, e := AllocateLayer(ReleaseDirectory, []Candidate{b, a}, nil, p, nil)
	if e != nil {
		t.Fatal(e)
	}
	if len(both.Reservations) != 2 || both.Claims[0].Path != "Artist/Album [2021]" || both.Claims[1].Path != "Artist/Album" {
		t.Fatalf("现有占位或稀疏记录错误：%+v", both)
	}
	filtered, e := AllocateLayer(ReleaseDirectory, []Candidate{b}, both.Reservations, nil, nil)
	if e != nil || filtered.Claims[0] != both.Claims[0] || !reflect.DeepEqual(filtered.Reservations, both.Reservations) {
		t.Fatalf("筛选重启丢失占位：%+v %v", filtered, e)
	}
	b.Base.Path = "Artist/New"
	changed, e := AllocateLayer(ReleaseDirectory, []Candidate{a, b}, filtered.Reservations, nil, nil)
	if e != nil || len(changed.Reservations) != 1 || changed.Claims[0].Path != "Artist/New" {
		t.Fatalf("基础路径改变未清理：%+v %v", changed, e)
	}
}
func TestSparseTrackAllocation(t *testing.T) {
	parent := r(1, "Album")
	a := Candidate{Base: f(1, 1, 1, "Album/Name.flac")}
	b := Candidate{Base: f(1, 1, 2, "Album/Name.flac"), Suffixes: []string{" [02]"}}
	c := Candidate{Base: f(1, 1, 3, "Album/Name [02].flac")}
	got, e := AllocateLayer(AudioFile, []Candidate{a, b, c}, nil, nil, []Claim{parent})
	if e != nil {
		t.Fatal(e)
	}
	if len(got.Reservations) != 3 || got.Claims[0].Path == got.Claims[1].Path || got.Claims[1].Path == got.Claims[2].Path {
		t.Fatalf("二次碰撞未稳定消歧：%+v", got)
	}
	if _, e = AllocateLayer(ReleaseDirectory, []Candidate{{Base: r(1, "A")}, {Base: r(2, "A-foo")}, {Base: r(3, "A/B")}}, nil, nil, nil); e == nil {
		t.Fatal("非相邻祖先冲突被接受")
	}
	if _, e = AllocateLayer(AudioFile, []Candidate{{Base: f(2, 1, 1, "Album/Name.flac")}}, nil, nil, []Claim{parent}); e == nil {
		t.Fatal("不同发行错误混合")
	}
}

// 仅逻辑路径的规模预检，不生成音频或管理库，不作为 V805 容量验收。
func TestHundredThousandLogicalPaths(t *testing.T) {
	if testing.Short() {
		t.Skip("逻辑容量预检")
	}
	candidates := make([]Candidate, 100000)
	parents := make([]Claim, 1000)
	for i := range parents {
		parents[i] = r(int64(i+1), fmt.Sprintf("Artist/Album %04d", i))
	}
	for i := range candidates {
		release := i / 100
		id := int64(i + 1)
		candidates[i] = Candidate{Base: f(int64(release+1), int64(release+1), id, fmt.Sprintf("%s/%03d - Track.flac", parents[release].Path, i%100+1))}
	}
	out, e := AllocateLayer(AudioFile, candidates, nil, nil, parents)
	if e != nil || len(out.Claims) != 100000 || len(out.Reservations) != 0 {
		t.Fatalf("逻辑路径规模失败：claims=%d sparse=%d err=%v", len(out.Claims), len(out.Reservations), e)
	}
	t.Log("LOGICAL_PATH_PRECHECK_PASS paths=100000 sparse=0 physical_audio_created=0")
}

package virtualname

import (
	"reflect"
	"strings"
	"testing"
)

var registry = Registry{"release.title": {Release, Text}, "release.year": {Release, Integer}, "release.edition": {Release, Text}, "disc.number": {Disc, Integer}, "disc.is_multi": {Disc, Boolean}, "track.title": {Track, Text}, "track.number": {Track, Integer}, "track.is_hidden": {Track, Boolean}}

func TestTemplateRender(t *testing.T) {
	tests := []struct {
		src    string
		scope  Scope
		values Values
		want   []string
	}{
		{`{track.number:02}`, Track, Values{"track.number": int64(103)}, []string{"103"}},
		{`{track.number:02}`, Track, Values{"track.number": int64(1)}, []string{"01"}},
		{`{track.number:02|"无"}`, Track, nil, []string{"无"}},
		{`{track.number|"未知"}`, Track, Values{"track.number": int64(0)}, []string{"0"}},
		{`{?disc.is_multi}{disc.number:02}-{/}{track.title}`, Track, Values{"disc.is_multi": true, "disc.number": int64(2), "track.title": "序曲"}, []string{"02-序曲"}},
		{`{?disc.is_multi}多碟{/}{track.title}`, Track, Values{"disc.is_multi": false, "track.title": "A/B"}, []string{"A/B"}},
		{`{track.is_hidden|"未知"}`, Track, Values{"track.is_hidden": false}, []string{"false"}},
		{`{{字面}}`, Track, nil, []string{"{字面}"}},
		{`{?release.year}{release.year} - {/}{release.title}`, Release, Values{"release.title": "第二人生", "release.year": int64(2011)}, []string{"2011 - 第二人生"}},
		{`{?release.year}{release.year}{/}/{release.title}`, Release, Values{"release.title": "A/B"}, []string{"A/B"}},
		{`{track.title|"a}b\"c"}`, Track, nil, []string{`a}b"c`}},
		{`第 1.2 版 - {track.title}`, Track, Values{"track.title": "歌"}, []string{"第 1.2 版 - 歌"}},
	}
	for _, x := range tests {
		t.Run(x.src, func(t *testing.T) {
			p, err := Compile(registry, x.scope, x.src)
			if err != nil {
				t.Fatal(err)
			}
			got, err := p.Render(x.values)
			if err != nil || !reflect.DeepEqual(got, x.want) {
				t.Fatalf("got %v, %v; want %v", got, err, x.want)
			}
		})
	}
}
func TestTemplateRejectsStaticWithoutRows(t *testing.T) {
	release := []string{`{?release.year}{?release.edition}x{/}{/}`, `{?release.year=2011}x{/}`, `{?release.year!=2011}x{/}`, `{?release.year}x{else}y{/}`, `{?!release.year}x{/}`, `{release.title:upper}`, `{release.title:lower}`, `{release_audio.quality}`, `{release.medium}`, `{track.title}`, `{release.unknown}`, `{release.title:02}`, `{?release.year}x`, `{else}`, `{/}`, `/abc`, `../abc`, `A//B`, `C:/A`, `A\B`, `{?release.year}a/b{/}`, strings.Repeat("x", 4097), strings.Repeat("a/", 16) + "a", `{release.title|".."}`, `{release.title|"C:"}`, `{release.title|null}`, `{release.title|"x"junk}`, strings.Repeat("{release.title}", 257)}
	track := []string{`{track.title}.flac`, `{track.title}{?release.year}.flac{/}`, `{track.title}.f{?release.year}lac{/}`, `{track.title}{?release.year}.FLAC{/} . `, `{track.title|"unknown.FLAC"}`, `{track.title}.mp3`, `{track.title}.fl{release.edition|"ac"}`, `{track.title}/x`, `{track.number:07}`, `{track.title:02}`}
	for scope, arr := range map[Scope][]string{Release: release, Track: track} {
		for _, s := range arr {
			t.Run(s, func(t *testing.T) {
				if _, err := Compile(registry, scope, s); err == nil {
					t.Fatal("非法模板被接受")
				}
			})
		}
	}
}
func TestTemplateDynamicFailure(t *testing.T) {
	p, err := Compile(registry, Track, `{track.title}`)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []any{"测试.flac", "X.MP3 . ", "..", "", int64(12), nil} {
		if _, err := p.Render(Values{"track.title": v}); err == nil {
			t.Fatalf("非法动态值被接受：%v", v)
		}
	}
}
func TestTemplateBoundedBranches(t *testing.T) {
	p, err := Compile(registry, Track, strings.Repeat(`{?release.year}x{/}`, 100)+`{track.title}`)
	if err != nil {
		t.Fatal(err)
	}
	got, err := p.Render(Values{"track.title": "A"})
	if err != nil || !reflect.DeepEqual(got, []string{"A"}) {
		t.Fatalf("%v %v", got, err)
	}
}

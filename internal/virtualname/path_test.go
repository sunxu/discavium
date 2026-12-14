package virtualname

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestPortableComponent(t *testing.T) {
	cases := []struct {
		raw, suffix string
		file        bool
		want        string
	}{
		{"CON .txt", "", false, "_CON .txt"}, {"COM¹.txt", "", false, "_COM¹.txt"}, {"LPT²", "", true, "_LPT².flac"}, {"Cafe\u0301", "", false, "Café"}, {"A/B:C\\D", "", true, "A_B_C_D.flac"}, {"  名称. ", " [01-02]", true, "名称 [01-02].flac"}, {"a\x00b\u0085c", "", false, "a_b_c"},
	}
	for _, x := range cases {
		t.Run(x.raw, func(t *testing.T) {
			s, e := Component(x.raw, x.suffix, x.file)
			if e != nil || s != x.want {
				t.Fatalf("%q %v want %q", s, e, x.want)
			}
		})
	}
	for _, s := range []string{"..", " ", "曲目.FLAC . ", strings.Repeat("x", 110) + ".flac-tail"} {
		if _, e := Component(s, "", true); e == nil {
			t.Fatalf("非法组件被接受：%q", s)
		}
	}
	s, e := Component(strings.Repeat("长", 100), " [suffix]", true)
	if e != nil || !utf8.ValidString(s) || len(s) > 120 || !strings.HasSuffix(s, " [suffix].flac") {
		t.Fatalf("裁剪错误：%q %v", s, e)
	}
	if CompareKey("Cafe\u0301") != CompareKey("CAFÉ") || CompareKey("Straße") != CompareKey("STRASSE") {
		t.Fatal("规范化或完整 case folding 错误")
	}
}
func r(id int64, p string) Claim { return Claim{Kind: ReleaseDirectory, ReleaseID: id, Path: p} }
func d(id, disc int64, p string) Claim {
	return Claim{Kind: DiscDirectory, ReleaseID: id, DiscID: disc, Path: p}
}
func f(id, disc, track int64, p string) Claim {
	return Claim{Kind: AudioFile, ReleaseID: id, DiscID: disc, TrackID: track, Path: p}
}
func TestGlobalClaims(t *testing.T) {
	bad := [][]Claim{
		{r(1, "A"), r(2, "A-foo"), r(3, "A/B")},
		{r(1, "A"), r(2, "a/b")},
		{r(1, "Café"), r(2, "CAFÉ/B")},
		{r(1, "Café"), r(2, "CAFÉ")},
		{f(1, 1, 1, "A.flac"), r(2, "a.FLAC")},
		{f(1, 1, 1, "A.flac"), r(2, "A.flac-foo"), r(3, "a.FLAC/B")},
		{f(1, 1, 1, "A.flac"), f(2, 2, 2, "A.flac-foo.flac"), f(3, 3, 3, "A.flac/B.flac")},
		{f(1, 1, 1, "Café.flac"), f(2, 2, 2, "CAFÉ.flac")},
		{r(1, "A"), d(1, 1, "A/Disc"), r(2, "a/disc")},
		{r(1, "A"), f(2, 1, 1, "a/track.flac")},
		{r(1, "A"), r(1, "B")},
		{r(1, "Artists/A"), r(2, "artists/B")},
		{r(1, "Album"), f(1, 1, 1, "album/Track.flac")},
		{f(1, 1, 1, "A/01.flac"), f(2, 2, 1, "B/01.flac")},
		{f(1, 1, 1, "A/01.flac"), f(2, 1, 2, "B/02.flac")},
		{r(1, "A/../B")}, {r(1, "A//B")}, {r(1, "/A")}, {r(1, "NUL.txt")}, {r(1, "Cafe\u0301")},
		{f(1, 1, 1, "A.flac.flac")}, {f(1, 1, 1, "A.mp3")},
		{r(1, strings.Repeat("x", 121))}, {r(1, strings.Repeat(strings.Repeat("x", 100)+"/", 5)+"enddddddddddd")},
	}
	for i, claims := range bad {
		if e := ValidateClaims(claims); e == nil {
			t.Fatalf("冲突 %d 被接受：%v", i, claims)
		}
	}
	good := []Claim{r(1, "Artists/A"), r(2, "Artists/B"), d(1, 1, "Artists/A/Disc 01"), f(1, 1, 1, "Artists/A/Disc 01/01.flac"), f(2, 2, 2, "Artists/B/01.flac"), {Kind: AudioFile, ReleaseID: 1, DiscID: 1, HiddenID: 1, Path: "Artists/A/Disc 01/00.flac"}}
	if e := ValidateClaims(good); e != nil {
		t.Fatal(e)
	}
	if e := ValidateClaims(append(good, good[0])); e != nil {
		t.Fatal("相同占位重复合并失败", e)
	}
}

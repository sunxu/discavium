package cue

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

const multiCue = `FILE "A.flac" WAVE
TRACK 01 AUDIO
INDEX 01 00:00:00
TRACK 02 AUDIO
INDEX 00 00:02:00
FILE "B.flac" WAVE
INDEX 01 00:00:00
INDEX 02 00:00:01
TRACK 03 AUDIO
INDEX 00 00:01:00
INDEX 01 00:02:00
`

func TestGapModes(t *testing.T) {
	sources := []Source{{"A.flac", 132317, 44100, 16, 2}, {"B.flac", 132319, 44100, 16, 2}}
	wants := [][]Track{
		{{1, []Span{{0, 0, 132317}}, 132317}, {2, []Span{{1, 0, 88200}}, 88200}, {3, []Span{{1, 88200, 132319}}, 44119}},
		{{1, []Span{{0, 0, 88200}}, 88200}, {2, []Span{{0, 88200, 132317}, {1, 0, 44100}}, 88217}, {3, []Span{{1, 44100, 132319}}, 88219}},
		{{1, []Span{{0, 0, 88200}}, 88200}, {2, []Span{{1, 0, 44100}}, 44100}, {3, []Span{{1, 88200, 132319}}, 44119}},
	}
	for m, want := range wants {
		p, err := BuildPlan(multiCue, sources, GapMode(m), false)
		if err != nil || !reflect.DeepEqual(p.Tracks, want) {
			t.Fatalf("模式 %d：%+v，错误 %v，预期 %+v", m, p.Tracks, err, want)
		}
		if !reflect.DeepEqual(p.Indexes[1], []Index{{0, 0, 88200, 88200, false}, {1, 1, 0, 132317, false}, {2, 1, 588, 132905, false}}) {
			t.Fatalf("索引证据不符：%+v", p.Indexes)
		}
	}
	t.Log("CUE_GAP_MODES_PASS modes=3 multi_file=true index02=true")
}

func TestHTOAThreshold(t *testing.T) {
	for _, rate := range []int{44100, 48000, 88200, 96000, 176400, 192000} {
		for _, c := range []struct {
			time   string
			frames int64
			show   bool
			count  int
		}{
			{"00:04:74", 374, false, 1}, {"00:05:00", 375, false, 1}, {"00:05:01", 376, false, 2}, {"00:00:01", 1, true, 2},
		} {
			s := []Source{{"A.flac", int64(rate*8 + 7), rate, 24, 2}}
			data := fmt.Sprintf("FILE \"A.flac\" WAVE\nTRACK 01 AUDIO\nINDEX 00 00:00:00\nINDEX 01 %s\n", c.time)
			p, err := BuildPlan(data, s, AppendGap, c.show)
			if err != nil || len(p.Tracks) != c.count || len(p.Hidden) != 1 || p.Hidden[0].End != c.frames*int64(rate/75) || p.Tracks[len(p.Tracks)-1].Spans[0].End != s[0].Samples {
				t.Fatal(rate, c, p, err)
			}
		}
	}
	t.Log("CUE_HTOA_PASS cases=24 rates=6")
}

func TestDeclaredGap(t *testing.T) {
	s := []Source{{"A.flac", 44117, 44100, 16, 2}, {"B.flac", 88219, 44100, 16, 2}}
	data := "FILE \"A.flac\" WAVE\nTRACK 01 AUDIO\nINDEX 01 00:00:00\nFILE \"B.flac\" WAVE\nTRACK 02 AUDIO\nPREGAP 00:02:00\nINDEX 01 00:00:00\n"
	wants := [][]Track{
		{{1, []Span{{0, 0, 44117}, {-1, 0, 88200}}, 132317}, {2, []Span{{1, 0, 88219}}, 88219}},
		{{1, []Span{{0, 0, 44117}}, 44117}, {2, []Span{{-1, 0, 88200}, {1, 0, 88219}}, 176419}},
		{{1, []Span{{0, 0, 44117}}, 44117}, {2, []Span{{1, 0, 88219}}, 88219}},
	}
	for m, want := range wants {
		p, err := BuildPlan(data, s, GapMode(m), false)
		if err != nil || !reflect.DeepEqual(p.Tracks, want) || !p.Indexes[1][0].Declared || p.Indexes[1][0].Source != -1 {
			t.Fatal(m, p, err)
		}
	}
	p, err := BuildPlan("FILE \"A.flac\" WAVE\nTRACK 01 AUDIO\nPREGAP 00:06:00\nINDEX 01 00:00:00\n", s[:1], AppendGap, false)
	if err != nil || len(p.Tracks) != 1 || len(p.Hidden) != 1 || p.Hidden[0].Source != -1 {
		t.Fatal(p, err)
	}
	t.Log("CUE_DECLARED_GAP_PASS cases=4")
}

func TestSingleFileAndSeparateHTOA(t *testing.T) {
	s := []Source{{"A.flac", 44100*8 + 1, 44100, 16, 2}}
	p, err := BuildPlan("\ufeffFILE \"A.flac\" WAVE\r\nTRACK 01 AUDIO\r\nINDEX 01 00:00:00\r\nTRACK 02 AUDIO\r\nINDEX 00 00:03:00\r\nINDEX 01 00:04:00\r\n", s, AppendGap, false)
	if err != nil || !reflect.DeepEqual(p.Tracks, []Track{{1, []Span{{0, 0, 176400}}, 176400}, {2, []Span{{0, 176400, 352801}}, 176401}}) {
		t.Fatal(p, err)
	}
	s = []Source{{"A.flac", 264601, 44100, 16, 2}, {"B.flac", 44103, 44100, 16, 2}}
	p, err = BuildPlan("FILE \"A.flac\" WAVE\nTRACK 01 AUDIO\nINDEX 00 00:00:00\nFILE \"B.flac\" WAVE\nINDEX 01 00:00:00\nINDEX 02 00:00:01\n", s, AppendGap, false)
	if err != nil || !reflect.DeepEqual(p.Tracks, []Track{{0, []Span{{0, 0, 264601}}, 264601}, {1, []Span{{1, 0, 44103}}, 44103}}) {
		t.Fatal(p, err)
	}
	t.Log("CUE_SINGLE_AND_HTOA_PASS cases=2")
}

func TestRejectInvalidCue(t *testing.T) {
	s := []Source{{"A.flac", 132317, 44100, 16, 2}, {"B.flac", 132319, 44100, 16, 2}}
	bad := []string{
		strings.Replace(multiCue, "A.flac", "../other.flac", 1),
		strings.Replace(multiCue, "B.flac", "A.flac", 1),
		strings.Replace(multiCue, "INDEX 01 00:00:00", "INDEX 01 00:00:01", 1),
		strings.Replace(multiCue, "INDEX 00 00:02:00", "INDEX 00 00:03:01", 1),
		strings.Replace(multiCue, "INDEX 02 00:00:01", "INDEX 03 00:00:01", 1),
		strings.Replace(multiCue, "INDEX 02 00:00:01", "INDEX 02 00:02:75", 1),
		strings.Replace(multiCue, "TRACK 03 AUDIO", "TRACK 03 MODE1/2352", 1),
		multiCue + "POSTGAP 00:01:00\n",
		multiCue + "TRACK 04 AUDIO\n",
		multiCue + "FILE \"A.flac\" WAVE\n",
		strings.Replace(multiCue, "INDEX 00 00:02:00", "PREGAP 00:02:00", 1),
		strings.Replace(multiCue, "INDEX 01 00:02:00", "INDEX 01 00:00:00", 1),
		strings.Replace(multiCue, "INDEX 02 00:00:01", "INDEX +2 00:00:01", 1),
		strings.Repeat("X", maxBytes+1),
		multiCue + "\x00",
		multiCue + "\xff",
	}
	for i, data := range bad {
		p, err := BuildPlan(data, s, AppendGap, false)
		if err == nil || !reflect.DeepEqual(p, Plan{}) {
			t.Fatalf("接受无效样本 %d：%+v，错误 %v", i, p, err)
		}
	}
	for _, name := range []string{"../A.flac", "/A.flac", "C:\\A.flac", "sub/../A.flac", "\\\\server\\A.flac", "sub//A.flac"} {
		c := append([]Source(nil), s...)
		c[0].Name = name
		if _, err := BuildPlan(strings.Replace(multiCue, "A.flac", name, 1), c, AppendGap, false); err == nil {
			t.Fatal("接受不安全引用", name)
		}
	}
	for _, modify := range []func([]Source){
		func(s []Source) { s[1].Rate = 48000 },
		func(s []Source) { s[1].Bits = 24 },
		func(s []Source) { s[1].Channels = 1 },
		func(s []Source) { s[0].Samples = 0 },
		func(s []Source) { s[0].Samples = maxSamples - 1 },
	} {
		c := append([]Source(nil), s...)
		modify(c)
		if _, err := BuildPlan(multiCue, c, AppendGap, false); err == nil {
			t.Fatal("接受不支持的源")
		}
	}
	t.Log("CUE_REJECT_PASS cases=27")
}

func FuzzBuildPlan(f *testing.F) {
	f.Add(multiCue)
	f.Add("FILE \"A.flac\" WAVE\nTRACK 01 AUDIO\nPREGAP 00:01:00\nINDEX 01 00:00:00\n")
	f.Fuzz(func(t *testing.T, data string) {
		s := []Source{{"A.flac", 132317, 44100, 16, 2}, {"B.flac", 132319, 44100, 16, 2}}
		for m := AppendGap; m <= OmitGap; m++ {
			p, err := BuildPlan(data, s, m, false)
			if err != nil {
				if !reflect.DeepEqual(p, Plan{}) {
					t.Fatal("失败泄露部分计划")
				}
				continue
			}
			for _, tr := range p.Tracks {
				var n int64
				for _, sp := range tr.Spans {
					if sp.Start < 0 || sp.End <= sp.Start || sp.Source < -1 || sp.Source >= len(s) || sp.Source >= 0 && sp.End > s[sp.Source].Samples {
						t.Fatal(sp)
					}
					n += sp.End - sp.Start
				}
				if n != tr.Samples || n <= 0 {
					t.Fatal(tr)
				}
			}
		}
	})
}

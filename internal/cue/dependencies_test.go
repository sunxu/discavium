package cue

import (
	"reflect"
	"testing"
)

func TestPhysicalDependenciesFromRealPlan(t *testing.T) {
	text := "FILE \"A.flac\" WAVE\nTRACK 01 AUDIO\nINDEX 01 00:00:00\nFILE \"B.flac\" WAVE\nTRACK 02 AUDIO\nINDEX 00 00:00:00\nINDEX 01 00:00:01\n"
	sources := []Source{{"A.flac", 1764, 44100, 16, 2}, {"B.flac", 1764, 44100, 16, 2}}
	for _, tc := range []struct {
		mode GapMode
		want [][]int
	}{
		{AppendGap, [][]int{{0, 1}, {1}}}, {PrependGap, [][]int{{0}, {1}}}, {OmitGap, [][]int{{0}, {1}}},
	} {
		plan, err := BuildPlan(text, sources, tc.mode, false)
		if err != nil {
			t.Fatal(err)
		}
		if len(plan.Tracks) != len(tc.want) {
			t.Fatal(plan)
		}
		for i, tr := range plan.Tracks {
			deps, ok := PhysicalDependencies(tr, len(sources))
			if !ok || !reflect.DeepEqual(deps, tc.want[i]) {
				t.Fatal(tc.mode, i, deps, ok)
			}
		}
	}
}

func TestPhysicalDependenciesRejectInvalidEvidence(t *testing.T) {
	for _, tr := range []Track{
		{Number: 1, Samples: 1, Spans: []Span{{-1, 0, 1}}},
		{Number: 1, Samples: 1, Spans: []Span{{2, 0, 1}}},
		{Number: 1, Samples: 1, Spans: []Span{{-2, 0, 1}}},
		{Number: 1, Samples: 1, Spans: []Span{{0, 1, 1}}},
		{Number: 1, Samples: 2, Spans: []Span{{0, 0, 1}}},
		{Number: 1, Samples: 2, Spans: []Span{{0, 0, 1}, {-1, 1, 2}}},
	} {
		if _, ok := PhysicalDependencies(tr, 2); ok {
			t.Fatal("invalid spans accepted", tr)
		}
	}
	valid := Track{Number: 1, Samples: 4, Spans: []Span{{1, 0, 1}, {-1, 0, 1}, {0, 0, 1}, {1, 1, 2}}}
	if deps, ok := PhysicalDependencies(valid, 2); !ok || !reflect.DeepEqual(deps, []int{0, 1}) {
		t.Fatal(deps, ok)
	}
}

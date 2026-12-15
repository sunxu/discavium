package archive

import (
	"reflect"
	"testing"
)

func TestVirtualReleaseSelection(t *testing.T) {
	candidates := []VirtualReleaseCandidate{{2, 1, true, true}, {1, 1, true, false}, {3, 2, true, true}, {4, 2, true, true}, {5, 0, true, false}, {6, 0, true, true}, {7, 3, true, false}}
	tests := []struct {
		name, mode, unset string
		pref              map[int64]int64
		want              []int64
		issues            []VirtualReleasePreferenceIssue
	}{
		{"all ignores preference", "all", "unique_available", map[int64]int64{1: 1}, []int64{1, 2, 3, 4, 5, 6, 7}, []VirtualReleasePreferenceIssue{}},
		{"offline preferred remains", "preferred", "all", map[int64]int64{1: 1}, []int64{1, 3, 4, 5, 6, 7}, []VirtualReleasePreferenceIssue{}},
		{"out of scope all", "preferred", "all", map[int64]int64{1: 99}, []int64{1, 2, 3, 4, 5, 6, 7}, []VirtualReleasePreferenceIssue{{1, 99, false, []int64{1, 2}}}},
		{"unique and ambiguous", "preferred", "unique_available", map[int64]int64{1: 99}, []int64{2, 5, 6}, []VirtualReleasePreferenceIssue{{1, 99, false, []int64{1, 2}}, {2, 0, true, []int64{3, 4}}, {3, 0, true, []int64{7}}}},
		{"no fallback for offline", "preferred", "unique_available", map[int64]int64{1: 1, 2: 4, 3: 7}, []int64{1, 4, 5, 6, 7}, []VirtualReleasePreferenceIssue{}},
		{"empty range", "preferred", "unique_available", map[int64]int64{1: 1}, []int64{}, []VirtualReleasePreferenceIssue{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cs := candidates
			if tt.name == "empty range" {
				cs = nil
			}
			got, err := SelectVirtualReleaseScope(cs, tt.pref, tt.mode, tt.unset)
			if err != nil || !reflect.DeepEqual(got.ReleaseIDs, tt.want) || !reflect.DeepEqual(got.Issues, tt.issues) {
				t.Fatal(got, err)
			}
		})
	}
}

func TestVirtualReleaseSelectionRejectsInvalid(t *testing.T) {
	for _, tt := range []struct {
		cs          []VirtualReleaseCandidate
		pref        map[int64]int64
		mode, unset string
	}{
		{nil, nil, "bad", "all"},
		{nil, nil, "all", "bad"},
		{[]VirtualReleaseCandidate{{0, 1, true, true}}, nil, "all", "all"},
		{[]VirtualReleaseCandidate{{1, 1, true, true}, {1, 1, true, true}}, nil, "all", "all"},
		{[]VirtualReleaseCandidate{{1, 1, true, true}}, map[int64]int64{2: 1}, "preferred", "all"},
		{[]VirtualReleaseCandidate{{1, 1, false, false}}, nil, "preferred", "unique_available"},
		{[]VirtualReleaseCandidate{{1, 1, false, true}}, nil, "all", "all"},
	} {
		if _, err := SelectVirtualReleaseScope(tt.cs, tt.pref, tt.mode, tt.unset); err == nil {
			t.Fatal("接受无效候选", tt)
		}
	}
}

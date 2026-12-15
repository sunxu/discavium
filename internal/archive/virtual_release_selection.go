package archive

import (
	"fmt"
	"slices"
)

// VirtualReleaseCandidate 只接受已通过业务范围筛选的真实发行。
// AvailabilityKnown 区分未完成计算与实际没有可用音源。
type VirtualReleaseCandidate struct {
	ReleaseID         int64
	GroupID           int64
	AvailabilityKnown bool
	Available         bool
}

type VirtualReleasePreferenceIssue struct {
	GroupID              int64
	ExcludedPreferenceID int64
	NeedsChoice          bool
	CandidateIDs         []int64
}

type VirtualReleaseSelection struct {
	ReleaseIDs []int64
	Issues     []VirtualReleasePreferenceIssue
}

// SelectVirtualReleaseScope 只做选版，不执行最终可用性过滤，不写全局偏好。
// group_id=0 表示独立未归组发行；不依据标题推断组身份。
func SelectVirtualReleaseScope(candidates []VirtualReleaseCandidate, preferences map[int64]int64, mode, unset string) (VirtualReleaseSelection, error) {
	if (mode != "all" && mode != "preferred") || (unset != "all" && unset != "unique_available") {
		return VirtualReleaseSelection{}, fmt.Errorf("无效发行选择策略")
	}
	out := VirtualReleaseSelection{ReleaseIDs: []int64{}, Issues: []VirtualReleasePreferenceIssue{}}
	seen := make(map[int64]int64, len(candidates))
	groups := make(map[int64][]VirtualReleaseCandidate)
	for _, c := range candidates {
		if c.ReleaseID <= 0 || c.GroupID < 0 || (c.Available && !c.AvailabilityKnown) {
			return VirtualReleaseSelection{}, fmt.Errorf("无效候选发行")
		}
		if _, ok := seen[c.ReleaseID]; ok {
			return VirtualReleaseSelection{}, fmt.Errorf("重复候选发行")
		}
		seen[c.ReleaseID] = c.GroupID
		if mode == "all" || c.GroupID == 0 {
			out.ReleaseIDs = append(out.ReleaseIDs, c.ReleaseID)
			continue
		}
		groups[c.GroupID] = append(groups[c.GroupID], c)
	}
	if mode == "preferred" {
		for group, preference := range preferences {
			if group <= 0 || preference <= 0 {
				return VirtualReleaseSelection{}, fmt.Errorf("无效发行组偏好")
			}
			if actual, ok := seen[preference]; ok && actual != group {
				return VirtualReleaseSelection{}, fmt.Errorf("发行偏好归组冲突")
			}
		}
		for group, cs := range groups {
			pref := preferences[group]
			if pref != 0 && seen[pref] == group {
				out.ReleaseIDs = append(out.ReleaseIDs, pref)
				continue
			}
			issue := VirtualReleasePreferenceIssue{GroupID: group, ExcludedPreferenceID: pref}
			if unset == "all" {
				for _, c := range cs {
					out.ReleaseIDs = append(out.ReleaseIDs, c.ReleaseID)
				}
			} else {
				var count int
				var unique int64
				for _, c := range cs {
					if !c.AvailabilityKnown {
						return VirtualReleaseSelection{}, fmt.Errorf("发行可用性尚未计算")
					}
					if c.Available {
						count++
						unique = c.ReleaseID
					}
				}
				if count == 1 {
					out.ReleaseIDs = append(out.ReleaseIDs, unique)
				} else {
					issue.NeedsChoice = true
				}
			}
			if issue.NeedsChoice || issue.ExcludedPreferenceID != 0 {
				issue.CandidateIDs = make([]int64, 0, len(cs))
				for _, c := range cs {
					issue.CandidateIDs = append(issue.CandidateIDs, c.ReleaseID)
				}
				slices.Sort(issue.CandidateIDs)
				out.Issues = append(out.Issues, issue)
			}
		}
	}
	slices.Sort(out.ReleaseIDs)
	slices.SortFunc(out.Issues, func(a, b VirtualReleasePreferenceIssue) int {
		if a.GroupID < b.GroupID {
			return -1
		}
		if a.GroupID > b.GroupID {
			return 1
		}
		return 0
	})
	return out, nil
}

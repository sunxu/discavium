package archive

import "sort"

type VirtualLibraryImpactCounts struct {
	Added     int `json:"added"`
	Removed   int `json:"removed"`
	Renamed   int `json:"renamed"`
	Updated   int `json:"updated"`
	Unchanged int `json:"unchanged"`
}

type VirtualLibraryChange struct {
	CursorID       int64  `json:"cursor_id"`
	TrackID        int64  `json:"track_id,omitempty"`
	HiddenID       int64  `json:"hidden_id,omitempty"`
	Type           string `json:"type"`
	Before         string `json:"before,omitempty"`
	After          string `json:"after,omitempty"`
	ContentChanged bool   `json:"content_changed"`
}

type VirtualLibraryImpact struct {
	Counts  VirtualLibraryImpactCounts
	Changes []VirtualLibraryChange
}

// CompareVirtualLibraryOutput 只比较两个真实准备集合。正式轨与 HTOA 身份独立。
// 路径变化同时伴随依赖变化时仅计入 renamed，详情标明内容变化。
func CompareVirtualLibraryOutput(before, after []VirtualFile) (VirtualLibraryImpact, error) {
	var out VirtualLibraryImpact
	out.Changes = []VirtualLibraryChange{}
	index := func(files []VirtualFile) (map[[2]int64]VirtualFile, error) {
		result := make(map[[2]int64]VirtualFile, len(files))
		for _, f := range files {
			if f.TrackID <= 0 || f.HTOAConfirmationID < 0 || f.Path == "" || f.Dependency == "" || f.Size <= 0 {
				return nil, ErrReleaseConflict
			}
			id := outputIdentity(f)
			if _, exists := result[id]; exists {
				return nil, ErrReleaseConflict
			}
			result[id] = f
		}
		return result, nil
	}
	old, err := index(before)
	if err != nil {
		return out, err
	}
	next, err := index(after)
	if err != nil {
		return out, err
	}
	for id, a := range old {
		change := VirtualLibraryChange{TrackID: id[0], HiddenID: id[1], Before: a.Path}
		b, ok := next[id]
		if !ok {
			change.Type = "removed"
			out.Counts.Removed++
		} else {
			change.After = b.Path
			change.ContentChanged = a.Dependency != b.Dependency || a.Size != b.Size || a.HeaderSize != b.HeaderSize
			switch {
			case a.Path != b.Path:
				change.Type = "renamed"
				out.Counts.Renamed++
			case change.ContentChanged:
				change.Type = "updated"
				out.Counts.Updated++
			default:
				out.Counts.Unchanged++
				continue
			}
		}
		out.Changes = append(out.Changes, change)
	}
	for id, b := range next {
		if _, ok := old[id]; !ok {
			out.Counts.Added++
			out.Changes = append(out.Changes, VirtualLibraryChange{TrackID: id[0], HiddenID: id[1], Type: "added", After: b.Path})
		}
	}
	sort.Slice(out.Changes, func(i, j int) bool {
		a, b := out.Changes[i], out.Changes[j]
		if a.TrackID != b.TrackID {
			return a.TrackID < b.TrackID
		}
		return a.HiddenID < b.HiddenID
	})
	for i := range out.Changes {
		out.Changes[i].CursorID = int64(i + 1)
	}
	return out, nil
}

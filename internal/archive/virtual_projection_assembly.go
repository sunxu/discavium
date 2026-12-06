package archive

// assembleReleaseProjections 只组装完整冻结记录。调用者负责代际、现场和发布前校验。
// 使用既有发行版顺序、正式轨ID顺序、全局HTOA游标和快照最终化算法。
func (s *Store) assembleReleaseProjections(releaseIDs []int64, records map[int64][]projectionRecord, maxTracks int) (*VirtualSnapshot, error) {
	ids, err := normalizeVirtualReleases(releaseIDs, MaxVirtualSnapshotReleases)
	if err != nil {
		return nil, err
	}
	if maxTracks <= 0 || maxTracks > MaxVirtualSnapshotTracks || len(ids) != len(records) {
		return nil, ErrInvalidReleaseData
	}
	v := &VirtualSnapshot{
		store: s, releaseIDs: ids, maxTracks: maxTracks,
		states: make([]virtualSnapshotState, 0), files: make([]VirtualFile, 0),
		issues: make([]VirtualIssue, 0), entries: make(map[string]frozenVirtualTrack),
		resources: newVirtualResources(s.virtualConfig),
	}
	seen := make(map[int64]bool)
	var cursor int64
	for _, id := range ids {
		rows, ok := records[id]
		if !ok {
			return nil, ErrReleaseConflict
		}
		for i, r := range rows {
			if err := validateProjectionRecord(r); err != nil || seen[r.state.TrackID] || (i > 0 && rows[i-1].state.TrackID >= r.state.TrackID) {
				return nil, ErrReleaseConflict
			}
			seen[r.state.TrackID] = true
			cursor = max(cursor, r.state.TrackID)
			v.stats.Tracks++
			if v.stats.Tracks > maxTracks {
				return nil, ErrInvalidReleaseData
			}
		}
	}
	for _, id := range ids {
		for _, r := range records[id] {
			v.states = append(v.states, r.state)
			if r.issue != "" {
				v.issues = append(v.issues, VirtualIssue{TrackID: r.state.TrackID, Reason: r.issue})
				continue
			}
			for _, f := range []*frozenVirtualTrack{r.normal, r.hidden} {
				if f == nil {
					continue
				}
				entry := *f
				entry.file.CursorID = 0
				if f == r.hidden {
					if v.stats.Tracks >= maxTracks || cursor >= 1<<53-1 {
						return nil, ErrInvalidReleaseData
					}
					cursor++
					v.stats.Tracks++
					entry.file.CursorID = cursor
				}
				if _, exists := v.entries[entry.file.Path]; exists {
					return nil, ErrReleaseConflict
				}
				v.entries[entry.file.Path] = entry
				v.files = append(v.files, entry.file)
				v.stats.Reused++
			}
		}
	}
	if err := v.finalize(); err != nil {
		return nil, err
	}
	return v, nil
}

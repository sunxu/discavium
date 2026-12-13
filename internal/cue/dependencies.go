package cue

import "sort"

// PhysicalDependencies returns distinct source indexes from the actual output spans.
// Declared silence never implies a file dependency. Invalid spans fail closed.
func PhysicalDependencies(track Track, sourceCount int) ([]int, bool) {
	if sourceCount <= 0 || sourceCount > maxSources || track.Samples <= 0 || track.Samples >= maxSamples {
		return nil, false
	}
	seen := make(map[int]bool)
	var total int64
	for _, span := range track.Spans {
		if span.Start < 0 || span.End <= span.Start || span.End-span.Start >= maxSamples-total || span.Source < -1 || span.Source >= sourceCount || (span.Source == -1 && span.Start != 0) {
			return nil, false
		}
		total += span.End - span.Start
		if span.Source >= 0 {
			seen[span.Source] = true
		}
	}
	if len(seen) == 0 || total != track.Samples {
		return nil, false
	}
	deps := make([]int, 0, len(seen))
	for i := range seen {
		deps = append(deps, i)
	}
	sort.Ints(deps)
	return deps, true
}

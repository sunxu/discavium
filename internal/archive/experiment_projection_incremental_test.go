package archive

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/sunxu/discavium/internal/flac"
)

// 冻结命中只核查当前源，不重新生成标签、布局或完整业务计划。
// 仅实验入口，不替代旧发布前Validate。
func verifyProjectionSiteProbe(ctx context.Context, s *Store, resources *virtualResources, entry frozenVirtualTrack) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if entry.composite != nil {
		l, err := s.acquireComposite(ctx, resources, entry)
		if err != nil {
			return err
		}
		defer l.close()
		if !l.stable() {
			return ErrReleaseConflict
		}
		return s.checkCompositeCUE(entry.composite)
	}
	obs, err := s.openFixedObservation(entry.observation)
	if err != nil {
		return errVirtualSiteUnavailable
	}
	defer obs.close()
	if entry.cue != nil {
		m, err := flac.Parse(obs.file, obs.source.size)
		if err != nil {
			return ErrReleaseConflict
		}
		hash, err := metadataHash(m)
		if err != nil || hash != entry.metadataHash {
			return ErrReleaseConflict
		}
		if err := s.checkVirtualCUE(entry.cue); err != nil {
			return err
		}
		idx, drop, err := resources.acquireFrameIndex(ctx, obs)
		if err != nil {
			return err
		}
		defer drop()
		if !entry.cue.matchesIndex(idx) {
			return ErrReleaseConflict
		}
	}
	if !virtualObservationStable(obs) {
		return ErrReleaseConflict
	}
	return nil
}

func prepareProjectionIncrementalProbe(ctx context.Context, s *Store, releases []int64) (*VirtualSnapshot, int, error) {
	batch, err := s.loadReleaseProjections(ctx, releases)
	if err != nil {
		return nil, 0, err
	}
	records := make(map[int64][]projectionRecord, len(releases))
	resources := newVirtualResources(s.virtualConfig)
	recomputed := 0
	for _, id := range releases {
		item := batch[id]
		usable := item.hit && item.reusable
		if usable {
			for _, r := range item.records {
				for _, f := range []*frozenVirtualTrack{r.normal, r.hidden} {
					if f != nil {
						if err := verifyProjectionSiteProbe(ctx, s, resources, *f); err != nil {
							if virtualReason(err) == "" {
								return nil, 0, err
							}
							usable = false
							break
						}
					}
				}
				if !usable {
					break
				}
			}
		}
		if usable {
			records[id] = item.records
			continue
		}
		// 冷路径暂复用单发行完整准备，仅测局部增量正确性；
		// 大规模首次准备需后续批量化，不据此承诺性能。
		v, err := s.PrepareVirtualSnapshot(ctx, []int64{id})
		if err != nil {
			return nil, 0, err
		}
		rr, err := snapshotProjectionRecords(v)
		if err != nil {
			return nil, 0, err
		}
		if err := s.replaceReleaseProjection(ctx, id, item.generation, rr); err != nil {
			return nil, 0, err
		}
		records[id] = rr
		recomputed++
	}
	// 在同一只读事务核对全体代际；隔离实验仍保留旧Validate作真值。
	after, err := s.loadReleaseProjections(ctx, releases)
	if err != nil {
		return nil, 0, err
	}
	for _, id := range releases {
		if !after[id].hit || after[id].generation != batch[id].generation {
			return nil, 0, ErrReleaseConflict
		}
	}
	v, err := s.assembleReleaseProjections(releases, records, MaxVirtualSnapshotTracks)
	if err != nil {
		return nil, 0, err
	}
	if stats := resources.stats(); stats.ActiveHandles != 0 || stats.HeaderBytes != 0 || stats.IndexReservedBytes != 0 {
		return nil, 0, ErrReleaseConflict
	}
	return v, recomputed, nil
}

func checkProjectionIncrementalProbe(t *testing.T, s *Store, releases []int64, old *VirtualSnapshot) {
	t.Helper()
	ctx := t.Context()
	start := time.Now()
	v, rebuilt, err := prepareProjectionIncrementalProbe(ctx, s, releases)
	check(t, err)
	warm := time.Since(start)
	if rebuilt != 0 || v.ID() != old.ID() || !reflect.DeepEqual(v.Files(), old.Files()) {
		t.Fatal("暖投影不等价", rebuilt)
	}
	check(t, v.Validate(ctx))
	check(t, s.SetMetadataFields(ctx, "release", releases[0], MetadataFields{Genres: []string{"Incremental"}}))
	start = time.Now()
	v, rebuilt, err = prepareProjectionIncrementalProbe(ctx, s, releases)
	check(t, err)
	incremental := time.Since(start)
	if rebuilt != 1 {
		t.Fatal("非单发行重建", rebuilt)
	}
	oracle, err := s.PrepareVirtualSnapshot(ctx, releases)
	check(t, err)
	if v.ID() != oracle.ID() || !reflect.DeepEqual(v.Files(), oracle.Files()) || !reflect.DeepEqual(v.Issues(), oracle.Issues()) {
		t.Fatal("增量投影不等价")
	}
	check(t, v.Validate(ctx))
	t.Logf("PROJECTION_INCREMENTAL_PROBE_PASS releases=%d tracks=%d warm_ms=%.3f incremental_ms=%.3f warm_rebuilt=0 local_rebuilt=1 old_validate=true exact_id=true", len(releases), v.Stats().Tracks, float64(warm.Microseconds())/1000, float64(incremental.Microseconds())/1000)
}

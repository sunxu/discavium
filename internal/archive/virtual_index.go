package archive

import (
	"context"
	"errors"
	"sync"

	"github.com/sunxu/discavium/internal/flac"
)

// 只使用同一快照中已授权且固定的源观察；不按路径或标签猜测。
type virtualFrameIndexKey struct {
	source    verifySource
	algorithm int
}

func frameIndexKey(source verifySource) virtualFrameIndexKey {
	source.scan = 0 // 无变化的扫描号不是内容版本。
	return virtualFrameIndexKey{source, flac.FrameIndexAlgorithmVersion}
}

type cachedVirtualFrameIndex struct {
	index  *flac.FrameIndex
	change string
	ready  chan struct{}
	refs   int
	used   uint64
}

// 以下预算方法由持有 virtualResources.mu 的调用方使用。
// 不提高现有 HeaderMiB；图片预算与既有行为独立。
func (v *virtualResources) indexRoom() int64 {
	return v.maxHeaders - v.headerBytes - v.indexBytes - v.indexReserved
}
func (v *virtualResources) evictIdleIndex() bool {
	var oldest *cachedVirtualFrameIndex
	var key virtualFrameIndexKey
	for k, x := range v.indexes {
		if x.index != nil && x.refs == 0 && (oldest == nil || x.used < oldest.used) {
			oldest, key = x, k
		}
	}
	if oldest == nil {
		return false
	}
	delete(v.indexes, key)
	v.indexBytes -= oldest.index.RetainedBytes()
	return true
}

func (v *virtualResources) indexLease(x *cachedVirtualFrameIndex) func() {
	var once sync.Once
	return func() {
		once.Do(func() {
			v.mu.Lock()
			defer v.mu.Unlock()
			x.refs--
			v.tick++
			x.used = v.tick
		})
	}
}

// acquireFrameIndex 复用已有 builders 并发槽：调用方必须持有该槽，
// 同一版本并发构建共享一个结果，等待可取消且不占资源锁。
// 索引不持有文件句柄；每次命中仍需当前固定源观察，实际 ReadAt 继续校验完整帧。
func (v *virtualResources) acquireFrameIndex(ctx context.Context, observed *verifiedObservation) (*flac.FrameIndex, func(), error) {
	if observed == nil {
		return nil, nil, ErrVirtualSourceUnavailable
	}
	key := frameIndexKey(observed.source)
	for {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		if !virtualObservationStable(observed) {
			return nil, nil, ErrReleaseConflict
		}
		v.mu.Lock()
		if x := v.indexes[key]; x != nil {
			if x.index == nil {
				ready := x.ready
				v.mu.Unlock()
				select {
				case <-ready:
					continue
				case <-ctx.Done():
					return nil, nil, ctx.Err()
				}
			}
			if x.change != "" && frameChangeToken(observed.file) != x.change {
				v.mu.Unlock()
				return nil, nil, ErrReleaseConflict
			}
			x.refs++
			v.tick++
			x.used = v.tick
			release := v.indexLease(x)
			idx := x.index
			v.mu.Unlock()
			if err := ctx.Err(); err != nil {
				release()
				return nil, nil, err
			}
			if !virtualObservationStable(observed) {
				release()
				return nil, nil, ErrReleaseConflict
			}
			return idx, release, nil
		}
		v.mu.Unlock()

		// 只读 STREAMINFO 提示；预留后在资源锁之外执行逐帧构建。
		hint, err := flac.FrameIndexBudgetHint(observed.file, observed.source.size)
		if err != nil {
			return nil, nil, err
		}
		if !virtualObservationStable(observed) {
			return nil, nil, ErrReleaseConflict
		}
		v.mu.Lock()
		if v.indexes[key] != nil {
			v.mu.Unlock()
			continue
		}
		for (hint > v.indexRoom() || len(v.indexes) >= v.maxHandles) && v.evictIdleIndex() {
		}
		budget := min(hint, v.indexRoom())
		if budget <= 0 || len(v.indexes) >= v.maxHandles {
			v.mu.Unlock()
			return nil, nil, ErrVirtualResourceLimit
		}
		x := &cachedVirtualFrameIndex{ready: make(chan struct{})}
		v.indexes[key] = x
		v.indexReserved += budget
		v.work.FrameScanAttempts++
		v.mu.Unlock()
		change := frameChangeToken(observed.file)
		idx, err := flac.BuildFrameIndex(ctx, observed.file, observed.source.size, budget)
		if err == nil {
			err = ctx.Err()
		}
		if err == nil && (!virtualObservationStable(observed) || change != "" && frameChangeToken(observed.file) != change) {
			err = ErrReleaseConflict
		}
		v.mu.Lock()
		v.indexReserved -= budget
		if err != nil {
			delete(v.indexes, key)
			close(x.ready)
			v.mu.Unlock()
			if errors.Is(err, flac.ErrFrameIndexBudget) {
				err = ErrVirtualResourceLimit
			}
			return nil, nil, err
		}
		v.work.FrameIndexBuilds++
		x.index, x.refs, x.change = idx, 1, change
		v.tick++
		x.used = v.tick
		v.indexBytes += idx.RetainedBytes()
		release := v.indexLease(x)
		close(x.ready)
		v.mu.Unlock()
		return idx, release, nil
	}
}

// 已完整验证的索引才可提供观察值；不额外保留索引或无界来源集合。
func (v *virtualResources) frameChangeWitness(source verifySource) string {
	v.mu.Lock()
	defer v.mu.Unlock()
	if x := v.indexes[frameIndexKey(source)]; x != nil && x.index != nil {
		return x.change
	}
	return ""
}

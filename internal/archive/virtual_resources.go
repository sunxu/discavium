package archive

import (
	"context"
	"errors"
	"sync"

	"github.com/sunxu/discavium/internal/flac"
)

var ErrVirtualResourceLimit = errors.New("虚拟读取资源达到当前预算")

// 逻辑字节/句柄工程上限，非 RSS 或生产 SLA；打开构建并发也独立限制。
const (
	virtualImageBudget  = int64(64 << 20)
	virtualHeaderBudget = int64(64 << 20)
	virtualHandleBudget = 128
)

type VirtualResourceStats struct {
	ActiveHandles      int   `json:"active_handles"`
	HeaderBytes        int64 `json:"header_bytes"`
	ImageCount         int   `json:"image_count"`
	ImageBytes         int64 `json:"image_bytes"`
	IndexCount         int   `json:"index_count"`
	IndexBytes         int64 `json:"index_bytes"`
	IndexReservedBytes int64 `json:"index_reserved_bytes"`
}

// VirtualPreparationWork 记录真实计算入口，不把投影命中数冒充零重算。
// 计数不包含后续播放器 Open/ReadAt；不改变任何验证门槛。
type VirtualPreparationWork struct {
	FrameScanAttempts    int `json:"frame_scan_attempts"`
	FrameIndexBuilds     int `json:"frame_index_builds"`
	SampleViewBuilds     int `json:"sample_view_builds"`
	OrdinaryLayoutBuilds int `json:"ordinary_layout_builds"`
	FrozenSiteChecks     int `json:"frozen_site_checks"`
}

func (w *VirtualPreparationWork) add(other VirtualPreparationWork) {
	w.FrameScanAttempts += other.FrameScanAttempts
	w.FrameIndexBuilds += other.FrameIndexBuilds
	w.SampleViewBuilds += other.SampleViewBuilds
	w.OrdinaryLayoutBuilds += other.OrdinaryLayoutBuilds
	w.FrozenSiteChecks += other.FrozenSiteChecks
}

type cachedVirtualCover struct {
	image CoverImage
	body  *flac.PreparedCover
	refs  int
	used  uint64
}

type virtualResources struct {
	mu                        sync.Mutex
	work                      VirtualPreparationWork
	builders                  chan struct{}
	images                    map[int64]*cachedVirtualCover
	pcmWitnesses              map[verifySource]pcmContainerWitness
	indexes                   map[virtualFrameIndexKey]*cachedVirtualFrameIndex
	indexBytes, indexReserved int64
	imageBytes                int64
	headerBytes               int64
	active                    int
	activeSources             int
	tick                      uint64
	maxImages                 int64
	maxHeaders                int64
	maxHandles                int
}

func newVirtualResources(config VirtualConfig) *virtualResources {
	return &virtualResources{builders: make(chan struct{}, config.Builders), images: make(map[int64]*cachedVirtualCover), indexes: make(map[virtualFrameIndexKey]*cachedVirtualFrameIndex), maxImages: int64(config.ImageMiB) << 20, maxHeaders: int64(config.HeaderMiB) << 20, maxHandles: config.MaxHandles}
}

func (v *virtualResources) preparationWork() VirtualPreparationWork {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.work
}

func (v *virtualResources) stats() VirtualResourceStats {
	v.mu.Lock()
	defer v.mu.Unlock()
	return VirtualResourceStats{ActiveHandles: v.active, HeaderBytes: v.headerBytes, ImageCount: len(v.images), ImageBytes: v.imageBytes, IndexCount: len(v.indexes), IndexBytes: v.indexBytes, IndexReservedBytes: v.indexReserved}
}

func (v *virtualResources) evictIdle(need int64) bool {
	for need > v.maxImages-v.imageBytes {
		var oldest *cachedVirtualCover
		for _, image := range v.images {
			if image.refs == 0 && (oldest == nil || image.used < oldest.used) {
				oldest = image
			}
		}
		if oldest == nil {
			return false
		}
		delete(v.images, oldest.image.ID)
		v.imageBytes -= oldest.image.ByteLength
	}
	return true
}

// 共享图片只保存一份正文，活跃引用禁止逐出。小前缀/句柄按打开对象记账；
// 失败或 Close 释放预留，未打开音轨不生成完整头。
func (v *virtualResources) reserve(ctx context.Context, s *Store, entry frozenVirtualTrack) (*flac.PreparedCover, func(), error) {
	return v.reserveSources(ctx, s, entry, 1)
}

// 复合轨按实际持有的物理源数量预留，不扩大既有 MaxHandles。
// ActiveHandles 保持打开虚拟对象计数，物理源额度内部独立记账。
func (v *virtualResources) reserveSources(ctx context.Context, s *Store, entry frozenVirtualTrack, sources int) (*flac.PreparedCover, func(), error) {
	return v.reserveSourcesWithCover(ctx, entry, sources, s.loadVirtualCover)
}

func (v *virtualResources) reserveSourcesWithCover(ctx context.Context, entry frozenVirtualTrack, sources int, load func(context.Context, *CoverImage) (*flac.FrontCover, error)) (*flac.PreparedCover, func(), error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	header := entry.file.HeaderSize
	if entry.cover != nil {
		header -= entry.cover.ByteLength
	}
	if header < 0 || (header == 0 && !entry.file.isRaw()) || sources <= 0 || v.active >= v.maxHandles || sources > v.maxHandles-v.activeSources {
		return nil, nil, ErrVirtualResourceLimit
	}
	// 索引与布局共享原有头部预算；空闲索引可逐出，活跃引用不可。
	for header > v.indexRoom() && v.evictIdleIndex() {
	}
	if header > v.indexRoom() {
		return nil, nil, ErrVirtualResourceLimit
	}
	var image *cachedVirtualCover
	if img := entry.cover; img != nil {
		image = v.images[img.ID]
		if image != nil && image.image != *img {
			return nil, nil, ErrContentConflict
		}
		if image == nil {
			if img.ByteLength <= 0 || img.ByteLength > v.maxImages || !v.evictIdle(img.ByteLength) {
				return nil, nil, ErrVirtualResourceLimit
			}
			raw, err := load(ctx, img)
			if err != nil {
				return nil, nil, err
			}
			body, err := flac.PrepareCover(*raw)
			if err != nil {
				return nil, nil, err
			}
			image = &cachedVirtualCover{image: *img, body: body}
			v.images[img.ID] = image
			v.imageBytes += img.ByteLength
		}
		v.tick++
		image.used, image.refs = v.tick, image.refs+1
	}
	v.active++
	v.activeSources += sources
	v.headerBytes += header
	var once sync.Once
	release := func() {
		once.Do(func() {
			v.mu.Lock()
			defer v.mu.Unlock()
			v.active--
			v.activeSources -= sources
			v.headerBytes -= header
			if image != nil {
				image.refs--
				v.tick++
				image.used = v.tick
			}
		})
	}
	if image == nil {
		return nil, release, nil
	}
	return image.body, release, nil
}

package archive

import "errors"

// VirtualConfig 是单服务实例的启动配置；不动态改变已发布快照。
// 上限沿用已通过有限验收的工程预算，不表示生产吞吐或进程 RSS 上限。
type VirtualConfig struct {
	MaxHandles int    `json:"max_handles"`
	ImageMiB   int    `json:"image_mib"`
	HeaderMiB  int    `json:"header_mib"`
	Builders   int    `json:"builders"`
	Naming     string `json:"naming"`
}

func DefaultVirtualConfig() VirtualConfig {
	return VirtualConfig{MaxHandles: virtualHandleBudget, ImageMiB: int(virtualImageBudget >> 20), HeaderMiB: int(virtualHeaderBudget >> 20), Builders: 2, Naming: "number-title"}
}

func (c VirtualConfig) Validate() error {
	max := DefaultVirtualConfig()
	if c.MaxHandles < 1 || c.MaxHandles > max.MaxHandles ||
		c.ImageMiB < 1 || c.ImageMiB > max.ImageMiB ||
		c.HeaderMiB < 1 || c.HeaderMiB > max.HeaderMiB ||
		c.Builders < 1 || c.Builders > max.Builders ||
		(c.Naming != "number-title" && c.Naming != "title-only") {
		return errors.New("虚拟曲库启动配置无效：须在现有工程预算内，命名仅支持 number-title 或 title-only")
	}
	return nil
}

func (s *Store) VirtualConfig() VirtualConfig { return s.virtualConfig }

// 预览、挂载与刷新共享同一个准备槽；不建立无界后台等待队列。
var ErrVirtualPreparationBusy = errors.New("已有虚拟快照准备任务，请完成后重试")

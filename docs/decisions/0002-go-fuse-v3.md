# ADR 0002：Go-FUSE v3 与三平台无 CGO 挂载

- 状态：APPROVED
- 日期：2026-12-04
- 决策来源：八轮有限实验后提出最终技术组合，Owner 指示继续推进选型收口。
- 替代关系：仅替代 ADR 0001 的 cgofuse 选择，Go 语言决策及历史不变。

## 决策

采用 Go-FUSE v3，目标 CGO_ENABLED=0，Linux 原生 FUSE、macOS macFUSE FSKit、Windows WinFsp。无需自行维护内核驱动，不以降低 macOS 安全策略或使用传统 kext 为首版前提。运行依赖仍须安装及授权，无 CGO 不等于无外部运行依赖。读取引擎采用 io.ReaderAt 与有界区间映射，独立于挂载适配层。

统一重挂载发布遵循 [虚拟曲库 §9.4](../requirements/VIRTUAL_LIBRARY.md#94-快照缓存与附属资料)，不纳入文件级动态更新。不复制完整原始音频，不默认构建通用版本平台。

## 依据与取舍

- [后端对照](https://github.com/sunxu/discavium/actions/runs/47172050643)：固定 Go-FUSE v3 伪版本 v3.0.0-20261123082201-3bfb9cc9eb57，cgofuse v1.6.0。Linux 10 万文件，Go-FUSE stat 总耗时较低，但目录枚举较慢、RSS 峰值较高；实现和缓存不同，不归因为 CGO 或宣称全面性能胜出。
- [桌面冒烟](https://github.com/sunxu/discavium/actions/runs/47173187836)：Windows 两后端均通过；Go-FUSE macOS 本地基础挂载通过，托管 FSKit 批准阻塞、cgofuse macOS 未实挂。Go-FUSE 无 CGO 组合具有三平台基本证据。
- [FLAC 核心](https://github.com/sunxu/discavium/actions/runs/47178366885)、[资源测试](https://github.com/sunxu/discavium/actions/runs/47184424351)、[重挂载证据](https://github.com/sunxu/discavium/blob/11831f8f060402aace3674c62d25764283d25390/experiments/fuse-compare/README.md)：Linux/Windows CI 与 macOS Owner 实测共 318/318 项重挂载检查。动态发布失败历史保留，不宣称已修复平台缓存。
- 选型优先考虑统一核心、无 CGO 构建及实际可行性，不把早期 Go-FUSE v3 实验版本直接冻结为生产依赖。正式版本、供应链、许可证、平台安装、实际兼容性需在开发前核定。

## 剩余风险

macOS 本地证据未独立核验二进制。普通文件 gate、注入失败与同进程内存复用不覆盖目录、mmap、OS 隐藏句柄、并发编辑发布及真实挂载故障。保留 A-005/A-006/A-020/A-027/A-031 及其他原件保护和生产级验收。未通过不得以强制卸载规避。具体实现待设计，不授权 MVP 或正式业务开发。

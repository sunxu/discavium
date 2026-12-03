# 项目当前状态

更新日期：2026-12-04

## 1. 当前阶段

M0，完整产品业务需求基线 v1.0 已收口（36 项 APPROVED，D1–D203 已确认）。Owner 此前明确暂不推进 MVP；首版范围及实际验收参数尚未冻结，M0 不退出，不自动启动 M1 或业务代码开发。

## 2. 需求及决策状态

| 模块 | 已确认需求 | 详细文档 |
| --- | --- | --- |
| 总体原则 | R-001 至 R-012（12） | [总体需求](REQUIREMENTS.md)、[领域模型](DOMAIN_MODEL.md) |
| 原始档案 | R-101 至 R-105（5） | [扫描与导入](requirements/ARCHIVE_SCAN.md)，D144–D163 |
| 元数据 | R-201 至 R-204（4） | [识别](requirements/IDENTIFICATION.md)、[元数据](requirements/METADATA.md)、[元数据标准](requirements/METADATA_STANDARD.md)、[外部来源](requirements/EXTERNAL_SOURCES.md) |
| 发行版及收藏 | R-301 至 R-304（4） | [发行版](requirements/RELEASE.md)、[收藏](requirements/COLLECTION.md)、[音频关联](requirements/IDENTIFICATION.md) |
| 虚拟曲库 | R-401 至 R-408（8） | [虚拟曲库](requirements/VIRTUAL_LIBRARY.md) |
| 系统管理 | R-501 至 R-503（3） | [管理与运维](requirements/MANAGEMENT.md)，D184–D203 |

F01–F09 文档一致性整理见 [统一业务基线](BUSINESS_BASELINE.md)；验收场景与追踪见 [验收标准](ACCEPTANCE.md)。保留决策编号及 Git 历史，不将业务规则确认为实现方案。Owner 已确认仅对元数据、识别与证据、重复文档实施有限收敛；具体工程边界见 [技术架构 §6](ARCHITECTURE.md#6-有限收敛约束approved)，文档权威规则见 [统一业务基线 §1](BUSINESS_BASELINE.md#1-文档权威与不变量)。2026-12-04 Owner 确认三平台统一重挂载发布，权威规则见 [虚拟曲库 §9.4](requirements/VIRTUAL_LIBRARY.md#94-快照缓存与附属资料)；其他候选架构及路线不变。

## 3. 工程约束

Go + cgofuse；Web UI 管理、FUSE 只读访问；原件不可变、元数据独立、双核心按证据关联。独立分支、PR 审核合并，中文解释及注释、英文标识符与 Conventional Commits，机器契约兼容。见 [开发规范](../AGENTS.md)、[技术架构](ARCHITECTURE.md) 及 [ADR 0001](decisions/0001-go-and-cgofuse.md)。

## 4. 尚未冻结或验证

- 首版范围、优先级、实际格式及平台矩阵、验收样本、性能阈值及资源预算。
- 详细字段、基数、枚举、查询统计、存储身份、校验及证据依赖失效、PCM 规范、识别规则及算法、母带分析、映射、缓存与快照、整轨分轨和选源实现。
- SQLite、前端框架及 UI、部署安全、任务持久化、配置、备份恢复、外部提供商及授权核验。
- 有限技术实验已取得下述基础证据，但三平台安全重挂载、真实播放器及 BT 并行兼容性等尚未验收；验收仍为候选测试基线。
- 开源许可证待 Owner 确认；无业务代码、CI 或可发布构建。

### 有限技术实验记录（不等于产品验收）

- [后端对照](https://github.com/sunxu/discavium/actions/runs/47172050643)：Linux 10 万文件两后端真实挂载通过；三平台编译。[桌面冒烟](https://github.com/sunxu/discavium/actions/runs/47173187836)：Windows 两后端通过；macOS 托管 CI 因 FSKit 批准阻塞，Owner 本地 macOS 26.6.2 后续 Go-FUSE FSKit 基础挂载通过（Owner 提供输出，未独立核验二进制）。
- [FLAC 核心](https://github.com/sunxu/discavium/actions/runs/47178366885)：三平台核心单元测试及编译，Linux 两个样本实际挂载、压缩帧/PCM 及原件一致性通过。
- [版本诊断](https://github.com/sunxu/discavium/actions/runs/47181382202)：Linux 旧新快照通过，Windows 同路径属性缓存冲突；[旧句柄失效](https://github.com/sunxu/discavium/actions/runs/47183682937) Linux/Windows 四组通过，但 macOS Owner 本地增长/缩短均失败（FSKit NotifyEntry ENOSYS，旧句柄仍读取成功）。完整证据见 [实验归档](https://github.com/sunxu/discavium/blob/9c07ada458df27cd35336f12278e168722c669cc/experiments/fuse-compare/README.md)。动态发布从首版排除，不将候选通过视为原语义验收通过。
- [资源稳定性](https://github.com/sunxu/discavium/actions/runs/47184424351) CI 已成功，具体趋势尚待分析；SQLite 无 CGO 方案待验证。
- 下一项相关风险为三平台安全重挂载（含忙碌不破坏原会话、失败恢复）及缓存复用；待明确授权后仅开展有限实验。Go-FUSE v3 仍为候选，现有 ADR 0001 保持有效，未批准更换框架。统一重挂载是已批准的设计方向，非已验证实现。

## 5. 后续授权边界

本轮业务需求讨论收口。没有自动启动的下一项开发任务。首版裁剪、正式技术架构、开发任务书、M1 实验及代码开发均等待 Owner 明确指示。暂停不等于删除长期需求或终止项目；候选路线见 [开发路线](ROADMAP.md)。

## 6. 交接

新 Agent 先读 [AGENTS.md](../AGENTS.md)、本文件、[总体需求](REQUIREMENTS.md)、[统一业务基线](BUSINESS_BASELINE.md)，再按授权任务读取详细文档与验收。以远端 main 为基线；结果、验证及后续事项更新于本文件，提交 SHA 及历史由 PR/Git 留存。

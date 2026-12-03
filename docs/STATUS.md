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

F01–F09 文档一致性整理见 [统一业务基线](BUSINESS_BASELINE.md)；验收场景与追踪见 [验收标准](ACCEPTANCE.md)。保留决策编号及 Git 历史，不将业务规则确认为实现方案。Owner 已确认仅对元数据、识别与证据、重复文档实施有限收敛；具体工程边界见 [技术架构 §6](ARCHITECTURE.md#6-有限收敛约束approved)，文档权威规则见 [统一业务基线 §1](BUSINESS_BASELINE.md#1-文档权威与不变量)。其他候选架构及路线不变。

## 3. 工程约束

Go + cgofuse；Web UI 管理、FUSE 只读访问；原件不可变、元数据独立、双核心按证据关联。独立分支、PR 审核合并，中文解释及注释、英文标识符与 Conventional Commits，机器契约兼容。见 [开发规范](../AGENTS.md)、[技术架构](ARCHITECTURE.md) 及 [ADR 0001](decisions/0001-go-and-cgofuse.md)。

## 4. 尚未冻结或验证

- 首版范围、优先级、实际格式及平台矩阵、验收样本、性能阈值及资源预算。
- 详细字段、基数、枚举、查询统计、存储身份、校验及证据依赖失效、PCM 规范、识别规则及算法、母带分析、映射、缓存与快照、整轨分轨和选源实现。
- SQLite、前端框架及 UI、部署安全、任务持久化、配置、备份恢复、外部提供商及授权核验。
- 三平台真实挂载、FLAC 合成、播放器及 BT 并行兼容性均未实测；验收仍为候选测试基线。
- 开源许可证待 Owner 确认；无业务代码、CI 或可发布构建。

## 5. 后续授权边界

本轮业务需求讨论收口。没有自动启动的下一项开发任务。首版裁剪、正式技术架构、开发任务书、M1 实验及代码开发均等待 Owner 明确指示。暂停不等于删除长期需求或终止项目；候选路线见 [开发路线](ROADMAP.md)。

## 6. 交接

新 Agent 先读 [AGENTS.md](../AGENTS.md)、本文件、[总体需求](REQUIREMENTS.md)、[统一业务基线](BUSINESS_BASELINE.md)，再按授权任务读取详细文档与验收。以远端 main 为基线；结果、验证及后续事项更新于本文件，提交 SHA 及历史由 PR/Git 留存。

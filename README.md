# Discavium

Discavium 是面向无损音乐收藏与长期归档的管理系统。它将原始音乐档案、唱片发行版信息和可编辑元数据分开管理，并通过虚拟文件系统向现有播放器提供整理后的音乐文件。

## 项目目标

- 保留原始音频及附属档案，不因标签编辑、目录整理或播放而修改原件。
- 管理具体唱片发行版本、音轨、收藏及其来源。
- 将标签、图片等信息独立保存，按需生成标准音频文件，避免完整复制音频库。
- 面向 macOS、Linux 和 Windows，复用现有播放器及音乐服务。

## 技术选型与状态

已确认使用 Go 和 cgofuse。其他技术及功能边界以项目文档中的确认状态为准。

当前完整产品业务需求基线 v1.0 已收口（36 项需求、203 项业务决策），仍处于 M0；Owner 已决定暂不推进 MVP。尚未授权或开展业务代码开发，暂无可安装版本。

## 项目文档

| 文档 | 职责 |
| --- | --- |
| [开发规范](AGENTS.md) | 开发、提交、审核及语言规范 |
| [项目愿景](docs/VISION.md) | 定位、目标与边界 |
| [总体需求](docs/REQUIREMENTS.md) | 功能清单及确认状态 |
| [统一业务基线 v1.0](docs/BUSINESS_BASELINE.md) | 跨模块职责、格式能力、证据边界及审核收口 |
| [领域模型](docs/DOMAIN_MODEL.md) | 管理对象、已确认业务规则及候选关系 |
| [发行版管理需求](docs/requirements/RELEASE.md) | 发行身份、制造变体、数字发行、复杂介质及发行关系 |
| [收藏管理需求](docs/requirements/COLLECTION.md) | 实体副本、收藏历史、覆盖、目标与缺失分析 |
| [扫描与导入需求](docs/requirements/ARCHIVE_SCAN.md) | 原地扫描、档案登记、增量更新及校验规则 |
| [元数据管理需求](docs/requirements/METADATA.md) | 分层元数据、可扩展数据源、标签及图片管理 |
| [音乐元数据标准](docs/requirements/METADATA_STANDARD.md) | Work、字段、署名、多语言、分析及输出映射 |
| [外部数据源需求](docs/requirements/EXTERNAL_SOURCES.md) | 来源能力、身份映射、协作、缓存同步及授权 |
| [自动识别与音频关联需求](docs/requirements/IDENTIFICATION.md) | 分层识别、证据门槛、PCM 比较、复用及纠错 |
| [虚拟曲库需求](docs/requirements/VIRTUAL_LIBRARY.md) | 只读视图、格式能力、分轨、动态合成、导出及真实兼容性 |
| [管理与运维需求](docs/requirements/MANAGEMENT.md) | Web UI、任务、配置、安全及备份恢复 |
| [技术架构](docs/ARCHITECTURE.md) | 技术选型及实现方向 |
| [开发路线](docs/ROADMAP.md) | 阶段、依赖与进入条件 |
| [当前状态](docs/STATUS.md) | 已确认事项、待决问题及下一步 |
| [验收标准](docs/ACCEPTANCE.md) | 验证原则与候选验收项 |
| [决策记录](docs/decisions/0001-go-and-cgofuse.md) | Go 与 cgofuse 选型 |

项目采用独立分支开发，经 PR 审核及验证后合并至 main。开源许可证尚待 Owner 确认。

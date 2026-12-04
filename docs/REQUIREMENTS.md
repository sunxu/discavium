# 总体功能需求

## 1. 文档状态

产品业务需求基线 v1.0：36 项需求全部 APPROVED，203 项业务决策 D1–D203 已确认。详见 [统一业务基线](BUSINESS_BASELINE.md) 与 [验收追踪](ACCEPTANCE.md)。首版范围 V01–V09 已确认，统一见 [开发路线](ROADMAP.md#首版建设范围-v01v09approved)；本表保留完整长期需求，不是第一版开发授权。

- `APPROVED`：Owner 已明确确认。
- `DRAFT`：讨论形成的候选需求，待细化与确认。
- `DEFERRED`：经明确决定暂缓的需求。

状态与优先级分开；候选功能即使重要，也不能自动转为 APPROVED。未确认内容不得作为正式开发授权。

## 2. 已确认的约束

| ID | 需求 | 状态 |
| --- | --- | --- |
| R-001 | 管理操作不得修改原始音乐档案。 | APPROVED |
| R-002 | 原始音轨与新增标签、图片独立保存，通过 FUSE 提供组合后的文件。 | APPROVED |
| R-003 | 开发语言为 Go，文件系统框架为 Go-FUSE v3；见 [ADR 0002](decisions/0002-go-fuse-v3.md)。 | APPROVED |
| R-004 | 发行版与原始音乐档案为并列核心，独立登记和管理，按需建立或修正关联，不修改原件。详细原则见 [领域模型](DOMAIN_MODEL.md)。 | APPROVED |
| R-005 | 独立建模 ReleaseGroup、Release、Disc、ReleaseTrack、Recording 及 Archive、OriginalFile、AudioAsset；第一版不独立建立 Mastering 实体，但允许保存母带信息和证据。详细规则见 [领域模型](DOMAIN_MODEL.md)。 | APPROVED |
| R-006 | 原始档案按逻辑来源管理，不等同目录；不同来源原抓独立、文件身份与物理位置分离、备份不重复计入收藏、允许校验后的在线副本供音、多维完整性允许未知，并保护所有原件。详细规则见 [领域模型](DOMAIN_MODEL.md)。 | APPROVED |
| R-007 | 收藏独立区分实体唱片、抓轨档案及原生数字专辑，共用档案模型；收藏类型、档案状态、音频覆盖、存储状态及收藏意愿分别管理，支持分类型缺失分析和分对象统计。详细规则见 [领域模型](DOMAIN_MODEL.md)。 | APPROVED |
| R-008 | 分别管理发行版归属、录音识别和音轨资产关联，采用多来源证据与独立内部 ID，支持分层识别、候选与冲突、按批准规则自动确认和人工确认保护，区分精确复用与替代播放并留存关联证据及历史。详细规则见 [领域模型](DOMAIN_MODEL.md)。 | APPROVED |
| R-009 | 支持多存储位置、分阶段原地导入、逻辑档案划分、增量扫描、独立异常状态、分级校验、重复与副本分析、可控可恢复任务及只读原件保护。详细规则见 [扫描与导入需求](requirements/ARCHIVE_SCAN.md)。 | APPROVED |
| R-010 | 分层管理元数据、按对象及字段继承与覆盖、共享音频的发行版元数据隔离、独立图片与歌词、多值及自定义标签、批量编辑与恢复、可扩展外部数据源及格式无关输出配置。详细规则见 [元数据管理需求](requirements/METADATA.md)。 | APPROVED |
| R-011 | 只读派生虚拟曲库、多视图与命名模板、分轨 FLAC 无重编码合成、独立随机读取引擎、音频选择与版本一致性、有界缓存、附属资料及三平台真实验证；整轨分轨独立验证，核心技术优先。详细规则见 [虚拟曲库需求](requirements/VIRTUAL_LIBRARY.md)。 | APPROVED |
| R-012 | Web UI 与 FUSE 职责分离，双核心管理入口、多维搜索、待处理事项及可恢复批量操作、统一任务、分类配置、本机与服务器安全访问、一致性备份恢复和运行诊断；不强制云端依赖。详细规则见 [管理与运维需求](requirements/MANAGEMENT.md)。 | APPROVED |

## 3. 具体业务功能（按确认状态管理）

| ID | 模块 | 功能概要 | 状态 |
| --- | --- | --- | --- |
| R-101 | 原始档案 | 统一登记原始音频及附属资料，独立文件身份、内容版本、格式能力及档案纠错。详见 [扫描与导入需求](requirements/ARCHIVE_SCAN.md)；首版纳入范围见开发路线，具体实现待设计。 | APPROVED |
| R-102 | 音乐库扫描 | 多设备多根目录、授权范围、分阶段全量及增量扫描、变化检测及任务恢复。详见 [扫描与导入需求](requirements/ARCHIVE_SCAN.md)；首版纳入范围见开发路线，具体实现待设计。 | APPROVED |
| R-103 | 存储状态 | 存储身份、跨平台重绑、独立异常状态、健康副本及一致切换。详见 [扫描与导入需求](requirements/ARCHIVE_SCAN.md)；首版纳入范围见开发路线，具体实现待设计。 | APPROVED |
| R-104 | 完整性校验 | 分级校验、证据有效性及历史、可配置巡检与资源控制。详见 [扫描与导入需求](requirements/ARCHIVE_SCAN.md)；首版纳入范围见开发路线，具体实现待设计。 | APPROVED |
| R-105 | 重复分析 | 路径别名、物理副本、字节及 PCM 重复、来源区分及冗余统计，原件不变。详见 [扫描与导入需求](requirements/ARCHIVE_SCAN.md)；首版纳入范围见开发路线，具体实现待设计。 | APPROVED |
| R-201 | 专辑识别 | 分层按需识别、证据分类、候选排序与确认分离、来源及结构匹配、批量审核、规则版本及证据失效。详见 [自动识别与音频关联需求](requirements/IDENTIFICATION.md)；首版纳入范围见开发路线，具体实现待设计。 | APPROVED |
| R-202 | 元数据来源 | 可扩展接入及能力声明、资料库与访问实例、外部映射、多来源协作、字段证据、缓存与持久数据分离、在线离线及混合访问、更新与收藏单向同步、调度隔离、隐私及授权。详见 [外部数据源需求](requirements/EXTERNAL_SOURCES.md)；首版纳入范围见开发路线，具体实现待设计。 | APPROVED |
| R-203 | 标签管理 | 独立内部标准、Work、署名与角色、多语言、类型及多值字段、分类扩展、继承与来源选择、分析、歌词及格式输出映射。详见 [音乐元数据标准](requirements/METADATA_STANDARD.md)；首版纳入范围见开发路线，具体实现待设计。 | APPROVED |
| R-204 | 图片管理 | 图片内容、用途、关联、来源和输出分离，保留原图及派生关系、页序、可靠去重及选择嵌入。详见 [音乐元数据标准](requirements/METADATA_STANDARD.md)；首版纳入范围见开发路线，具体实现待设计。 | APPROVED |
| R-301 | 发行版 | 独立发行身份、制造变体、数字发行及商品、套装及收录、复杂介质、母带证据、多角色署名、多语言及发行关系纠错。详细规则见 [发行版管理需求](requirements/RELEASE.md)；首版纳入范围见开发路线，具体实现待设计。 | APPROVED |
| R-302 | 资产关联 | 复杂音轨匹配、文件及 PCM 与录音作品身份分离、统一 PCM 校验规范、偏移及母带差异分析、目标参考证据、授权替代播放及关联失效纠错。详见 [自动识别与音频关联需求](requirements/IDENTIFICATION.md)；首版纳入范围见开发路线，具体实现待设计。 | APPROVED |
| R-303 | 收藏管理 | 独立实体副本、品相及交易、三类收藏与历史、独立覆盖及完整性判断、统计和可扩展收藏清单导入导出。详见 [收藏管理需求](requirements/COLLECTION.md)；首版纳入范围见开发路线，具体实现待设计。 | APPROVED |
| R-304 | 缺失与愿望 | 独立 CollectionGoal，多层级多条件、固定与动态目标、基于明确范围及证据的缺失分析和历史快照。详见 [收藏管理需求](requirements/COLLECTION.md)；首版纳入范围见开发路线，具体实现待设计。 | APPROVED |
| R-401 | 虚拟文件 | 只读虚拟文件、独立统一读取引擎、精确大小、任意偏移、跨区间、并发、大文件及版本一致性。详见 [虚拟曲库需求](requirements/VIRTUAL_LIBRARY.md)；首版纳入范围见开发路线，具体实现待设计。 | APPROVED |
| R-402 | 格式合成 | 分轨 FLAC 无重编码合成及结构合法，独立格式能力矩阵、透传及适用无损输出。详见 [虚拟曲库需求](requirements/VIRTUAL_LIBRARY.md)；首版纳入范围见开发路线，具体实现待设计。 | APPROVED |
| R-403 | 虚拟目录 | 多视图及独立挂载、筛选、首选发行版、命名模板、稳定冲突与缺失展示。详见 [虚拟曲库需求](requirements/VIRTUAL_LIBRARY.md)；首版纳入范围见开发路线，具体实现待设计。 | APPROVED |
| R-404 | 虚拟分轨 | 整轨 CUE 虚拟分轨、间隙与隐藏音轨、精确采样边界及必要无损编码。详见 [虚拟曲库需求](requirements/VIRTUAL_LIBRARY.md)；首版纳入范围见开发路线，具体实现待设计。 | APPROVED |
| R-405 | 附属文件 | 配置展示原始与派生附属资料，主动复制及批量导出不增加收藏。详见 [虚拟曲库需求](requirements/VIRTUAL_LIBRARY.md)；首版纳入范围见开发路线，具体实现待设计。 | APPROVED |
| R-406 | 播放兼容 | 真实播放器、音乐服务器及文件管理器扫描、播放、跳转、并发及更新验证。详见 [虚拟曲库需求](requirements/VIRTUAL_LIBRARY.md)；首版纳入范围见开发路线，具体实现待设计。 | APPROVED |
| R-407 | 跨平台 | 统一核心及平台适配，三平台真实挂载、缓存、断开恢复与只读验证。详见 [虚拟曲库需求](requirements/VIRTUAL_LIBRARY.md)；首版纳入范围见开发路线，具体实现待设计。 | APPROVED |
| R-408 | 做种兼容 | 扫描、编辑、播放、BT 做种并行时原件字节及路径不变，资源竞争及性能验收。详见 [虚拟曲库需求](requirements/VIRTUAL_LIBRARY.md)；首版纳入范围见开发路线，具体实现待设计。 | APPROVED |
| R-501 | 管理界面 | 双核心 Web 入口、多维查询复用、详情导航、字段编辑、待处理事项及批量恢复。详见 [管理与运维需求](requirements/MANAGEMENT.md)；首版纳入范围见开发路线，具体实现待设计。 | APPROVED |
| R-502 | 备份恢复 | 一致性备份、恢复验证、版本升级、跨设备迁移及生命周期边界。详见 [管理与运维需求](requirements/MANAGEMENT.md)；首版纳入范围见开发路线，具体实现待设计。 | APPROVED |
| R-503 | 运维 | 统一任务及资源控制、分类配置、安全访问、分模块运行状态、脱敏诊断及长期运行验收。详见 [管理与运维需求](requirements/MANAGEMENT.md)；首版纳入范围见开发路线，具体实现待设计。 | APPROVED |

## 4. 需求细化方法

逐模块讨论目标、使用场景、正常流程、异常处理、自动化边界和验收标准。每项需求经 Owner 确认后更新状态；必要时拆分详细需求文档并保留本表 ID 作为索引。

核心业务与管理对象见 [领域模型](DOMAIN_MODEL.md)，发行版详细规则见 [发行版管理需求](requirements/RELEASE.md)，收藏详细规则见 [收藏管理需求](requirements/COLLECTION.md)，扫描与导入规则见 [扫描与导入需求](requirements/ARCHIVE_SCAN.md)。元数据规则见 [元数据管理需求](requirements/METADATA.md) 及 [音乐元数据标准](requirements/METADATA_STANDARD.md)、[外部数据源需求](requirements/EXTERNAL_SOURCES.md)。自动识别与音频关联规则见 [自动识别与音频关联需求](requirements/IDENTIFICATION.md)。虚拟曲库规则见 [虚拟曲库需求](requirements/VIRTUAL_LIBRARY.md)。管理与运维规则见 [管理与运维需求](requirements/MANAGEMENT.md)。第一版范围 V01–V09 已确认；Owner 明确暂不启动代码开发，长期业务需求的 APPROVED 不等于全部纳入首版。候选实施顺序见 [开发路线](ROADMAP.md)。

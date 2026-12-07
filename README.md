# Discavium

Discavium 是面向无损音乐收藏与长期归档的管理系统。它将原始音乐档案、唱片发行版信息和可编辑元数据分开管理，并通过虚拟文件系统向现有播放器提供整理后的音乐文件。

## 下载

当前公开预览版 [v0.2.0-beta.1](https://github.com/sunxu/discavium/releases/tag/v0.2.0-beta.1) 已发布（2026-12-06 北京时间）；首版 [v0.1.0-beta.1](https://github.com/sunxu/discavium/releases/tag/v0.1.0-beta.1) 保留用于兼容回退。macOS ARM64 有限实际使用，Linux/Windows AMD64 工程预览；未签名、公证。升级前须验证备份，在独立副本中验收 Schema 25→31，按 [安装、升级与回退](docs/INSTALL_UPGRADE.md) 操作。请核对 ZIP 与 SHA256SUMS.txt 及包内 manifest；不直接覆盖旧库或已有服务，不绕过系统安全机制。

## 项目目标

- 保留原始音频及附属档案，不因标签编辑、目录整理或播放而修改原件。
- 管理具体唱片发行版本、音轨、收藏及其来源。
- 将标签、图片等信息独立保存，按需生成标准音频文件，避免完整复制音频库。
- 面向 macOS、Linux 和 Windows，复用现有播放器及音乐服务。

## 技术选型与状态

已确认 Go、Go-FUSE v3、SQLite（modernc.org/sqlite）及统一重挂载设计。核心选型和验证边界以 ADR 0002/0003 及项目文档为准。当前 main 源码构建最低 Go 1.26.11（与正式 CI 工具链一致），CGO_ENABLED=0；历史版本的构建环境见各自冻结记录。

当前完整产品业务需求基线 v1.0 已收口（36 项需求、203 项业务决策），[首版建设范围 V01–V09](docs/ROADMAP.md#首版建设范围-v01v09approved) 已批准，Owner 已授权开发。第一至第四阶段基础切片已收口，第五阶段 E01–E03 基础工程与 UI-A–F 最小 Web/交付工程闭环已完成，Owner 已批准首版工程有限收口，macOS ARM64 有限实际使用、Linux/Windows 工程预览，剩余实际场景在使用中补验；完整验收未证项仍 NOT_RUN/HOLD，有限公开预览版已交付。交付准备见 [首版交付终审](docs/FIRST_EDITION_REVIEW.md)。最新证据与剩余事项见 [当前状态](docs/STATUS.md) 和 [E04 验收安排](docs/E04_ACCEPTANCE.md)。首版公开预览 [v0.1.0-beta.1](https://github.com/sunxu/discavium/releases/tag/v0.1.0-beta.1) 已发布，非稳定版；后续实际使用按已批准范围补验，不启动 V09。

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
| [核心数据设计](docs/DATA_DESIGN.md) | S01–S07 已批准 |
| [SQLite 物理设计参考](docs/SQLITE_SCHEMA.md) | 候选表及约束（DRAFT，暂停细化，按需使用） |
| [开发路线](docs/ROADMAP.md) | 已批准首版范围 V01–V09、阶段及进入条件 |
| [当前状态](docs/STATUS.md) | 已确认事项、待决问题及下一步 |
| [验收标准](docs/ACCEPTANCE.md) | 验证原则与候选验收项 |
| [ADR 0002](docs/decisions/0002-go-fuse-v3.md)、[ADR 0003](docs/decisions/0003-sqlite-and-derived-attributes.md) | FUSE、数据库及派生属性；[ADR 0001](docs/decisions/0001-go-and-cgofuse.md) 保留历史 |

项目采用独立分支开发，经 PR 审核及验证后合并至 main。

## 许可证

Discavium 项目自身代码采用 [PolyForm Noncommercial License 1.0.0](LICENSE)（SPDX: `PolyForm-Noncommercial-1.0.0`），为源码公开的非商业软件，而非 OSI 定义的开源软件。个人非商业使用、修改及按许可证分发适用标准许可条款；商业用途须另获授权，标准条款规定的特别许可及法定权利不受本说明缩减。第三方组件保留各自许可证及通知义务；本许可不覆盖第三方原有权利。首个预览版分发已获 Owner 批准，附第三方许可原文与清单；不是全面法律审计。

## 第一阶段登记基础切片

本节记录第一阶段的历史能力与限制；后续 Web、虚拟挂载、备份及容量增量以相应章节和最新 STATUS/E04 为准。

绑定 V01、R-001/R-009/R-101/R-102/R-103、A-001/A-007/A-018/A-028 的适用断言。沿用 Go 1.25.14 与 SQLite 实验驱动 v1.39.1 作为开发基线，不声明正式发行依赖版本。该历史切片使用 Go 1.25+、CGO_ENABLED=0；构建当前 main 需满足上方 Go 版本要求。管理目录必须预先存在，位于原件授权范围之外；一次扫描一个显式授权根，可重复登记其他根。

```bash
mkdir -p "$HOME/.discavium"
CGO_ENABLED=0 go run -mod=readonly ./cmd/discavium -data-dir "$HOME/.discavium" -scan /path/to/music
CGO_ENABLED=0 go run -mod=readonly ./cmd/discavium -data-dir "$HOME/.discavium"
```

原始档案本机只读 API: `GET http://127.0.0.1:18590/api/health`、`GET /api/storages`、`GET /api/files?after=0&limit=100`。用 `-storage-id ID` 重新扫描已登记根，记录不可访问或身份观察冲突；不自动重绑。默认增量快速筛选，`-full` 重读支持格式元数据，不代表全文件校验。FLAC 元数据块解析复用实验的 ReaderAt 和头部限制；保留原始注释字符串及块偏移，暂不提取完整图片、不解码。其他格式基础登记。文件变化或未观察后重新出现时保留旧观察绑定并登记新待核查身份；设备/文件观察值用于拒绝明显身份冲突，不证明内容完整或卷全局身份；未观察不认定缺失。扫描中断不确认缺失；崩溃留下 running 记录时拒绝竞争扫描；通过 `/api/scans` 查询任务 ID，`-abandon-scan ID` 显式终止后再用 `-storage-id ID` 重扫，已终止任务不能提交新观察或覆盖完成状态。此为安全重试，不是字节级断点续扫。当前不支持跨设备重绑、自动移动识别及副本关联、完整存储身份核验、自动归组建议、批量拆分合并、真实 Web UI、挂载或生产备份恢复。PR #27 已合并，首次正式迁移已进入 main；后续数据库结构变更使用新的版本化迁移。早期草稿数据库不兼容正式校验值，测试请使用独立管理目录，勿删除有用旧数据。有限真实曲库样本已通过 Owner 本机测试；完整 V01 及生产性能未验收。管理目录与原件分离由调用前核查及路径限制保障；拒绝管理数据库及附属文件的硬链接/符号链接；扫描跳过符号链接，拒绝明显跨设备、管理目录及重复目录身份。当前只针对明确授权、可信管理目录和非恶意并发修改的本地目录，不能保证发现全部同设备挂载别名、硬链接来源或恶意竞态。后续仍需补足 V01，不把本切片当作整个阶段完成。

人工档案登记（CLI，暂不引入写入 HTTP API；使用实际返回的 ID）：

```bash
go run -mod=readonly ./cmd/discavium -data-dir "$HOME/.discavium" -create-archive "原始档案 A"
go run -mod=readonly ./cmd/discavium -data-dir "$HOME/.discavium" -archive-id 1 -add-file 12
go run -mod=readonly ./cmd/discavium -data-dir "$HOME/.discavium" -archive-id 1 -remove-file 12
```

成员 ID 使用 `/api/files` 返回的 original_file_id，而非 location_id。明确人工确认才建立成员；重复添加不重复登记，解除保留历史。通过 `/api/archives`、`/api/archives/{id}/members` 查询，包括历史成员。无自动来源判定、无自动归属迁移；同路径替换不继承旧成员关系。此为 V01 基础人工归组，不代表完整 V01 或 V05 已完成。

目录候选预览：`GET /api/files?storage_id=1&dir=Album&after=0&limit=100`（相对目录，含子目录，`.` 表示整个登记根；URL 参数按标准编码）。返回现有登记记录及观察状态，不自动建立档案或证明来源。选择明确的 original_file_id 后可使用 `-archive-id 1 -add-files 12,13,14` 一次确认最多 500 个成员，任一 ID 不存在则整批回滚。重复确认幂等；不依据路径动态扩大成员范围。此切片不新增数据库表，不包含复杂自动档案划分、移动识别或跨设备重绑。

未归组文件预览（v0.2.0 N01 首个增量）：`GET /api/archives/ungrouped-files?after=0&limit=100`，可同时指定 `storage_id` 与 `dir`（相对目录，`.` 表示根，含子目录）。按原始文件身份排除仍有活动档案成员关系的登记位置，保留观察状态；不读取新根、不自动建档。原始档案页可展开“查看未归组文件”，按明确存储及目录预览，或从单个位置预览所在目录。结果为分页登记观察，不证明文件完整、可播放、同一来源或完整档案；实际确认另行审核。

候选标签及碟轨预览：`POST /api/archives/ungrouped-preview`，`sources` 为 1–50 个明确选择的 `{location_id, original_file_id, version_id}`（同一原始文件只选一次）。只比较当前未归组登记版本的原始标签，不扫描或读取现场；已归组、位置/身份/版本变化拒绝请求。非 FLAC 或无已解析标签的文件保持未知；同一碟轨号重复仅提示冲突。Web 可跨页选择候选、比较标签及清空，结果不创建档案或发行版。

审核后原子建档：`POST /api/archives/ungrouped-confirm`，提交 `request_key`（16–128 字节、无首尾空白）、`name` 和明确 `sources`（1–50 个位置/身份/版本三元组）。事务重验未归组、指定位置观察、存储扫描已完成、版本无登记冲突；失败不留空档案。返回创建时的不可变凭据（档案、成员 ID、来源三元组、确认时间），同键同内容安全重试；同键异内容拒绝。Web 在发送前冻结本会话请求，ACK 丢失后可在同一标签页刷新并重试；不是全局跨设备任务。仅创建档案及成员，不修改原件、不推断来源或持有事实、不关联发行版，不替代现场校验。旧手工建档入口保留。

已预览目录可一键选入候选并比较标签（含子目录，最多50个登记位置）；请求51条检测超限，超限、重复身份或已在审核队列均拒绝整个选择，不截断、不自动建档。仍可逐项移除后重新比较并明确确认。

多档案审核：逐一比较明确成员并输入名称后加入队列（最多10档案、每档案最多50文件，同一原始身份不得跨队列重复）；确认整批后顺序调用既有原子建档接口。每项独立凭据，明确拒绝继续处理其他项，结果未知暂停并保留原请求；同标签页刷新后只重试未知/继续未执行项，已成功和已拒绝项不重新提交。已确认批次保存于 sessionStorage，离开页面不启动新项；未确认草稿离开页面丢弃，不是服务端持久调度或跨设备任务。结束批次后可重新审核拒绝项。

多根顺序扫描：存储页明确选择已登记根或逐行填写新授权绝对路径，每批1–10个不重复根；一次确认后逐根调用已有扫描接口和执行槽。完成/明确失败逐项显示；未知结果或取消停止后续请求。完成项从下一次选择移除；核查原持久扫描任务后明确重试未完成根，离开页面请求取消，不设新后台任务，不自动发现或修改原件。

按需字节校验：`discavium -data-dir "$HOME/.discavium" -verify-file 1`（使用实际 location_id），历史查询 `GET /api/files/1/verifications`。读取完整文件 SHA-256，首次为 baseline，再次比较为 match 或 conflict；冲突保留证据并拒绝继续复用该观察，重新扫描建立待核查记录。只针对最近完成扫描且身份、长度、时间观察一致的文件，读取期间与提交前复核；不保证检测恶意同时间戳并发修改，不把首次哈希视为历史无损坏、实时健康或来源证明。默认扫描不计算全文件哈希；本切片不自动移动、重绑、合并、推断副本或验证 PCM。正式迁移 002 保留 001 及原数据。

人工确认已发生的文件移动（不移动物理文件）：旧位置在移动前需建立 SHA-256 基准；移动后完成相关存储扫描，旧位置未观察、新位置登记。用 `-move-from OLD_LOCATION_ID -move-to NEW_LOCATION_ID` 明确确认，现场复核旧根/旧路径及目标观察，重新读取目标 SHA-256，与历史基准匹配才在事务中结束旧绑定和目标暂登记绑定，将目标新观察关联到原 OriginalFile；保留原成员、旧身份/版本及实际证据，`GET /api/moves` 查询确认记录。已独立归档的目标、缺少基准、旧位置仍存在、观察冲突均拒绝；失败可能留下实际目标校验记录，但不改变移动关系。支持已登记且可访问的根之间的显式确认，不证明物理移动历史，不支持自动推断、根重绑或副本合并；移动确认也不证明并发静默修改不存在。新增 003，保持 001/002 原样。

存储根显式换路径：`discavium -data-dir "$HOME/.discavium" -rebind-storage ID -rebind-path /new/music`。仅接受相同目录身份观察值且旧根现场不可见、新根不重叠、无活动扫描的情况；保留存储 ID、相对路径、档案及校验历史，记录旧/新根于 `GET /api/storage-rebinds`，状态为 rebind_pending，随后用 `-storage-id ID` 重扫。重扫前不允许文件校验或移动确认；重扫仍仅是观察，不证明整盘字节一致。拒绝身份不同、权限错误、仍存在的旧根及跨设备/跨平台身份变化；这类重绑尚未实现，不用抽样哈希冒充全盘身份。禁止旧路径的已登记扫描在重绑后创建新登记。新增 004，不修改既有迁移。

版本详情 `GET /api/versions/VERSION_ID` 返回已经保存的原始标签、音频规格（时长由 total_samples/sample_rate 得出；total_samples=0 表示未知）、压缩帧偏移及解析异常，不要求原件在线。现场图片描述 `GET /api/files/LOCATION_ID/pictures` 按需只读解析 PICTURE 的用途、MIME、描述、尺寸及数据偏移/长度；不复制或解码图片、不请求外部 URL，不更新历史版本。当前观察不等于完整字节校验；未完成扫描、离线或观察变化时拒绝。此增量不改 Schema，不因解析器扩展重新分配已登记文件身份。

### 第一阶段真实样本验收

候选代码固定为 `c15a9f063e976fd1186c161325f4d263b3ef73b0`（PR #33 合并后的 main），不代表正式发行或 V01 完整验收通过。使用 Go 1.25.14（CI 基线）及独立工作树；在现有仓库目录执行 `git fetch origin main`、`git worktree add --detach ../discavium-v01-acceptance c15a9f063e976fd1186c161325f4d263b3ef73b0`，再进入新工作树。目标目录须尚不存在且位于原件范围之外。

选择一个静止的、明确授权的真实分轨 FLAC 专辑目录（最多 200 个普通文件、4 GiB，至少 1 个 FLAC；先不要选择整个音乐库，优先有内嵌封面及附属资料的专辑）。默认 CI 跳过此测试。记录 `git rev-parse HEAD`、`go version`，执行：

```bash
DISCAVIUM_ACCEPT_ROOT="/Volumes/Music/某张专辑" CGO_ENABLED=0 go test -mod=readonly -count=1 -v ./internal/archive -run '^TestLocalArchiveAcceptance$'
```

测试用独立临时管理数据库，不写入原始目录，不移动或删除音乐；比较两次原件路径及全文件 SHA-256，核查首次登记、FLAC 规格/帧区间及现场图片描述、临时档案重复确认、增量/全量重扫及数据库重开。退出码 0 且输出汇总 `LOCAL_ARCHIVE_ACCEPTANCE_PASS` 才算有限样本通过；图片数为 0 不证明真实图片样本覆盖。若原件被其他程序修改、解析失败或样本超限则失败，不将其自动认定为数据损坏。不要求上传原件、路径或标签；分享结果前检查错误信息可能含路径。该测试不能代替大规模性能、BT 并行、跨设备、真实 FUSE、独立 PCM 或生产备份恢复验收。

按需现场可用性：`GET /api/files/LOCATION_ID/availability` 同时返回历史存储/观察/解析状态及 current_check。openable_unverified 仅表示现场普通文件可打开且基础观察一致；missing_at_check 要求同根身份、完整扫描未观察及现场确认不存在；access_error 为权限异常；scan_in_progress、storage_not_ready、needs_rescan 不表示缺失。`check_reason` 进一步区分本次检查的根路径不可见、根身份冲突、权限、目录/文件观察异常等证据；不推断物理设备离线、克隆或故障域。根离线或身份不明不能据此确认丢失，历史记录不变；未做全量读、PCM 或下载完成判定。已有 `/api/scans` 额外返回任务 error（可能含路径，仅本机）。权限失败或中断仍保守停止本次扫描，不自动标记其他文件缺失。真实样本前确认临时目录不在原件内。

2026-12-04 Owner 本机真实样本结果：`LOCAL_ARCHIVE_ACCEPTANCE_PASS files=16 bytes=271061102 flac=10 pictures=7 repeat_scans=2 source_sha256_unchanged=true`，测试 0.27 s。仅为有限样本通过，实际运行 HEAD/Go/OS 版本尚未随输出提供，不代表完整 V01 或生产性能验收。

### 第二阶段发行资料管理（B01）

本机管理服务保持 `127.0.0.1` 监听及 Host 校验。发行资料接口：`/api/artists`、`/api/release-groups`、`/api/releases`、`/api/recordings`（GET 列表、POST 创建）；`/api/discs`、`/api/release-tracks`（POST 创建）；上述六类均支持 GET/PUT `/{id}`。碟片及曲目列表使用 `GET /api/releases/{id}/discs` 与 `GET /api/discs/{id}/tracks`。列表沿用 after/limit。PUT 为基础字段完整编辑，不隐式变更父关系。

写入请求需 `Content-Type: application/json` 与 `X-Discavium-Write: 1`；浏览器 Origin 须与当前 Host 完全一致，无跨域授权。创建示例：

```sh
curl -X POST http://127.0.0.1:18590/api/releases \\
  -H 'Content-Type: application/json' -H 'X-Discavium-Write: 1' \\
  -d '{"title":"Example release"}'
```

`PUT /api/releases/{id}/group` 显式提交 `expected_group_id`、`group_id`（允许 null），保留历史；`GET /api/releases/{id}/group-changes` 查询历史。发行版与曲目的 `/credits` 支持 GET 与 PUT 有序数组，成员字段为 artist_id、credited_name、role（可空）、join_phrase；空数组明确解除，历史保留。不自动推断发行、收藏或音频关联；不修改原件。当前无正式 Web UI。

### 第二阶段人工关联（B02）

- `GET/POST /api/releases/{id}/archive-links`：POST 明确提交 archive_id 与 coverage（unknown、partial 或 whole，仅人工声明）。
- `GET/POST /api/release-tracks/{id}/recording-links`：POST 提交 recording_id 与正整数 position；不推断录音范围。
- `GET/POST /api/release-tracks/{id}/asset-links`：POST 提交 archive_release_link_id、archive_member_id、content_version_id；仅接受当前已观察且采样数已知的完整分轨 FLAC，固定 [0,total_samples)。
- `DELETE /api/archive-release-links/{id}`、`/api/track-recording-links/{id}`、`/api/track-asset-links/{id}`：仅结束指定关系，保留历史。修正范围或来源时显式解除后重新确认。POST 使用 JSON；DELETE 无请求体；写入均要求既有本机安全头。

查询包括已解除历史，after/limit 分页。音频关系的 observation_state 仅反映登记库观察及依赖状态，不检查现场文件，不保证可播放、PCM 一致或收藏；需要现场观察时沿用位置 availability API。离线不取消人工归属，旧版本及校验冲突不自动沿用。

### 标签辅助录入（B03）

POST /api/archives/{id}/tag-preview 接受 sources 数组，每项包含 archive_member_id、content_version_id（最多 50 项）；沿用本机 JSON 安全头。只读预览，原始标签保留，未知编号不补造，重复位置提示。DATE、LABEL、CATALOGNUMBER 可作为建议供用户选择；完整字段管理留 V03。

审核后 POST /api/archives/{id}/tag-confirm，提交 request_key（16–128 字节）、release（title、可空 group_id/edition/release_date/label/catalog_number）、可选 credits（既有 Artist ID）、discs 数组（每项 disc 与 tracks，tracks 每项 track、source、可选 credits）。所有新实体 ID/父 ID 必须为 0 或省略；source 明确 archive_member_id/content_version_id；未知编号保留 null。不自动创建 Artist 或关联。一次最多 50 个实际曲目，部分多碟允许。相同请求键和内容重试返回原 release_id，键冲突返回 409。录入要求当前未冲突登记版本；历史标签仍可预览或手工录入。GET /api/releases/{id}/tag-import 查询已确认来源。发行日期支持 YYYY、YYYY-MM、YYYY-MM-DD；PUT 基础字段为完整编辑。此处不是 PCM 或归属证据。

### Web UI（B04 基础增量）

开发依赖 Node.js 22（至少 22.12）。在 web 目录执行 npm ci、npm run build，再按既有 Go 命令启动服务；Vite 输出至 cmd/discavium/web/dist，由 Go embed 内嵌。访问 http://127.0.0.1:18590/（使用实际 -port）。不运行独立前端服务作为正式部署；无前端产物的纯 Go 源码构建仍可使用 API/CLI，但首页返回 503。当前 Web 有概览、原始档案、发行版、存储管理、虚拟曲库、系统设置六类入口；首版仍待完整现场验收。候选单文件程序、构建版本核查及升级前备份/隔离恢复/回退见 [安装升级说明](docs/INSTALL_UPGRADE.md)，不代表正式发布。

B04 发行版操作：通过发行版页管理艺术家、发行组、录音独立身份；在发行版详情确认归组、编辑有序署名、建立/解除档案归属，创建碟片与曲目，并在曲目详情编辑署名、确认/解除录音及固定内容版本的音频来源关系。明确 ID 从相应列表查询，未知编号留空。关联历史保留；不对登记观察宣称现场可播放或 PCM 验证。

标签审核：原始档案页选择档案成员，再选择同一登记文件的 FLAC 内容版本，最多 50 项，预览后审核发行字段、碟片分组、曲目及既有 Artist ID 署名。明确勾选确认才提交；来源凭据成功后可打开发行版并另行确认归属。请求先保存在当前标签页 sessionStorage，网络结果不明时重试同一请求，不另建发行。明确拒绝时重新审核；关闭标签页可能丢失待重试记录。原始标签多值不自动择一，未知编号不补造。

第二阶段有限浏览器回归：CI Linux 在已构建 Go 二进制上运行 `web/tests/business.cjs`，使用独立 FLAC 工具和临时目录，Playwright 仅安装于 runner 临时目录（固定版本），不进入产品依赖。仅在真实测试完成时输出 `B04_BROWSER_ACCEPTANCE_PASS`。此为合成样本功能验收，不替代真实曲库验收或其他浏览器/平台交互验证。

第二阶段真实样本（仅 Owner 本机显式授权）：复用原第一阶段样本根和独立临时数据库；只在临时库模拟明确审核、确认及解除，核查原件路径及 SHA-256。默认不运行，不上传样本或私人元数据。最多 200 个普通文件、4 GiB，选取最多 50 个可确认完整采样范围的 FLAC。此入口验证实际曲库后端业务，不代替本机浏览器交互。

```bash
DISCAVIUM_ACCEPT_ROOT="/Volumes/Music/某张专辑" CGO_ENABLED=0 go test -mod=readonly -count=1 -v ./internal/archive -run '^TestLocalReleaseAcceptance$'
```

仅成功执行后输出 LOCAL_RELEASE_ACCEPTANCE_PASS 及计数。请提供成功标记或错误信息，不需要上传真实曲库。

### v0.2.0 MusicBrainz 核心文字资料（N03 当前增量）

发行版页的“MusicBrainz 外部文字查询”默认禁用。明确输入有效公开联系 HTTPS 地址并启用当前会话后，手动输入专辑、艺术家、目录号或条码查询。搜索/详情可复用有界内存缓存；禁用清理缓存，不删除已导入资料。核对发行版及碟轨结构后，可预览并明确确认新发行资料导入；同名不合并，不建立本地档案归属或音频关系。

已导入的发行版：在“MusicBrainz 导入凭据”点击“查看导入时证据”，再选择“查询并比较外部字段”。默认不勾选；只有明确选择后才确认采用标题、发行日期、厂牌或目录号。来源未知、低精度及多值歧义不可采用；未选字段保留，已有人工值不会自动覆盖。响应不确定时在同一标签页重新选择该发行版、查看导入凭据并重试原冻结请求，已提交请求可离线重放。

既有手工登记的发行版：先在本地列表明确选中对象，查询外部详情并点击“将此 MBID 送入本地发行 #… 身份审核”，在“MusicBrainz 发行身份绑定”查询并比较双方资料与碟轨，明确确认精确发行身份。绑定不会采用字段或创建碟轨、音频、收藏关系；绑定后可使用同一字段审核。错误绑定可明确解除，原有字段和历史保留。同键重放不重新激活解除的绑定；冲突不自动合并。

发行版元数据的生效预览、当前字段来源及字段修改历史提供“查看字段采用凭据”，包括许可、获取/确认时间、外部 MBID、审核原值和采用值、历史 ID；现有历史恢复保留外部来源引用。初始导入标量在生效预览及明确恢复历史中可“查看初始导入字段凭据”，人工改回同值不冒充外部来源；署名及录音结构仍可查看原导入凭据。不下载封面。真实 Chromium 合成来源与三平台 CI 已通过；独立公开样本实际公网 API 搜索/详情、缓存、导入及禁用后离线操作已通过（#176），正常 CI 不联网。这不是生产部署或正式版本发布。

### v0.2.0 跨发行版批量元数据（N04）

在发行版列表勾选明确目标（最多 20 个发行版，跨搜索和分页保留选择），打开跨发行批次面板，选择发行日期、厂牌或目录号及相应设置/清除/恢复操作。预览实际受影响的发行版及继承对象、旧值/新值和来源；一次最多 500 个影响对象，超过上限须明确缩小集合，不自动截断。预览不写入；明确确认后使用单事务提交，陈旧审核拒绝。未选发行版、独立子级覆盖、原始档案和音频关系不变；不自动合并身份。

响应不确定时在同一浏览器标签页重试冻结的原请求，不重新确认其他集合。跨发行批次历史支持分页查看成员及凭据、打开成员发行版和整批恢复；不允许单独恢复其中一个子批次。任一成员后续独立编辑或影响范围变化导致冲突时整批拒绝，查看提示的发行版及历史，不以强制恢复覆盖人工值。MusicBrainz 初始导入/明确采用来源可随历史恢复，人工改成相同文字仍是人工来源。只写管理库，原件保持不变。实际验收证据见 [STATUS](docs/STATUS.md)。

## 第五阶段 E01：一致性备份与隔离恢复

系统设置页提供当前管理目录内备份创建、候选列表、完整性验证及隔离恢复；恢复只在固定 `restores/restore-*` 新建管理目录，不自动启动或替换当前库，不接受任意服务器路径。需异盘复制、外部可信备份或指定独立父目录时继续使用下列 CLI。Web 单槽同步操作预算五分钟，超时后先检查实际目录再决定是否重试。

仅备份管理数据库（含独立管理图片、身份、关系、来源及历史），不读取或复制原始音频。使用支持该管理库迁移版本的程序，在独立可信管理目录内执行一次性命令；在线备份使用独立 SQLite 读连接，正常管理服务可以保持运行。创建备份不会调用数据库升级或创建空源库。

```bash
CGO_ENABLED=0 go run -mod=readonly ./cmd/discavium -data-dir "$HOME/.discavium" -backup
```

成功输出 JSON 中的 `directory` 为新建的 backup-* 目录；仅 `manifest.json` 和 `discavium.db` 都存在且验证通过的备份才可使用。清单保存格式/迁移版本、生成时间、文件字节数及 SHA-256。为防止同盘故障，请在命令成功后将整个备份目录复制至另一独立可信存储，再验证副本；不要单独复制运行中的源 .db 或 WAL。

```bash
CGO_ENABLED=0 go run -mod=readonly ./cmd/discavium -verify-backup "/path/to/backup-123"
CGO_ENABLED=0 go run -mod=readonly ./cmd/discavium -restore-backup "/path/to/backup-123" -restore-parent "/path/to/independent-existing-parent"
```

恢复仅在明确授权、与原件和备份均不重叠的既有父目录中新建 restore-* 管理目录，绝不覆盖已有管理库；返回 `restored_data_dir`。命令成功后才使用这个新目录启动独立服务（若原服务仍运行，请使用其他端口及不同挂载点）。历史进行中扫描改为已中断，不判缺失；派生属性清除后按实际固定来源重建。旧挂载栅栏只有现场已确认正常空目录/未创建路径且身份一致时才能从恢复副本移除，否则拒绝恢复；不执行卸载、不改变原库栅栏。不要同时复用旧挂载点。磁盘路径不自动重绑。

当前仅支持可信同平台、已知完整迁移版本（自 024 起）的备份；仅在独立恢复副本升级，原备份及源库不升级；校验值用于检测损坏，不验证陌生第三方备份的真实性。后续 Schema 变更必须补足已生成版本的兼容恢复验证。跨设备重绑、原位覆盖、自动定时/保留策略、跨平台迁移、生产规模资源与故障恢复仍未验收；不要将生成成功当成灾难恢复已验证。

真实样本专项（在 E04 按需执行）：复用已授权 `DISCAVIUM_ACCEPT_ROOT`、最多 200 文件/4 GiB 的限制及独立临时库。要求 `LOCAL_BACKUP_ACCEPTANCE_PASS`，同时记录前后原件字节一致、真实发行及关系历史、独立管理图片、恢复后虚拟文件实际字节和精确属性重建；不要求上传私有文件。

```bash
CGO_ENABLED=0 go test -mod=readonly -count=1 -v ./internal/archive -run '^TestLocalBackupAcceptance$'
```

### 第五阶段 E02：收藏事实及连续确认

原始档案页可明确维护来源分类（抓轨、原生数字或未知）及持有事实，修正留历史。概览与发行版详情分别显示独立档案计数、发行版去重计数及已登记目标轨覆盖，独立完整原抓保持未知。离线、标签录入及播放不自动增加收藏。

发行版标签录入完成后打开该发行版，选择已审核录入档案，明确确认归属范围；在“从已审核录入凭据确认音频”选择对应有效档案关系，勾选实际归属的曲目再提交。每项复用既有固定版本确认 API、独立事务；失败显示原因，保留待重试，成功项不必再次选择。不自动解除其他来源或选择替代音频。曲目详情仍支持手工修正及采用该曲目审核凭据。挂载选择可搜索标题、版本、厂牌、目录号，并显示稳定 ID 等区分同名发行版；预览明确区分缺少有效关联、固定版本无当前可用登记位置、范围不支持及现场无法安全打开等原因。原件及已有历史不变。

### 第五阶段 E03：启动配置与诊断

默认保持既有行为。正常卸载并重启后可通过启动参数调低当前工程预算：

```bash
CGO_ENABLED=0 go run -mod=readonly ./cmd/discavium -data-dir "$HOME/.discavium" -virtual-handles 64 -virtual-image-mib 32 -virtual-header-mib 32 -virtual-builders 1 -virtual-naming number-title
````

句柄 1–128、图片/非共享头部各 1–64 MiB、构建槽 1–2；预算是单快照逻辑资源，不是实际 RSS。命名 number-title 保持既有路径，title-only 去掉文件名前的规范轨号，两者保留稳定对象 ID 后缀；不使用任意模板。配置仅为本次服务启动参数，不自动写盘或热切换。非法参数拒绝；挂载仍执行既有路径现场/原件边界核验。单 Store 同时只准备一个快照，竞争请求拒绝后由用户重试。

概览“运行配置与脱敏诊断”及 GET /api/system/diagnostics 显示当前配置、受控状态/计数、保留快照资源及 Go 内存观测。没有私人路径、标签、文件名或原始错误正文；数据库诊断不可用与服务状态分开。普通服务 slog 记录错误类型而非任意错误正文；本机 CLI 与具体对象详情可能含必要路径和错误信息，分享前检查。未引入远程访问或独立监控。生产规模、长期 RSS/CPU 与并发播放/BT 性能仍需 E04 实测。

存储管理页支持对已登记存储发起只读重新扫描（可选完整元数据重读）、刷新持久任务状态、请求取消本次 HTTP 扫描，以及终止遗留运行任务后重试。终止不撤销已独立提交的观察、不判定缺失，文件系统阻塞可能延迟实际退出；离开页面会请求取消，最终以任务记录为准。Web 支持明确输入并确认授权根，根登记及已登记根重扫共享任务栅栏；同目录身份换路径重绑仍走本机 CLI，不开放任意目录浏览或自动发现。当前不保证检测瞬时稳定的预分配或正在下载文件；解析异常不代表损坏，未完成下载应在完成后才进行最终校验。未加入 BT 客户端控制或后台调度器。


### 第五阶段 C2：单挂载点容量适配

单挂载点代码硬上限为 100000 个发行版、100000 首曲目；含不可用曲目，不是保证有十万可播放文件，也不是性能 SLA。C1 已通过十万独立短合成来源的 Store 快照验证（含每发行版一首的分布）；C3 macOS 已通过 100000 发行版/100000 曲目独立短合成源的完整真实 OS 挂载，Linux/Windows 32 首 smoke 已通过但完整十万首未验；不代表生产曲库容量 SLA 或首版正式发布。

Web 可明确选择全部已提交搜索条件匹配的发行版（空搜索匹配全部），超限整体拒绝，不自动挂载。状态与预览使用摘要，文件/问题按快照 ID 分页（默认100、最大500；Web每页50）；预览单槽保留10分钟，管理写入和挂载动作使其失效，正式挂载重新准备及核验。

CLI 小清单仍用 `-mount-release-ids 12,13,14`（最多500项）；大清单使用一个普通 JSON 文件（正 int64 ID 数组、无重复、4 MiB、最多100000项），与逗号参数互斥：

```bash
CGO_ENABLED=0 go run -mod=readonly ./cmd/discavium \
  -data-dir "$HOME/.discavium" \
  -mount-path /path/to/mount \
  -mount-release-ids-file /path/to/release-ids.json
```

挂载点必须符合各平台既有规则，不与原件或管理目录重叠。HTTP preview/mount 请求体4 MiB，普通管理请求1 MiB；挂载操作同步工作预算300秒、额外5秒写响应余量。竞争操作拒绝、不排队；超时或错误后先读实际状态，不自动重试，不强制卸载。代码预算不能保证各平台和真实曲库均在期限内完成。

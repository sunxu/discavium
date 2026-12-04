# 项目当前状态

更新日期：2026-12-04

## 1. 当前阶段

M0，完整产品业务需求基线 v1.0 已收口（36 项 APPROVED，D1–D203 已确认）。Owner 于 2026-12-04 整体批准 [首版范围 V01–V09](ROADMAP.md#首版建设范围-v01v09approved)，明确暂不启动代码开发。Owner 随后明确授权首版开发。按 ROADMAP 顺序进入第一阶段，当前仅 V01 登记基础切片，首轮 CI 三平台编译/登记/解析及 Linux 真实 FLAC 测试通过（run 47273068609）；身份观察及不可访问状态补充后，run 47273906633 / 47273912605 三平台通过；已回写 gofmt 和依赖锁定，人工档案成员及显式扫描终止栅栏在 run 47275288902 的 Linux/macOS 通过，Windows 在格式检查退出；随后统一源码 LF，补充原件保护及旧任务实际提交路径回归，run 47276560970 三平台通过。PR #27 已合并（main 68eca6af2e14）；PR #28 目录候选预览及批量人工确认通过 run 47279166733 三平台 CI，已合并（main 893fcedbd04c）；PR #29 按需 SHA-256 与迁移 002 通过 run 47282494724 三平台 CI，已合并（main 37e2dcc4befc）；PR #30 人工确认文件移动与迁移 003 通过 run 47283719277 三平台 CI，已合并（main 3a2ff6b76368）；PR #31 同目录身份存储换路径与迁移 004 通过 run 47284252932 三平台 CI，已合并（main 60b7ba60e81f）。PR #32 版本详情、图片描述及真实样本入口通过 run 47285980152 三平台 CI，已合并（main a0e8a65692a7）；本机样本在 CI 跳过。PR #33 现场可用性及任务错误展示通过 run 47286828021 三平台 CI，已合并（main c15a9f063e97）。第一阶段基础实现进入有限真实样本验收，候选代码固定为 `c15a9f063e976fd1186c161325f4d263b3ef73b0`，Owner 于 2026-12-04 提供实际 macOS 曲库样本测试 PASS 输出，状态 `LOCAL_ARCHIVE_ACCEPTANCE_PASS`（有限样本）；完整 V01 尚未验收。Owner 于 2026-12-04 明确批准第一阶段基础切片收口，保留完整 V01 未完成事项并授权第二阶段 B01–B04；开始 B01 基础实体持久化。

### 第一阶段验收收口

- 代码基线：[c15a9f063e97](https://github.com/sunxu/discavium/commit/c15a9f063e976fd1186c161325f4d263b3ef73b0)；PR #27–#33 已合并；迁移 001–004；Go 1.25.14、SQLite 驱动 v1.39.1、CGO_ENABLED=0 为当前验证基线。最新 PR CI [47286828021](https://github.com/sunxu/discavium/actions/runs/47286828021) 三平台成功。真实用户样本测试默认 SKIP，不计入 PASS。
- Owner 已按本机测试流程执行 `TestLocalArchiveAcceptance`（macOS，真实分轨 FLAC 专辑）。前两次因环境变量未传递而 SKIP，不计入通过；显式传递后实际执行 PASS。汇总：`LOCAL_ARCHIVE_ACCEPTANCE_PASS files=16 bytes=271061102 flac=10 pictures=7 repeat_scans=2 source_sha256_unchanged=true`，测试 0.27 s，包 0.486 s。依据为 Owner 提供的终端输出，非独立远程核验；本次输出未附实际 HEAD、Go 版本与 OS 版本，验收候选代码仍为上述固定 SHA，具体运行环境待补证。保护用户资料，不存储绝对路径、文件名或标签。
- 通过条件：测试退出码 0，输出 `LOCAL_ARCHIVE_ACCEPTANCE_PASS`，至少 1 个 FLAC，文件数及路径/字节不变，首次登记、元数据/图片描述、人工归组、两次重复扫描及数据库重开检查通过。图片数为 0 不证明真实样本图片能力。最多 200 文件、4 GiB 是本轮样本限制，不是产品容量或性能 SLA。记录固定代码 SHA、Go/OS/架构、测试汇总及失败时脱敏诊断。
- 当前非完整 V01 验收结论：跨设备/跨平台身份变化后的重绑、完整存储身份及别名判断、未完成下载识别、实际多盘及大规模资源/性能、虚拟曲库循环导入保护仍缺证据或实现；权限错误可中止扫描，不误确认其他文件缺失。保留已批准需求，不能将待办直接改为 V09 或已通过。实际 Web UI、FUSE、BT 并行及生产备份恢复依后续阶段验证。
- 有限真实样本通过，基础登记闭环获得实际证据；完整 V01 仍 HOLD。Owner 已确认阶段退出口径：保留未覆盖的 V01 功能及验收任务，在后续适用切片补齐；不把它们删除或转入 V09。第二阶段已授权；不主动重复技术实验或扩大扫描框架。

### 第二阶段 B01

- 复用同一个 Store、SQLite 连接及迁移校验；新增 005：Artist、ReleaseGroup、Release、Disc、ReleaseTrack、Recording 基础身份、查询与编辑。规范碟轨号可空，原始编号独立保留；已知正整数位置在父范围内唯一，允许同名实体和部分结构。
- PR #36 已合并（main `d169578e3481`），CI 47294285650 三平台通过，005 升级及独立身份测试通过。
- B01 管理增量：006 增加有序发行版/曲目署名、角色及归组纠错历史；本机 REST 支持六类实体创建/查询/编辑、署名及归组纠错。写入须明确 JSON 与同源请求意图，保持本机 Host 检查；不写原件。PR #37 已合并（main `c57c90aa2dd5`），CI 47295306567 三平台通过；实际业务验收仍随第二阶段闭环完成。

### 第二阶段 B02

- 新增 007：明确人工档案归属、录音关系、全轨 FLAC AudioAsset 与目标曲目来源关系；保留确认和解除历史。档案范围为人工声明，不推断收藏；音频资产绑定固定版本及采样范围，不声明 PCM 精确复用或现场可播放。当前数据库观察状态与确认历史分离；离线不撤销，旧版本不自动迁移。新增 REST 确认/查询/解除接口，复用本机安全边界。初次 CI 47295970215 三平台通过；补充真实校验冲突、成员解除及 HTTP 确认/解除/安全边界专项回归，最终 CI 47296560989 三平台通过，PR #38 已合并（main `845c99db19a2`）。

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

Go + Go-FUSE v3；SQLite + modernc.org/sqlite；Web UI 管理、FUSE 只读访问；原件不可变、元数据独立、双核心按证据关联。独立分支、PR 审核合并，中文解释及注释、英文标识符与 Conventional Commits，机器契约兼容。见 [开发规范](../AGENTS.md)、[技术架构](ARCHITECTURE.md) 及 [ADR 0002](decisions/0002-go-fuse-v3.md)、[ADR 0003](decisions/0003-sqlite-and-derived-attributes.md)。

Owner 于 2026-12-04 指示按剩余工程选型及领域模型细化建议推进，React + TypeScript + Vite、shadcn/ui + Tailwind CSS、REST/JSON、单 Go 服务 + embed、模块化单体、版本化 SQL、进程内任务、slog 已登记于 [技术架构 §1–2](ARCHITECTURE.md)。Owner 于 2026-12-04 整体批准 S01–S07，见 [核心数据设计 §5](DATA_DESIGN.md)。已确认其中核心基数及约束；具体 SQL Schema 等仍待设计。

## 4. 尚未冻结或验证

- 首版 V01–V09 已批准；实际支持格式细节、平台/驱动版本、验收样本、性能阈值及资源预算仍待确认。
- 详细字段、基数、枚举、查询统计、存储身份、校验及证据依赖失效、PCM 规范、识别规则及算法、母带分析、映射、缓存与快照、整轨分轨和选源实现。
- SQLite 具体 Schema、迁移及资源参数，前端实际页面与交互、部署安全、任务持久化、配置、备份恢复、外部提供商及授权核验。
- 有限技术实验已取得下述基础证据，但三平台安全重挂载、真实播放器及 BT 并行兼容性等尚未验收；验收仍为候选测试基线。
- 开源许可证待 Owner 确认；首版开发进行中，暂无可发布产品；有限实验与产品验证分开。

### 有限技术实验记录（不等于产品验收）

- [后端对照](https://github.com/sunxu/discavium/actions/runs/47172050643)：Linux 10 万文件两后端真实挂载通过；三平台编译。[桌面冒烟](https://github.com/sunxu/discavium/actions/runs/47173187836)：Windows 两后端通过；macOS 托管 CI 因 FSKit 批准阻塞，Owner 本地 macOS 26.6.2 后续 Go-FUSE FSKit 基础挂载通过（Owner 提供输出，未独立核验二进制）。
- [FLAC 核心](https://github.com/sunxu/discavium/actions/runs/47178366885)：三平台核心单元测试及编译，Linux 两个样本实际挂载、压缩帧/PCM 及原件一致性通过。
- [版本诊断](https://github.com/sunxu/discavium/actions/runs/47181382202)：Linux 旧新快照通过，Windows 同路径属性缓存冲突；[旧句柄失效](https://github.com/sunxu/discavium/actions/runs/47183682937) Linux/Windows 四组通过，但 macOS Owner 本地增长/缩短均失败（FSKit NotifyEntry ENOSYS，旧句柄仍读取成功）。完整证据见 [实验归档](https://github.com/sunxu/discavium/blob/9c07ada458df27cd35336f12278e168722c669cc/experiments/fuse-compare/README.md)。动态发布从首版排除，不将候选通过视为原语义验收通过。
- [资源稳定性](https://github.com/sunxu/discavium/actions/runs/47184424351)：Linux 两形态各十轮，200 万 stat、2 万次打开读取；最终 RSS 116.6/108.4 MiB，FD 20，短时未见明显持续线性增长，非长期泄漏证明。
- [安全重挂载 CI](https://github.com/sunxu/discavium/actions/runs/47190261142)：Linux/Windows 四组 212/212；Owner 本地 macOS 两组 106/106，共 318/318。普通文件忙碌拒绝、同进程同路径刷新、注入失败重试、内存视图复用、原件及 PCM 通过；[归档](https://github.com/sunxu/discavium/blob/11831f8f060402aace3674c62d25764283d25390/experiments/fuse-compare/README.md)。macOS 本地证据未独立核验二进制。尚非生产安全卸载证明。
- [SQLite 无 CGO](https://github.com/sunxu/discavium/actions/runs/47191320527)：三平台真实数据库运行；100000 组记录，批量属性加载 90/94/115 ms，20 条更新、99980 条不变，WAL、并发、回滚、外键、重开及 quick_check 通过。[归档](https://github.com/sunxu/discavium/blob/3b660d74a1f68aa3823cc2b26a71dee9361bf488/experiments/sqlite-probe/README.md)。合成数据，不代表真实挂载性能或依赖失效已实现。
- Owner 于 2026-12-04 指示继续推进选型收口，核心技术采用 ADR 0002/0003，八轮有限实验收口，不再扩大范围。生产级卸载与真实故障恢复、真实曲库性能、播放器、BT 并行、长时资源与数据库恢复留待后续授权开发阶段验收。

## 5. 后续授权边界

核心技术选型及有限实验已收口，剩余工程方向已确认；S01–S07 已整体批准；Owner 批准有限文档收敛，[SQLite 物理设计参考](SQLITE_SCHEMA.md) 保留候选关系、约束及索引，T01–T04 改为按需检查事项，不再全面细化。当前 M0 前期设计收口，V01–V09 已确认；暂停追加全量设计与实验。Owner 已授权开发；按 [开发路线](ROADMAP.md) 第一阶段推进，固定候选版本已获得 Owner 有限真实样本 PASS 输出；已确认基础切片退出并授权第二阶段，不新增通用能力。未通过的验证不合并，不扩大 V09。暂停不等于删除长期需求或终止项目；候选路线见 [开发路线](ROADMAP.md)。

## 6. 交接

新 Agent 先读 [AGENTS.md](../AGENTS.md)、本文件、[总体需求](REQUIREMENTS.md)、[统一业务基线](BUSINESS_BASELINE.md)，再按授权任务读取详细文档与验收。以远端 main 为基线；结果、验证及后续事项更新于本文件，提交 SHA 及历史由 PR/Git 留存。

### 第二阶段 B03

- 标签辅助录入首个增量：明确成员及版本、原始标签值、未知/多值、规范碟轨编号、重复位置提示；只读预览，不创建实体或关联。PR #39 已合并（main `166ff4a668c4`），CI 47297700202 三平台通过。

- B03 确认增量：008 为已审核的发行、碟轨、署名和明确标签来源保存原子录入及重试凭据；复用 B01 单实体写入和署名逻辑，独立来源证据不自动建立 B02 归属。发行日期保留年/月/日精度，厂牌及目录号为单值基础资料；完整字段来源/继承仍留 V03。专项 CI 47298391142 三平台通过，PR #40 已合并（main `38ff454dba42`）。

### 第二阶段 B04

- 首个 Web UI 增量：React/TypeScript/Vite、Tailwind、本地 shadcn/ui 风格源码组件，Go embed 交付；概览、档案成员及登记文件、存储状态/扫描错误、发行版创建编辑及详情。复用本机 API 安全和分页，不新建服务。首轮 CI 47299029520 三平台 npm 安装、TypeScript 和 Vite 构建成功，Go 格式检查失败（web_ui.go）。从 Linux CI 原始 npm lock 回写 package-lock.json，恢复严格 npm ci，修正格式并要求 CI 实际读取内嵌 JS/CSS；复测 CI 47299909798 三平台全部通过，PR #41 已合并（main `5aeac6da57b5`）。没有虚拟曲库/系统设置空壳。

- B04 第二增量：独立艺术家/发行组/录音管理，发行组纠错历史、有序署名、碟轨创建编辑及三类人工关系确认/解除/历史/登记观察；复用已合并 REST 与分页，不新增后端依赖或迁移。采用明确 ID 选择，不自动匹配。PR #42 已合并（main fe09f7bfe729），CI 47300979573 三平台通过；真实浏览器交互仍未验收。

- B04 标签审核增量：档案成员与明确版本选择、原始标签多值/未知/冲突、人工碟轨分组和既有艺术家署名审核、显式确认录入及来源凭据展示。请求在当前浏览器标签页会话先冻结，结果不明重试同键同内容；明确拒绝可重新审核。不自动确认归属。不新增接口、迁移、依赖。CI 47302345108 三平台通过，PR #43 已合并（main 8f77aa48abd3）；Linux Chromium 业务闭环已通过 CI 47303068304；macOS/Windows 未执行浏览器交互。

### 第二阶段有限验收

- 基础实现基线：main `8f77aa48abd3db6fd2518e931b502d20ffe8448f`。新增有限 Linux Chromium 浏览器回归，使用独立 flac 工具编码的合成样本、真实 Go 服务及临时 SQLite；覆盖原始标签冲突、人工多碟录入、响应丢失同键重试、归属及音频关系解除、重启恢复和原件 SHA-256。不新增生产依赖或迁移。CI 47303068304 Linux 实际输出 B04_BROWSER_ACCEPTANCE_PASS files=2 flac=2 releases=1 discs=2 tracks=2 lost_ack_replay=true restart=true history=true source_sha256_unchanged=true；三平台构建与后端回归通过，PR #44 已合并（main f312b8c8ab23）。当时真实用户曲库尚待验收；完整 V01/V02 仍 HOLD。

- Owner 本机有限第二阶段验收入口 TestLocalReleaseAcceptance：复用第一阶段样本快照、登记与重启检查；最多 200 文件/4 GiB，最多 50 个具备完整采样范围的 FLAC；临时独立数据库中执行原始标签预览、测试审核录入、来源凭据、手工确认及解除，验证原件路径与 SHA-256 不变。实际用户资料不认定真实发行身份，不操作生产数据库，不上传私人标签或路径。CI 47303914568 三平台构建及 Go 回归通过，Linux 既有合成 FLAC 实际执行此入口（2 文件、19575 字节、2 FLAC、2 碟），并再次取得 B04_BROWSER_ACCEPTANCE_PASS。PR #45 已合并（main `3935949d56037f77a6c905c138959e6fc03a9b5d`）。

- 2026-12-04 Owner 提供本机真实样本实际测试输出（按上述验收基线执行，未独立核验本机 HEAD 或二进制）：`LOCAL_RELEASE_ACCEPTANCE_PASS files=16 bytes=271061102 flac=10 selected_tracks=10 discs=1 idempotent=true restart=true history=true source_sha256_unchanged=true`，TestLocalReleaseAcceptance PASS 0.26s，包测试 0.900s。真实样本后端有限验收 PASS；不代表真实多碟、大规模性能、现场可播放或本机浏览器交互已通过。与第一阶段样本计数和容量一致，不凭计数推定跨次哈希完全一致。

- 第二阶段当前裁决：B01–B04 基础实现已合并，三平台构建/后端回归、Linux Chromium 合成双碟业务闭环及 Owner 真实单碟后端验收通过。当时尚待本机浏览器有限操作核验及 Owner 收口审批；不新增业务代码，完整 V01/V02/V08 不标记全量 PASS，不启动第三阶段。

### 第二阶段基础切片收口（2026-12-04）

- Owner 本机截图证据：16 个登记文件及 16 个已确认成员；同名发行版独立显示；真实 FLAC 标签预览、日期候选、未知厂牌/目录号、规范轨号与原始轨号、审核表单正常。发行版、碟片及曲目已建立；人工档案关联及固定版本音频关联实际显示；后续截图显示档案关系与音频关系解除时间、历史及音频状态 ended，实体仍保留。Owner 明确确认本机服务重启恢复。未独立读取本机数据库、HEAD、浏览器日志或二进制；单独的录入成功凭据画面及中间 archive_link_ended 状态未在本机截图中展示，相关行为由 Linux Chromium CI 实测覆盖。不将用户测试资料认定为真实发行身份，不归档私人截图、标题或路径。
- 验收结论：B01–B04 基础切片有限验收满足收口条件，Owner 于 2026-12-04 明确批准收口（CLOSED）；完整 V01/V02/V08 保持 HOLD。CI 三平台构建和后端回归、Linux Chromium 双碟业务闭环（CI 47305137775）、Owner 本机真实单碟后端 PASS 与有限 Web UI 证据互补，不代表 Windows 浏览器、真实多碟、规模、生产备份恢复、现场可播放或完整识别等已验收。
- 已发现的有限交互欠账（归入 V08，未授权开发）：UI 直接登记/解除档案成员并复用既有管理逻辑；按成员展示文件名称及可选版本、明确批量选择；紧凑碟轨审核；明确关联目标选择而非手填 ID（含 Artist）；详情选中反馈、定位及分区；内部状态中文化。保留核心独立身份、明确版本和人工确认约束；不新增自动识别，不重建数据库模型或 UI 框架。优先修复实际流程阻塞，其他易用性事项按 Owner 批准范围处理。
- Owner 于 2026-12-04 明确批准第三阶段 V03 最小建设范围设计，暂不启动代码开发；保留完整 V01/V02/V08 未完成事项。第二阶段收口候选证据 PR #47 已通过 CI 47313124848 三平台并合并（main a1e7ea230d1b25dc969c8e2b3c03d2f36a1a7fb9）。第三阶段设计见 [开发路线：第三阶段 V03 最小建设范围](ROADMAP.md#第三阶段-v03-最小建设范围approved)，此条为当时设计授权历史，随后 Owner 已批准 C01–C04 开发（见下条）；仍不授权虚拟曲库集成。

- 当前执行状态：第二阶段基础切片 CLOSED；第三阶段 V03 C01 有限工程收口，C02 开发中（Owner 已批准 C01–C04，按顺序执行）。完整 V01/V02/V08 未完成及验收欠账不删除、不移入 V09。V01 保留跨设备/平台重绑、存储身份及别名、未完成写入、规模和递归保护；V02 保留真实多碟及更广范围的表达、异常/证据验证和完整适用验收；V08 保留上述交互问题、实际任务控制、搜索、配置/诊断、虚拟曲库与系统入口及一致性备份恢复等适用项。既有 V09 明确排除项仍按原清单，不借欠账扩张首版。第三阶段按已批准范围开发；PR #48 已合并（8a8c970bd9fb）。

- C01 首个增量：009 新增声明总数、流派/作曲家有序多值、备注及有限字段修改历史。原有实体 CRUD 不清空新增字段；总数与已知编号一致性由具体约束覆盖原有写入路径。新增本机 metadata GET/PUT/history，复用 HTTP 安全与分页；此专用 PUT 为当前新增字段完整替换（未提供项视为未知），旧核心 PUT 完全不影响新增字段。新增 008 实际升级测试及 HTTP 安全/旧 PUT 回归。当前仅新增字段及手工修改历史；既有核心字段审计、原始标签明确选值和来源、UI 与专项验收仍属 C01 待完成事项。C02–C04 未启动。CI 47315072144 三平台及 Linux Chromium 通过，PR #49 已合并（main 1ca55ad81b11）。

- C01 第二增量：010 扩展原字段历史白名单，保留 009 数据及历史 ID；旧 Release/Disc/ReleaseTrack PUT 的实际字段变化和新增字段复用同一历史记录函数及短事务，归组/署名继续使用既有历史；不补造旧资料的来源或创建历史。新增明确目标、曲目、成员和固定版本的原始 comments 只读查询，来源须为既有审核录入凭据或当前有效业务范围的人工音频关系；原样返回未知键、顺序、大小写及重复值。历史凭据可只读查看，不等同新确认或可播放验证。原始标签明确采用、字段级来源、UI 待 C01 下一增量；C02–C04 未启动。CI 47316482359 三平台及 Linux Chromium 通过，PR #50 已合并（main 188a679cad42）。

- C01 第三增量：011 仅给既有字段历史增加明确来源引用（曲目、成员、版本、原始 comments 下标及实际字符串）。采用时在同一事务重新校验来源范围、当前登记观察及有效成员，按固定标签/字段白名单转换，复用既有更新和审计；相同值不同来源记录变化，同源重复提交不重复历史，普通写入仅实际值变化时转为人工来源。历史只读保留；不补造旧资料逐字段来源。新增 adopt 与 sources 接口。署名仍以明确 Artist ID 和既有有序历史管理，不自动由文本认定艺术家；署名来源证据及 UI 待接续。C02–C04 未启动，CI 47320485987 三平台及 Linux Chromium 通过，PR #51 已合并（main 0c45ed5e8ec5）。

- C01 第四增量：012 直接在既有署名历史行保存明确原始来源，复用原标签范围校验、有序署名和 Artist 身份；仅 ALBUMARTIST/ARTIST 的确切原始文字，不推断身份、角色或连接语。普通编辑保持未改变位置的历史行；改变或重排位置重新确认，原来源保留在历史，不自动移植。相同署名不同来源生成新历史行，同源重复确认不重复。新增 adopt-credit/credit-history；UI 与专项验收待接续，C02–C04 未启动。CI 47324249397 三平台及 Linux Chromium 通过，PR #52 已合并（main 8d0b7d635b5c）。

- C01 第五增量：复用既有 Release/Disc/Track 详情及本机 API，新增共享可展开元数据区；手工编辑声明总数和有序多值/备注，选择已有录入来源或明确指定曲目/成员/版本，原始标签分页及明确采用（含署名），当前字段来源、分页字段/署名历史。无新增 Schema、依赖或自动识别。仍使用现有独立 Artist ID，完整 V08 选择器及全局交互优化不在本增量。CI 47325169758 三平台、Linux Chromium C01_BROWSER_ACCEPTANCE_PASS 与 B04 回归通过，PR #53 已合并（main dc6e9383cede）；独立双碟合成 FLAC 2 文件 19667 字节，实际编辑、采用、来源、历史、重启及原件 SHA-256 不变。C01 有限工程收口；真实曲库 V03 整体验收保留至 C04。

- C02 首增量：固定业务字段的只读生效预览，单个短只读事务复用现有字段/署名/来源读取。Release 投影至本碟及所属曲目、Disc 投影至所属曲目；曲目未知流派默认继承本发行版、空多值仍为显式登记值；作曲家与曲目署名暂不自动继承，备注独立；没有已登记总数则未知。不从音频/Recording/其他发行版推定。现有元数据区增加管理值/生效值/归属来源预览；无新增 Schema 或依赖。明确清除、显式继承开关、恢复及专项验收仍待 C02 后续；C03–C04 未启动，CI 47326101467 三平台及 Linux Chromium 通过，PR #54 已合并（main 59f0dd5cfb4c）。

- C02 第二增量：013 仅追加固定业务字段的投影状态历史，无第二套管理值。default 沿既有规则，cleared 抑制当前字段及其下级投影；inherit 仅曲目流派、作曲家、署名明确采用所属 Release 的生效值（保留原管理值但停用其投影，回到 default 可恢复登记值）。必填标题清除仅抑制投影，不删除实体标题。普通编辑实际改值退出原模式，未改值不隐式取消；明确原始采用即使同值也恢复 default。继承/清除状态可审计、重复操作幂等。恢复指定历史值及完整 C02 验收待后续。C03–C04 未启动，CI 待验证。

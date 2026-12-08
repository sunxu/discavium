# Discavium v0.6.0 — S0 核查、设计与施工映射（v1.1 修订候选）

状态：Owner 已批准任务书 v1.3，并已对 v1.0 作有限修订裁决；本包为 S0 Design Candidate v1.1，已按 Owner 条件授权通过 UI Design Freeze。2026-12-08。仅本地修订；无正式业务代码、GitHub 写入、远端 CI 触发、部署或原件访问。

## 1. S0-A：固定基线与交接证据

- 原 ZIP `Discavium_UI_Design_Candidate_v0.1(1).zip`，SHA-256 `ead3738c73631d161b5cc9fb9f25f604940ef8efd0cdecdad7d27a2d3c57f19b`，ZIP CRC 检查无错误；DESIGN/REVIEW/Skill/HTML/测试/结果/4 张截图齐全。原设计基线 `f92fe7d7567183f88dc51da84b9fe740e588ddae`；继承 Token、工作台、列表与检查器、审核、测试，增量扩展，不重制。
- GitHub 只读 API 本轮返回 main `65f9416867d6189db9ea76ee8ba3ba5d415085c0`；[与发布提交的比较](https://github.com/sunxu/discavium/compare/f92fe7d7567183f88dc51da84b9fe740e588ddae...65f9416867d6189db9ea76ee8ba3ba5d415085c0) ahead=1、behind=0，唯一变化 `docs/STATUS.md` +8 行。候选原型基线与现行源码无业务差异。
- [v0.5.0-beta.1](https://github.com/sunxu/discavium/releases/tag/v0.5.0-beta.1)，ID 473516873，prerelease=true；tag 解析为 `f92fe7d7567183f88dc51da84b9fe740e588ddae`；三个 ZIP + SHA256SUMS.txt，API 返回 4 个 SHA-256 摘要。本轮核对附件元数据，未下载重验二进制。
- [main 48033535698](https://github.com/sunxu/discavium/actions/runs/48033535698) SUCCESS：Scope 成功、其余 6 个 Job 跳过，属发布记录纯文档变更；不能说成完整产品测试。[发布固定提交 L4 48022492771](https://github.com/sunxu/discavium/actions/runs/48022492771) 11/11 SUCCESS，系既有 v0.5.0 证据，非本轮验收。
- 当前 open PR API 返回一项：[Draft #351](https://github.com/sunxu/discavium/pull/351)，`experiment/ci-common-browser-split`，head `108ffd6f2b7299effbd0db17c1f3f18dbd0834e9`；PR run [47895544409](https://github.com/sunxu/discavium/actions/runs/47895544409) SUCCESS，保留不改动，不将实验视为正式 CI 策略。
- 分支 API 首批 100 项，存在历史分支，不对全部历史分支做重新审计；queued API 返回两条旧分支 `feat/v050-mb-track-credits` 的排队记录 [47969438465](https://github.com/sunxu/discavium/actions/runs/47969438465)、[47900587437](https://github.com/sunxu/discavium/actions/runs/47900587437)，不动、不取消。in_progress API 返回 total_count=3 却无明细，不能确认完整在途清单。此为基线核查剩余缺口；正式施工前再次只读核实 main、全部 open PR、活跃 run/branch；若与本候选共享文件有变更，复核差距，不覆盖已有成果。不得把本次有限查询表述为全部分支已审计。
- 固定源码：[AGENTS.md](https://github.com/sunxu/discavium/blob/65f9416867d6189db9ea76ee8ba3ba5d415085c0/AGENTS.md) §39–40：按实际 diff 的 L0/L3-Web/L3-Full；Common Linux，阶段/高风险完整，冷 L4 及独立发布批准。[ROADMAP](https://github.com/sunxu/discavium/blob/65f9416867d6189db9ea76ee8ba3ba5d415085c0/docs/ROADMAP.md) §24–28 已有 v0.5 全新库及旧库拒绝，[STATUS](https://github.com/sunxu/discavium/blob/65f9416867d6189db9ea76ee8ba3ba5d415085c0/docs/STATUS.md) 已记载 v0.5 发布、Schema37 和各阶段证据。v1.3 对 v0.6.0 的范围/授权及取消真人验收裁决优先，正式冻结后才更新仓库规范。
- Schema 37；`internal/archive/store.go` L132–133/150–232 的 37 脚本是空库原子初始化和校验，并非旧库迁移；`internal/archive/database_boundary.go` L12 当前 application_id=`0x44535635`；`VirtualOutputVersion=1`（`virtual_comments.go`），冻结投影规则不变。源码核查为定向阅读，尚未运行真实服务、源码编译、业务浏览器或本版 CI。历史记录不能冒充 S0 新实测。

以下源码路径及行号均相对上述固定提交，可用 `https://github.com/sunxu/discavium/blob/65f9416867d6189db9ea76ee8ba3ba5d415085c0/<path>#L<line>` 追溯。

## 2. S0-B/F：18 项差距、复用、实施及验收矩阵

P1/P2 沿用 v1.3；本表“待改/待验”来自固定源码与 Owner 本轮裁决，不代表生产实现或真实业务验收已通过。必交项均须在对应阶段取得实际 PASS。OBS-14、OBS-16～18 按 Owner 本轮裁决延后。

| OBS | 当前证据/根因 | 最小改动与复用（包） | 验收 / CI |
|---|---|---|---|
| 01 P1 | `cue-review.tsx` L46–48 已有来源及声明状态，但 unsupported/unavailable 合并原因；`Inspection.files[].candidates` 有 format/parse_state/match/state，preview 有 reason。 | FLOW-01：优先按既有结构显示具体可证实原因；不新建诊断引擎。缺失细分只在有服务端事实时最小补充，否则说明未知。 | 格式、声明、TRACK、采样、缺失、多候选、冲突、不可访问用受控样本验证；纯 Web L3-Web，有 Go/API 改动 L3-Full。 |
| 02 P1 | `cue-review.tsx` L191–194/304 已有唯一精确候选及批选，额外点击而非缺匹配核心。 | FLOW-01：复用既有 canSelectUnique、身份去重、同授权目录及数量限制；新检查完成时一次草稿预填；允许移除后不自动选回。 | 唯一/多义/重复/不可用/移除，提交前持久关系无变化；L3-Web。 |
| 03 P1 | `cue-review.tsx` L304、315–338 选择来源和采样预览被目标选择/外部资料等隔开。 | FLOW-01：先在来源区邻近放已有无目标采样预览；选定目标再用现有目标预览刷新，不复用无目标 token 提交。 | 桌面/窄屏入口可见，独立解析不需预建发行；目标变更重验；L3-Web。 |
| 04 P1 | `musicbrainz-query.tsx` L65/136–154 启用按钮、联系地址；`cmd/discavium/main.go` L315 NewService；`internal/musicbrainz/service.go` L57–95 启用/禁用。 | FLOW-01：默认构造可用客户端；移除仅供用户启用/禁用的路由和 UI、按真实消费者整理状态；保留合法联系标识、缓存/限速/错误和明确采用。 | 无启用操作、打开页面/扫描不联网、主动查询才联网、异常/离线、取消、确认/恢复；L3-Full（Go + Web）。 |
| 05 P1 | `main.tsx` L162–184 ArchivePage 同页组合收藏、CUE、普通标签工作流；原候选已提供列表/检查器。 | UI-01：档案浏览摘要和两独立入口；FLOW-01 完成审核工作区。 | 导航/分页/对象/返回、全部既有动作和冻结恢复；L3-Web。 |
| 06 P2 | `collection.tsx` L8–11 未知枚举回退原英文；`tag-review.tsx` L23 field.state；CUE sourceState/registrationState 有原值回退。 | UI-01：复用现有 labels，统一必要中文映射与“未知状态（技术值可查看）”；FLOW-01/S3 使用同一映射。非业务技术标识不强译。 | 检查目标页面用户可见状态及未知回退，不改机器值；L3-Web。 |
| 07 P1 | `cue-review.tsx` L325 有 cueContext.selectImported 回调；`musicbrainz-query.tsx` 既有导入回执校验与冻结请求。 | FLOW-01：在有效上下文唯一回执成功后调用既有目标选择；多结果不任意选；不自动关联；改变目标后重新审核。 | 导入成功、旧异步回执、切换对象、重复回执、未知结果；L3-Web 或随 04 Full。 |
| 08 P1 | `cue-review.tsx` L14–22/233–235 按轨号及 active_links=0 取候选；`api.ts` L18 Track 无目标时长字段；CUE preview 有来源 samples/rate，inspection 有原始轨字段。v1.0 把整碟结构/标题差异作为整体门槛，过度阻止独立曲目预选。 | FLOW-01：按 DESIGN §9 改为“全局结构冲突门控 + 单轨独立证据”。单轨唯一编号 + 单一 TITLE 精确一致、无该轨冲突即可独立预选；局部标题/时长/缺失差异只阻止本轨。目标时长缺失显示未比对，不单独阻止预选。复用现有 choices/preview/token/mappings，不新增匹配引擎。 | 局部差异仍允许其他轨预选；全局歧义阻止自动预选；目标时长缺失/已知矛盾、重复编号、活动关系、单轨手动确认、ACK 失效、服务端重验及同请求恢复；L3-Web（若需后端安全改动则 Full）。 |
| 09 P1 | Owner 已确认 CUE 专用后端当前仅接受 `unknown`、`partial`；CUE UI 也仅提供两值。不能以通用关联层支持 `whole` 推断 CUE 专用路径已支持。 | FLOW-01：把 CUE 专用请求校验/确认路径接受 `whole` 的最小前后端修改纳入本包。复用现有归属字段、请求、事务与回执；不重建归属机制，不改变完整原抓判定。 | CUE `unknown/partial/whole` 三值贯通确认请求、服务端校验、回执与历史；whole 只能人工明确声明，不由曲目全选/轨数推导；完整原抓统计不变；按实际 Go/Web diff 定级。 |
| 10 P1 | ArchivePage L184 同时呈现 CUE/普通标签审核。 | UI-01/FLOW-01：与 05 同一页面结构改动，不二次改导航。复用两个现有 workflow。 | 各入口独立、不会混用请求状态；L3-Web。 |
| 11 P1 | `main.tsx` L208–213 ReleaseDetail 默认 ReleaseEditor。 | UI-01：只读摘要、显式编辑，保留既有编辑/身份/署名/碟轨等操作及错误回退。 | 编辑、取消、保存错误、冲突、未提交草稿提示及冻结请求恢复；L3-Web。 |
| 12 P2 | `collection.tsx` 已有归属映射局部实现，其他显示需核查；`associations.go` 枚举不变。 | UI-01：与 06 同一语义标签，unknown/partial/whole = 未确认/部分归属/整版全部归属。 | UI 中文与 API/历史不变；L3-Web。 |
| 13 P1 | `virtual-mount.tsx` L8/14–17 issue 仅 track_id/reason；`virtual_snapshot.go` L38–40 同字段；HTTP L107–129 两个分页接口。 | VIRTUAL-UI-01：保留 issue 分页和输出契约，只补必要只读身份显示（优先现有读取/批量窄范围），明确当前登记信息与已发布冻结事实区别。不可凭 ID 伪造标题。若无法可靠显示则提交裁决。 | 候选/发布、标题/碟号/轨号/缺失事实/中文原因、旧输出规则不变；预计 Go+Web L3-Full。 |
| 14 P2 | `virtual-mount.tsx` L24 `useState("")`，仓库 localStorage 代码搜索无结果，尚无可直接复用的持久本机偏好证据。 | DEFER 候选：不新建存储；现行路径输入/重验不变。 | 延后，不作为门槛。 |
| 15 P1 | `collection.tsx` L49–54/62–143 已有收藏事实、参考及覆盖/完整证据；`main.tsx` L264 已有全部 holding 条件；`pending-evidence.tsx` L8–25 七类入口。概览跳转需要确保同时应用目标筛选。 | COLLECTION-01：默认概要、必要边界、细节按需展开；修正七类待处理入口导航，跳转时设置现有 holding/关联/档案证据筛选；复用现有查询，不另建收藏馆/任务引擎。 | 七类入口分别检查目标页筛选值与结果集；全部/持有/曾持有/丢失/未知/未归属、重叠类别、零与未知、无隐式查询/统计；L3-Web。 |
| 16 P2 | 已报告 Unix Epoch；不开展原生时间戳技术核查（范围已延后）。 | DEFER，不改 FUSE。 | 不作为目标。 |
| 17 P1 | 已报告虚拟路径内部 ID；输出规则延后。 | DEFER，不改路径或命名。 | 不作为目标。 |
| 18 P2 | 已报告单碟目录；输出规则延后。 | DEFER，不改目录结构。 | 不作为目标。 |

## 3. 关键施工裁决与最小改动

### DATA-01：新 application_id 隔离旧库，保持 Schema 37

DATA-01 按 Owner 已批准方向采用新数据库世代标识；沿用 v1.0 已提出的候选值 `0x44535636`（v0.5.0 当前为 `0x44535635`），保持 Schema 37、37 个既有 SQL 定义、空库原子初始化和完整校验机制。该值仍是 S0 设计候选，S1 实施前须核对未被其他世代占用，并确保 Store、备份和恢复校验一致。`schemaMigrations()` 在当前实现中用于新库初始化与当前结构/校验记录验证，不是旧库逐版迁移路径；不重写 Store、不增加迁移兼容层、不修改表结构。

S1 实施时必须同步更新并验证 `currentDatabaseApplicationID`、`checkCurrentDatabaseHeader`、`checkMigrationRecords`、备份验证、恢复准备及相关测试。旧 v0.5 数据库与备份只允许必要只读头识别并拒绝；不得打开旧库业务表、迁移、修改 header/application_id 或重写校验和来伪装新库。v0.6 在全新独立管理目录初始化；空目录创建后正常重启保留数据；不明非空目录拒绝；恢复仅创建独立新目录，不覆盖原目录/备份。回退使用旧二进制与旧数据目录，不让新版本降级打开旧数据。

测试：复用 `internal/archive/database_boundary_test.go`、`store_test.go`、`backup*_test.go`、`cmd/discavium/main_test.go`、`backup_cli_test.go`、`scan_http_test.go` 等现有测试，最小增加旧 application_id 数据库/备份拒绝、新 application_id 空库初始化及重启、旧库不读业务表、恢复目录隔离、非空目录拒绝。使用小型隔离合成库验证世代边界；不需要真实收藏操作。Go/SQLite/API 改动按实际 diff 执行 L3-Full。

### FLOW-01：MusicBrainz 默认可用并保持合法联系标识

`internal/musicbrainz/client.go` L87–98 要求合法公开联系 HTTPS URL 和版本以构造 User-Agent；GitHub repository API 已确认 public、has_issues=true。采用公开项目问题反馈页 `https://github.com/sunxu/discavium/issues` 为候选联系入口，无需用户输入；S2 用现行校验及可控 HTTP 服务验证。初始化客户端本身不发起搜索；`NewService` 当前无客户端，改为启动时初始化、仅由显式用户搜索/详情获取触发 HTTP；保留客户端限速、缓存、取消、超时，不关闭安全机制。仅移除用户会话开关及无用端点/状态；不重写资料采用。涉及 `musicbrainz/service.go`、`client.go`、`cmd/discavium/musicbrainz_http.go`、`main.go`、Web 查询与其他消费者；保留已明确的外部采用、缓存证据、错误。公开外网验证在 S2 按适用条件，不在 S0 发起真实搜索。原型使用虚构候选。

### FLOW-01：OBS-08 CUE 单轨独立准入与全局冲突测试矩阵

现有 CUE 候选按轨号及 `active_links=0` 取得可选目标；`Track` 传输无目标时长。S0 不新增匹配引擎或目标时长模型。全局结构冲突与单轨差异分开处理：只有来源/CUE 结构或采样边界无法可信解析、来源或目标碟尚未唯一选定、整碟编号/碟片边界体系矛盾导致无法建立映射上下文等全局问题，才关闭全部自动预选。某一轨编号未知/重复、该轨多候选或局部目标重复占用属于该轨/冲突轨组的局部歧义，只阻止相关轨；其他独立唯一且无冲突的曲目仍可预选。只有局部冲突扩散到整碟编号/边界无法解释时，才升级为全局阻断。单纯曲目数量/顺序差异，在其他曲目仍可唯一映射时不升级为全局阻断。

单轨预选至少要求：当前预览有效、来源曲号和目标曲号各自已知且唯一、单一非空标题 NFC/trim 后精确一致、目标无活动关系、映射不重复且无该轨已知矛盾。目标时长缺失显示“未提供/未比对”，不阻止其他证据充分的曲目预选；可信可比的时长矛盾仅阻止该轨。所有预选都只是草稿，最终仍由现有 ACK、token、request_key、服务端重验、关系约束、事务和幂等回执确认。

| 场景 | 预选 / 下一步 |
|---|---|
| 多首曲目各自编号唯一、单一标题精确一致、无活动关系；其中一首局部标题不同 | 精确曲目独立预选；标题不同的曲目不预选，其他曲目不受影响 |
| 个别来源/目标曲目未配对、局部重复/未知编号、该轨多候选或数量/顺序局部差异，但其他轨仍唯一 | 仅未匹配/冲突轨组待审核；其余充分证据曲目可预选 |
| 目标时长缺失 | 显示“目标时长未提供，未比对”；编号和标题等独立证据充分仍可预选 |
| 单轨可信可比时长矛盾、标题不同/缺失/多值、已有活动关系 | 仅该轨不预选；其余轨独立评估 |
| 来源绑定多义、目标发行版/碟片未唯一选定、CUE 边界/整碟编号体系矛盾，导致整个映射上下文不可信 | 全局禁止自动预选；先解决全局歧义并重新预览 |
| HTOA | 独立现有证据，不当作正常正式曲目；不能确定边界时升级结构风险 |
| 移除预选、改变来源/目标/映射/策略、过期证据 | 不自动选回；ACK 失效并重新预览，取得当前 token |
| 提交未知结果、导航/重载、重试 | 保留原 request_key 与冻结 payload；未决状态锁定目标/映射/归属/ACK；新提交及存储入口不得覆写，重试不得生成新键或替换 payload |

### FLOW-01：OBS-09 CUE `whole` 最小贯通

Owner 已确认 CUE 专用后端仅接受 `unknown`、`partial`。S1/S2 需定位 CUE 专用请求校验与确认入口，在不改动通用收藏归属模型的前提下，将 `whole` 加入 CUE 专用确认请求的允许枚举并贯通 UI → 请求 → 服务端校验 → 事务 → 回执/历史。`whole` 仍为用户明确作出的人工归属声明；不得从本次映射全选、曲目数量或 CUE 结构自动推出。不得重建归属机制，不改 `verified_complete_rips` 或完整原抓判定。

验收必须覆盖三值 `unknown/partial/whole` 在 UI 选项、确认请求校验、服务端接受/拒绝、错误反馈、回执和历史的一致性；验证 `whole` 仅在用户明确选择时保存，曲目全选但未选择 `whole` 不会变更声明，声明为 `whole` 也不自动将完整原抓变成已验证。Go 后端改动按实际 diff 执行 L3-Full，Web 随相应 L3-Web/Full。

### COLLECTION-01：证据与 API 对照

全部发行资料：`/releases` 或现有 query 无 holding 条件；`/releases/query?holding=held/former/lost/unknown/unassociated` 分别按已有关联档案事实查询，条件可重叠，不能把未命中当前持有误作已丢失。保留 Paged 游标，不能以当前页统计全库。收藏概要沿用 CollectionOverview，参考使用 `/releases/{id}/collection-reference`，独立档案覆盖沿用 `/releases/{id}/collection-archives`；ReleaseCollection 的 known_tracks、covered_known_tracks、declared_whole_rips、verified_complete_rips 等按现有证据展示，不改统计。

| 待处理类别 | 既有入口 |
|---|---|
| 未归组文件 | `PendingEvidence.openUngrouped` → ArchivePage |
| 无活动档案归属 | `/releases/query?holding=unassociated` |
| 未知持有 | `/releases/query?holding=unknown` |
| 无活动音频关联曲目 | `/releases/query?unassociated_track=true` |
| 已知内容冲突 | `/releases/query?source_conflict=true` |
| 待字节基准 | `openVerification("no_baseline")` |
| 登记观察需复查 | `openVerification("observation_attention")` |

上述查询及跳转复用，不新增统一问题模型或全局计数。各项可能重叠，不自动校验、扫描、修复或外部查询。

### VIRTUAL-UI-01：不改变输出契约

OBS-13 现有 `VirtualIssue` 仅 track_id/reason。优先在 HTTP 展示层对分页 issue 补充只读身份数据，按 snapshot 当前/冻结来源标注证据口径；只读标题缺失时显示未知，不改变 snapshot 结构/命名/时间/输出规则/版本。保留分页及代际，避免逐条无界请求。S1/2/3 无权修改 `VirtualOutputVersion`，OBS-14 本次延后。若现有只读关系无法可靠补齐，单独提出最小只读方案与测试，不冒充已完成。

## 4. 既有十万首资产复用边界（v1.1 明确）

**历史 v0.3 容量镜像（四项）**：[47750199241](https://github.com/sunxu/discavium/actions/runs/47750199241) 普通冷 16030467430、普通暖 16030747114、混合 CUE 冷 16029159898、混合 CUE 暖 16030985406。保留作为既有历史性能/回归证据，不冒充 Schema37 或 v0.6 新 application_id 运行结果。

**Schema37 保留资产（四项）**：[48010880453](https://github.com/sunxu/discavium/actions/runs/48010880453) 普通查询库 16146670301；[48013765796](https://github.com/sunxu/discavium/actions/runs/48013765796) 普通暖 16147101243、混合冷 16148146176、混合暖 16149106379。前序只核对附件元数据与名称，未下载资产、未检查内部 manifest/SQLite header；因此“Schema37”标签不能证明 application_id、校验记录或当前二进制可直接打开。附件当时 API 返回未过期，期限至 2027-01-07；不等于本轮重新验收。

v0.6 新 application_id=`0x44535636` 后，复用边界如下：

1. **可直接打开/恢复**：仅当资产 manifest 和实际数据库头均证实 application_id=`0x44535636`、Schema 37、migration checksum/完整定义及生成提交匹配时。仅文件名或 Schema 标签不够。
2. **旧 application_id 资产**：只作为历史性能证据；v0.6 必须拒绝直接打开/恢复。禁止改 SQLite header/application_id、迁移记录或校验和来绕过隔离。
3. **物理原件复用**：只有资产清单可明确分离并验证原件身份时，才可将原有物理合成文件作为只读测试输入；不重新生成、转码、复制十万首原始音频。
4. **新管理库边界**：如需要在 v0.6 代码上验证 application_id，可用小型合成库覆盖初始化/拒绝/备份恢复边界。若十万首端到端容量验收必须依赖新标识管理库而既有资产无法合法复用，先报告 manifest 缺口及最小测试侧方案；S0 不重建十万首管理库/投影，也不自动重跑完整容量资产生成，须另行授权。
5. **既有结果保留**：既有十万首正式 HTTP 挂载、普通/混合 CUE 冷暖证据继续引用，注明其实际版本、Schema、application_id 和测试提交；不因本次隔离改造而删除或改写历史证据。

## 5. 施工依赖及共享文件

```
DESIGN-01 (S0-G Owner 冻结)
  ├─ DATA-01 (S1，空库边界与隔离，Go/Full)
  └─ UI-01 (S1，共享 App/nav/labels/组件，Web)
           ├─ FLOW-01 (S2，MB 默认可用、CUE 单轨对应及 whole、普通分轨)
           ├─ COLLECTION-01 (S3，现有查询、收藏语义及待处理跳转筛选)
           └─ VIRTUAL-UI-01 (S3，只读未输出信息)
全部适用包 → V060-RELEASE (S4，完整集成/候选)
```

- DATA-01 与 UI-01 可并行；共享“空库/首次建档”以 DATA 已有健康/档案/存储查询为契约。UI-01 统一 `main.tsx`、`ui.tsx`、`common.tsx`、`index.css`、导航及中文状态，其他包依赖此接口，不各自重写。S2/S3 可在共享契约就绪后并行；`main.tsx` 集成改动由 UI-01/后续集成分支单一维护。FLOW-01 维护 cue-review/tag-review/musicbrainz 相关模块；COLLECTION-01 维护 collection/pending-evidence；VIRTUAL-UI-01 维护 virtual-mount 及必要只读 API，Go 变更按 Full。既有业务测试的跨工作流断言由集成统一维护，不删减。
- 每自然包按实际 Git diff 预审，现行 AGENTS.md 规则为准；纯文档 L0，纯 Web L3-Web（Linux Common），Go/SQL/未知路径/AGENTS 等 L3-Full。正式文档/Skill 与 AGENTS 引用修改实际分类，不自行改 CI。阶段集成、适用完整 L4、原件及挂载保护保持。CI 期间推进无依赖任务；不跳过正式门槛。S0 不执行 GitHub CI。
- S4 A–E：空库主动扫描及重启，普通分轨，CUE（含 whole）、收藏/待处理跳转、既有虚拟曲库；逐项 14 必交 OBS PASS；OBS-14/16–18 DEFER。适用自动化 Go、SQLite、HTTP、真实 Chromium、三平台原生、PCM、实际挂载和候选校验。真实外网/物理环境技术条件按 v1.3 记录，必交 NOT_RUN 阻塞；取消真人使用、点击/耗时效率及 Owner 试用门槛。

## 6. S0-C/D/E 原型与定稿

继承同一原型文件、六入口、原样式、原列表/详情、元数据字段选择/确认和测试；本轮补充普通分轨连续流程、CUE 来源/目标摘要与紧凑对应区、单轨局部差异/全局冲突/时长缺失、MusicBrainz 多候选与失败重试、收藏证据、七类待处理筛选跳转、whole 人工声明及冻结请求恢复。不对生产界面进行像素级复制，不引入新组件库。`TEST_RESULTS.md` 记录实际本地 Chromium 结果及未验证范围。

## 7. S0-G v1.1 修订与最终 Owner 冻结裁决

本轮按 Owner 的 v1.1 裁决完成有限修订：

| Owner 要求 | v1.1 处理 |
|---|---|
| CUE 区分局部差异与全局结构冲突 | DESIGN §9、OBS-08 测试矩阵及原型按单轨独立评估；局部差异不再阻止其他曲目预选 |
| 目标时长缺失不单独阻止预选 | 明确显示“未提供/未比对”；其他独立证据充分可预选；已知矛盾只影响该轨 |
| OBS-09 支持 CUE `whole` | FLOW-01 增加 CUE 专用后端最小前后端改动、三值与完整原抓边界测试 |
| DATA-01 新 application_id | 明确 `0x44535636`、Schema37 不变、原子初始化不变、旧库/备份拒绝 |
| 十万首容量资产复用边界 | 区分历史镜像与 Schema37 保留资产；要求真实 manifest/header 验证，禁止伪造兼容和重建十万首原件 |
| CUE 大专辑页面过长 | 来源/目标摘要 + 主对应区 + 局部滚动表格 + 集中确认入口 |
| 普通分轨、MusicBrainz、收藏、冻结恢复 | 原型与 Playwright 测试增加连续流程、多候选/失败、收藏证据、同键同 payload 恢复及独立负向覆盖测试 |
| 待处理入口筛选跳转 | 七类入口跳转时设置对应既有筛选，原型逐项验收 |
| MusicBrainz 默认可用与公开 Issues | DESIGN/Skill 保留项目公开 Issues 联系标识，默认可用、仅主动联网 |
| 延期与验收裁决 | OBS-14、16–18 延后；不改现行 CI 策略；取消真人实际使用验收 |

### 本轮本地原型验收

`python test_prototype.py` 在 Chromium 144.0.7559.96 实际退出码 0；详细结果见 `TEST_RESULTS.md`。覆盖六入口继承、列表搜索、空库主动扫描、编辑取消、普通分轨连续操作、CUE 局部/全局匹配、MusicBrainz 多候选/失败重试、收藏证据、七类待处理筛选、whole 归属选项、冻结请求 sessionStorage 接口恢复与同键同 payload 重试、窄屏和长专辑滚动。无 JS 异常、无外部请求。冻结请求测试使用 `sessionStorage` 测试替身，因为 Chromium `about:blank` 是不透明来源；未将其表述为真实生产浏览器持久化验收。

**本轮未修改 GitHub、未触发远端 CI、未运行正式业务代码或真实业务 API、未读取/修改原始音乐文件、未启动 S1。** Owner 已明确授权本轮唯一负向门槛实际通过后直接冻结；不再重复审批。冻结后正式施工前，按原 v1.3 规则重新只读核对 main、open PR、活跃 CI/branch 与共享文件差异；容量资产实际 manifest/application_id 仍未下载验证，不把附件名视为兼容证据。设计冻结不等于生产验收或公开发布批准。

## 8. 最终冻结门槛复验

原始 ZIP SHA-256 `37ec61232b6c9f4dc92cd8840d7c51080adb4a0908720cf35d25ddd8dc8ac6cf`，清单 17 文件全部一致。仅修复未决 CUE 请求覆盖问题及相关记录。原测试、独立负向测试实际 PASS；详细证据见 TEST_RESULTS.md 与 FREEZE.md。原生 sessionStorage 和生产业务仍 NOT_RUN；不改变 18 项决定或业务范围。

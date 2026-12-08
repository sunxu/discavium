# S0 Design Candidate v1.1 — 本地交互原型验证

日期：2026-12-08

环境：Linux 沙箱；Python Playwright；Chromium 144.0.7559.96。执行命令 `python test_prototype.py`，实际退出码 `0`。

原型以 `page.set_content` 渲染独立 HTML；无真实服务、生产数据库、音频文件、外部 API 或外网请求。所有候选、身份和回执均为虚构示例。

## 实测结果

| 验收项目 | 结果 |
|---|---|
| 继承六入口、发行/档案列表、搜索、清除、空状态、详情 | PASS（原型） |
| 元数据候选默认不选、字段选择、确认对话框、取消与模拟回执 | PASS（原型） |
| 详情关闭后的焦点恢复、长名称、档案不可访问不等于丢失 | PASS（原型） |
| 空库主动选择目录、扫描输入校验、扫描不自动归组 | PASS（原型） |
| 发行资料显式编辑、空标题错误、取消 | PASS（原型） |
| 普通分轨连续流程：来源→本地候选→目标→曲目对应→确认 | PASS（原型） |
| MusicBrainz 多候选明确选择、失败反馈、查询条件保留、重试 | PASS（原型） |
| CUE 来源摘要、目标摘要、主要对应区、集中确认入口 | PASS（原型） |
| CUE 单轨局部标题差异/重复编号：仅影响对应曲目或冲突轨组，其他证据充分曲目仍可独立预选 | PASS（原型） |
| CUE 全局结构冲突：目标碟身份不唯一，全部选择禁用，先解决冲突 | PASS（原型） |
| 单轨可信时长矛盾仅阻止该轨 | PASS（原型） |
| 目标时长缺失时明确显示未比对，其他独立证据充分仍可预选 | PASS（原型） |
| CUE `unknown`、`partial`、`whole` 三个归属选项 | PASS（原型） |
| 32 首曲目映射表局部滚动、固定表头、筛选与移除预选不自动选回 | PASS（原型） |
| 收藏事实、登记覆盖、人工整版声明、完整原抓证据分别显示 | PASS（原型） |
| 七类待处理入口跳转时应用对应筛选 | PASS（原型） |
| 冻结请求恢复、重试保留同一 request_key 和 payload | PASS（原型测试替身） |
| 窄屏下页面无横向溢出，CUE 映射区仍局部滚动 | PASS（原型） |
| JavaScript 异常 / 外部网络请求 | 0 / 0 |

## 冻结请求测试边界

`prototype.html` 按 `sessionStorage` 接口保存冻结请求。由于 Playwright 的 `page.set_content` 使用不透明 `about:blank` 来源，测试在页面加载后以 `window.name` backing 的 `sessionStorage` 测试替身验证：

1. 保存冻结请求与 request_key；
2. 清除全局内存引用；
3. 调用与页面初始化相同的 `loadFrozen()` 读取逻辑；
4. 从概览打开恢复入口；
5. 重试后断言 request_key 与序列化 payload 完全一致。

这证明原型的存储接口和恢复状态逻辑；**不等于**真实生产浏览器原生 sessionStorage、真实页面刷新、服务端 request_key 幂等或数据库事务验收。生产验收仍按 FLOW-01 和 v1.3 要求进行。

## 截图

- `preview-desktop.png`：桌面工作台
- `preview-archives.png`：原始档案
- `preview-review.png`：元数据审核
- `preview-cue.png`：CUE 主对应区域
- `preview-cue-local-differences.png`：单轨局部差异
- `preview-cue-global-conflict.png`：全局结构冲突
- `preview-musicbrainz-candidates.png`：MusicBrainz 多候选
- `preview-collection.png`：收藏证据
- `preview-narrow.png`：窄屏 CUE 工作区

## NOT_RUN：S0 明确不做

- 真实 CUE 文件解析、真实曲目身份匹配、真实目标时长比较。
- CUE 专用 Go 后端 `whole` 校验、真实事务、服务端重验与回执。
- 真实 MusicBrainz HTTP、限速/超时/取消、外部字段采用与恢复。
- 真实 SQLite application_id 新旧库拒绝、备份/恢复隔离。
- 十万首容量资产 manifest/header 核查或容量重跑。
- 正式业务 Chromium、Go/SQLite/HTTP、三平台原生、PCM、FUSE/挂载与 CI。
- 真人实际使用验收已按 Owner 裁决取消。

本报告只证明本地静态交互原型行为，不证明生产功能或技术门槛通过。

## 最终冻结门槛复验（2026-12-08）

- `python test_prototype.py`：实际退出码 0，原有全部场景通过；更新全局结构冲突与存储替身描述；窄屏仍检查原冻结对应表局部滚动、锁定和恢复。
- `python test_frozen_negative.py`：实际退出码 0，`S0_FROZEN_NEGATIVE_PASS`。独立页面建立冻结请求后，尝试修改曲目、目标、归属、场景、查询及再次提交；强制重新启用控件、派发事件、直接调用提交 handler、调用新请求持久化入口均被阻止。页面切换、重新进入及清空内存后读取存储替身保留原请求；重试只更新结果和次数，request_key/payload 完全一致。
- Chromium 144.0.7559.96，两个测试均无 JS 异常、无网络请求。当前浏览器策略禁止 file:// 及自定义 HTTP 导航；因此独立负向测试仍使用 sessionStorage 接口替身，未宣称原生存储、真实刷新或生产 API 验收。
- `preview-frozen-lock.png`：冻结后的只读目标/映射/归属与原请求重试入口。

UI Design Freeze PASS（仅设计与原型门槛）；正式业务测试仍按 FLOW-01 执行。

## S4 生产验收证据索引（2026-12-08，候选冻结前）

以下是已取得的生产代码实测证据，不改写上文 S0 原型的边界。S2 主线 [48110933118](https://github.com/sunxu/discavium/actions/runs/48110933118)、S3 [48111632205](https://github.com/sunxu/discavium/actions/runs/48111632205) 和 main [48112251675 attempt 2](https://github.com/sunxu/discavium/actions/runs/48112251675/attempts/2) 均 11/11；S4 Web [48114442116](https://github.com/sunxu/discavium/actions/runs/48114442116) 实际 checkout `128c70f0bb90d86d4fe6b0c4f9e4cc7b19ab8da6`、tree `68c0f5c069ac43039bda089e2231d293f57a9000`，Scope/Common PASS、83+19 Chromium 标记；L3-Web 范围外原生不计 PASS。下表为冻结前证据定位，不以阶段历史绿标替代最终冷 L4。

| OBS | 证据及剩余核查 |
| --- | --- |
| 01 | V040_CUE_FORMAT_BOUNDARY_BROWSER_PASS、V040_CUE_SOURCE_CANDIDATES_PASS、V050_STORAGE_CHECK_BROWSER_PASS；真实 WAV 不支持、WAVE 引用 FLAC、缺失及弱匹配不绑定、错误不推断为丢失。 |
| 02 | V040_CUE_EVIDENCE_PRESENTATION_BROWSER_PASS、CUE_MULTI_FILE_BROWSER_PASS、V040_CUE_SOURCE_AMBIGUITY_PASS；唯一来源预填、移除与重新选择、歧义待审核。 |
| 03 | V040_CUE_INSPECT_BROWSER_PASS、V060_NARROW_BROWSER_PASS；无目标独立预览、窄屏确认入口可达。 |
| 04 | V060_MB_DEFAULT_QUERY_PASS、N03_LOCAL_AUTHORIZATION_PASS、N03_POSITIVE_IMPORT_BROWSER_PASS、N03_FIELD_BROWSER_PASS；默认可用、受控失败/重试、明确采用、离线重放；非公网查询 PASS。 |
| 05 | BETA2_ARCHIVE_NAV_BROWSER_PASS、V050_REVIEW_RECOVERY_NAV_BROWSER_PASS、BETA2_SOURCE_REVIEW_BROWSER_PASS；普通分轨和 CUE 独立工作区，历史冻结请求恢复。 |
| 06 | V040_CUE_EVIDENCE_PRESENTATION_BROWSER_PASS、V050_TRACK_EVIDENCE_BROWSER_PASS、V060_VIRTUAL_ISSUE_BROWSER_PASS；中文业务状态及未知分离；技术原值保留，最终浏览器回归仍须执行。 |
| 07 | V060_CUE_IMPORT_CONTEXT_BROWSER_PASS、N03_POSITIVE_BROWSER_STORE_PASS；受控导入回执预填单碟、相同令牌新代次保护、独立真实 Store 导入与无自动归属。 |
| 08 | V060_CUE_MATCH_SCOPE_BROWSER_PASS、V040_CUE_REGISTRATION_AMBIGUITY_PASS、CUE_CONFIRM_RANGES_PASS、CUE_BROWSER_ACCEPTANCE_PASS；局部单轨证据、结构门控、目标时长缺失未比对；现有目标 Track 无时长字段，不宣称实际目标时长矛盾比较已运行。 |
| 09 | V060_CUE_EXPLICIT_COVERAGE_PASS；三值、非法值拒绝、无自动 whole、完整原抓未知、同键重放及源不变。 |
| 10 | N02_REVIEWED_LOCAL_MATCH_BROWSER_PASS、CUE_BROWSER_ACCEPTANCE_PASS、V050_REVIEW_RECOVERY_NAV_BROWSER_PASS；各自固定请求及独立确认链路。 |
| 11 | V050_RELEASE_SUMMARY_BROWSER_PASS；business.cjs 发行资料摘要后的显式编辑、409 草稿保留、取消回读断言（同一真实 Chromium 全部通过）。 |
| 12 | V060_CUE_EXPLICIT_COVERAGE_PASS、V040_CUE_NEW_REGISTRATION_BROWSER_PASS；保留原枚举、人工声明；中文标签在同一业务浏览器内验证。 |
| 13 | V060_VIRTUAL_ISSUE_DISPLAY_PASS、V060_VIRTUAL_ISSUE_BROWSER_PASS；候选非空问题页、编号和未知、分页、冻结原因及当前登记区分。已发布非空问题页新增 C3 smoke 断言 V060_PUBLISHED_ISSUE_HTTP_PASS，当前 NOT_RUN，必须实测。 |
| 14 | DEFER：沿用冻结条件决定，无现成本机偏好机制，不新增存储。 |
| 15 | V050_PENDING_EVIDENCE_BROWSER_PASS、V050_FILE_REVIEW_BROWSER_PASS、V060_PENDING_UNKNOWN_NAV_BROWSER_PASS、V050_PENDING_UNASSOCIATED_TRACK_BROWSER_PASS、V050_PENDING_CONFLICT_BROWSER_PASS、V050_COLLECTION_REFERENCE_PASS、V050_INDIVIDUAL_COLLECTION_PASS；七类实际筛选及返回、收藏参考与覆盖分离、按需历史。 |
| 16 | DEFER：时间戳契约。 |
| 17 | DEFER：虚拟路径命名。 |
| 18 | DEFER：单碟目录布局。 |

### A–E 与版本隔离

A：V08_BROWSER_ROOT_PASS、V08_BROWSER_ARCHIVE_PASS、V060_NARROW_BROWSER_PASS、V050_FRESH_DATABASE_PASS、V060_OLD_GENERATION_REJECT_PASS；B：B04_BROWSER_ACCEPTANCE_PASS、N02_REVIEWED_LOCAL_MATCH_BROWSER_PASS；C：CUE_HTTP_ACCEPTANCE_PASS、CUE_MULTI_FILE_BROWSER_PASS、CUE_SILENCE_BROWSER_PASS、CUE_HTOA_BROWSER_PASS；D：见 OBS-15；E：PROJECTION_HTTP_UNCHANGED_PASS、CUE_REAL_MOUNT_ACCEPTANCE_PASS、CUE_COMPOSITE_REAL_MOUNT_PASS，另见新增非空已发布问题页门槛。上述旧名标记为历史机器契约名称，当前实测均采用 v0.6 实现；不把测试专用外部响应当作公网证据。安装与回退见 INSTALL_UPGRADE.md 的 v0.6 独立空库条款。旧库保持原样，不进行跨代恢复或真实生产切换。

### 容量资产及技术条件

- [48010880453](https://github.com/sunxu/discavium/actions/runs/48010880453) 生成源码 `09d7339a0915adfad436c55f605b0dc4aa139656`；[48013765796](https://github.com/sunxu/discavium/actions/runs/48013765796) 生成源码 `f41f8a2d1b2e6dbb9c32fbf78b4342414a9d7b35`。两者 database_boundary.go 的 currentDatabaseApplicationID 为 0x44535635；当前 v0.6 为 0x44535636。历史原件预检与新库构建日志、普通/混合十万首实际枚举、每种 32 首独立 PCM、暖投影零写入、旧会话及局部刷新实际 PASS；不能直接复用旧管理库。不将生成源码核查冒充附件内部 SQLite Header 读取。
- 四份保留附件 16146670301、16147101243、16148146176、16149106379 未过期，期限 2027-01-07；附件 API digest 分别为 `be5c4af54be4cb2b168fc7fa8882e5e1acfdc4c09717c2f79b7602a56064bcaa`、`1892650eb672018f3cb446668ecdd9b143b15656dc59501a5bc3850cb6acdebc`、`1b70b1c75fb3307cd70726d6b70a5aa3374ef43125de43d63a3959ac32255051`、`7ed7b3f827963f7c2a893d9df163848f2b70833c26c5dd966e0c274b83f3e789`。内部 manifest/header NOT_RUN；不修改旧标识或重建原件。
- 当前 32 首小型容量回归实际 PASS；本代十万首端到端容量 NOT_RUN，原因是历史库代际不同；现行输出规则未修改，保留历史证据，不将规模外推为本代 PASS。若后续确定必须获得本代完整规模证据，先评估复用可验证物理夹具、独立新库的最小方案及授权，不重建原件。
- 当前真实公网 MusicBrainz、实际 macOS FSKit、特定物理介质/故障域及真实播放器技术场景没有本代现场证据；受控外部服务、Linux/Windows 实挂、独立解码及隔离库技术回归为有限证据，最终按适用门槛如实记录。真人使用/效率不是本版验收范围。

### CI24 已完成运行的观测记录

墙钟按 run_started_at 至最后完成 Job，首 Job 排队按同一时间差，Job 秒为已结束非 skipped Job 执行区间总和，非计费分钟。重跑列表时间异常不计算伪排队；不推断反事实节省。

| Run / attempt | 结果 | 墙钟秒 | 首 Job 排队秒 | Job 秒 |
| --- | --- | ---: | ---: | ---: |
| 48108820008 / 1 | 11/11 | 548 | 3 | 1442 |
| 48110933118 / 1 | main 11/11 | 142 | 3 | 919 |
| 48111632205 / 1 | 11/11 | 148 | 2 | 895 |
| 48112251675 / 1 | Common 取消、10 PASS | 743 | 3 | 1447 |
| 48112251675 / 2 | main 11/11 | 114 | 未知（API 时间倒挂） | 831（原始列表求和） |
| 48114442116 / 1 | Web 2 PASS、5 范围外跳过 | 112 | 2 | 108 |

S3 main 自首次启动至最终通过约 872s；记录实际取消和重跑，不将单 Job 请求视为已证实只使用一个 Runner。#389 已合并 `ab4ec31990d94529d0f00f41ee88c4a6efa5aa2d`；main [48115346476](https://github.com/sunxu/discavium/actions/runs/48115346476) 与最后的实际挂载补充、最终冷 L4、候选 ZIP 校验待完成。未发布、未部署。

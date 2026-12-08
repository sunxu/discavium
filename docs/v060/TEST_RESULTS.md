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

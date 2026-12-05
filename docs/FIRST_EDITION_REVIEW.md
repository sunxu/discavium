# 首版交付终审（Owner 已裁决 / 有限工程 CLOSED）

日期：2026-12-05。证据基线 main b3327b81c9289c116f1ee8fa3429ccde32cb4cc5，含 #131（CI 47537542829 三平台成功）。以 ROADMAP 已批准 V01–V09 为唯一功能范围，以 ACCEPTANCE 候选 A-001–A-031 为追踪线索（完整长期 A 项及验收参数尚未冻结），以 E04 §5.2、STATUS 历史记录为证据。不将候选场景全部视为首版义务，不重新裁剪已批准范围，不把未验写为 PASS。

## 1. 裁决建议

2026-12-05 Owner 明确批准：macOS ARM64 有限实际使用、Linux/Windows 工程预览；真实多碟、副本、离线及移动等剩余现场场景在实际使用中补验；首版工程建设有限收口并保留未验；进入许可证、依赖核查、版本号及分发方式准备。首版工程及第五阶段有限 CLOSED，E04 已执行专项有限收口；完整 V01–V08 验收与正式发布不标无条件 PASS，未验继续 NOT_RUN/HOLD。此裁决不授权自动部署、生产导入、停止已有服务、tag、Release 或 V09。

## 2. 首版矩阵

| 范围 | 首版适用 A 项（仅适用子断言） | 工程与实际证据 | 裁决及残余边界 |
| --- | --- | --- | --- |
| V01 | A-001/007/015/018/028 | 多根授权、手动重扫、独立身份/版本/位置、原地归组与校验；真实16文件单碟、34文件双根两设备、P2 双版本23文件；Web 归组及重启；原件保护 | 有限 PASS。实际离线恢复、移动、同一原始文件多个真实副本、全库规模 NOT_RUN；合成回归保留。瞬时稳定预分配文件不等于完成下载，继续仅扫描明确完成写入的根；不自动重绑跨设备未知身份。 |
| V02 | A-008/013/014/017/022/026 | 双核心独立实体、手工关联/解除、固定版本、原始标签审核；UI-C，合成双碟 Chromium；P2 真实同专辑两个发行版10/11轨、跨版拒绝与历史 | 有限 PASS。真实多碟 NOT_RUN；母带/制造变体、外部自动识别及精确复用等长期子项不在首版。 |
| V03 | A-009/019/024 | LOCAL_METADATA_ACCEPTANCE_PASS（继承、清除、原始来源、批量/父级恢复等）；15轨实际封面、UI-D；P2 编辑隔离及 B 封面恢复 | 有限 PASS。A 封面采用跳过，不等于功能失败；各类字段组合及其他环境非穷尽覆盖。歌词/复杂作品/扩展字段不纳入。 |
| V04 | A-002/003/020/027 | 独立解码、原压缩帧/PCM、精确大小、随机/跨区间/并发/EOF、合成超4 GiB、源错误及缓存测试；真实10/15/21轨；P2 30分钟活跃读取，P3 全21轨帧相等 | 有限 PASS。合成超大文件不等于真实超大文件；生产吞吐/长期运行无 SLA 或充分证据。 |
| V05 | A-010/016/023 | 来源/持有事实及历史、重复位置与离线合成回归；真实 A=rip、B=digital、两者 held；独立统计及 P3 恢复 | 有限 PASS。真实未知分类、同一原件副本不误计、离线持有事实 NOT_RUN；实体唱片详细管理、交易和愿望/缺失分析不纳入。 |
| V06 | A-004/020/027 | 稳定命名、只读单视图、快照安全刷新/忙碌、缓存；D03 三平台实际挂载，C3 macOS 十万首/发行版/独立合成源实际挂载；Linux/Windows 32轨 smoke；#127 Windows 保留设备名修复 | 有限 PASS。Linux/Windows 十万首 NOT_RUN；HFS+ 挂载点一次失败（FSKit 69），同一 HFS+ 库改 APFS 挂载成功，根因未唯一确定；推荐 APFS，不宣称 HFS+ 普遍不兼容。 |
| V07 | A-001/005/006/027/031 | 三平台实际挂载/读取/卸载及无 CGO 构建；Navidrome 0.58.0 macOS 真实15轨扫描、标签/封面、播放/跳转/切歌；Owner BT 原件保护专项 CLOSED；30分钟实际虚拟读 | 有限 PASS。未证明全长持续播放器、其他播放器/音乐服务器或 Linux/Windows 实际使用者流程；BT 吞吐不要求且未测，不宣称 I/O 无竞争。 |
| V08 | A-011/021/029/030/031 | UI-A–F 六入口及 Linux Chromium 回归，三平台候选包、配置校验及日志/诊断；P1 macOS 安装同 schema25 升级/回退；24→25 隔离迁移 CI；P3 36业务表异盘恢复及21轨重建；P2 有限资源释放 | 有限 PASS。生产规模恢复已获 Owner 批准延后；生产跨 Schema/在线切换、断电与长期负载未证。配置应用仍人工启动，不自动重启。 |
| V09 | A-012/025 及其他 A 项明确暂缓子断言 | 不启动，不改变长期基线 | NOT_IN_SCOPE；不得把 V01–V08 剩余现场场景移入 V09。 |

A-001–031 的首版适用部分在表中追踪；A-012 整轨分轨、A-025 外部资料流程明确暂缓；其余 A 项混有首版及长期子项，完整 A 项不做整体 PASS 计数。证据以历史实际版本为准，不能把最新 main 的所有代码都视为已在 Owner 本机运行。

## 3. 证据版本及支持矩阵（有限范围已批准）

- macOS ARM64：Owner 实测候选 5f8e0f74e4511debe52e152fdc0f83bbc73455d4（Go1.25.14、Darwin25.6.0、macFUSE5.5.0 为 P1 环境）；P2/P3 固定候选，不反推每轮驱动版本。建议本机有限试用，独立管理目录、APFS 挂载点、授权完成写入样本。十万首为另一个固定提交的独立短合成源容量验收，不是生产性能保证。
- Linux amd64 / Ubuntu24.04、Windows amd64 / Server2025：CI 原生构建及实际32轨 OS smoke；#127 CI 47530120217 验证设备名路径边界。依赖 FUSE3、WinFsp（CI 2.2.26323）；建议工程预览，不宣称实际用户播放器兼容或完整十万首。其他 OS/架构无正式支持承诺。
- 正式交付需从最终代码基线生成干净候选包并核对 manifest/-version；现场旧候选与最新 main 有 #127 等差异，不能声称已部署。旧 CI artifact 仅短期保留。
- 上述有限使用/工程预览分级已批准，不降低 V07 三平台功能建设范围。扩大为正式三平台支持前，先补相应现场验收及完整容量目标裁决。

## 4. 已裁决与待裁决

已裁决：BT 只验原件保护，不强制真实上传；生产规模恢复延至正式使用后，有限异盘恢复已通过。P1、P2 活跃负载、P2 双发行版、P3 有限异盘和定向工程终审均 CLOSED（仅各自范围）。

2026-12-05 Owner 四项裁决见 §1，已批准真实多碟、副本、离线及移动等剩余现场场景在实际使用中补验（不删除需求，不改 V09）。生产规模恢复此前已经批准延后。

Owner 已明确确认项目自身代码采用 [PolyForm Noncommercial License 1.0.0](../LICENSE)（SPDX: PolyForm-Noncommercial-1.0.0）；保留标准原文及第三方原许可证，源码公开非商业许可不等于 OSI 开源。待 Owner 决定：正式版本号、分发范围、签名/公证及正式发布授权；实际生产切换及扫描根仍须另行授权。未批准事项保持原状态。

## 5. 交付准备（进行中）

复用现有 CI 原生候选包和锁定依赖，不改产品架构、功能及 Schema。PR #132 CI 47538091368 实际三平台通过，构建记录 a47352b9eea18e02c79d3de566df810b73ee8b9c（PR 合并测试提交，非实际部署）；go version -m 显示 macOS 13 个、Linux 10 个、Windows 11 个实际依赖模块，锁定 go.mod 2 直接+11间接；三平台 npm ci 实际审计均报告 0 vulnerabilities（当时数据库结果，不代表 Go/标准库/后续漏洞或完整安全审计）。Web lockfile 非 dev 项6个（react、react-dom、scheduler、clsx、tailwind-merge MIT；class-variance-authority Apache-2.0），不能用 dev 标记证明实际 bundle 不含该代码。现有候选包仅含二进制、manifest、安装文档，无完整第三方许可通知；正式公开分发前补实际构建清单、原许可正文/通知义务、Go 标准库及模块漏洞核查、npm 审计，按适用风险决定修复或保留 HOLD。项目根 LICENSE 按 Owner 确认的标准 PolyForm Noncommercial 1.0.0 原文纳入；不添加未授权的权利人署名，不改变第三方许可。建议首个正式预览版本 0.1.0 或 0.1.0-beta.1（不冻结）；优先复用 GitHub 候选 artifact 和现有单文件交付，不建立安装器、自动升级或新分发平台；正式 GitHub Release 需另行授权。未获证据不判通过。


2026-12-05 交付安全及许可核查：#134 run 47538934577 artifact 15940173641（临时证据，非分发包）npm audit 全量与 omit=dev 均 exit=0/total=0，Go 1.25.14 三目标二进制均报告10项标准库漏洞（exit=3），13个链接模块及6个非dev Web 组件均收集根许可文件；另确认 Tailwind CSS 虽为 dev 依赖，CSS 实际导入。Owner 明确批准 PolyForm Noncommercial 1.0.0 与工具链升级。#135 合并 637e2ddd00c6，#136 合并 54a8e74e4754，标准许可证 blob 1a71cb64397535482ff19542d1093c0d4a6442d0，CI 47540320038 文档快通道实际跳过重型任务，push 47540367307 成功。#137 CI 47540410057 三平台完整测试、Linux/Windows 32轨实挂、候选运行及 govulncheck@v1.10.0 binary 均 PASS、No vulnerabilities found、Go1.26.11；合并 c3f034a28dc867a8fe49d50d115b796783e50251。不改 go.mod、go.sum、业务或 Schema；不外推完整安全审计或 macOS 新候选实际挂载。第三方许可交付候选拟复用 Vite7 build.license、实际二进制 Go 模块、锁定 Web 生产依赖及 Tailwind/Vite 辅助代码，复制原文和哈希清单。待本次三平台 CI 和实际候选清单检查；不以自动收集替代最终合规审核，不部署、不发布。

### 第三方许可打包与最终候选核查（2026-12-05）

#138 HEAD 42f0a14bbc123a5df609d4747946b1b6eb702a9d，CI 47541338925 三平台成功，合并 main e584a5fbfadf178af55c2cf20e6eee3eb7fde879。实际 Vite bundle 许可报告6项，额外收集 Tailwind CSS 与 Vite（共8个 Web 组件）；macOS/Linux/Windows 实际 Go 模块13/10/11，许可及报告文件39/37/38，均输出 DELIVERY_NOTICES_PASS、V08_DELIVERY_CANDIDATE_PASS、DELIVERY_GO_VULN_SCAN_PASS go1.26.11，Go 与 npm 当次检出0项；Linux/Windows 实际32轨挂载回归通过。PR实际合并测试提交 34f70fa458fe7d84c18a4d46736670cbefd30062，并非最终 main 或本机已部署版本。

复核 #134 临时证据 ZIP（artifact 15940173641）：Go 标准库及13个模块根许可为 BSD/MIT/Apache 系列及附加通知（modernc.org/libc 含 COPYRIGHT-MUSL/LICENSE-GO，memory 含附加许可证，x/exp、x/sys 含 PATENTS）；Web 8个组件根文件均存在，CVA 为 Apache-2.0，其他为 MIT 主许可，Vite LICENSE.md 含附加第三方许可。此复核针对先前固定模块及实际安装 npm 包的原文；#138 已按当前构建收集原文与哈希，不能把历史 Go1.25.14 标准库原文视为 Go1.26.11 当前交付物，也不等同全量法律或来源审计。外部驱动不随包分发。项目自身非商业许可不缩减第三方原许可证授权。

第三方许可打包工程 PASS；最终交付包核验仍 HOLD。无需再增加功能、扫描原件或机械重跑现场专项。下一步从当前 main 通过 Go CI 的 Run workflow 手动生成三平台短期候选 artifact；必须检查触发事件 workflow_dispatch、实际 HEAD/构建 Go1.26.11、三平台 CI 和漏洞结果。对三个真实下载包分别核对 manifest.revision/os/arch/bytes/sha256、项目 LICENSE 原文、安装说明、THIRD_PARTY_NOTICES.md、third-party-licenses/manifest.json 各文件路径与 SHA-256、实际模块和 Web bundle 清单；缺失、冲突或不安全归档路径拒绝交付。候选仅用于验收，不等于 Release；不自动部署、扫描生产库、重启服务、创建 tag 或发布。现有连接器无 workflow_dispatch 调用，需 Owner 手动触发（不需要额外本机测试或生产权限）；验收实际包后再裁决发布。建议版本 v0.1.0-beta.1，未冻结；公开分发、签名及公证策略待 Owner 决定。macOS ARM64 有限使用，Linux/Windows 工程预览继续有效；新工具链 macOS 实际 FSKit/生产升级未验证，不外推既有实挂证据。

### 最终手动候选包独立核验（2026-12-05）

Owner 手动 workflow_dispatch main，run 47542171601，固定实际构建提交 9238c65c52a2601291ba15ef7063a19131fe8842；scope=manual-candidate/full=true，三平台完整 CI 成功。三个原生候选均 DELIVERY_NOTICES_PASS、V08_DELIVERY_CANDIDATE_PASS、DELIVERY_GO_VULN_SCAN_PASS go1.26.11，Go 及 npm 当次报告0项，Linux/Windows 32轨 C3_REAL_MOUNT_PASS。下载真实三个 artifact ZIP（保留期至 2026-12-12 UTC），逐字节核查：

| 目标 | artifact ID | ZIP bytes | ZIP SHA-256 | 二进制 bytes | 二进制 SHA-256 | Go 模块 / Web组件 / 许可及报告文件 |
| --- | --- | --- | --- | --- | --- | --- |
| darwin-arm64 | 15941881725 | 9975787 | f2744a11e8bfdb84b826b625beb194f7f63ab5aca2f1e9a420bc901d20d13144 | 17934418 | 54d5edb78ca8235e61d062f9b421c13d9ddc6f79301fd236ba0b72cead01edd6 | 13 / 8 / 39 |
| linux-amd64 | 15942007508 | 10229549 | a5cda6fbf99e82ba1350a9328575241a956c10ea8c3c0f138fe5e7cf7f1449b3 | 18599978 | 836f2cddc175167c6d6534e97fbdc3c3579c351b9ffcab8658280180698b169a | 10 / 8 / 37 |
| windows-amd64 | 15942012526 | 10528551 | 61da12a88cd26b1b8c9158a5f15251cbb3f232ae5f65731e611db4ecf2166bba | 19047936 | 0db7238fb2245e514a10e412263fd3d635f3337a7b7e6a894df2a5e086801e2f | 11 / 8 / 38 |

独立核查：外层 SHA-256 与 GitHub digest 一致，ZIP CRC 全部通过，拒绝重复（含大小写冲突）、路径越界、符号链接/异常类型及超限；清单与所有普通文件集合一致；二进制实际大小/SHA-256、go version -m 实际模块、GOOS/GOARCH/CGO=0、vcs.revision、modified=false 及 file 格式一致；LICENSE 与标准仓库 blob 1a71cb64397535482ff19542d1093c0d4a6442d0 一致，安装说明 blob aa113b583af671a2b806d612ef5c7fbb5ed319ab 一致。Windows 两个仓库文本仅 CRLF 转换（LICENSE 131处、安装说明50处），归一换行后字节一致，保留原包未重打包；各第三方许可文件按包内原字节核 SHA-256，不归一。三包共享第三方文件哈希全部相同；与 #134 原始许可证据同路径可比文件分别28/25/26个逐字节相等；新工具链标准库许可及额外子包通知以本次真实包为准。Vite bundle 报告6项版本与许可标识匹配，8个 Web 包含 Tailwind CSS/Vite 补充；每个已列模块/组件均有非空许可正文，THIRD_PARTY_NOTICES.md 包含各版本。未执行下载二进制；原生运行证据来自上述固定 CI。FINAL_CANDIDATE_PASS all=3 cross_platform_shared_notices_equal=true。

有限最终候选包完整性、许可清单与安全扫描专项 PASS/CLOSED；并非全面法律/安全审计、签名认证、生产实际使用或新构建 macOS FSKit 实挂。首版工程有限 CLOSED，候选已可供 Owner 裁决。归档文档更新会改变 main，不改变本次固定候选的二进制或证据，不机械重建；如果决定改变代码、发行包内容或版本构建契约，需对最终实际产物重新核验。正式版本号、分发范围、签名/公证及公开 Release 仍未授权，不创建 tag，不自动部署、重启或扫描生产库。

### 首个公开预览版发布（2026-12-06 北京时间，CLOSED）

Owner 明确确认 v0.1.0-beta.1、GitHub Pre-release、PolyForm Noncommercial 1.0.0、原三个已验收 ZIP、macOS ARM64 有限实际使用/Linux 与 Windows AMD64 工程预览、本次不签名或公证并披露；V09 不启动。#140 轻量 CI 47542898441 成功（test skipped），合并 dacd9fb07e689c2070b1f407ba8a1bf172c1e8d8；归档不改变发行基线。Owner 运行发布脚本，VERIFIED 3、REMOTE_ASSET_SHA256_PASS 4（草稿和发布后两次）、RELEASE_PUBLISHED_PASS；不归档私人路径。

独立通过 GitHub API GET releases/tags/v0.1.0-beta.1 与 git/ref/tags/v0.1.0-beta.1 核对：[v0.1.0-beta.1](https://github.com/sunxu/discavium/releases/tag/v0.1.0-beta.1)，ID 470481396，published_at=2026-12-05T16:41:59Z，draft=false，prerelease=true，tag object type=commit、sha=9238c65c52a2601291ba15ef7063a19131fe8842。实际附件均 state=uploaded，三个 ZIP bytes/sha256 与上方固定候选完全一致，仅修改分发文件名为 discavium-<os>-<arch>-v0.1.0-beta.1.zip；SHA256SUMS.txt bytes=321、sha256=fea16cc6e172d4809cc24af837a2282049ebc4ad8dba6fc596f2fffd93d8a75c。未重编译、未重打包、未修改 tag 或 Release。公开发行附件已取代临时 CI artifact 作为下载入口。

发布专项 PASS/CLOSED，首版有限工程及有限交付 CLOSED；并非稳定版、全平台完整现场验收、全面合规/安全审计或签名身份认证。保留新候选 macOS FSKit 实挂未验、实际多碟/副本/离线/移动、生产规模恢复及其他系统完整支持边界；后续实际使用按授权补验，发现具体缺陷再最小修复。生产部署、重启、扩大扫描授权及 V09 仍未获批准。历史准备阶段 HOLD 由本记录覆盖；后续不重跑已验收候选或改动既有发行。

# 项目当前状态

更新日期：2026-12-06

## 1. 当前阶段

**阶段 0 有限收口（2026-12-06，PASS_LIMITED，阶段1 NEXT）：** #217 合并后 main `7f98d34835d74ff37bac13e9fa55f74cbe0b789e` / CI47640145629 SUCCESS。直接区间游标与共享 prefix（不先生成旧逐帧布局）16/24bit 12组整文件字节对照、12000随机读及重新索引通过，逻辑 plan bytes/run/frame 上限拒绝；最终加完整帧摘要、边界引用后16bit非对齐跨源描述符27432→720 B、单源14112→288 B（仅描述符），纯静音小案例216→432 B，非全面节省。正式 Go 最后一轮 20秒内存源1000份暖计划6.665ms、源读取0、heap delta2440192B、每计划两run/440B、共享 prefix1736B（单次，非SLA）。独立预算模型共享索引8704B只记账一次、活跃固定、句柄/读并发限额、失败/最终释放通过，不是产品资源实现。缓存实验1MiB容纳短样本216帧，4KiB请求2000次无缓存13750152B/1.678倍、热缓存597823B/0.073倍；64KiB预算12553764B/1.532倍。身份/size/mtime相同原地改写反证热命中仍返回已验证旧字节，关闭热缓存的完整帧 SHA256 正确拒绝；预编码边界加入原帧引用后，同stat改写也拒绝。缓存默认关闭；仅被访问帧摘要验证，正式产品授权/版本契约仍须集成，不宣称每读全文件重哈希。RFC9639 §9.2.7 原先接受首分区无残差及 -2^31 residual 两个CRC有效反证，修复后拒绝。mewkiz/flac v1.0.14 源码复核不引入（见 ROADMAP）。
 
实验分支固定 HEAD [98b5563](https://github.com/sunxu/discavium/commit/98b55638caa7d6583f3699ac5904475a59eb46ea) 的 [CI47641669825](https://github.com/sunxu/discavium/actions/runs/47641669825) 三个实际 Go1.26.11 Job146057226604/146057226637/146057226468 macOS ARM64/Linux AMD64/Windows AMD64 均 CORE_PROBE_OFFSET_PASS logical_bytes=4502774391 frames=149987 seek_checks=10000、CORE_PROBE_ROOT_PASS parent_escape/absolute_escape/replacement=true symlink=PASS；仅核心逻辑与根路径探针。Go1.23.2 早期原型 macOS/Windows 交叉编译通过，不是最终原生验收。隔离分支 [CI47641931888](https://github.com/sunxu/discavium/actions/runs/47641931888) 官方 Go1.26.11 Linux 工具链 artifact15984153577，ZIP 67852398B SHA256 26dc14672fedc3fbad8d14840309aeabf2000f086ec6a204c3cfc6e5e9074ee2，内tar SHA256 81611c8fae5537026b8d03c710788db536b1dd501362baeb9df0f8cadc105492，实际下载、双摘要核验、隔离运行成功。最终完整原型 go vet PASS、go test 8.368s PASS、定向 race 7.560s PASS，普通测试可选fixture/性能SKIP不作PASS。另独立 direct-player fixture 815529 samples/589600B/13runs，ffprobe 18.492721s title/album 正确，FFplay Xvfb/dummy audio实际时钟1.97→7.88→3.67、exit0；未验真实声卡、Navidrome、封面及挂载。证据包 `discavium-v030-t4-closure.zip` 63020B SHA256 `3b0be899a0587babc68495b68e594e063316a1c40ab9742b71ead10575d3e155`（源码、实际日志，不提交产品）。本轮未改变产品代码或依赖、未合入实验分支、未部署发布。依据任务书阶段0有限风险退出证据，允许阶段1独立核心开发；完整三平台原生FLAC、实际产品版本绑定、持久属性、资源压力及真实挂载/播放器保留阶段1/2门槛，不能降级为发布可选项。

**v0.3.0 阶段0 T4 续验（2026-12-06，隔离原型有限 PASS，产品门槛仍 HOLD）：** #216 合并后 main `6de154a68ad5f6b7d9e7f69d8469264042d76c36` / CI47638614662 SUCCESS，开放 PR 0（开始续验时）。Linux AMD64 Go1.23.2、flac1.5.0、FFmpeg7.1.5 隔离副本；沿用 CUETools 行为契约独立实现。T4.4 三种间隙模式与多 FILE 精确区间通过；六采样率 HTOA 24/24、声明静音4/4、异常13/13、另6种不安全已绑定路径拒绝、独立 HTOA 文件及 INDEX02 证据通过。10个实际源区间双解码器 PCM 一致。复合 ReaderAt 在44.1k/16bit与96k/24bit各5个输出（跨文件、声明静音归前/后、极短边界、纯静音）均独立双解码及重新索引通过，2000次随机读取、4个源文件摘要不变；静音 constant subframe、非末块至少16 samples，不完整物化派生音频。限同碟同规格已预绑定源、UTF-8 AUDIO、quoted FILE WAVE；真实源授权/版本绑定及产品多碟流程未验，POSTGAP/数据轨等拒绝。未执行上游 CUETools 运行对照。

T4.3 复合紧凑布局实验4组整文件字节一致、4000随机读取通过，旧描述符/紧凑描述符分别27432/720、10080/2160、13968/432、14112/288 B；仅描述符，仍从旧 View 投影，未证明直接规划峰值内存或完整缓存预算。T4.5 复现同长度同 CRC 的不同合法 FLAC payload，加入共享帧 SHA-256 验证后，旧索引 payload 随机读和边界解码均拒绝，不能替代实际文件身份/版本保护；新增 CUE/FLAC 有限 fuzz 127466/171099 次，最新普通测试、vet、定向 race PASS（五分钟性能另跑，播放器 fixture 本轮 SKIP）。同五分钟样本单次对照，索引逐帧解码未加/加入 payload 摘要时分别887.079/876.424ms、索引分配描述符188400/319440 B；顺序读35.214/48.115ms，源读取8935420/9688579 B；长 PCM、seek、变长块及原件哈希通过。20秒内存源随机读每规格2000次，1B/4KiB/64KiB 源读取放大2753.616/1.669/1.037倍；非磁盘或产品 SLA。后续须用直接紧凑计划及有界共享帧缓存解决短读放大，活跃计划不得被淘汰。证据包 `discavium-v030-t4-continuation.zip` 47899 B，SHA-256 `7f0fb207ac7e92f7a65d99a1c42eaa2a89753113c3c5db6dfacc1458097f837f`，包含隔离源码和实际日志（不提交产品仓库）。未改产品代码、未引入新依赖；T4.1依赖裁决、T4.3直接紧凑规划/资源上限、T4.5实际源版本保护、T4.6正式Go工具链及三平台、T4.7适用播放器补证仍待完成，不提前进入阶段1、不发布、不部署。

**V302/T4.4 CUETools 行为源码核查（2026-12-06，有限静态证据）：** Owner 指定参照 CUETools 同样处理方式。固定上游提交 [f2ec334](https://github.com/gchudov/cuetools.net/tree/f2ec33486c233827c39d782111bbcb657f24a7e9)。实际核查 CUEConfig.cs L101–102/L151（默认 preserveHTOA=true、useHTOALengthThreshold=true、GapsAppended）；CUESheet.cs L1170–1508（FILE/INDEX/统一时间轴、PREGAP 独立空源、POSTGAP 拒绝、顺序检查及轨长）、L3586–3655/L4072–4112（输出与长度采用相同 INDEX 分配、严格 >5s HTOA 阈值）、L4163–4200（空源走 NULL decoder）、L4155–4160（CD 输出 PCM 规格）。上游 Processor/License.txt 为 GPL-2.0-or-later，只参照行为，独立实现。默认间隙策略见 ROADMAP V302 小节；不照搬 CD 扇区补齐、截断等改变目标采样的行为，不丢弃原始 HTOA、不越权定位文件。未运行 CUETools、未执行产品 CUE 新测试或修改产品代码，T4.4 实测仍待完成，阶段0 HOLD。

**v0.3.0 阶段 0 启动（2026-12-06，有限核查，HOLD）：** Owner 已授权本轮 P0 及通过门槛后的普通增量；N01–N04 KEEP、V306/V308–311 为条件 P1，详见 [路线](ROADMAP.md)。远端核查基线 main `2b855b8a1def9b7552c96b3cbe9fd028b8765c44`，开放 PR 0；CI47634249412 scope SUCCESS、Common/test skipped（文档快通道）；beta.2 Release ID471058971、四附件大小/摘要与历史一致（本轮仅 API 元数据核查）。源码确认现有 virtual_track.go 明确拒绝非全轨采样区间；flac/view.go 保留原始完整音频帧；现有 virtual_attributes.go、virtual_snapshot.go 与固定内容版本关系可最小扩展，不重建挂载或管理系统；go.mod 1.25.0、迁移 001–031。

从历史文件库取得独立原型 ZIP 24372 B，SHA-256 `757f75d9b1ea421774c76c7618408636d378c8e206869e15227e923a35281c28`（源码、测试、test/race/performance 原始日志）；仅在 Linux AMD64 隔离副本验证，Go1.23.2 / flac1.5.0 / FFmpeg7.1.5。实际 go vet PASS；原型8组格式探针仅44.1k/16bit/4096 PCM PASS，另7组明确拒绝；新增 CRC 有效而预测溢出的畸形输入复现索引及完整帧复用错误接受（边界解码拒绝）。隔离副本改为索引逐帧验证 PCM 值、参数化双声道6采样率/16及24bit/块大小，8组各一个非对齐区间双解码器 PCM 一致，畸形输入拒绝；定向 race PASS。CUE 原型有限 fuzz 80833次/3s 未发现崩溃或区间断言失败；不是完整解析器安全审计。紧凑映射实验复用源 payload 前缀与每轨6个编码编号阈值：216帧、32个对齐区间、9614个偏移/定位检查通过；每个内部区间描述符64B，1k/10k/100k 描述符 64000/640000/6400000B，100k heap delta 6405016B、准备20.170ms（单次共享短源轻量模型，不含标签、边界、seektable、句柄、完整读取及生产 RSS）。历史五分钟性能不外推至逐帧解码或高解析度。mewkiz/flac v1.0.14（Unlicense）源码核查：frame.New 仅读帧头、Frame.Parse 解码全部子帧并分配样本；可评估作为有界帧解码复用候选，但未验证其畸形输入行为及依赖许可/漏洞，未引入依赖。隔离实验未提交产品代码。阶段0尚须完成正式 CUE/间隙策略、源稳定性及完整资源控制、格式/安全补证、Go产品工具链与真实播放器风险验证；本地 checkout DNS 不可用、无 /dev/fuse，未执行产品 CI 或真实挂载。保持 HOLD，不提前实施阶段1、不发布、不部署。


**v0.2.0-beta.2 已公开发布（2026-12-06 17:36:43 北京时间 / 09:36:43 UTC）：** Owner 明确批准，现场验收 #213 已合并 `9b3ad555f280bd376c7ff3c931f31990c5b630b5`、main CI47633727133 SUCCESS。Release ID 471058971，draft=false、prerelease=true，tag 实际指向冻结候选 `2a79f1e2986c7bc3309eb306e04e0306cb73e512`，见 [Release](https://github.com/sunxu/discavium/releases/tag/v0.2.0-beta.2)。按 AGENTS.md §2.4 统一标题、六章节、四列平台表和版本专属链接。一次性发布工作流首轮 CI47633935973 重新下载三原始ZIP并校验通过、创建草稿后即时列表未返回草稿，安全停止（StopIteration），未公开；第二轮 CI47634015603 / Job146032819866 SUCCESS，固定 ID 复用同一空草稿，重新独立核验三 ZIP 大小/摘要、manifest/二进制及114个许可文件摘要，实际 RELEASE_FROZEN_ZIP_PASS×3、RELEASE_FORMAT_PASS、RELEASE_DRAFT_VERIFIED、RELEASE_PUBLISHED_PASS；四附件名称/数量/大小/摘要上传后逐项通过才公开，发布后再次通过 API 验证实际 ID、tag、时间、标题/章节及附件。darwin/arm64 840317533、linux/amd64 840317587、windows/amd64 840317636，ZIP 大小/摘要与下述最新冻结候选完全一致；SHA256SUMS.txt 840317678，321B，SHA-256 `00502bdc748d9b6adb2665fc525204cfde48ad4d194beb6886c5eabaf47a1eb9`。历史两 Release 及八附件、公开时间和 tag 均未改变；未重编译、未重打包；一次性工作流未进入 main，发布后已从独立分支删除（提交 f1b0a7b360dd32ccea0648793f52cf7b3b4740eb）。UI-01～11 修复及本轮有限实际验收交付 CLOSED；Schema31、macOS ARM64有限实际使用、Linux/Windows AMD64工程预览，不扩大原支持范围。现场原件/卸载为 Owner 确认，总体真人效率、实际播放器播放/跳转专项 NOT_RUN。不自动部署、不切换本地实例，v0.3.0 暂缓。

**v0.2.0-beta.2 本机真实专辑验收及预览交付审查（2026-12-06，待 Owner 发布裁决）：** 最新冻结候选仍为 `2a79f1e2986c7bc3309eb306e04e0306cb73e512` / CI47630937901。#212 已合并 `2558d7cfed8aafa3da7655095a9d24f1848825d7`，main 文档 CI47631528709 成功；再次读取 GitHub artifact 列表，三个候选 ID、摘要均与冻结记录一致且未过期，未重构建。Owner 本机独立测试流程截图显示档案14成员、明确FLAC 10、非FLAC 4、异常0；UI-09重复审核折叠、UI-10九首缺轨建议、UI-11批量选择实际通过。提交后历史凭据显示发行版#1、保留1首、新增9首、固定10条关系，曲目及关系ID各10个无重复；虚拟预览可用10、不可用0、复用属性10、重算0。Owner 实际终端回传挂载文件数10，独立 flac 1.5.0 对十首全部返回 ok；随后明确确认现场原件完整性核验及正常卸载通过。未取得现场前后原始摘要清单、完整终端卸载日志或原发行字段/初始录入凭据前后导出，故现场原件核验/卸载记 Owner 确认，不追溯宣称整个历史操作过程字节不变；旧字段及凭据保护仍以三平台专项和真实浏览器合成回归证据为准。未执行真人总体耗时对照、实际播放器播放跳转专项或生产切换。现场核心闭环通过，建议有限公开预览交付，版本仍 v0.2.0-beta.2、Schema31；macOS ARM64有限实际使用、Linux/Windows AMD64工程预览，未签名/公证，原件保护与已知限制不扩大。未获发布授权，不打tag、不创建Release、不切换现有服务；v0.3.0 暂缓。

**v0.2.0-beta.2 最新冻结候选及独立包核验 PASS（2026-12-06，仍暂缓发布）：** #211 合并后 main CI47630247313 五Job全过，Common Job146020942324 实际15项公共测试、十轨及补齐专项、完整业务/MusicBrainz浏览器通过；三原生补齐专项通过。#210 合并 `2a79f1e2986c7bc3309eb306e04e0306cb73e512`，文档 CI47630305583、main CI47630545953 通过。Owner 手动触发 CI47630937901，冻结该提交，09:01:59–09:05:32 UTC（213s），scope12/Common123/Linux115/macOS105/Windows196s，五Job全过，manual-candidate/full_native=true，三原生各15项公共测试及 BETA2_LOCAL_COMPLETION_PASS，Common Job146023144983 六项 BETA2 浏览器标记（含 existing=1/added=9/fixed=10、取消无写入、丢失响应重试、旧凭据及原件不变）及完整业务/MusicBrainz通过。Linux/Windows D03与32轨C3实挂通过，macOS Runner未实挂；三原生候选启动/重启/备份、许可收集、实际二进制已知Go漏洞扫描（No vulnerabilities found）通过。实际下载三个原始 ZIP，独立核验外层大小/摘要、CRC、安全路径/非符号链接、manifest、二进制大小/摘要、Mach-O arm64/ELF x86-64/PE x86-64、go version -m（Go1.26.11、CGO0、revision、modified=false、平台）、实际Go依赖集合及114个许可文件摘要（darwin39/Linux37/Windows38）；内嵌Web由CI实际启动验收。非数字签名或全面安全审计。

| 平台 | Artifact ID | ZIP bytes | ZIP SHA-256 | 二进制 SHA-256 |
| --- | ---: | ---: | --- | --- |
| darwin/arm64 | 15979597276 | 10555173 | d97ba303afb806a01e8537d5764739fa71d6c429f01a80fff72a5cabe186061a | fcf1dabf2a86d1c9fb8a295e7e05fbcafa4969ce3ad7359fdc266ff5eb293901 |
| linux/amd64 | 15978849593 | 10817578 | b80dff49c19267f6432d5109521562d8242eb2793a4676b49fb64998efd799c8 | c681239df78e5a225c08409e43187ffc2b43039bb7a6a699c425b2ff35d12cfe |
| windows/amd64 | 15980120596 | 11122753 | 2bb1690cd745344d2453adb0635ac1024077be0c72893c7eea2dc32acdfe3ce3 | 73d94863f631efb83119a842e7353f603b03887d1b1b58785e173d3c7213eeb7 |

原始 artifacts 保留至2026-12-13；后续文档提交不改变冻结候选。旧候选 a733bfeb 已被替代，未重打包。下一步仅本机独立副本验收：新程序目录、现有测试库一致性备份的独立恢复目录、独立端口及APFS挂载点，Schema31不变；明确核对目标已有发行版、保留1首/补齐9首/固定10条关系及原凭据、真实虚拟FLAC解码/读取/正常卸载、原件不变。现场补齐与实挂、总体真人效率尚未验证；不切换生产、不打tag、不发布，v0.3.0暂缓。

**v0.2.0-beta.2 第二轮可用性修复（2026-12-06，Owner 已批准 UI-09～11，暂缓发布）：** 实际使用旧候选发现原始档案14个活动成员、10首明确FLAC、4个非FLAC文件、0待处理；原有发行版仅1首，另9首位置缺失，原始DATE多值冲突。此次截图仅证明实际来源选择及本地候选比较，不代表现场已补齐、实挂或总体真人效率已通过。#209（HEAD `fa47ee7acb221f546e01857a257731c2d2eed864`）已合并 `5550374606565b740130faaa6ab09374307968da`；不增加 Schema 迁移、依赖、外部来源或下一版本建设。
- UI-09 折叠重复来源和档案成员历史，预览后紧接本地候选与录入审核；UI-10 复用既有本地审核和曲目创建事务，仅对专辑标题一致、明确缺失且已有唯一碟内轨位、明确标题、不超声明总数的来源提出新增建议；UI-11 用户主动批量选择位置及标题明确相同的唯一已有目标和缺失建议，默认未选中、可逐项撤选，须声明归属范围和明确确认。不自动创建碟片，不自动推断整版完整，不覆盖发行日期、署名、已有曲目、初始录入凭据或其他发行版。
- 沿用 ConfirmLocalMatch、createReleaseTrack、confirmArchiveReleaseTx、confirmTrackAssetTx 和 local_match_confirmation：同一事务重算来源及目标结构、补齐证据，拒绝陈旧/重复/冲突来源，新增曲目、归属、固定音频和持久凭据一同提交或回滚。新增字段采用 omitempty 保留旧冻结请求摘要语义；同键重试返回历史凭据，不重新激活已解除关系。来源最多50、目标结构最多50碟/100轨，保持现有上限。
- PR CI47626152957 五Job全过，scope 明确 full_native=true/database-sensitive，三平台各15项公共测试通过；三原生 Job146008006877/146008006880/146008006962 实际 BETA2_LOCAL_COMPLETION_PASS（atomic、stale、declared_total、exact_sources、no_new_disc、old_receipt、replay、later_edit、backup、source_unchanged），对应新测试 TestReviewedLocalTrackCompletion；Common Job146008006856 实际 BETA2_COMPLETE_EXISTING_BROWSER_PASS（existing=1、added=9、fixed=10、no_default、batch、collapsed、cancel_no_write、lost_ack_replay、old_import_unchanged、other_release_unchanged、source_unchanged），完整既有业务及 MusicBrainz 浏览器通过。首轮 Go 格式失败已修正。PR 原生测试构建为合并测试提交，不是新的冻结交付候选。
- 合并后 main CI47627376607 三原生及 scope 成功，Common Job146011848351 在十轨录入后刷新、重新选择档案时等待批量审核入口超时（business.cjs:1484），未通过。#211 仅增3行浏览器测试：等待实际录入成功提示并断言对应 sessionStorage 冻结键清除后才刷新；未修改产品或放宽既有断言。HEAD `de0c8de82651bb49f4769522b7a5bb500df752de` / CI47627758067 五Job全过，Common Job146013109444 实际15项公共测试、十轨及补齐专项、完整业务和MusicBrainz浏览器通过，三平台 BETA2_LOCAL_COMPLETION_PASS；支持测试同步问题判断，不能据此断言所有偶发失败已消除。#211 已合并 `c46c4cbae20bb2bb350b667b207c348187aff2f2`，待 main CI47630247313 完整复核。
- 原冻结候选 `a733bfeb3b2a2d1f0a2e34632493bbb19d809bf4` / CI47623050155 保留历史完整性核验，不再作为当前发布候选，不重新发布或替换历史附件。新版须先核查 #211 合并后 main CI47630247313、文档收口，然后重新触发三平台手动冷候选及独立摘要/许可核验；现场使用独立恢复副本确认保留1首、补齐9首、10条固定音频及实挂、正常卸载、原件不变。当前现场补齐与挂载尚未执行，总体真人效率 NOT_RUN；公开发布、生产切换仍需 Owner 决策。版本号仍为 v0.2.0-beta.2，v0.3.0 暂缓。

**v0.2.0-beta.2 冻结候选冷构建及独立包核验 PASS（2026-12-06）：** Owner 手动触发 CI47623050155，冻结提交 `a733bfeb3b2a2d1f0a2e34632493bbb19d809bf4`，07:28:41–07:32:12 UTC（211s），scope4/Common109/Linux103/macOS117/Windows201s，五 Job 全过。manual-candidate/full_native=true，三原生各15项公共测试、其余 Go test/vet/build、无Web构建、实际候选启动/重启/备份、许可及二进制已知 Go 漏洞扫描通过（均 No vulnerabilities found）；Linux/Windows D03及32轨C3实挂通过，macOS Runner未实挂。Common 新增五项 BETA2 浏览器标记及既有业务/MusicBrainz全过。#206合并后 main CI47622600781五 Job通过，#207文档CI47622705603及main CI47622863488通过。实际下载三个原始ZIP，独立核对外层GitHub大小/摘要、CRC/路径/非符号链接、内层manifest、二进制大小/摘要、Mach-O arm64/ELF x86-64/PE x86-64、go version -m（Go1.26.11、CGO0、revision、modified=false、平台）及Go模块集合、114个许可相关文件摘要（darwin39/Linux37/Windows38）；manifest embedded_web=true已由CI实际启动验收。非数字签名或全面安全审计。

| 平台 | Artifact ID | ZIP bytes | ZIP SHA-256 | 二进制 SHA-256 |
| --- | ---: | ---: | --- | --- |
| darwin/arm64 | 15976955302 | 10549734 | d5914395a82e51410d832f9b051486ae8d2e9ea2171289e6c3bd8d2270ad3835 | fca318bd28bdd5515229efe7062507b969ca4d4af93fedd8c858ad9199369c54 |
| linux/amd64 | 15975479605 | 10812860 | 9a4c7156b147027573437105c846b77073bea1c7ffcbf124ccf1f8c20c6fad84 | 0fc405c317967b390b3e50fd0bd450994c901d5aec4aa1dea63c9116ee82a74c |
| windows/amd64 | 15976551972 | 11114568 | 442094b0b3cf5a1e298509bfcff3174ff1d871c59779abc77b689317fa5aa6d7 | bd18e53fe29f38a3962a1f1b19ea57539577d995091c964f9031c81ed8c24cca |

原始 artifacts 保留至2026-12-13，后续文档提交不改变冻结候选；未重编译或重新打包。下一步 Owner 在本地现有 beta.1 管理库一致性备份的独立恢复副本验收同 Schema31、现有档案/发行资料及十轨来源审核，保留旧实例/原件，不重复录入已有发行版；现场实挂/切换与公开发布尚未授权或完成，总体真人效率仍未验证。v0.3.0 暂缓。

**v0.2.0-beta.2 可用性修复（2026-12-06，Owner 已批准）：** v0.3.0 暂缓，基于 beta.1 实际使用反馈开展有限 Web 修复，不增加业务功能或 Schema 迁移，不改变原件保护、固定音频关系、人工确认、外部查询授权及冻结请求语义。八项修复已合并：
- UI-01 建档入口前移并提示下一步；UI-02 保存后保留当前档案，App 内跨顶部导航保留档案选择，可明确返回列表（此前保存后选择丢失的根因未复现，不声称已定位）；UI-03 批量选择唯一明确且已解析 FLAC 登记位置；UI-04 仅查询当前成员对应文件版本；UI-05 展示来源覆盖并对部分或未知覆盖另行确认；UI-06 发行详情折叠分组、优先归属与固定音频；UI-07 连续业务引导及凭据曲目数；UI-08 未有 MusicBrainz 初始导入凭据作为中性状态，其他错误正常报告。
- #205 HEAD `f7a9c0e06de6d90499f75de874200d4c3d1edc1b` / CI47620928090 五 Job 全过，合并 `8abea604e37ef14a88ef767cd17be709baeea633`，main CI47621209845 五 Job 全过；复用现有成员及 original_file_id 筛选 API，成员历史至多500条、每成员位置至多50（探测额外行）、明确来源至多50、读取并发4，超限不静默截断；非 FLAC 不参与录入，多位置/缺失/异常需人工处理。
- #206 HEAD `cc773d492b24990ea33890a60250d35ee0edd32a` / CI47622287564 五 Job 全过，Common Job145995893641 实际通过 BETA2_SOURCE_REVIEW_BROWSER_PASS、BETA2_ARCHIVE_NAV_BROWSER_PASS、BETA2_RELEASE_LAYOUT_BROWSER_PASS、BETA2_SOURCE_BOUNDARY_BROWSER_PASS、BETA2_TEN_TRACK_BROWSER_PASS 及完整原有业务/MusicBrainz 浏览器回归；合并 `a5c0c5096173ecd4688b945315d64d8952071119`。两轮主要失败为旧录入成功文案定位器、并发模拟响应路由重复处理，已修正测试；不把失败轮视为通过。
- 十轨合成独立编码 FLAC、2个非 FLAC 附件，全部位置在全库第一页之后；真实服务12次成员限定文件读取，1次批量选择+1次预览，10首实际录入凭据精确、未经授权的归属/音频关系0、源SHA-256不变。相对 beta.1 每轨成员+版本选择及一次预览的21次操作，限定环节2次（减少90.48%，旧数按既有交互计数，非本次旧版实测；不代表整体整理或真人耗时）。缺失、多位置、超限和读失败使用浏览器只读响应模拟，无写入，正常十轨复核使用真实服务。总体真人效率仍 NOT_RUN，不外推至真实收藏规模或完整发行覆盖。
- 后续门槛：主线 CI、手动全量冷候选三平台、冻结 ZIP 与 manifest/二进制/许可摘要核验；实际本机 beta.1→beta.2 同 Schema 31 独立恢复副本验收及已有部分发行资料补齐（沿用现有碟轨和音频关联能力，不自动补录、不重复创建发行版）。Owner 实际使用复核后另行决定公开发布；暂不签名、公证、打 tag、发布、切换本地服务或启动 v0.3.0。平台支持边界不因 UI 修复扩大。发布说明遵循 AGENTS.md §2.4。

**Release 格式统一（2026-12-06，Owner 已批准）：** v0.1.0-beta.1 与 v0.2.0-beta.1 标题和六章节已统一，专项 CI47617210540 / Job145979964824 SUCCESS，两个 RELEASE_FORMAT_PASS，原8个附件、SHA-256、标签指向、公开时间与预览状态不变；一次性工作流已移除（未进入main）。后续发布说明遵循 [AGENTS.md §2.4](../AGENTS.md#24-github-release-发布说明规范)，此处仅记录实际证据，不重复定义格式，不授权新发布或生产部署。

**v0.2.0-beta.1 已公开发布（2026-12-06 14:11:05 北京时间 / 06:11:05 UTC）：** Owner 明确批准，Release ID 470948859，pre-release=true、draft=false，标签实际指向冻结候选 `010373776a77b43134becb1fbf40f9e1ba0e8b63`，见 [Release](https://github.com/sunxu/discavium/releases/tag/v0.2.0-beta.1)。一次性独立发布工作流 CI47616606448 / Job145978049764 SUCCESS，重新下载手动冷构建 CI47613964415 的三个原始 ZIP，复核外层大小/摘要、内层 manifest 与二进制摘要后创建草稿，四附件全部上传及逐项校验后公开，实际 RELEASE_PUBLISHED_PASS；再次读取 Release API 核验公开状态、时间、四附件摘要一致。darwin/arm64 839738706、linux/amd64 839738700、windows/amd64 839738705，原始 ZIP SHA-256 与下述冻结候选完全相同；SHA256SUMS.txt 839738704，321B，SHA-256 2b25db615cadfbbad9f2e8db9d4c06277e3b4ba69e6e14b87a63f6940074cf18。一次性发布工作流未合并，发布后已从独立分支删除，不重建、不重打包。#202 现场验收文档已合并，main CI47616435221 SUCCESS。阶段5有限工程及现场验收、预览交付 CLOSED；总体真人效率 NOT_RUN，N01/N04有限保守中位未达50%，不宣称整体指标达成。macOS ARM64 有限实际使用、Linux/Windows AMD64 工程预览；未签名、公证，未部署或切换生产。后续实际问题按批准范围补验，新增建设另需Owner裁决。

**阶段5 macOS 现场跨版本升级与回退 PASS（2026-12-06，Owner 实际终端回传）：** P1_V020_ACCEPTANCE_PASS，Darwin 25.6.0 arm64 / macFUSE 5.5.0。已核验公开首版 `9238c65c52a2601291ba15ef7063a19131fe8842`（binary SHA-256 54d5edb78ca8235e61d062f9b421c13d9ddc6f79301fd236ba0b72cead01edd6）和冻结候选 `010373776a77b43134becb1fbf40f9e1ba0e8b63`（binary SHA-256 64dd28ebbc178673c7c0a9bad55c1a35bd88682e27bacb3eeba53d8bdb0a9bb3），均 Go1.26.11、CGO0、modified=false、embedded_web=true。复用已授权 E04 独立旧备份（17个原始文件、15首FLAC），真实新版恢复25→31、旧版独立恢复25→25；35张旧表核验范围含挂载保留表，34张业务表既有字段一致；原备份含1条历史挂载保留，正式恢复安全检查后仅清理恢复副本，挂载保留清空，原备份及原件SHA-256不变。fresh/upgrade/rollback 内嵌HTML及2个资源验证、旧管理API可读、15首实际虚拟FLAC SHA-256一致、正常卸载，PASS。前两次脚本只读预检因表数口径和错误要求旧备份无历史挂载保留而停止，第三版按正式恢复规则通过；不属于产品迁移失败，不改产品。仅脱敏有限现场证据，不发布原始路径、私人收藏或完整日志。#201主线CI47614665173已成功，冻结候选字节未变。阶段5工程与有限现场验收通过，待Owner明确裁决第二个公开预览 v0.2.0-beta.1；总体真人效率NOT_RUN及N01/N04有限中位未达50%仍如实保留，不宣称完整目标达成。不自动发布、打tag或切换生产；建议维持macOS ARM64有限实际使用、Linux/Windows AMD64工程预览及暂不签名/公证。


**阶段5 最终手动冷构建与候选包独立核验 PASS（2026-12-06）：** Owner 已手动触发 workflow_dispatch；冻结候选提交 `010373776a77b43134becb1fbf40f9e1ba0e8b63`，CI47613964415 实际成功，05:37:21–05:40:17 UTC（176s），scope4/Common106/Linux115/macOS89/Windows165s。scope full_native=true reason=manual-candidate，三原生各15项白名单与新增 N02 Top-5、其余 Go test/vet/build、无前端构建、依赖锁、实际原生包启动/重启/备份、许可及二进制 govulncheck 全过，Common 35个浏览器标记；Linux/Windows D03/C3真实挂载通过（各32首独立短FLAC采样），macOS真实FSKit挂载未执行。Windows冷安装 WinFsp 3066ms / FLAC 4170ms，Go test32s，冷Job165s不与暖目标直接比较。三个实际ZIP已通过连接下载，并在独立环境核对外层GitHub digest、ZIP CRC及目录安全、内层二进制大小和SHA-256、目标Mach-O/ELF/PE架构、go version -m的Go1.26.11/CGO0/revision/modified=false及平台、manifest embedded_web=true（实际CI启动已验证）、Go依赖集合与许可清单、所有114个许可及相关文件SHA-256（darwin39/Linux37/Windows38）；仅证实完整性与已知Go漏洞扫描，非签名或完整安全/法律审计。冻结产物：

| 平台 | Artifact ID | ZIP bytes | ZIP SHA-256 | 二进制 SHA-256 |
| --- | ---: | ---: | --- | --- |
| darwin/arm64 | 15972128360 | 10545755 | 7ea6dd73d6d5f501c066148c46484c401534717f8e3ee73513bb5a869ffaae7f | 64dd28ebbc178673c7c0a9bad55c1a35bd88682e27bacb3eeba53d8bdb0a9bb3 |
| linux/amd64 | 15973080713 | 10810459 | 8b758df319b3d5fcca70b799d5471617e4e9971272071ac918ab4f4daddd2428 | 1206dc4ccda7edb6479075e1af8018586baa4e71e05ba9a1fef3b7cd5c71e67d |
| windows/amd64 | 15972956358 | 11111952 | 755437edab4e6e641d1376d60504529f611d0cdf77d543fe38a2c38587c85000 | 3ff92eb107d774b855d2d85490ffc7e93b2eb35072060dd35e7baec4c24fc78d |

原始 artifacts 保留至2026-12-13；候选文件未重新构建或改变ZIP字节。后续纯文档证据提交不改变该冻结候选身份；若批准发布，必须使用上述候选commit及核验字节，不自动采用更新main或重新构建。#199最终普通CI47613397029已成功。N01/N04有限保守中位未达50%、N03有限中位达标，N02无可比真人基线，整体真人效率NOT_RUN；不将工程候选PASS视为整体目标完成。阶段5工程候选证据已齐，真实macOS现场跨Schema升级/回退、真实人工耗时、支持范围及最终发布裁决由Owner决定；不自动部署、切换、打tag或创建Release。建议维持预览性质及首版平台支持边界，等待Owner明确批准。

**阶段5 N09.3 补充 N03 有限导入效率 PASS（2026-12-06）：** #199 最终HEAD `e37322df15de3a1fa9cb5db2eaa1e8ba8de167c2` / CI47613397263 / Job145967972717 SUCCESS；先前实际专项CI47613232163 / Job145967447401亦成功（130s），两轮结果完全一致。1/3/10轨固定同一外部文字清单，旧版手工录入16/26/61→新版启用、搜索、查看、预览、确认导入10/10/10次（37.50/61.54/83.61%，中位61.54%）；实际填值8/14/35→2，POST请求3/5/12→5/5/5。真实Chromium、固定首版实际构建、新版真实Store及测试专用离线MusicBrainz来源，四发行标量、碟号、规范/原始轨号及标题一致，未授权档案归属及音频关系为0；新版额外外部身份/录音关联不算旧版等价对象，不测外部资料取得、人工阅读及真人耗时。首次专项工作流引号失败，后普通CI格式失败均修复，最终专项通过；普通CI47613397029收口时仍执行。#199已关闭不合并。N01保守中位42.31%、N04中位45.16%、N03本有限场景61.54%；任务口径不同，不汇总伪造N01–N04整体≥50%，N02无可比人工阅读基线、真人时间NOT_RUN。保持必要确认及最小范围，不为跑分扩大产品。下一门槛为固定main手动冷候选、三平台包清单及真实Owner裁决，当前连接无workflow_dispatch动作，未执行生产/发布。

**阶段5 N02 有限真值补充 PASS（2026-12-06）：** #198 HEAD `f17d0519609b0b5db1f47168620ec2df37f60876` / CI47612959894 五Job全过（scope14/Common105/Linux52/macOS50/Windows146s），合并 `bee1996923d0c9474320f7eac0e1b366f665d00d`。新增永久回归 TestLocalCandidateBoundedTop5：单碟10轨、双碟各1轨多语言/原始编号、无目录号数字3轨，各7个同名实际候选，六个干扰先登记、真值最后；同证据干扰保留，正确对象三例均第3名，三平台一致，N02_BOUNDED_TOP5_PASS known_truth_top5=3/3 candidates_per_case=7 unauthorized_links=0 source_unchanged=true；先前独立1/1仍过，合计有限4/4，不外推真实收藏准确率或自动身份确认。源文件数/内容不变、未知目录号不推定。仅测试代码，archive变更触发三平台全量；合并后 main CI47613259774 五Job全部成功（scope14/Common99/Linux83/macOS66/Windows149s）；三原生各实际通过15项名单及新增Top-5，Common浏览器35标记，适用挂载及交付漏洞扫描保持。N02 候选比较主要减少人工阅读/比对，首版没有等价自动证据比较，未构造虚假的真人操作基线。N03有限同文字/结构导入效率实验#199已实际完成，见下条。总体真人效率、冷候选与正式发布仍待验。

**阶段5 N09.3 补充 N01 有限效率证据（2026-12-06）：** #196 HEAD `6472a0cb0534b269c11eff56392492e06b5625f2` / CI47611933026 / Job145963339998 SUCCESS（88s），真实首版与新版浏览器登记并重扫3/5/10根，旧16/26/51→新9/11/16次动作（43.75/57.69/68.63%，中位57.69%）；按每条路径录入保守计数11/15/25次（31.25/42.31/50.98%，中位42.31%）。扫描请求数6/10/20不变，全部任务、未选根、原件SHA-256一致，无自动建档，N09_EFFICIENCY_N01_PASS。首次专项47611908149定位器超时失败，修正精确完成行后通过；普通CI47611933017成功。#196关闭不合并。N01此有限保守中位与N04有限中位45.16%均未达50%，不是总体人工效率或真人耗时，N02/N03同口径证据仍待核查，不减少确认。

**Windows 有限并行裁决：** #195 HEAD `43ed29f550f58d8abb79b05c85576c984074f239` / CI47611746913 / Job145962765150 SUCCESS（203s），同Runner同二进制三对串行/并发2：19014/19061、18802/19536、18867/20084ms，六次均65顶级PASS/9 SKIP，15项实际并行，覆盖一致，中位慢734.5ms（3.91%），KEEP_SERIAL。普通CI47611746859成功；#195关闭不合并，不扩大并发或Common、不改SQLite。未发布或部署。

**阶段5 N09.4 活跃并发有限 PASS（2026-12-06）：** #189 固定 HEAD `b553cb6b7391cd7f9e2a0036a65796c081644be2` / CI47608450347 / Job145952389486 SUCCESS，Job1846s，实际满时测试1800.07s。N09_ACTIVE_CONCURRENT_PASS mode=full seconds=1800 reads=7201 management_cycles=181 scan/candidate/batch_restore/replay/old_snapshot/rebuilt/no_unauthorized_links/source_unchanged=true active_handles=0。七次五分钟采样 Go GC 后 HeapAlloc 402920→507672B（采样峰567600B），HeapSys 11763712→11567104B，goroutines 3→3（采样峰11），FD12→12（采样峰14）；有限观察无明确持续泄漏证据，非RSS/CPU测量或无限期证明。合成样本实际持续管理与进程内虚拟读取，非生产、私人规模或实际挂载现场。普通三平台 CI47608450310 SUCCESS，#189 已关闭不合并。跨版本恢复、规模查询及活跃并发三项有限工程验收通过；整体真人效率与最终手动候选/发布仍未验。

**Common 精确扩容（2026-12-06）：** #193 HEAD `44ff0affdb7c56de5e60eec7f49a8bae96b895ac` / CI47610932829 五 Job 实际成功，scope5/Common108/Linux46/macOS62/Windows141s，合并 `f8ccba1a3dd4cffd59d257bf596e9e1e8e54e2a3`。公共名单由4扩至15，新增11项在前次main Windows实际测试计时合计6.31s；Common 逐项实际一次及35个浏览器标记完整，三原生15项均0，19项重点保留测试均PASS及原生包/许可/漏洞、适用挂载不变。Windows archive25.029s/Go test31s；前次39.769s/47s差异不能全部归因于名单。任意archive/MusicBrainz/FLAC/virtualmount目录变更及原敏感路径/手动候选全量复核；单一名单派生精确匹配，新增测试默认原生。主线CI47611209516 五Job实际成功（scope8/Common118/Linux79/macOS63/Windows134s），15项及35浏览器标记仅Common，原生包/许可/漏洞及适用实挂保持；Windows archive30.504s/Go test37s。详细见 CI_WINDOWS_OPTIMIZATION.md。未改变产品代码、原件、生产或正式发布。

**阶段5 N09.3 有限效率对照（N04）PASS / 总体人工效率 NOT_RUN（2026-12-06）：** #191 HEAD `1c16c319d43c411f0f52e4aa256b2b6d933236da` / 专项 CI47609439753 / Job145955489284 SUCCESS（104s），实际从固定公开预览提交9238c65c52a2601291ba15ef7063a19131fe8842和阶段5基线0661e903623f1c087b1765a84b6c044cfb604aaa分别构建嵌入Web程序；5/10/20明确发行相同厂牌任务，旧版实际脚本 UI 动作16/31/61、新版12/17/27（含入口、明确勾选、预览及确认），下降25.0/45.16/55.74%，中位45.16%；填写同值5/10/20→1，变更相关HTTP请求5/10/20→2（含只读预览）。全部最终字段与独立真值一致，未选不变，N09_EFFICIENCY_N04_PASS。脚本实际点击与控件动作不是人工时间/认知成本，不外推N01–N04总目标；此三案例全动作中位未达50%，不删安全确认、不额外扩建。#191 已关闭不合并。其他专项的同口径效率和真人时间待验。#189 30分钟实际活跃管理/虚拟读取专项CI47608450347短核验已成功，普通CI47608450310成功；长时仍执行，未标PASS。

**CI Common 独立优化：** #190 HEAD `308a621c6b5f95cc6707e08fe87178c1e3e7f809` / CI47609175358 scope + Common + 三原生全部成功，合并 `fbc67c4b032e4cc59e2e0046ac27efd0857a2b25`。macOS Common 四项明确白名单各一次、35个既有浏览器 marker；普通 PR/push 原生跳过四项，数据库敏感/未知/手动候选全量原生；原生挂载、包、许可及实际二进制漏洞扫描不变。详细证据及合并门槛见 CI_WINDOWS_OPTIMIZATION.md 和 AGENTS.md。主线CI47609499623 对应实际合并提交五Job全过（scope13/Common90/Linux52/macOS57/Windows147s），四项及35浏览器marker仅Common，原生包/许可/漏洞和适用实挂保持。Workflow创建至最后Job结束165s，累计runner359s，Windows固定原包缓存命中及校验通过；单次观测不证明稳定节省。手动冷候选、3–5次自然暖样本及服务端保护仍未收口；详细保护读取403，branch protected=false/rulesets=[]，不冒充服务端强制检查。未部署/发布。

**阶段5 N09.2 管理查询规模有限 PASS（2026-12-06）：** 实验 #187 HEAD `2c174bbc2d88854beec2e409ce8b4cfaa56f306e` / CI47608024724 / Job145951011803 SUCCESS（52s），实际 TestStage5ManagementQueryScale 11.61s；Go1.26.11 darwin/arm64，真实 Schema31 约束、索引、管理 HTTP handler 与 JSON。1k/10k/100k 发行各一碟一轨、同数登记文件、5%未归组；7类100条分页，每类20次新连接及20次暖请求，共840次独立编号真值全过，N09_QUERY_SCALE_PASS。三规模最慢冷/暖 P95 分别1.531/1.103、7.461/6.599、91.883/94.297ms。100k规模首页0.293/0.221、深页0.236/0.290、常见标题0.902/0.722、罕见目录号56.606/51.064、无结果48.583/48.665、未归组全部3.315/3.018、未归组目录91.883/94.297ms；数据库52,011,008B，建夹具2087ms，GC后Go存活堆2,121,376B（不是RSS）。批准候选冷≤3000ms/暖≤1000ms在此有限分布全部通过，不新增索引或优化。冷指新Store/SQLite连接首次请求、OS缓存未清且不含Open；不含socket、浏览器、真实文件读取，不能外推真实私人分布/物理磁盘冷启动。#187关闭不合并，普通实验PR CI47608024655在专项收口时仍运行，临时工作流不进入main。#185普通实验PR CI47607623986随后也实际成功。下一项有限活跃管理/虚拟读取并发观察、效率对照、候选交付仍未完成，不部署或发布。

**阶段5 N09.1 跨版本隔离恢复有限 PASS（2026-12-06）：** 实验 #185 HEAD `58cabf159b81a428283944cadb595fb87abaf7f1`、macOS CI47607624052 / Job145949750522 SUCCESS（62s）。固定首版发布提交 `9238c65c52a2601291ba15ef7063a19131fe8842` 实际编译运行旧版 Store/测试，复用标签、封面、人工归属、固定音频、收藏与历史夹具；N09_V25_FIXTURE_PASS schema=25 tables=35 virtual=1 source_unchanged=true。新版独立恢复实际 N09_CROSS_VERSION_RESTORE_PASS mode=upgrade from=25 to=31 tables=35 virtual=1 legacy_db_unchanged/backup_unchanged/source_unchanged/derived_rebuilt=true，旧版独立回退 mode=rollback from=25 to=25 同口径通过。比较35张旧业务表既有列及一首合成虚拟文件实际字节；新增业务凭据为空，未自动确认身份、未覆盖旧库或原件。实验 PR 已关闭不合并，临时工作流未进入主线；普通实验 PR CI47607623986 在专项完成时仍运行，专项结果不宣称其全量通过。限于固定发布源码及合成夹具，不是已发布二进制安装切换、真实解码/实挂或生产规模验收。阶段5下一独立增量为管理查询规模测量，实际人工效率/活跃30分钟并发及最终发行包仍待验；生产和正式发布未操作。


**阶段4 N04 有限核心 CLOSED / 阶段5 NEXT（2026-12-06）：** #180 HEAD `b8f2e4733f52c44468e8049f6b26de4c2e092c88` CI47603800258 三平台成功，合并 `e319f625594978a7eace08e1418d0695b119f473`，main CI47604234333 全量成功。031 只为既有父级批次增加明确集合、幂等凭据及原子恢复，不复制字段事实。#181 HEAD `8eab1a6a12e89e2344744b5ce7cff7228f879a75` CI47604540336 三平台成功，合并 `8e82dee3d14ca99a84c03cd5a018571e205e0b55`，main CI47604791559 成功；HTTP/Web 复用现有发行列表、跨搜索明确选择、预览、历史及恢复。同一标签页冻结请求，响应不确定同键重试。#182 HEAD `3b326a06bbac76da33f6c5a003d10b6bad4d7bbf` CI47604843583（Linux122s/macOS54s/Windows136s）成功，合并 `0a8778e6ca18c27451e0b7c2b3b3fb5ca346e867`，main CI47605065144 全量成功（130/56/158s）。#183 HEAD `1514574cd78fb1465107c8ff2cf19e42175d2324` CI47605112096（126/50/141s）三平台成功，审阅实际 diff 及日志后合并 `bf4e31bba4b7b7a7b28674bffb1406a5b9ea8214`；main CI47606978880 对应该 SHA 三平台全量成功（110/62/163s）。Linux 真正 Chromium 输出 N04_CONFLICT_NAV_BROWSER_PASS identified_release/member_navigation/zero_partial_restore=true、N04_RELEASE_BATCH_BROWSER_PASS explicit_set/cross_search/read_only/cancel_no_write/lost_ack_replay/restore/later_manual_protected/unselected_protected/restart/source_unchanged=true；Store/HTTP 输出 N04_RELEASE_BATCH_CORE_PASS explicit_set/read_only/stale_rejected/atomic_confirm/atomic_restore/later_manual_protected/child_restore_rejected/inherited/replay/backup=true、N04_BATCH_SOURCE_PASS initial_preview/initial_restore/adopted_restore/same_text_manual/mode_restore=true、N04_BATCH_BOUND_PASS exact_500/overflow_501_rejected/zero_partial_write=true，原 N03 及备份重建、原生包/漏洞和适用 Linux/Windows 实挂回归通过。限定日期、厂牌、目录号，最多20明确发行、500影响对象；恢复任一成员冲突整批回滚，保留人工来源和外部凭据。不新增通用批处理平台。

**阶段4 条件项裁决：** N06 KEEP/DEFER：collection.go 已有收藏事实、已登记目标覆盖、可空 VerifiedCompleteRips（独立完整原抓未知）；不将人工 whole 或音轨覆盖等同完整原抓，不额外建设固定目标/完整性分析。N07 KEEP/DEFER：verification.go 已有明确 locationID 的 SHA-256 基准/校验/冲突历史；无新增必须解决的副本或批量巡检缺口，暂不新增。N08 KEEP：现有选择/不可用状态/安全刷新，适用挂载回归继续，不增加挂载方式、格式或热路径。N05/N09 只随核心闭环建设；当前有限阶段4工程退出已通过，不认定全部长期 R/D/A 或真实使用验收通过。

**阶段5 有限执行顺序（继承 #142 已批准范围，不追加功能）：**
1. 升级/恢复优先：当前 Schema 31，首版发布 Schema 25；既有 TestBackupV24CompatibleRestore 已实际通过至当前迁移，但只有旧档案单行及未知收藏语义，TestBackupVirtualRebuild 和 N01–N04 新凭据备份回归已通过，不替代实际首版兼容。优先使用固定发布提交 9238c65c52a2601291ba15ef7063a19131fe8842 的隔离合成数据，验证 25→31 的独立恢复、旧库和备份不变、原件/身份/历史/封面/固定关系及虚拟字节一致；旧版本只能使用未迁移的兼容副本。先定向测试，若可用 CI 再做旧/新程序实际切换与候选运行，不碰生产。复用现有备份/恢复 API、迁移、样本夹具，不新建备份机制。
2. 规模查询：现有十万边界 TestPublicVirtualCapacityBoundary 证明选择/曲目上限，不证明管理分页时延；先复用 SQL 夹具，对 1k/10k/100k 发行和明确曲目分布测试实际管理列表、搜索与待处理查询，记录每组冷/暖样本及 p95、内存/环境、结果完整；批准目标暖≤1s、冷≤3s，未测 NOT_RUN，不机械重跑十万实挂。
3. 效率和正确性：现有 N02_FINITE_ACCEPTANCE_PASS known_truth_top5=1/1（有限真值，不外推），N01–N04 浏览器证据验证流程、原件及人工确认保护。复用固定相同目标/独立真值的 v0.1 与新版工作流，区分实际用户点击/输入/确认、业务请求和脚本耗时；实际人工操作中位数下降≥50% 为已批准候选目标，真人耗时/私人覆盖未测。保持未知和冲突，不减少必要确认。
4. 资源：复用首版30分钟真实读取、现有并发扫描/虚拟读取、共享限流和短事务回归；对新批量识别/元数据管理路径补有限30分钟活跃并发观察、资源/错误/原件证据，保持既有快照保护，不建监控平台。
5. CI/交付：Common 或其他提速仅独立工程验证，不降低原生实挂、独立解码、包运行及实际二进制漏洞扫描；当前 Windows main 163s，稳定提速未证。最终按手动候选构建核验三平台实际架构、版本、许可、哈希和包运行，真实平台支持/未验边界据实整理。正式发布、生产实例升级或私人资料现场仍独立 Owner 裁决。

上述阶段5新增专项实测尚未执行；不把历史或代码路径算作真人效率或新版本现场通过。不改发布 tag、原件或生产。


**阶段3 N03 有限核心闭环 CLOSED / 阶段4 NEXT：** #175 HEAD `8eb4107567a40de070ead09a01163552b89b3821` CI47569518335（Linux96s/macOS50s/Windows129s）三平台 N03_BINDING_CORE_PASS explicit/stale_rejected/duplicate_rejected/metadata_unchanged/no_derived_links/end_history/offline_replay/adoption_scoped/backup=true，合并 `dd642e6ed472565e5fd7dbe6e7552937c1022e86`，main CI47569804628 成功。030仅明确精确发行身份的活动绑定和解除历史，不规定一般映射一一对应，不合并实体；#177首轮CI47570224991 Linux候选受控输入异步断言失败，修复后HEAD `ba26ec2f46df214287da43fb6221ac4e84235814` CI47570627821（Linux109s/macOS37s/Windows122s）全部成功，N03_BINDING_HTTP_PASS explicit_intent/server_evidence/stale_rejected/forged_rejected/offline_replay/no_reactivation/scoped_history=true，N03_BINDING_BROWSER_PASS explicit/cancel_no_write/candidate_reused/lost_ack_replay/disabled_replay/no_derived_links/field_adoption/end_history/metadata_kept/no_network=true，合并 `6cf231be196b5c097e55dce927b06620349c705f`；main CI47602964414全量成功（Linux126s/macOS76s/Windows163s）。#178 HEAD `328ae400d2c830c92f6f9b052ae0003c34c4ef7b` CI47603038711三平台成功（Linux83s/macOS55s/Windows137s），实际 N03_INITIAL_PROVENANCE_PASS scalar_fields/inherited/no_fabricated_history/manual_same_value_protected/restore_chain/cleared/new_track_protected/backup=true，Linux N03_INITIAL_BROWSER_PASS actual_import/same_manual_value_protected/restored_baseline/evidence_visible/offline=true，原绑定、字段采用、原生挂载及漏洞扫描通过；合并 `b4a5bb97d1a3c8b15d1c59f57c70b89b7dc060c9`，main CI47603267259 三平台全量成功（Linux123s/macOS60s/Windows164s），上述核心及浏览器、共享限流/缓存、原生挂载和漏洞扫描实际通过。初始标量来源由不可变导入凭据及真实恢复链解析，不新增历史存储/迁移、不增加虚拟投影热路径查询；署名及录音结构仍以原始导入凭据留证，不声称每个当前署名行已单独绑定外部来源。

**N03.5 真实 API 有限验收 PASS：** #176 独立实验 HEAD `61bba4573b6c571844cdaadd24056315cd244839` / CI47569771880 / job145829670789，实际 N03_LIVE_SEARCH_PASS returned=2 count=2，N03_LIVE_DETAIL_PASS mbid=987f3e2d-22a6-4a4f-b840-c80c26b8b91a media=1，N03_LIVE_SMOKE_PASS public_only=true logical_requests=2 max_http_attempts=6 cached=true imported=true disabled=true offline_edit=true historical_evidence=true。官方 Examples 公开 Become Desert 样本，项目公开 Issues URL 作为维护联系入口；实际 Go Service/临时SQLite，非合成响应，不保留原始响应或私有资料附件；实验工作流不合并，#176已关闭。只验证该公开样本，不外推全球数据或私人收藏准确率。N03文字闭环限定四标量更新、精确发行身份及已批准核心资料导入；CAA及其他来源仍 HOLD。此前 main CI47568671293三平台全量通过（Linux106s/macOS49s/Windows171s）。正常CI仍有波动，不宣称稳定提速。按 ROADMAP 阶段3 退出项：外部核心字段语义、精确身份、明确采用、幂等/离线/缓存/错误/隐私、陈旧版本及人工保护均有实际证据，真实 smoke 已记录；有限核心闭环 CLOSED。N04 先复用现有单发行父级影响预览、字段事务、批次历史及恢复，扩展明确选择的发行集合（仅日期/厂牌/目录号）；不跨发行合并身份、不自动扩大范围。N05/N09 随实际闭环补最少导航和结果恢复，N06/N07 条件项按实际缺口裁决，N08 仅必要回归。真实效率、全库准确率、生产规模、最终交付保持未验。生产部署/私人原件/正式发行未操作。


**N03.4.2/N03.4.3 已合并（阶段3收口仍待核查）：** #172 HEAD `c25e04e46bc44383dcaec9f6b57b05150cf569ea` CI47567401288 三平台通过（Linux95s/macOS42s/Windows128s），实际 N03_FIELD_ADOPTION_PASS explicit_fields/source_stale_rejected/local_stale_rejected/unselected_protected/cleared_explicit/offline_replay/manual_protected/provenance_restored/backup=true，合并 `0f69d40db312ebfd2b0bddb0aa942ae0da1ead59`；main CI47567900528 三平台全量成功（Linux99s/macOS52s/Windows138s，mode=full），正向导入浏览器回归和漏洞扫描通过。#173 HEAD `bbca9b3b64f698eaa844b0bcca638ca4cd36ee56` CI47568361793 三平台通过（Linux123s/macOS51s/Windows172s），三平台 N03_FIELD_HTTP_PASS server_evidence/forged_rejected/source_stale_rejected/explicit_intent/offline_replay/manual_protected/scoped_receipt/no_network=true；Linux N03_FIELD_BROWSER_PASS explicit_fields/default_unselected/cancel_no_write/unselected_protected/lost_ack_replay/disabled_replay/manual_protected/provenance_restored/history_visible/no_network=true，原导入浏览器、原生挂载及漏洞扫描通过，合并 `801232c4b0a70713f82cddbef294bdfd57dd636c`，合并后全量 CI47568671293 尚待核查。029 将采用凭据与既有字段历史同事务提交，#173 接入现有导入凭据区和生效/当前/历史来源显示，单字段恢复保留原引用；仅已导入且同一明确MBID发行版四个标量，未选字段不改，未绑定手工发行版及初始导入字段的逐字段来源适用范围仍待有限核查，不隐式建立外部映射。真实联网 NOT_RUN，CAA HOLD，阶段4未启动；无生产或私人资料操作。正常CI耗时样本继续记录，不扩大优化。

**N03.3 CLOSED / N03.4 受控字段采用候选：** #170 首轮CI47565943864工作流命令截断、重复候选包导致失败，修复HEAD `74e9cc01e12197d30d082a38caf0e181f7c727c1` CI47566242367 三平台通过（Linux113s/macOS58s/Windows150s），Linux N03_POSITIVE_IMPORT_BROWSER_PASS explicit_confirmation/read_only_preview/lost_ack_replay/disabled_replay/one_release/history/no_network=true、unauthorized_links=0及真实Store标记通过；合并 `591fad30231fb00b8e262242ab8c5fd5cdcb8188`，main整合CI47566896403通过（Linux108s/macOS66s/Windows175s）。#171首轮CI47566185471通过，整合#170后HEAD `35ccb4b9b602fd91ddbf71c97feaa8705a6bd052` CI47566946024三平台通过（Linux113s/macOS41s/Windows145s），N03_FIELD_PREVIEW_PASS exact_identity/precision/ambiguity/unknown/manual_revision/cleared/read_only=true及正向浏览器回归通过，合并 `fcaf86e0cad4d48f1b5af0f6735937ef7a04c18a`。当前N03.4采用核心候选029：明确选中四个标量内的可采用字段，复用现有字段/模式历史、受控证据、同键离线重放及恢复，不写其他业务事实；Store测试及CI待验，HTTP/UI后续，手工发行版外部映射仍待核查。真实联网 NOT_RUN，CAA HOLD；不提前进入阶段4。CI优化专项不扩大，Windows仍有175s样本，稳定提速目标未证。无生产或私人数据操作。

**N03.3 受控导入增量已合并：** #163 HEAD `77904a6ba2af31f5c61c22727c4ba2622d74cbf4` CI47562582428 三平台通过（Linux101s/macOS59s/Windows144s），N03_IMPORT_CORE_PASS 实际通过，合并 `8ec4b370280865e00ae01c8679dcfa225499795a`；#168 HEAD `c2f47fd3c1a145a7a4c11115e2f562d2a3c0f1ca` CI47564599081 三平台通过（Linux123s/macOS69s/Windows171s），N03_IMPORT_HTTP_PASS server_evidence/forged_rejected/stale_rejected/explicit_intent/replay_offline/one_release/no_network=true，TestReviewedDetailCacheOnly 通过，Linux N03_IMPORT_BROWSER_BOUNDARY_PASS untrusted_response_rejected/no_import=true，合并 `993a7c6da809aaf7a0ed2e11aacd3001d98de06c`。浏览器确认成功/丢ACK完整正向验收仍未运行（HTTP/Store 正向合成实际通过）；N03.3整合CI47565001391待核查，N03.4待实施；真实外部API smoke仍NOT_RUN，CAA HOLD。CI五项优化已执行验证及裁决：#164/#165合并、#166/#167实验完成关闭未合并，详见CI_WINDOWS_OPTIMIZATION.md；单次110s不是稳定指标。未执行生产部署或私人原件操作。

**N03.1/N03.2 CLOSED；N03.3 核心导入候选：** #156 首轮 gofmt 失败，修复 HEAD `6aa8058d08d9ced35a1501efb7fa026a39127221` CI 47560363940 三平台成功（Linux120s/macOS64s/Windows141s），N03_OFFLINE_CLIENT_PASS、共享限流实际测试及原回归通过，合并 `51cb1d083edeb0da0cdaa74fcc4925f1cd3a9411`。#159 HEAD `3cd881dfcd21d248066426962925981b19282e67` CI 47561356177 三平台成功（Linux110s/macOS59s/Windows161s），N03_SESSION_CACHE_PASS、N03_LOCAL_AUTHORIZATION_PASS、N03_QUERY_BROWSER_PASS 实际通过；合并 `01ad2af3cb4d0dbcfabd07b355b66b9590ae4fa2`。默认关闭、当前进程明确启用、公开联系入口、64项/16MiB临时缓存、搜索10min/合法空1min/详情1h、单外部请求槽，错误不缓存、禁用取消清除、无自动检索/归属/导入。N03.3 本次追加028，可信类型化来源及投影摘要、独立身份与不可变凭据，复用原事务、明确确认新发行，拒绝部分结构及陈旧证据、同名不合并、同类型MBID复用、不同值拒绝不覆写、零音频/档案关系；Store 合成测试待完整CI，后续受控HTTP/UI接入仍待实施。真实MusicBrainz API smoke NOT_RUN、联系入口有效性未验证、CAA HOLD。Windows计划#157及W01 #158已合并；W02 #160 单对照CI47561807728：overlap162s/serial170s，archive61.743s/39.155s，WinFsp30.973s/10.898s，保留原模式、实验已关闭；W03 #161 CI47562032618通过，V8/V9夹具事务化，Windows0.20/0.34s（此前整合5.69/9.58s），整体176s，合并 `dcfe72fcdfa91439140f094d5b56c3c9d42385d2`，#162备份夹具待验。稳定提速未验证。生产/私人数据未操作。

**N02.2–N02.4 已合并 / 阶段2 CLOSED：** #153 首轮 CI 47557619775 Linux 浏览器失败（新增审核凭据按钮使旧“历史”精确状态定位失效，Go TestReviewedLocalMatch 已通过）；独立 span 保留旧状态断言，最终 HEAD `357aed799dbc28eae5b6143ca1cea49f724e40d9`、CI 47558343949 三平台完整成功（Linux118s/macOS55s/Windows190s），TestReviewedLocalMatch、TestLocalReleaseCandidates、TestManualAssociations、TestAssociationTransactionPrimitives、TestBackupV24CompatibleRestore 均实际 PASS，Linux N02_REVIEWED_LOCAL_MATCH_BROWSER_PASS no_default_mapping/explicit_confirmation/lost_ack_replay/history_preserved/source_unchanged=true，Linux/Windows 实挂及三平台漏洞扫描通过，合并 `cda2da41e2bf307300b60c4d86e659860d238dc4`。#154 HEAD `c555507fdf7d99a7abf382ec1d0b381e39103ffd`、CI 47558463074 三平台完整成功（Linux103s/macOS57s/Windows214s），三平台 N02_FINITE_ACCEPTANCE_PASS same_title_10_11=true known_truth_top5=1/1 partial=true unknown=true duplicate=true shared_recording=true overflow_rejected=true unauthorized_links=0 source_unchanged=true，合并 `57f41edf8d29815533f1c6eb86ef0703eb869113`。本地有限真值只包含该独立固定合成真值1例，不外推全库或十个计划样本；无结果、未知、歧义及超限独立报告，实际人工效率与规模查询性能仍阶段5。按 ROADMAP 阶段2退出项逐项核对：离线/多版/未知/冲突/部分、固定版本及历史、明确确认/重复请求/纠错均有实际测试；合并后 main CI 47559175518 三平台完整通过，阶段2 CLOSED；N03 NEXT。027 仅新增审核凭据表与索引，无旧迁移变更；未进行生产部署、真实目录访问或私有样本验证。Windows CI 仍存在波动，不宣称稳定提速。现进入已批准 N03，仅 MusicBrainz 核心文字、先合成查询/详情/限流，再映射采用；真实网络 smoke 仍 NOT_RUN，CAA HOLD。

**N02.1 CLOSED / N02.2–N02.3 最小联合候选：** #151 HEAD `3f81e8599bf64a97dc77a8b88c6b616975516473`、CI 47556047772 三平台通过（Linux119s/macOS69s/Windows218s），真实 N02_LOCAL_CANDIDATE_BROWSER_PASS offline/explicit_sources/unknown/conflict/read_only/existing_release_navigation/source_unchanged=true，合并 `a2d218ae43a9c4ffa9338ab05b171579b224d298`。#152 HEAD `4e6f964c0c22e543fa72faf8c2ceaa2b34e4d155`、CI 47556320968 三平台通过，TestAssociationTransactionPrimitives/TestManualAssociations 实际 PASS，合并 `a8983ea041499feae7ec8e16cd3b99f758d81718`。合并后 main CI 47556640678 三平台通过（Linux116s/macOS48s/Windows164s），上述测试及浏览器、漏洞扫描回归通过。Windows 仍波动，未宣称稳定提速。N02.2–N02.3 候选复用共享关系事务，读取一致快照及有界候选摘要、确认重算；默认不选择固定音频，人工声明归属及明确选择0–50条来源，拒绝陈旧/跨发行版/同一归属内不同活动来源，原子写入关系和027追加历史凭据；同键重放不复活历史，原有解除入口保留，凭据按关系分页和只读详情。Web 冻结请求及同标签页恢复，新增 Store 回滚、陈旧、重启/备份恢复及浏览器确认/取消/丢ACK/历史测试；脚本语法独立通过，完整 CI 待验，不提前合并。阶段2退出仍需有限多版本/部分/未知/冲突/纠错验收及缺口核查，N03 尚未开启，效率实测阶段5。

**阶段1 CLOSED / N02.1 本地候选比较候选：** #150 HEAD `f929b8ec98413ff09c6d04c9a77895c2fad0e591`、CI 47555216010 三平台成功（Linux122s/macOS63s/Windows205s），真实 N01_DIRECTORY_REVIEW_BROWSER_PASS 与 N01_INCREMENTAL_SCAN_BROWSER_PASS（observed=3 unchanged=1 new_observations=2 repeat_unchanged=3 repeat_new=0 source_unchanged=true），原批量建档、幂等、顺序扫描、挂载/容量/漏洞回归均通过，合并 `d42666dc969eac90e8becd53dbfba5de9a7b8523`。阶段1功能退出完成；真实人工效率目标阶段5核验，不提前认定。N02.1 复用已选档案成员/固定登记版本、ArchiveTagSuggestions、SearchReleases、ReleaseCredits、Discs/ReleaseTracks，明确非空查询、最多50发行（超限拒绝）、结构最多50碟/100轨（超限未知），显示相同/不同/多值/未知、明确碟轨与标题证据，按相同证据数、不同证据数、ID排序（非概率）；导航已有发行版，不建立关系或修改资料。新增同名中文发行、目录号冲突、未知轨号、空结果、解除成员拒绝、原件不变及Chromium导航测试；完整CI待验。N02.2 后续绑定审核证据与显式归属/固定源确认，复用原有关系Store，不提前实现外部来源。

**N01.5 CLOSED / 阶段1有限收口候选：** #149 HEAD `18dcdae4cfbc8facb4a8c08edbb7241af2af2666`、CI 47554696449 三平台成功（Linux129s/macOS70s/Windows185s），N01_MULTI_ROOT_SCAN_BROWSER_PASS 与 N01_MULTI_ROOT_RECOVERY_BROWSER_PASS 实际通过，原建档/挂载/漏洞回归通过，合并 `ae8c6515d865d696fd6909652e21ef8535f6fa2a`。先前 TS2339 已通过显式 ScanTarget[] 修复。#148 HEAD `4dea4769989ba6b500281e0841f31a8bd82fc72c`、CI 47554025136 三平台成功，Windows 双退出码0、实挂/C3/漏洞扫描通过，合并 `2165e4ecf2e3473dae265bb57b4c7f57875c5ad9`；Windows并行区间71s（原79s），Job184s（原175s），合并后 main CI 47554734551 全过，Windows159s、Linux106s/macOS66s，尚无稳定提速结论。阶段1最后有限补充：复用已预览目录查询+固定来源证据，最多50登记位置、取51检测超限，重复身份/队列冲突整项拒绝；一键候选、仍人工确认，不扩建自动归组。新增 Chromium 目录边界/超限与新增/变化/未变化重扫计数、源SHA256断言；脚本语法已独立解析，实际 CI 待验。阶段2进入以此收口实际通过为准，不提前宣称效率目标达标。

**N01.4 CLOSED / N01.5 候选：** #147 HEAD `78ccfe825583aa2b0660bc7af3f09437b7a0beb4`、CI 47553554939 三平台成功（Linux111s/macOS58s/Windows175s）；Linux N01_MULTI_ARCHIVE_BROWSER_PASS explicit_queue/duplicate_excluded/partial_rejection/lost_ack_replay/successful_items_skipped/source_unchanged=true，原子建档、实挂及三平台漏洞扫描通过，合并 `4cce86b14b022ec662cac3d2ae5b0757a9462afc`。N01.5 复用现有 Web 单槽、ScanRegistered/Scan、持久任务及取消机制；1–10明确根顺序请求，逐根结果、明确拒绝继续、未知暂停、成功项从下一选择移除，未完成核对持久任务后明确重试，未新增后端/迁移/后台任务。新增 Chromium 多根重扫、新根授权、拒绝继续、丢 ACK 停止和原件保护断言，脚本语法独立解析通过，实际 CI 待验。同步独立 #148 优化 Windows 工具安装与 Go 验收重叠以及前置 JS 语法检查，手动交付冷构建保持串行，未确认实际提速。

**N01.3 CLOSED / N01.4 候选：** #146 最终 HEAD `3b4aa0c47db30f4a5dd6d31b2138e3f725978ca6`、CI 47552648487 三平台成功，实际 TestConfirmUngroupedArchive/TestAtomicArchiveHTTP/TestBackupV24CompatibleRestore 与 Linux N01_ATOMIC_ARCHIVE_BROWSER_PASS（explicit_confirmation/lost_ack_replay/page_reload/one_archive/source_unchanged=true），实挂及三平台漏洞扫描通过，合并 `d36c7bf1380dec6cf0b32fe60bd9f0801b3e9c34`。先前浏览器脚本变量重复已修复。该轮 Job Linux123s/macOS67s/Windows215s，均命中 Go 缓存，仍有 runner 波动，90–120s 非稳定达标。N01.4 仅复用已有候选及原子建档接口：逐档案审核入队、10档案×50成员上限、跨队列身份去重、一次明确确认、逐项顺序提交、成功与明确拒绝不重放、未知暂停、同标签页冻结恢复；无新增后端调度或迁移。未确认草稿不持久化；新增浏览器部分失败/ACK丢失及原件保护断言，脚本语法已独立解析，实际CI待验。下一增量多根顺序扫描；CI 前置语法检查单独处理，不混改业务工作流。

**N01.2 CLOSED / N01.3 候选：** #145 HEAD `56c7631fc606d95360c45d0800a49dd6c469d431`、CI 47551226945 三平台成功，实际 TestUngroupedSuggestions/TestUngroupedEvidenceHTTP 与 Linux N01_CANDIDATE_EVIDENCE_BROWSER_PASS、原生漏洞扫描通过，合并 `75ec2224f5b877441593528e46961942f705d6d7`。Go 暖缓存三平台实际命中，Job Linux 87s/macOS 54s/Windows 177s（#143 137/96/203s，单轮对照，最慢平台缩短 12.8%）；Windows 恢复约190MB缓存的 setup-go 30s、编译测试44s、WinFsp/FLAC安装29s，保留完整验收，不在本业务切片继续改 CI。N01.3 追加 026 迁移和独立创建凭据，复用 createGroup、未归组固定来源核查、版本冲突逻辑；1–50 个明确来源短事务创建档案、成员、请求哈希及不可变凭据；同键重试不恢复后来解除的成员。Web 先冻结 sessionStorage 请求、明确确认、丢 ACK 同标签页刷新重试；旧手工路径保留。新增 Store/HTTP/Chromium 回归及备份恢复凭据验证，待 CI；无现场访问、生产部署或原件写入。下一增量为多档案审核与逐项结果。

**N01.2 候选（待 CI）：** #144 CI 47550314440 三平台通过，Go 冷缓存均实际保存，合并 `bf59722eed5e833af568e7f8bc651770c06d7a34`；冷 Job Linux 142s/macOS 106s/Windows 239s，尚无净提速结论。N01.2 复用未归组分页、readVersionDetail、tagFields、suggestTagNumber 和原档案页；最多 50 个明确选中的原始文件（位置/身份/版本三元组）在一致事务中重验未归组登记观察，逐项显示原始专辑/艺术家/标题/碟轨、重复位置与未知/附属文件，不自动归组，不访问现场，不新建 Schema。新增 Store/HTTP/Chromium 断言；后续 N01.3 才进入原子建档与幂等恢复，仍需验证旧版本拒绝及原件保护。当前候选尚未通过实际 CI。

**N01.1 已收口（#143）：** 最终 HEAD `2b23565e578d0de2bf26e2eb8d9393c9c3405461`，CI 47549462387 三平台成功，合并 main `1052762ee2c92ede4b692c5b0bff4183fabfbadd`。实际日志核查三平台 TestListUngrouped / TestUngroupedPreviewHTTP PASS，Linux N01_UNGROUPED_BROWSER_PASS（read_only/directory/active_members_excluded/ended_member_visible=true），Linux/Windows D03 与 C3 实挂回归及原生候选、二进制漏洞扫描均通过。N01.1 CLOSED，下一增量为 N01.2 标签/碟轨结构候选，不自动确认。

**CI 性能优化（候选，待实测）：** #143 同一 CI 的 test Job 耗时 Linux 137s、macOS 96s、Windows 203s；Windows 无前端构建 50s、Go 编译测试 53s，日志证实 Go 缓存被禁用且反复下载依赖。仅调整现有 setup-go@v5 的日常缓存，按平台/Go 版本/go.mod+go.sum 区分；workflow_dispatch 保留禁用 Go 缓存及完整候选构建。所有测试、-count=1、锁定依赖校验、实挂、Chromium、隔离包运行及实时二进制漏洞扫描不变；不缓存发布产物或跳过完整验证。首轮冷缓存与后续暖缓存分别记录，比较含恢复/保存的 Job 总耗时；未测得净收益前不承诺提速幅度。缓存服务清单连接器不可读，不预先假设已有可复用缓存。

**v0.2.0 阶段 1 N01 首个增量（候选，待 CI）：** #142 已合并（main `d2b627b25bf16b6016c602603a6b10189106633f`，最终 HEAD `587b1d97fde6f41c1076ae47822d30d70028b0ff`，CI 47549120649 scope PASS/test skipped），阶段 0 CLOSED。N01 首先复用 listEntries、成员活动关系和 Paged：新增只读未归组文件查询、明确登记存储及目录预览、Web 入口和现有浏览器工作流断言。原始文件身份有任一活动成员关系即排除；解除最后一条活动关系后重新可见，历史不删除。目录及观察不证明同一来源，不自动创建档案或关联。无迁移、依赖、新任务引擎或原件写入。本增量不完成 N01 整体，后续仍需标签/碟轨证据、明确集合的原子建档及重试恢复。未执行实际新 CI 前不标 PASS。

**v0.2.0 接手（2026-12-06，战略及细化范围 APPROVED）：** Owner 已批准规模化收藏管理方向、N01–N09 规划框架和 MusicBrainz 首个来源；要求阶段 0 自主有限差距核查，减少 Owner 介入，Owner 随后明确批准 PR #142 最小范围、MusicBrainz 核心文字资料接入、候选验收标准及阶段 1–5 自主开发/审核/合格合并授权。固定 main `b15ed78bbd18debccad8c11ca1a9210a5a59ada2`，开放 PR 初始为 0，#141 已合并、公开预览未变化。已定向核查权威文档、目录树、25 个迁移、Store/HTTP/Web/CLI、测试及锁文件，结论及唯一细化范围见 [ROADMAP：v0.2.0](ROADMAP.md#v020-规模化音乐收藏管理approved)。已有单档案多成员事务、标签辅助多碟曲目录入、人工固定关系、专辑内元数据批量恢复、收藏统计及虚拟筛选/待刷新，均复用；N03 MusicBrainz 核心文字资料接入为新增，优先 CC0 白名单，补充数据暂缓，CAA 图片权利 HOLD。当前 main CI 47543971605 scope PASS/test skipped；冻结发行候选 CI 47542171601 三平台 PASS。直接联网和本地运行基线因隔离 DNS 无法解析 GitHub/MusicBrainz 标 NOT_RUN；官方文档/结构示例核查完成，未把历史 CI 或源码步骤算作新测试或真实人工耗时。阶段 0 仅规划文档，无业务代码、迁移、依赖、生产或原件操作；候选验收阈值已获批准作为建设目标，条件项仍按实际价值及证据取舍。PR #142 原 HEAD 57e1da58c2dd 的 CI 47548663458 成功；本次授权更新须核查新 HEAD 的适用 CI。合并后阶段 0 CLOSED、阶段 1 NEXT；不要求真实全库、外部账号或重复首版测试。历史发布及支持边界继续有效。


**最新发布状态（2026-12-06 北京时间，优先于下方历史记录）：** Owner 已确认 v0.1.0-beta.1 公开预览、分级支持、暂不签名/公证，实际发布成功；[v0.1.0-beta.1](https://github.com/sunxu/discavium/releases/tag/v0.1.0-beta.1)（Release ID 470481396，UTC 2026-12-05T16:41:59Z）。独立 GitHub API 核实 draft=false、prerelease=true、tag 指向 9238c65c52a2601291ba15ef7063a19131fe8842，四附件 uploaded 且摘要与已验收产物一致。首版有限工程、交付及发布专项 CLOSED，转入实际使用和缺陷维护；完整未验项继续 NOT_RUN/HOLD，V09 暂缓，无生产切换/扫描或重启授权。详见 [首版交付终审](FIRST_EDITION_REVIEW.md) 最终发布记录。此后文档历史中的待发布状态不再代表当前状态。

**最新状态（2026-12-05，覆盖下方历史阶段快照）：** 第一至第四阶段基础切片、E01–E03、C0–C2 及 UI-A–F 最小工程闭环均已收口；C3 macOS 十万首合成独立来源实挂 PASS，Linux/Windows 32 首 smoke PASS。UI-F #123 已合并，工程基线 5f8e0f74e4511debe52e152fdc0f83bbc73455d4。P1 macOS 安装与同 Schema 隔离升级/回退有限 PASS、CLOSED；并行工程终审发现的 Windows 命名缺陷 #127 已修复合并，定向终审有限 CLOSED；下一步为 [E04 §5.2 P2/P3 现场验收](E04_ACCEPTANCE.md#52-首版最终差距复核与现场验收计划)，BT 原件保护专项按 Owner 裁决有限 CLOSED；P2 持续活跃负载有限 PASS、CLOSED；P2 真实双发行版及基础收藏专项有限 PASS、CLOSED；P3 有限异盘恢复及21轨重建 PASS、CLOSED（HFS+ 恢复库/APFS 挂载点）；实际生产规模恢复按 Owner 批准延至正式使用后。真实多碟、实际副本/离线及其他支持环境仍未覆盖；Owner 已批准 [首版交付终审](FIRST_EDITION_REVIEW.md) 的有限收口及分级支持（macOS ARM64 有限实际使用，Linux/Windows 工程预览）；剩余真实场景实际使用中补验，未证仍 NOT_RUN/HOLD。首版工程及第五阶段有限 CLOSED，进入交付准备；#135/#136 文档快通道及 PolyForm Noncommercial 1.0.0 已落实，#137 Go1.26.11 三平台漏洞复验 PASS（0项检出），#138 三平台第三方许可打包工程 PASS、已合并；手动候选 run 47542171601 三平台真实 ZIP 独立核验 PASS/CLOSED（固定 9238c65c52a2）；正式版本、分发、签名及发布裁决待定。完整验收及正式发布仍待证据与授权。未获现场证据不标 PASS，不部署、不启动 V09 或正式发布。

### 历史阶段记录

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

- C02 第二增量：013 仅追加固定业务字段的投影状态历史，无第二套管理值。default 沿既有规则，cleared 抑制当前字段及其下级投影；inherit 仅曲目流派、作曲家、署名明确采用所属 Release 的生效值（保留原管理值但停用其投影，回到 default 可恢复登记值）。必填标题清除仅抑制投影，不删除实体标题。普通编辑实际改值退出原模式，未改值不隐式取消；明确原始采用即使同值也恢复 default。继承/清除状态可审计、重复操作幂等。恢复指定历史值及完整 C02 验收待后续。C03–C04 未启动；CI 47332453598 三平台 TestCoverStorage/TestCoverValidation/TestCoverHTTP 及 Linux C02/C01/B04 回归通过，PR #58 已合并（main f21fee1a3a25）。

- C02 第二增量首轮 CI 47327237958：三平台构建/后端通过，Linux Chromium 在状态切换后的曲目独立备注编辑超时。代码核查发现投影状态更新会重挂整个 MetadataContent，存在异步刷新丢弃其他编辑草稿的路径；修复为只刷新生效预览及状态历史，浏览器用例先填写未保存备注，再实际切换三种状态，逐次等待 UI 状态并确认草稿不丢失及保存成功。不修改后端语义，不降低验收条件。修复效果待 CI。

- C02 修复轮 CI 47328759151：三平台后端通过；Linux Chromium 已完成三种状态切换及界面核对，但读取备注输入框时 locator.inputValue 超时（非后端保存失败）。补充备注及多值 textarea 的稳定 aria-label，避免嵌套 label 随输入值变化影响定位；保留原草稿保护断言，并明确核查保存请求实际 comment 与 204 响应。同步更新表单说明，区分管理值和投影状态。未放宽验收条件；CI 47329495262 三平台及 Linux Chromium 全部通过（含草稿、PUT、204、实际保存与 C01/B04 回归），PR #55 已合并（main bdbb15293c68）。

- C02 第三增量：014 仅为既有字段历史追加恢复引用与侧别（value/baseline）。复用原字段更新及来源审计，指定历史必须属于目标对象；baseline 取该字段首条历史的原值，不虚构原始来源。恢复固定历史值及其来源无需原件在线，不是新采用；现有校验失败回滚，重复同值同源同模式不产生新历史。恢复默认投影状态，旧历史不覆写。署名历史恢复仍待本切片后续增量；CI 47330249124 三平台及 Linux Chromium 通过，PR #56 已合并（main 712d87018b40）。C03–C04 未启动。

- C02 第四增量：015 只给现有两类署名历史追加恢复行引用；用户明确选择同一对象历史行及完整顺序（可选空列表解除署名），不以时间戳推断过去快照、不重新识别艺术家、不读取原音频。复用既有有序署名事务，恢复原身份/文字/角色/连接语及来源，恢复默认投影模式；未改变位置及同值同源重试不重复历史，空列表解除由原有 ended_at 留证。历史记录跨对象拒绝。CI 47331052727 三平台及 Linux Chromium C02_BROWSER_ACCEPTANCE_PASS、C01/B04 回归通过，PR #57 已合并（main a6016a57b358）。C02 有限工程收口；真实曲库验收保留 C04。

- C03 首增量：016 有界原图 BLOB 按 SHA-256 去重；独立 Release/Track 封面选择历史，默认曲目继承本发行版，可独立选择、清除、恢复默认或指定历史。仅本机二进制上传 JPEG/PNG，8 MiB/4000 万像素、完整解码校验（限制并发完整解码为 1，拒绝动画 PNG），不重编码；普通 JSON 仍保持原限制。原件不在线也可读取已保存管理图；不开放任意路径、URL。内嵌图和登记目录图片的安全读取及来源引用、UI、专项验收待 C03 后续。C04 未启动；PR #58 已合并，CI 47332453598 三平台及浏览器回归通过。

- C03 第二增量：017 为既有封面历史增加固定来源位置/成员/版本/曲目/图片序号。复用 Pictures 的现场身份读取及 FLAC 描述解析，内嵌仅正面封面 type=3，目录仅所属发行版已确认档案或录入凭据档案的活动成员 JPEG/PNG。范围先查、事务外读取有限原图并校验、提交前复核登记与现场，复用原图去重和封面历史；同图异源单独留证，恢复不重读原件。无任意路径或 URL，无新依赖；CI 47333540592 三平台 TestCoverRegisteredSources、TestVersionDetailAndPictureObservation 等及 Linux C02/C01/B04 回归通过，PR #59 已合并（main 3e2618121145）；UI 及专项浏览器验收仍待后续。

- C03 第三增量：发行版与曲目详情接入独立封面区，显示管理状态、生效封面、实际归属及来源，独立上传、内嵌描述选择、登记目录图采用、清除/默认/历史恢复。复用原文件分页、录入凭据、图片描述及封面 API；活动成员 ID 仍明确填写（完整 V08 选择器不扩展）。局部刷新不重挂元数据编辑区。无新 Schema 或依赖；CI 47338003326 三平台及 Linux C03_BROWSER_ACCEPTANCE_PASS、C02/C01/B04 回归全部通过，PR #60 已合并（main 708d47550551）；C03 有限工程收口。真实曲库验收保留 C04。

- C04 首增量：单一 Release 明确选中 1–100 曲目，只读预览曲目标题、原始轨号、流派、作曲家、备注及适用投影模式；复用固定继承计算，列明前后管理/生效值、实际归属和来源。规范化请求与曲目/碟片归属、本地字段历史、模式修订号、实际父级相关字段及模式修订号绑定 SHA-256；无试写、无持久预览或新迁移。跨发行/重复/超限/无效值拒绝；编号约束、署名、封面、父级编辑影响范围及原子确认、批次恢复、UI、真实样本仍待后续，不宣称 C04 完整。CI 47339463585 三平台 TestMetadataBatchPreview/TestEffectiveMetadata 及 Linux C03/C02/C01/B04 回归通过，PR #61 已合并（main dd9bc6a83f36）。

- C04 第二增量：018 仅增加批次幂等凭据及既有字段/模式历史前后引用。确认在同一短事务重新计算预览，核对 token 后复用 applyMetadataValue/setMetadataModeTx；任一曲目失败整批回滚（含凭据和历史），同 request_key/规范化请求/预览/发行版重试返回原凭据，不重放旧修改。保留无变更项但不新增字段历史；不同内容使用同键拒绝。按所属发行版读取凭据，为后续安全恢复保留确切历史引用；未建立快照、任务调度或第二权威值。批次恢复、其余字段/父级影响、UI 和真实样本仍待后续。CI 47340523758 Linux/Windows 通过，macOS 下载依赖 HTTP/2 INTERNAL_ERROR，原提交失败任务重跑通过；PR #62 已合并（main 33c3fcb31299）。

- C04 第三增量：019 仅增加批次恢复时间及新字段/模式历史引用。一次事务先检查所有实际变更项的所属发行版和提交后最新历史 ID，任何后续独立值/模式修改均拒绝整批恢复（含往返修改）；未变更项不写入，其他字段不覆盖。复用原字段恢复及来源证据，首条历史原值为登记基线，恢复原本地模式，继承按当前父级计算而非冻结旧生效值。恢复后重试返回同一批次凭据，不重复写入。CI 47343446404 三平台 TestMetadataBatchRestore/Confirm/Preview 及 Linux C03/C02/C01/B04 回归通过，PR #63 已合并（main a1175897b9fc）；UI、批次列表、其他字段/父级影响及真实样本仍待后续。

- C04 第四增量：曲目规范编号纳入已有批次预览/确认/恢复；仅可空正整数或对应投影模式，不自动重排。同碟多个目标同号、已有其他曲目占位、超过声明轨数明确标出冲突，确认拒绝；目标碟片声明总数及字段历史、占位 ID 纳入预览 token。不同碟片同号合法，NULL 不占位；仍复用既有编号约束和恢复事务，不改 Schema。CI 47344612880 三平台 TestMetadataBatchNumbers 及既有批次、浏览器回归通过，PR #64 已合并（main 451ea6e52641）。署名、封面、父级影响、批次列表/UI 和真实样本仍待后续。

- C04 第五增量：有序曲目署名整体替换/明确清除/显式继承/默认模式纳入已有批次，020 仅保存前后及恢复的活动署名历史 ID 顺序与最大历史 ID（不复制署名值）。复用既有身份及字段校验、署名关系写入、C02 投影及历史恢复；预览核查 Artist ID，绑定实际父级署名和模式修订号及本地隐藏署名历史，恢复核对后续变更并恢复旧来源及模式。CI 47345559449 三平台 TestMetadataBatchCredits 及既有批次、浏览器回归通过，PR #65 已合并（main 16acba85277c）。封面、父级影响、批次列表/UI、真实样本待后续。

- C04 第六增量：曲目封面批次限定所属 Release 已管理的正面封面历史选择、明确清除、恢复默认继承；021 仅增加跨层明确选择引用与批次前后/恢复的封面历史外键，原始来源仍保留且不重新采用原件。不接受全库图片 ID、其他发行版历史、批次内上传/解码；预览列出本地和生效封面、绑定父级历史，确认与恢复沿用既有原子/幂等保护，恢复按当前父级生效。无重复 BLOB 或新依赖；CI 47346963850 三平台 TestMetadataBatchCovers/TestCoverRegisteredSources 及既有批次、浏览器回归通过，PR #66 已合并（main 8bd36bde658d）。父级影响、批次列表/UI、真实样本待后续。

- C04 第七增量：单一 Release 或其所属 Disc 的单字段父级影响只读预览，完整枚举所属碟片/曲目（最多各100，超限拒绝、不截断），支持父级基础字段、署名及发行封面历史选择，复用 C02/C03 投影及既有校验，列出前后值、继承/覆盖、未受影响对象、编号/声明总数冲突及精确依赖 token。无新迁移、无试写。CI 47348034982 三平台 TestParentImpactPreview 及既有批次、浏览器回归通过，PR #67 已合并（main 82b27cc5db59）。父级确认与恢复凭据、批次列表/UI、真实样本仍待后续。

- C04 第八增量：022 复用既有批次头、全局请求键、凭据读取/恢复入口，增加一个父级历史引用项及确认影响对象清单（不复制子级值）。同一事务重算完整父级预览、校验 token/冲突、单次修改父实体；子级投影随继承变化，不逐曲目覆写。恢复复用字段/模式/署名/封面原历史与来源，拒绝父字段后续独立修改，按当前子级继承及约束生效；恢复范围仍受限。跨类型同键拒绝，故障回滚及重试不重复历史。CI 47350900787 三平台 TestParentImpactConfirmRestore 及既有批次、浏览器回归通过，PR #68 已合并（main 5585240cd914）。批次列表/UI 和真实样本待后续。

- C04 第九增量：统一批次摘要游标分页及既有详情/恢复接口接入发行版详情；复用 Disc/Track 分页明确选择（跨碟、最多100）、有序列表/署名编辑器及本发行封面历史，显示前后管理/生效值、继承、冲突、来源和历史引用；确认前冻结请求于 sessionStorage，结果不明同键重试，明确首次拒绝重新预览。确认/恢复后刷新详情，操作前提示保存其他草稿。无迁移、新依赖或扩展后端业务范围。CI 47353098435 三平台 TestMetadataBatchList 及 Linux C04_BROWSER_ACCEPTANCE_PASS（multi_disc/conflict_preview/lost_ack_replay/track_restore/parent_impact/parent_restore/history/restart/source_sha256_unchanged=true），C01–C03/B04 回归通过；PR #69 已合并（main df94fb0fbcd4）。真实曲库仍待验收。

- V03 收口验收入口：TestLocalMetadataAcceptance 复用 DISCAVIUM_ACCEPT_ROOT、有界原件 SHA-256 前后快照、独立临时管理库、既有登记/发行审核与重启检查。真实 ALBUM 标签采用、来源、父级清除/恢复、过期批次拒绝、曲目批次与封面批次恢复、实际图片字节及继承、凭据重启重试；内嵌/目录候选各最多成功采用一张，至少一类满足限制才通过，缺失另一类明确记录布尔值。CI 用原双碟独立编码样本调用同一入口，不能代替 Owner 真实样本或实际本机浏览器核验。Owner 运行 go test -mod=readonly -count=1 -v ./internal/archive -run '^TestLocalMetadataAcceptance$'（保留已授权 DISCAVIUM_ACCEPT_ROOT）；仅回传汇总 PASS 行。完整 V03 与 V01/V02/V08 未完成项保持 HOLD，不启动第四阶段。PR #70 已合并（main 8527513425f6）；首次 CI 47354281248 的 Linux 验收断言误将曲目自身管理值视为父值，修正测试而非业务规则；CI 47354906292 三平台通过，Linux 实际 LOCAL_METADATA_ACCEPTANCE_PASS（3 文件、19868 B、2 FLAC、2 曲目、2 碟，embedded/directory/raw_provenance/inheritance/suppression/cover_bytes/batch_restore/parent_restore/stale_rejected/idempotent/restart/source_sha256_unchanged 均 true），C01–C04/B04 浏览器回归通过。

- 2026-12-04 Owner 提供实际本机输出：`LOCAL_METADATA_ACCEPTANCE_PASS files=16 bytes=271061102 flac=10 selected_tracks=10 discs=1 embedded=true directory=true raw_provenance=true inheritance=true suppression=true cover_bytes=true batch_restore=true parent_restore=true stale_rejected=true idempotent=true restart=true source_sha256_unchanged=true`；专项 0.32s，包测试 1.602s。真实单碟后端有限验收 PASS。未独立核验本机 HEAD、二进制或数据库；计数与前两阶段一致，不据此推断跨次哈希一致。
- Owner 本机 Web UI 有限验收：截图显示三新增入口、有序流派管理/生效值及修改历史、曲目流派默认→显式继承→明确清除→显式继承历史、登记目录图采用与来源/历史、曲目清除→默认后生效图重新显示；部分录入发行版加入两条临时曲目后，曲目批次确认和恢复凭据均显示两目标及新恢复历史，父级流派批次确认及恢复凭据列出完整 5 对象（1 发行版、1 碟片、3 曲目，碟片不受流派影响）；Owner 明确确认本机重启核验通过。截图未逐一展示恢复后所有字段值、确认前预览画面或未选中曲目实际值，这些断言由专项及 Chromium 实测补充，不归档私人截图、路径或标题。有限验收满足第三阶段基础切片收口条件，等待 Owner 正式批准；完整 V01/V02/V03/V08 保持 HOLD，第四阶段未授权。
- V08 交互欠账补充（不授权开发）：第三阶段 Web UI 为业务验收基础界面，不是最终交互。复用第二阶段既有 UI-01–06 欠账，不另建平行清单；发行版详情纵向过长、同名版本区分、封面候选/来源 ID 手填、曲目及批次往返定位、历史及生效信息分区、操作后滚动位置与草稿提示均需后续产品化设计。保持独立身份、明确版本/来源、历史恢复及原件保护；最终布局未冻结，不新增播放器或业务模型，不擅自启动 V08 全量重构。

### 第三阶段基础切片收口及第四阶段授权（2026-12-04）

- Owner 在已确认重启核验通过后指示按建议推进，批准第三阶段基础切片正式收口（CLOSED）。代码基线 8527513425f67300a730fe0c45099a33258ac26d；PR #71 文档证据合并于 6a6aae702386f1050ce9033f7ee8a4554bece9a9，CI 47365254908 三平台及 Linux 实际专项/浏览器回归通过。完整 V01/V02/V03/V08 继续 HOLD；不将当前界面冻结为最终版。
- 已核查历史实验分支固定 SHA 与文件清单、正式 main 的 FLAC 解析、固定源关联、元数据/封面投影及 ADR；第四阶段 D01–D04 最小范围见 ROADMAP。Owner 于 2026-12-04 明确批准按顺序开发。本 PR 仅记录授权；合并后启动 D01。已核查历史 flacview.go 的 ReaderAt 映射及正式 internal/flac.Parse：前者仅实验 TITLE/固定 RGB8 PNG，正式核心须复用 Parse 的块位置，不重复解析器；保留 STREAMINFO、验证 SEEKTABLE 与有界头部，采用固定输出规则及 int64 映射，补足实际标签/封面和源检查。不重做实验、不合并实验分支、不预建 Schema，不提前启动 D02–D04。

- D01 首个增量：从冻结 flacview.go 提取双区间 ReaderAt 映射，复用正式 internal/flac.Parse 块位置，不重写解析器。精确 int64 大小、保留 STREAMINFO 与结构/范围通过的 SEEKTABLE、固定完整输出 comments、可选已校验 JPEG/PNG 原图，未知色深/调色板不推断；原标签/封面/padding 不回退，暂拒绝其他 FLAC 块。测试并发任意偏移/跨区间/EOF、6 GiB 模拟范围、溢出/短源读、独立 flac 编码和实际解码 PCM/压缩帧一致。源身份/固定关联与生效字段映射留给 D01 下一增量，读取核心本身不承担文件现场身份验证。无新迁移、依赖或挂载。PR #73 已合并（main 046b8635cee9）；CI 47368989409 三平台核心通过，Linux 实际独立 D01_FLAC_CORE_PASS，macOS/Windows 独立工具未安装而 SKIP；C04 浏览器回归通过。

- D01 第二增量：固定 `VirtualOutputVersion=1`，仅 C02 实际生效值输出 TITLE/ALBUM/ARTIST/ALBUMARTIST、规范轨碟号、声明总数、日期、EDITION/LABEL/CATALOGNUMBER、GENRE/COMPOSER/COMMENT；有序多值，显式连接语保留、无连接语分组为重复标签，原始编号/角色/未知标签保留管理库不直接输出，不回退原件。OpenVirtualTrack 仅有效本发行版人工全轨关联，单一来源/单一当前位置，拒绝歧义/冲突/缺失，短事务冻结依赖、事务外只读源与管理图、复核登记和现场，原图 SHA-256 与实际 FLAC 解析观察一致性检查。ReadAt 无 DB 查询，前后核对现场根/文件/路径，失败锁定旧句柄，管理编辑不改变已有头部。真实播放器/资源测量仍待 D02–D04；现场观察不等于完整 SHA-256 校验。测试录入凭据不足、固定来源、输出抑制及图片、旧新句柄、多候选拒绝、未扫描变化及重扫旧关联保护。无迁移、新依赖、挂载。PR #74 已合并（main 569d853c79c8），CI 47370080012 三平台 TestVirtualTrackSource 及既有回归通过。

- D01 真实源合成验收：TestLocalVirtualTrackAcceptance 复用既有有界登记、标签审核、元数据/封面恢复及重启验收，在隔离管理库重新明确确认固定音频关系，逐轨从 OpenVirtualTrack 流式读取；核对实际压缩帧摘要、STREAMINFO、大小、有效标签及原图字节。可用独立 flac 时管道解码并比对 PCM 摘要（Linux CI 强制），不落盘完整虚拟文件；原件全文件前后 SHA-256 仍由既有 sampleSnapshot 验证。现有 CI 双碟 fixture 执行同一入口及既有 V03 标记。Owner 实际样本留待 D04 一并验收，不提前请求重复操作。PR #75 已合并（main 6936cae85855），CI 47370816735 三平台通过，Linux 实际 LOCAL_VIRTUAL_TRACK_ACCEPTANCE_PASS tracks=2 source_bytes=19790 virtual_bytes=3187 independent_decode=true frames_equal=true streaminfo_equal=true cover_bytes=true effective_tags=true source_sha256_unchanged=true，既有 V03 回归通过。D01 有限工程收口；真实用户样本及播放器仍留 D04。

- D02 首个增量：FLAC PlanView 精确派生大小与实际 NewViewPrepared 共享块长度/标签编码规则，独立 ValidateViewSource 复用源块检查；图片正文封装为不可变 PreparedCover，由多个 View 共享，头部仅保存小前缀/图片描述，读取跨前缀/图片/原压缩帧。未读取实际图片正文即可计算布局，源结构/现场有效性仍需实际核查。测试 PlanView 与输出长度一致、图片共享及跨区间；PR #76 已合并（main bd8b39ec3647），CI 47371457210 三平台 TestViewLayoutAndSharedCover、Linux 独立 FLAC 及真实目录/C04 回归通过。目录快照与有界缓存待后续。

- D02 第二增量：023 只保存每轨当前可重建精确属性（固定版本、实际依赖 SHA-256、头/文件/源帧区间），不存头部/图片/音频；依赖绑定实际源关系/位置/身份、登记结构、输出规则、有效 comments 与有效图片内容，排除重复扫描号/无关管理编辑。未变化现场检查但不重读 FLAC 头、不读图片正文；变化项复用 ValidateViewSource 和 PlanView，事务外计算、短事务复核精确依赖并保存。测试实际合成尺寸、重复扫描复用、父级流派只使继承轨失效、独立封面变化、重启/丢失重建及源现场异常。PR #77 已合并（main 535e6e80c447），CI 47372144010 三平台 TestVirtualAttributeCache 与 Linux 实际虚拟目录源验收/C04 回归通过。目录快照、有界缓存待后续。

- D02 第三增量：明确 Release 集合（初始工程上限 100 Release/1000 曲目，非生产容量），稳定带对象 ID 的跨平台路径、只读目录/属性索引及不可用曲目原因；逐轨准备，最后一次有界一致性读取核对完整目标和实际依赖，发布前可复核。快照仅冻结实际标签、图片描述、源观察及登记结构摘要；后续管理修改后旧快照的已有与新打开均保持旧投影，不读取当前可变值，源现场变化仍失败。按需共享不可变图片缓存（逻辑64MiB、空闲 LRU、活跃引用保护），头部前缀逻辑64MiB、128句柄、2并行构建，关闭/失败释放，不复制完整音频/头部，非 RSS/SLA。测试路径、同名隔离、共享资源及预算、旧新快照、局部失效、过期集合、不可用提示及现场变化。未挂载，规模与实测资源仍待验收。CI 待验证。

- PR #77/#78 三平台 CI 47372144010/47373077700 通过并合并；D02 快照真实样本验收：沿用 D01 样本入口，冷/热快照及属性复用、快照索引精确大小、共享封面与句柄归还；实际原始/虚拟帧摘要和独立解码沿用既有验证。记录冷/热构建及帧摘要读取时长（不设未经实测的生产 SLA）。CI 待验证。

- PR #79 CI 47374196652 三平台通过；Linux 真实编码双轨样本快照冷 12 ms、热 11 ms、属性复用与封面共享/句柄回收通过，原帧/独立 PCM/原件 SHA-256 不变。D02 有限工程收口；实际 Owner 曲库容量、性能及挂载实测 D04。
- D03 第一增量：平台无关会话门闩与发布状态机，正常卸载、忙碌拒绝、失败后保留旧发布、卸载未确认禁止新会话、新挂载失败待安全重试；未变快照无需重挂。仅模拟后端测试，尚未接实际平台及 CLI/API。PR #80 三平台 CI 47374941650 通过并合并。

- D03 第二增量：迁移 024 单库持久挂载路径保留，与扫描登记及存储重绑事务互斥；Linux/macOS 已存在的空规范目录、Windows 不存在的规范目录路径；原空目录/父目录身份再核对，正常卸载后才解除，异常退出保留安全栅栏。拒绝源库/管理库重叠、可观察的目录身份别名及挂载设备别名，未宣称抵抗任意恶意别名。路径保护 PR #81 已合并（bca64ede0313）；CI 47376238607 三平台通过，修正 V1 迁移数量断言。

- D03 第三增量：按 ADR 0002 接固定 Go-FUSE v3 commit 3bfb9cc9eb57（曾验证版本），只读内存目录及文件属性、按快照打开，原有 ReadAt 无 DB 查询；文件/目录句柄门闩、普通卸载，FSKit 不调用含强制卸载的上游 Server.Unmount，WinFsp 排空文件及目录句柄后停 dispatcher。只读节点显式拒绝修改，实际 OS 权限语义尚待真挂载，特别是 WinFsp 忽略 POSIX ro 选项。CI 47377613821 三平台锁定依赖、编译、TestReadonlyTree/TestMountTreeRejectsInvalidPaths 和会话状态机通过，PR #82 已合并（b2824bcf1051）。实际挂载仍待验收。

- D03 管理入口增量：复用本机 Host/同源写入校验、严格 JSON、显式发行版集合和挂载路径；虚拟文件预览、当前发布状态/未输出原因、主动检查待刷新、正常重挂载/卸载，CLI 启动参数。管理写请求保守标记需检查，不声称所有修改都影响投影，外部改动主动检查；服务退出等待正常卸载后才关闭库，不强制卸载。未增加自动挂载、自动重试发布或长期后台任务。

- D03 管理入口 PR #83 已合并（8c941017081b），CI 47378382342 三平台通过。PR #84 首轮 CI 47378823065 因 workflow 重复键及截断命令未创建任务；修复后 CI 47468288361 Linux 实挂与 Chromium 通过，Windows 驱动/编码工具安装及核心通过，但 WalkDir 将 WinFsp 根重解析点当作非目录。测试改为显式 Stat/ReadDir 已授权挂载根，再逐子目录 WalkDir，保留严格文件清单断言，不修改生产代码。最终 CI 47469895960 三平台通过，Linux 与 Windows 均实际输出 D03_REAL_MOUNT_ACCEPTANCE_PASS（independent_decode/exact_size/random_read/file_busy/directory_busy/old_session/refresh/read_only/scan_guard/source_unchanged/normal_unmount 全 true），Linux D03_BROWSER_PREVIEW_PASS 及既有真实编码样本与 C04 回归通过。PR #84 合并于 135ed85103f2616bde9f8ece12fb2560019fe0e3，固定为第四阶段有限本机验收候选代码基线。macOS 仅核心/编译通过，不把历史实验或 CI 当成正式 FSKit 实挂证据。
- D04 Owner 本机验收已具备入口：沿用此前已批准的 macFUSE FSKit（不重装已正常运行的驱动、不启用 kext、不降低安全策略）及 flac CLI。在干净工作树固定上述代码基线；先运行 `DISCAVIUM_TEST_MOUNT=1 CGO_ENABLED=0 go test -mod=readonly -count=1 -v ./internal/virtualmount -run '^TestRealMountAcceptance$'`，要求实际 darwin PASS；再沿用此前授权 `DISCAVIUM_ACCEPT_ROOT` 运行 `CGO_ENABLED=0 go test -mod=readonly -count=1 -v ./internal/archive -run '^TestLocalVirtualTrackAcceptance$'`，要求 LOCAL_VIRTUAL_TRACK_ACCEPTANCE_PASS（independent_decode=true）及 LOCAL_VIRTUAL_SNAPSHOT_ACCEPTANCE_PASS，记录冷/热构建与实际原件/虚拟帧读取时长，不据单次时间设 SLA。两个测试使用隔离临时数据库，实际样本有界，不重复执行无关早期专项。只回传汇总和必要异常，勿上传私人路径/标签/原件。
- D04 仍须用实际 Web 管理服务及已人工确认固定音频来源的真实发行版，在原件根、管理库之外的独立空目录挂载，核验候选文件/未输出原因、Finder 目录及大小、至少一种现有播放器识别标签/封面/时长、播放与跳转，管理编辑后主动检查待刷新、关闭播放器后安全重挂及重新扫描识别新标签、正常卸载。使用隔离测试管理库，保留前后原件 SHA-256/路径证据；不要强制卸载，不自动给未确认曲目关联音频。在此记录时实际播放器及 macOS 正式挂载证据尚未取得；后续 Owner 本机补证见下；不启动后续阶段，不扩展完整 V04/V06/V07/V08，不宣称生产性能或 BT 并行已验证。

- 2026-12-05 Owner 提供正式本机终端结果：`D03_REAL_MOUNT_ACCEPTANCE_PASS os=darwin independent_decode=true exact_size=true random_read=true file_busy=true directory_busy=true old_session=true refresh=true read_only=true scan_guard=true source_unchanged=true normal_unmount=true`，专项 0.93s / 包测试 1.620s。结合 CI 47469895960，正式版本三平台有限实挂 PASS，D03 有限工程验收满足。真实样本专项 `LOCAL_VIRTUAL_SNAPSHOT_ACCEPTANCE_PASS tracks=10 cold_ms=14 warm_ms=11 frame_source_read_ms=100 frame_virtual_read_ms=148 attributes_reused=true shared_cover=true handles_released=true`；`LOCAL_VIRTUAL_TRACK_ACCEPTANCE_PASS tracks=10 source_bytes=270733287 virtual_bytes=271741675 independent_decode=true frames_equal=true streaminfo_equal=true cover_bytes=true effective_tags=true source_sha256_unchanged=true`；V03 回归 `LOCAL_METADATA_ACCEPTANCE_PASS files=16 bytes=271061102 flac=10 selected_tracks=10 discs=1 embedded=true directory=true raw_provenance=true inheritance=true suppression=true cover_bytes=true batch_restore=true parent_restore=true stale_rejected=true idempotent=true restart=true source_sha256_unchanged=true`，专项 4.95s / 包测试 5.385s。证据为 Owner 提供的终端输出，未独立核验本机 HEAD/工具链/驱动版本；逻辑文件大小净增 1008388 B，不代表实际复制音频；单次帧摘要耗时不代表实际 FUSE 吞吐或播放器性能。D04 真实样本后端 PASS；当时实际使用验收仍待补证，见下。完整 V04/V06/V07/V08 保留 HOLD，不启动第五阶段。

- 2026-12-05 D04 实际使用补证：Owner 截图显示已部署虚拟曲库管理入口；初次预览未确认来源的 3 曲目均不可用，未发布。随后独立发行版的单轨人工录入、归属与固定来源确认后，截图显示已挂载、已发布快照、1 个虚拟 FLAC（27593698 B）、无未输出曲目、活跃句柄/操作 0、无待刷新。Owner 在收到 Finder 访问、实际播放器标签/封面/时长/播放/跳转、编辑待刷新、安全重挂并重新识别、恢复标题及正常卸载的步骤后明确回复“验收通过”。按 Owner 有限实际使用确认 PASS 记录；未提供播放器名称/版本、逐项播放截图、重挂载日志或该 UI 操作独立前后 SHA-256 清单，不将其虚构为逐项独立取证。原件字节与路径保护已有本机十轨专项及三平台真实挂载专项的独立测试断言。截图不归档私人路径、专辑名或内部实例 ID。D01–D04 基础切片满足有限收口条件，Owner 于 2026-12-05 明确批准第四阶段关闭（CLOSED）；完整 V01–V08 剩余需求及完整 V07、生产规模、长时资源、BT 并行、备份恢复等不据此判 PASS，不启动第五阶段。
- V08 既有交互欠账补充：标签辅助录入与明确音频关联的人工确认步骤需连续可操作，直接从已审核来源选择而不是跨页抄写档案/成员/版本 ID；预览不可用原因需可定位缺失关联或现场异常；同名发行版选择应可区分，挂载路径内部 ID 后缀只是当前稳定冲突策略，不冻结最终命名。合并到既有 UI 欠账，不自动确认归属、不修改原件、不新增业务代码或全量 UI 重构授权。

### 第四阶段收口与第五阶段授权（2026-12-05）

- Owner 已批准第四阶段基础切片关闭，代码验收基线 135ed85103f2616bde9f8ece12fb2560019fe0e3；实际证据与限制见上。当前正式实现含迁移 001–024、单连接 WAL Store、扫描任务历史、只读快照与有界资源、现有五个 Web 入口。第五阶段依原建设顺序 5 为实际使用验收；不重做 D01–D04、不删除 V01–V08 未完成项。
- Owner 于 2026-12-05 明确批准第五阶段 E01–E04 最小建设范围及顺序开发，见 ROADMAP（APPROVED）。优先一致性备份/隔离恢复，再补 V05 基础事实和阻塞性管理交互，最后配置/资源及实际使用验证。未发现专门备份/恢复、收藏模块文件；实施前须核对具体既有表、API 与迁移，不能由文件名断言全部能力缺失。本轮仅登记授权并交接新 Agent，不修改业务代码、Schema 或依赖。PR #85 前一提交 5fcaef7f9fe3f 的 CI 47474220181 已通过；最新授权提交需重新核验 CI，合并后从 E01 启动。无需逐个增量重复授权；遇到 Owner 本机验收、重大需求/架构变化、越界授权或不可安全解决的阻塞时停止并报告。

### 第五阶段 E01 一致性备份与隔离恢复

- PR #85 最新授权提交 522eedd04fa6 的 CI 47474654432 三平台通过，已合并（5cbc183a5ffe）；按批准顺序启动 E01。
- PR #86 在线一致性备份核心已合并（5d9c690210ff），CI 47475246190 三平台通过：复用 modernc.org/sqlite v1.39.1 在线 Backup API、独立只读源连接、分页复制及完整性/外键、文件校验清单，并发事务一致性与取消测试。仅在独立管理目录内生成备份，不复制原件。
- PR #87 独立恢复核心已合并（a6362aff423b），CI 47475686691 三平台通过：精确迁移校验、严格清单/字节验证、可信备份只读打开、恢复到授权独立新目录；原库及原件不变，历史运行中任务转为 abandoned，派生属性重建，旧挂载状态不明拒绝恢复；不自动重绑、卸载或接管挂载。
- PR #88 当前增量：三个独立 CLI 入口、源库不创建/升级、复用现有业务夹具核对历史/图片/关联和虚拟实际字节；补旧挂载状态及迁移不匹配拒绝测试，实际用户样本入口保留 E04。当前完整迁移版本限定；未来新增迁移时必须验证已有备份版本的兼容恢复，不能使已完成备份因普通升级失去保护。README 说明同盘备份后另盘复制和验证、隔离恢复及安全边界。无新增 Schema 或依赖。CI 尚待核验，不宣称完整 E01 或 V08 通过。

- PR #88 最终提交 916e23479044 的 CI 47476283035 三平台全部成功，已合并（a85e9472c0e6）；Linux/macOS 实际 BACKUP_VIRTUAL_REBUILD_PASS，CLI、并发备份、迁移不匹配、旧挂载拒绝与隔离恢复专项通过。E01 基础工程收口；真实曲库及生产备份恢复留 E04，不宣布 V08 完整通过。

### 第五阶段 E02 基础收藏与连续管理操作

- E02 首个增量：复用 archive.source_kind 与既有 Archive/ArchiveReleaseLink/TrackAssetLink，025 仅新增独立持有状态与人工修正历史，旧记录一律 unknown。归属、录入、播放、离线及副本不改变收藏；已确认当前持有档案数、发行版去重及已登记目标轨覆盖分开统计，人工声明 whole 不等于独立完整原抓，后者保持未知。复用既有迁移事务对已校验的 024 备份仅在恢复副本升级，保护已有备份，旧源库不升级。尚待 CI、HTTP/UI 连续确认及交互验收。

- PR #89 最终提交 47b8a7789f56a，CI 47477242099 三平台通过并合并（a67a7bad13e47）；迁移 025、收藏事实及统计、发行搜索、本机 HTTP/UI 与 024 备份兼容恢复通过。首轮旧测试固定迁移号导致失败，改为真实迁移数后重新三平台验证。E02 连续确认和具体未输出原因仍需后续验证。
- 本增量复用录入凭据及既有人工确认 API，选择档案、归属、逐项或明确多选确认固定音频；每条独立事务，失败显示并可重试，不保证批次原子性，不自动解除其他来源。挂载选择复用搜索并展示 ID/日期/厂牌/目录号；原因区分无有效关联、无当前登记位置、不支持范围、现场无法打开等，不放宽源检查。不新增迁移或依赖。CI 待核验。

- PR #90 最终提交 fb73b965cc80，CI 47477737030 三平台成功并合并（9b86ea36d75e）；Linux 实际挂载及真实浏览器回归通过，明确选择审核凭据、未选不写、重复幂等、未输出具体原因均验证。E02 基础工程收口，实际体验留 E04；不宣称完整 V05/V08 通过。

### 第五阶段 E03 最小运行配置与资源保护

- 复用当前任务栅栏、只读挂载/正常卸载及既有资源统计，不创建通用调度器。启动参数在既有工程上限内允许调低活跃句柄、共享图片及非共享头部字节、构建槽；默认不变，命名仅增加 title-only（稳定 ID 后缀保留）。配置无效在打开库前拒绝，不写配置文件、不动态改变已发布快照。单 Store 快照准备统一拒绝并行请求。最小只读脱敏诊断展示管理服务、DB、任务计数、挂载及保留快照资源、实际启动配置和 Go 运行时观察，不返回私人路径/标签或错误正文，普通 slog 日志只保留错误类型。配置及统计不等于生产资源 SLA；CLI 及对象详情仍含本机操作所需证据。CI 待核验。

- E03 扫描/读取实挂回归发现 Linux/Windows 挂载根 inode 为 0，既有安全栅栏保守拒绝并行扫描。复用锁定 go-fuse 的 RootStableAttr（根 inode=1），不放宽路径或真实原件身份检查。新增实挂持有音频句柄并通过另一 Store 重复扫描的回归，检查读取字节、身份及原件不变。
- 本增量补已登记存储 Web 重新扫描与终止入口；复用 ScanRegistered/AbandonScan 和持久栅栏，Web 单执行槽，取消使用请求/服务上下文，终止保留已独立提交观察，不承诺 OS 阻塞立即退出；总量未知不伪造百分比。只允许已登记 ID，无任意服务器路径入口。真实下载/预分配文件在瞬时稳定时不能证明已写完，解析失败不视为损坏；实际 BT 并行留 E04，不擅自设置静默期或接管下载客户端。CI 待核验。

- PR #91 最终提交 32daab16c0e6，CI 47478934884 三平台全部成功并合并（900b47c6df77）；原先 gofmt 格式失败已修复，实际挂载并行扫描失败直接原因是根 inode=0，修复后 Linux/Windows 实际挂载及扫描/读取回归通过，macOS 编译和测试通过（FSKit 实挂仍仅本机执行）。默认资源预算未变；无新增迁移、依赖。

- PR #92 最终提交 763b65484f56，CI 47479285958 三平台全部通过并合并（dfe810679dea）；Linux E03_BROWSER_SCAN_PASS、HTTP 登记根限制和重复扫描、Linux/Windows E03_SCAN_READ_REGRESSION_PASS 均有 CI 证据。E03 基础建设收口，完整首版仍 HOLD。

### 第五阶段 E04 实际使用验收（进行中）

- 已授权样本仍只使用现有单碟十轨；复用单碟/双碟验收帮助函数，将 CI 独立编码 fixture 从 LocalVirtualTrack 扩展到其超集 LocalBackup，补恢复收藏历史/统计。新增双根入口复用既有哈希、登记、归组、重启验证；严格两个显式根，合计仍限制 200 文件 / 4 GiB，记录设备观察数而非假定跨磁盘。合成 fixture 非真实曲库证据。
- 剩余现场证据及停止条件见 [E04 验收安排](E04_ACCEPTANCE.md)，不自动扫描用户其他目录、不启动音乐服务或 BT 客户端、不重做已通过的全部历史专项。真实备份/多根/实际音乐服务/BT 并行/长时资源未取证，完整 V01–V08 不标 PASS；待 Owner 实际操作与新增数据授权。

- PR #93 最终提交 2cf1231b52b9，CI 47479784046 三平台全部通过并合并（e560d70e62be）；合成双根、独立编码样本备份恢复及收藏历史、实际 Linux/Windows 挂载回归通过。仅测试与文档，不修改生产代码。
- 2026-12-05 Owner 回传本机专项结果：TestLocalBackupAcceptance PASS（5.33 s，包测试 5.984 s），16 文件 / 271061102 B / 10 曲目；manifest、schema、history、collection_history、cover_bytes、links、virtual_rebuilt、source_sha256_unchanged 全 true。虚拟快照冷 16 ms、暖 12 ms、原帧读取 102 ms、虚拟帧读取 150 ms；attributes_reused、shared_cover、handles_released 全 true。源音频 270733287 B、虚拟 271741675 B，独立解码、帧、STREAMINFO、封面、生效标签及原件 SHA-256 均通过；元数据专项全部通过。TestRealMountAcceptance PASS（0.52 s，包测试 0.973 s），os=darwin，E03_SCAN_READ_REGRESSION_PASS（scan_retry_identity、published_read_bytes 全 true），D03_REAL_MOUNT_ACCEPTANCE_PASS 所有列出的断言为 true（独立解码、精确大小、随机读、文件/目录忙碌、旧会话、刷新、只读、扫描栅栏、原件不变、正常卸载）。证据为 Owner 提供的终端输出，未附实际 HEAD、Go/FLAC/macOS 及驱动版本；不能视为独立现场访问。真实单碟临时库备份恢复与 macOS 实挂并行回归有限 PASS；不代表现有生产管理库恢复、实际音乐服务、BT 并行、双根多磁盘或长时资源已通过。完整 V01–V08 仍 HOLD。下一步由 Owner 提供明确第二样本根及实际播放器/音乐服务环境，复用 E04 验收文档，不重新执行已通过专项。

- PR #94 最终提交 b25cfe541cf0，CI 47482707783 三平台通过，已合并（e8ef3d68fb38）。2026-12-05 Owner 回传 TestLocalMultiRootAcceptance：PASS（1.56 s，包测试 2.196 s），roots=2、observed_devices=2、files=34、bytes=667490669、repeat_scans=true、group_members=2、restart=true、source_sha256_unchanged=true。证据支持有限真实双根、跨设备观察、跨根归组、幂等重扫、重启与原件保护；设备观察值不等同物理设备全局身份，不外推生产规模。Owner 同时回传 HEAD e560d70e62be7c376e8f98398b9ac76f2071a91b、Go 1.27.0 darwin/arm64、Darwin 25.6.0 arm64、FLAC 1.5.0；此为双根专项现场版本及前两项补录环境信息，未独立核验前两项执行瞬间版本，FSKit/驱动版本仍缺。无需重复三个已通过专项。E04 整体 HOLD，下一步明确实际播放器/音乐服务、BT 环境及生产管理库备份目标，按最小范围合并现场观察；不新增业务功能。

- PR #95 最终提交 d42ec28058c8，CI 47483136322 成功，已合并（f6ddcb317ef6）。Owner 另明确授权一张已完成做种的 15 轨 FLAC 样本，独立管理库通过 CLI 批量归组及 HTTP 录入、固定版本关联、标题编辑、快照与真实挂载；tracks=15 ready=15 unavailable=0。Navidrome 本机原生服务截图显示管理标题、15 首、59:21、344.78 MB；Owner 确认播放/跳转/切歌正常、BT 做种未出现异常。未附 Navidrome 版本及独立实例实际配置、实际上传、原件最终哈希、完整播放时长证据；封面及标签清理后刷新未通过。
- E04 真实使用阻塞：刷新返回 409，挂载层 active=1，retained_snapshot_resources.active_handles=0、header/image bytes=0、running_scans=0、snapshot_preparing=false，Owner 回传 lsof 无输出、Navidrome 停止后仍 active=1，pending=true。疑似目录生命周期或短操作未释放；未证明根因，禁止清零计数、绕过栅栏、强制卸载。本增量只区分音频/目录/临时操作计数并新增有界反复目录枚举真实回归，保持原 drain 语义，待 CI 与 macOS 本机专项证据；现存旧实例不具备新增诊断字段。E04 安全刷新 HOLD，整体 HOLD。

- PR #96 分类诊断版 d4edea854579：Owner 本机真实目录枚举 20 轮 PASS（active=0）、E03/D03 PASS（0.79 s）；复用原验收管理库与真实 Navidrome 后，停止播放及退出均为 operations=0/file_handles=0/directory_handles=1，音频资源为零。Finder 曾正常推出；Owner 后续非强制系统调用对照：持有真实目录 FD 返回 EBUSY=16，关闭 FD 后仍有 1 个目录引用却正常卸载成功。直接阻塞已定位为 FSKit 目录引用作为最终判据的误判，未证明具体上游回调缺陷。最小平台修复与回归见 E04 §3.3；Linux/Windows 保护不变，待新提交 CI、真实 macOS 实挂及同一 Navidrome 场景复验。此前 Windows CI 两次依赖下载 HTTP 503，不计为代码测试失败也不视为通过。

- 2026-12-05 Owner 回传修复版本实际使用：修改一次专辑标题测试正常，虚拟曲库卸载测试正常。真实刷新及卸载有限 PASS；未回传修复提交的本机自动化新增验收标志、快照 ID 对照、最终原件哈希。PR #96 最新一次 CI 47488043283 三平台因 manager_test.go gofmt 格式检查失败，未进入后续测试；本提交修正格式，待 CI 重新核验，E04 整体仍 HOLD。

- 2026-12-05 Owner 回传修复版原验收库标题编辑刷新、正常卸载均通过；BT_SOURCE_UNCHANGED_PASS（本轮前后 SHA-256 清单一致）。固定 HEAD 8d8bea508108555098c71de2bbf03da242257f0e 本机 TestRealMountAcceptance PASS（0.59 s，包测试 1.534 s）：E04_DIRECTORY_LIFECYCLE_PASS repeated_walks=20 active=0；E03_SCAN_READ_REGRESSION_PASS；E04_FSKIT_DIRECTORY_DRAIN_PASS real_fd_busy=true old_snapshot_preserved=true residual_directory_refresh=true；D03_REAL_MOUNT_ACCEPTANCE_PASS 全部断言 true。CI 47488750007 三平台成功，Linux/Windows 实挂通过；PR #96 已合并，main 07d205c334fa2cd74d31a5c8356130678e220346。故障专项 CLOSED；不证明上游引用消失，不将 BT 做种正常等同实际并发上传。 下一步按 E04 §3.4 完成实际封面识别，随后生产管理库独立恢复和资源观察，不再重复故障诊断。

- PR #97 已通过 CI 47489610004 并合并（7f0a2cd2b592）。2026-12-05 Owner 回传 E04_COVER_BYTES_PASS tracks=15，管理封面 SHA-256 与全部虚拟 FLAC 的前封面图片字节一致，并确认 Navidrome 专辑封面正常显示；版本 Navidrome 0.58.0 darwin arm64。Owner 随后回传 E04_REAL_LIBRARY_RESTORE_PASS：按独立备份、验证、正常解除旧测试挂载、隔离恢复和新端口/挂载点的流程，发行版与封面 JSON、虚拟文件完整 SHA-256 清单比较通过。现场仅见验收实例，未建立独立生产规模库；备份介质实际设备身份、清单具体计数及收藏/历史逐项对照未回传，不外推异盘容灾或生产规模。原件保护此前 BT_SOURCE_UNCHANGED_PASS，封面与恢复后如需最终确认则复用同一基准。 下一步仅复用恢复实例进行有限资源观察及环境补录，保持 E04 整体 HOLD，待 Owner 裁决剩余差距。

- PR #98 已通过 CI 47491312032 并合并（4012a1ea6a78）。以该固定 main 为基线完成首版定向差距审查，详见 [E04 §5](E04_ACCEPTANCE.md#5-首版差距审查2026-12-05draft)。确认容量硬上限 100 发行版/1000 曲目及既有 Web 交互欠账；建议先完成当前资源证据，再由 Owner 确认目标容量与最小连续管理范围，最后审定交付方式。审查未执行新测试，未改生产代码或现场服务，完整 V01–V08 仍 HOLD；无新功能、架构、发布授权。

- PR #99 已通过 CI 47492083048 并合并（0e0369e2d112）。Owner 明确批准单挂载点 100000 首可用曲目容量目标，记录 ROADMAP 与 ACCEPTANCE；源码容量路径及分层方案见 E04 §5.1。当前仅增加默认跳过的隔离基线测量测试，生产上限、接口、架构和当前运行实例不变；未运行规模实测，不宣称容量 PASS。

- C0 Owner 回传两专项有限 PASS：100/1000 轨 Store cold=117/1183 ms，warm=114/1145 ms，validate=33/330 ms；100000 内存目录树 build/inode/walk=36/19/18 ms，heap 增量 61186688 B、active=0。详细原始汇总见 E04 §5.1；未回传本次独立 HEAD/工具环境，PR #100 初始 CI 47492658787 三平台成功。保留生产上限，C1 优先定向测量 Store 计划/属性与复核热点，不重构目录树，不把本结果认作真实 10 万挂载通过。

- PR #100 最终提交 970c9b775390 的 CI 47493063360 成功，已合并（1ec8fbf80a5a）。C1 首个增量复用同一容量夹具，显式详细模式对照 1000 轨共享源与独立文件，分段及额外探针见 E04 §5.1；仅测试/文档，不改生产路径、上限或现场服务，待 CI 与实际诊断数据。

- Owner 2026-12-05 上传资源观察：121 点/1806.917 秒，隔离恢复实例 18592；RSS 51168→51872 KiB，Go Heap 15324856→11289528 B，FD 恒 11、CPU 峰0.3%、goroutine 9→10（峰21）、缓存图恒82408 B，目录引用恒1，无错误；所有采样无音频句柄/扫描/准备。E04 小规模低负载观察有限 PASS，持续工作负载/卸载后/实际 BT 上传及生产规模仍 HOLD；详细见 E04 §4.1。
- PR #102 正确性与 CI PASS 但性能无有效收益，NO_PROMOTE，已关闭未合并。C1 新分支仅在原有 Validate 事务内一槽复用父级元数据与署名，保留完整依赖与安全核验；现有上限不变，待 CI 与同口径性能数据。若不足则按已批准容量方案核查有界批量计划，而不继续零碎改动。

- #103 Owner 固定 HEAD 8f0c7e227671 两组 1000 轨专项 PASS，Validate 328/330→242/242 ms，暖快照 1128/1156→1048/1083 ms；CI 47494824564 三平台成功，合并至 185fe872b022。C1 下一增量以 16 轨有界短只读事务复用父级数据准备计划，逐轨现场/提交复核及最终 Validate 保持，新增完整计划对照及取消/超限回归；待实测及 CI，不改容量上限或对外接口。

- #104 Owner 固定 HEAD 8cadd86c299b 两组1000轨 PASS，独立源 cold/warm/validate=959/967/247 ms，CI 47495142901 三平台成功，已合并 a407f9cf5c35。结束千轨微优化，进入10000独立源隔离完整快照及局部修改专项；私有有界参数复用正式路径，公开100/1000限制不变。详细方案见 E04 §5.1，未运行规模实测，不宣称真实挂载或10万容量 PASS。

- #105 Owner 固定 HEAD 0807b2ab6781 万轨独立源完整Store快照 PASS，cold/warm/validate=10481/10238/2569ms，refresh=10277ms，重算10/复用9990，32抽样及原件、旧快照、超限、预取消、句柄均通过；CI 47495531192 三平台成功，合并 af31abd06524。相对千轨近线性，直接扩展同一测试模式至100000，生产上限不变；待十万实测与CI，不宣称实挂或生产容量通过。

- PR #106 Owner 固定 HEAD 03289fe88350 十万首完整 Store 快照专项 PASS（422.68 s，包423.238 s）：100000 tracks/10000 releases/100000 独立短合成源，setup=67320ms，cold/warm/Validate=108659/105734/26944ms，JSON=29200146B，GC后双快照Heap=281760288B，32抽样=2ms，refresh=103951ms，重算10/复用99990；旧快照、原件、超限、取消、句柄均PASS。CI 47496129200 ubuntu/macOS/Windows 全成功，已合并 main 46b2c9508dc6。相对万首近线性。C1 有限 Store 容量核查 CLOSED；不等于真实挂载/独立 PCM/媒体服务器/BT 并行。C2 关键差距：preview/status 全量返回约29.2MB且Web全量DOM；显式挂载2分钟预算低于基线估算首挂载135.6s、刷新162.5s；Web发行选择100、CLI 500、HTTP body 1MiB。10k发行版/10轨平均夹具不能决定产品发行版上限；100k单轨发行版是否需要支持待Owner确认。生产100/1000限制暂不改变。

- PR #107 容量结果与 C2 差距文档 CI 47497518941 首次 Windows 依赖下载中断，单独重跑后 Ubuntu/macOS/Windows 全成功，已合并 788c7c70580d。Owner 采用 100000 首/100000 发行版/每版1首作为目标分布；新增 test-only 专项，复用完整 Store 正式路径，私有 maxReleases/maxTracks=100000，不改公开100/1000限制。待 Owner 本机执行显式容量命令并回传结果；通过前不调整产品限制。专项验收包含1首重算/99999复用、旧快照、来源原件、双重超限、取消和句柄归还。

- Owner 2026-12-05 回传 #108 极端分布专项 PASS：100000曲目/100000发行版/100000独立短合成源，cold/warm/Validate=130497/129695/38685ms，JSON=29400056B，GC后双快照Heap=283955288B，refresh=129218ms，重算1/复用99999；旧快照/原件/双超限/取消/句柄均通过，测试507.01s（未另回传本次HEAD及环境）。C1有限Store分布证据完成。C2先单独实现摘要与绑定快照ID的分页、单槽有期预览和Web分页，待CI；生产100/1000限制不变。详见 E04 §5.1；不重复既有规模测试，不提前开放容量。

- #109 修复分页回调编译错误后 CI 47503546967 三平台成功，已合并 037d04b436da；C2.1 分页 CLOSED。C2.2 独立增量：共享发行版搜索条件的明确批量ID选择、Web Set与数量摘要、CLI JSON文件及仅挂载选择4MiB传输，待 CI；生产100/1000、2分钟期限不变。

- #110 修复 gofmt 后 CI 47504756116 三平台通过，合并 3db53f56a350；C2.2 CLOSED。C2.3 提交有界5分钟同步工作预算/5秒响应余量、竞争请求即时拒绝、取消保护、管理脏代数及有界状态摘要，待 CI；公开100/1000不变，不改变安全核验或正常卸载。

- #111 CI 47505212976 三平台成功，合并 3a9d17ee6732；C2.3 CLOSED。C2.4 候选：统一公开100000/100000容量、轻量真实SQLite集合边界与双超限、HTTP/CLI/诊断回归；旧规模夹具改用公开准备入口，不重复C1实测。待CI；C3真实OS实挂和峰值资源未验，不部署或宣称首版正式发布。

- #112 CI 47505712593 三平台成功，合并 a2ce438a7f39；C2 CLOSED，代码公开100000/100000，未部署。C3 新增同一真实 OS/HTTP 容量用例 smoke=32 / full=100000，独立短编码文件、单轨发行版、完整清单与OS枚举、PCM/区间抽样、旧会话/刷新/正常卸载/原件及采样资源；待CI和授权现场全量验证，不等同真实曲库或正式发布。

- PR #113 HEAD 5d44104c1238、CI 47506883976 三平台成功（Linux/Windows 真实32首 smoke PASS，macOS真实用例CI跳过），合并 7f81fc7fe4ca。Owner 2026-12-05 固定同一HEAD，Go1.27.0/Darwin25.6.0 arm64/FLAC1.5.0，macOS smoke及100000曲目/100000发行版/100000独立短合成源实挂全部PASS，32首独立PCM，完整枚举两次、旧会话与局部修改、只读、原件和正常卸载通过，active=0。mount/walk/busy_refresh/refresh/refresh_walk/unmount=175011/295412/180932/240283/285355/44388ms；RSS采样616、峰值RSS/Heap/Sys=1424179200/1117891512/1412341832B，测试1334.69s。300s工作预算本次满足，非SLA。C3 macOS完整容量PASS，Linux/Windows完整规模仍未验；E04整体HOLD，详见 E04 §5.1。停止容量微优化，保留性能观察项；建议下一步按既有§5审查最小Web操作闭环，待Owner范围确认，不部署或发布。

- #114 CI 47511587567 三平台成功，合并 35df10a3a25d；Owner 批准转入 V08 最小操作闭环。首增量 Web 授权根登记/只读扫描复用 Store.Scan 与既有扫描槽、取消和栅栏；HTTP/浏览器回归待 CI，不改原件，不启动其他业务或部署。详见 E04 §5.1 后 V08 小节。

- #115 CI 47511981916 三平台成功，合并 b77f84851573，Web首次登记/重扫及真实挂载回归 PASS。UI-B 候选补齐逻辑档案创建、明确文件选择和批量成员、按关系ID解除及历史；复用原事务、现有目录预览、标签审核入口，浏览器替代CLI建档/归组，待CI；不部署、不改原件及Schema。

- #116 CI 47512905721 三平台成功，合并 09fa5c885ac5；UI-B Web建档/明确成员/历史/重启/原件保护实际浏览器PASS。UI-C.1 候选：艺术家/发行组/录音搜索与有界选择，复用现有列表和业务确认，消除相关手填ID；待CI，后续收口手工固定音频来源。

- #117 CI 47513353496 三平台成功，合并 c4b7393d43ee；UI-C.1 命名实体搜索及选择完成。UI-C.2 候选：按原始文件身份有界查询、明确逐级选择有效关系/成员/固定音频版本，切换清除下级、非FLAC禁用、保留凭据快捷确认及服务端核验；待CI。封面选择仍属UI-D，不改原件或部署。

- #118 HEAD 297e5dcd7351、CI 47516652871 三平台成功，合并 80a9b167ea6bf；实际 V08_BROWSER_FIXED_SOURCE_PASS、完整 Chromium 及实挂回归通过。修复同级分页组件刷新 key 冲突，验证两次确认 HTTP 响应和唯一关系身份。UI-C CLOSED。UI-D.1 候选：复用已确认音频关系与录入凭据、固定版本详情及成员文件分页，替代封面/原始标签手填ID；后端采用、历史及原件保护不变，待CI。尚未增加候选原图预览端点，不部署。

- #119 HEAD 59b9718ac518、CI 47517278571 三平台成功，合并 4901b93fac1e；V08_BROWSER_METADATA_SOURCE_PASS、完整 Chromium 原件保护及实挂回归通过。UI-D.1 CLOSED。UI-D.2 候选：单张候选图按原采用安全路径读取及校验、只读预览不写库、采用重验现场及预览摘要、切换清理候选；待CI。不增加图片转码、缓存或依赖，不部署。

- #120 HEAD 967c9476c49c、CI 47518572731 三平台成功，合并 11f365ba33a0；V08_BROWSER_COVER_PREVIEW_PASS、完整 Chromium 及挂载状态/原件保护回归通过。UI-D 最小闭环 CLOSED。UI-E.1 候选：系统设置入口复用脱敏诊断，按现有 VirtualConfig.Validate 校验启动参数草稿并返回启动选项，不保存、不自动重启，不影响运行配置/快照；待CI。备份、验证及隔离恢复留 UI-E.2，不部署。

- #121 HEAD e87c1238548b、CI 47519211855 三平台成功，合并 6a88a59716c4；V08_BROWSER_CONFIG_PASS 及完整 Chromium/实挂回归通过。UI-E.1 CLOSED。UI-E.2 候选：仅当前管理目录 backup-* 候选、显式生成/验证/隔离恢复至固定 restores/restore-*；复用 E01，恢复重验已验证摘要，不覆盖当前库、不接管挂载、不接受任意路径。单槽同步工作预算5分钟，超限保留 CLI；待CI，不部署。

- #122 HEAD 4c73086354f4、CI 47519906918 三平台成功，合并 0399326dd429；V08_BROWSER_BACKUP_PASS、完整 Chromium/实挂/备份恢复回归通过，UI-E 最小闭环 CLOSED。UI-F 候选：复用既有三平台原生构建，实际 Go VCS 版本、内嵌 Web 与 CGO 标识，候选单文件/清单/安装升级回退说明及隔离运行 smoke；CI 短期 artifact 不等于 Release。待CI。许可证、正式支持矩阵及发布授权仍未确定，不部署。

- UI-F #123 最终 HEAD ce970d31c588448d6afb4ca1c6f32dcf568e5371，CI 47524522804 三平台成功，合并 main 5f8e0f74e4511debe52e152fdc0f83bbc73455d4。首轮 CI 47522018969 因 Vite 清理受 Git 管理的输出占位文件导致 vcs.modified=true 而拒绝候选包；移除输出目录受管文件、上级忽略规则及占位 embed 后，中间 CI 47523207466 三平台通过；修正工作流替换错误后最终 CI 验证无前端源码构建、正式干净构建、实际二进制运行、重启、备份、内嵌页面与字节。V08_DELIVERY_CANDIDATE_PASS 三平台；实际 PR 合并测试提交 e167e6d0cb6ead47c8f453debd719a7ebade16f6，候选 artifact ID darwin-arm64=15934236963、linux-amd64=15934282001、windows-amd64=15934248340，七天临时保留。Linux 实际 Chromium 与 Linux/Windows 实挂及32轨回归通过；macOS CI 不宣称实挂或实际浏览器通过。UI-F 交付工程 CLOSED，UI-A–F 最小闭环 CLOSED，完整 V01–V08、E04 和正式发布仍 HOLD。

- 2026-12-05 Owner 实际 P1：候选 main 5f8e0f74e4511debe52e152fdc0f83bbc73455d4，push CI 47525265075 三平台成功，macOS ARM64 artifact 15934259588。现场 -version revision 一致、modified=false、Go 1.25.14、darwin/arm64、CGO=0、embedded_web=true，Darwin 25.6.0、macFUSE core/preferencepane 5.5.0。旧程序实际 SHA-256 a96b5340a9e14720d7b8df0115b404af507101039a369863819247230c83324f，Go 构建记录 revision=d1afcb04cbad3f43d25a4dc8e2db7e68c96736b2、modified=true、CGO=0，不将其视为该提交的干净构建。首轮候选校验及独立空库六入口人工 PASS；升级挂载请求 409，脚本未预建 macOS 所需空目录，未保存响应正文，修订脚本后成功，不修改产品路径保护。失败工作区保留，续验报告 previous_mount_absent=true、previous_service_not_observed=true；新建两个独立恢复副本，复用首次 Web PASS。Owner 回传 P1_ACCEPTANCE_PASS candidate_sha256=true version=true fresh_web=true isolated_upgrade=true rollback=true management_equal=true virtual_tracks=15 virtual_sha256_equal=true backup_unchanged=true normal_unmount=true；P1_SCHEMA before=25 candidate=25 rollback=25。备份不变以续验基线为准；只证明实际旧/新二进制在同 Schema 的隔离验收库兼容与回退，未发生跨 Schema 迁移，未控制原有实例、未切换生产库，未声称全量字段或生产规模恢复。P1 有限现场 CLOSED；不重跑。

- 2026-12-05 Owner 明确 BT 验收以原件不被修改为核心，不要求真实上传窗口或特定客户端版本。依据既有 BT_SOURCE_UNCHANGED_PASS、实际扫描/管理编辑/虚拟读取及只读边界，BT 原件保护专项有限 PASS、CLOSED；路径、字节及大小不变仍为硬约束，不主动暂停、校验或控制 BT，不扫描未完成写入或未授权根。实际 BT 上传吞吐没有测量，不宣称完全无磁盘 I/O 竞争；持续负载、资源及生产规模证据独立保留 HOLD。此前要求实际上传及客户端版本的历史计划由本裁决替代，不删改历史实测，不扩大 V09。

### 首版工程终审（2026-12-05，P2现场观察并行）

固定 main `0e3a5669d5f86eb611ab49bd83b7c79447fcb6b4`，只读定向审查 scan/verification/virtual_track/virtual_snapshot/virtual_resources、Store 与备份恢复、Manager、HTTP 同源保护、association/collection/release 更新及相关 Web 选择；复用现有 CI 与现场验收，不在 Owner 本机增加负载。本轮非全仓逐行安全审计，未独立执行新测试；不将缺少证据当成已验证。已检查的原件路径为只读打开，固定来源关系按发行归属/成员/版本联结核对；快照保留旧数据、拒绝源观察变化；原件保护、事务及手工恢复约束保持。未发现这些已检查路径中必须重写模块的证据。初步发现 V06 最终命名缺口：Windows 保留设备名后接扩展名仍不合法（[Microsoft 文件命名规则](https://learn.microsoft.com/en-us/windows/win32/fileio/naming-a-file)）；例如 NUL.demo 的 ID 后缀不足以规避，title-only 或未知轨号的 COM¹.song 同理。候选仅转义最终保留设备名组件、保留 ID 和标签原值，不改原件、Schema、依赖、正常命名模式或缓存引擎。增加两种命名模式单测及既有32轨真实挂载 smoke 中单个边界样本，十万轨夹具不改；待CI。历史已知边界（可信独立管理目录、同设备别名/预分配识别、有限样本）不作扩大承诺。P2/P3现场仍HOLD；正式许可证、分发与支持矩阵未决。

#127 最终 HEAD 80e00954f8eddc0d66bcf3cc9db0aa6811497cf5，CI 47530120217 三平台成功，合并 main 2b594f3611236fc9233cc70d575e0905d8bacd23。首轮 CI 47529796292 的 C3 新样本未含旧搜索条件，挂载前选择集合断言失败；补版本说明保留原搜索集合断言。最终 TestVirtualPathWindowsDeviceNames 三平台 PASS；Linux/Windows C3_REAL_MOUNT_PASS mode=smoke tracks=32 releases=32 independent_sources=32 sampled_pcm=32 exact_size=true unique=true old_session=true local_edit=true read_only=true scan_guard=true source_unchanged=true normal_unmount=true active=0，覆盖新增设备名目录与文件。macOS 普通 CI PASS，不宣称本次 CI 实挂。三平台 TestBackupV24CompatibleRestore PASS：既有24→25隔离恢复迁移、旧库及备份字节不变、旧档案收藏未知值保护；P1 现场仅25→25，不外推生产跨版本迁移。命名缺陷 CLOSED，不重跑十万首或 P1；P2 固定原候选 5f8e0f74e451，证据注明版本。

并行定向工程终审收口：进一步检查重绑身份与事务、离线观察、元数据采用及历史、批量预览、封面及派生属性校验，未发现需立即新增修复的明确证据。不新增验收编号，不重复全套回归，不宣称全仓逐行审计、独立漏洞扫描或生产验证。交付预检：go.mod 2个直接、11个间接依赖（2026-12-05 终审更正原统计10）；Web lockfile v3 含162个非根 package 记录（含可选平台包），声明许可 MIT 137、0BSD 1、Apache-2.0 4、CC-BY-4.0 1、ISC 5、BlueOak-1.0.0 1、MPL-2.0 12、BSD-3-Clause 1；caniuse-lite、graceful-fs、lightningcss 系列标 dev，不等于发行物实际包含或排除相应代码。仅为锁文件元数据清点，未逐项核查上游许可正文、实际打包清单或漏洞数据库；仓库根 LICENSE/LICENSE.md 未见。正式分发前由 Owner 确定项目许可、平台支持及分发策略，再按实际产物核查第三方许可与漏洞。工程终审本轮有限 CLOSED；P2 活跃负载/多版本收藏、P3 生产恢复及正式发行仍 HOLD，不放宽现有保护和待验差距。

2026-12-05 Owner P2 有限现场验收（固定候选 5f8e0f74e4511debe52e152fdc0f83bbc73455d4，darwin/arm64、Go 1.25.14、CGO=0、embedded_web=true、modified=false）：Owner 确认已授权且完成写入的 E04 根1个，17个原始文件、361769707字节；报告重扫、独立备注编辑恢复、77次完整读取（15轨）、累计1873973513字节、原件不变、正常卸载及进程退出均 PASS。核对完整364条 JSONL：基线1、活跃356、句柄关闭3、卸载后4；总观察1830.77秒，首末活跃采样间1795.24秒，间隔中位5.05秒；356次活跃采样均为2个文件/资源句柄。全部采样数据库可用、挂载诊断可用、has_error=false；运行中扫描数均0，重扫成功来自 Owner 终端报告，5秒采样未捕获扫描执行过程，不宣称持续并发扫描压力已证。RSS KiB 首20496/峰56112/末56016，活跃最后59次均56048；HeapAlloc 字节首3077928/峰21789584/末10990848，Go Sys 字节首12667144/末37112072、后20分钟稳定；FD 首11/活跃峰21/末11，goroutines 首7/活跃峰21/末7；活跃头部1073–1744字节，共享图片1个82408字节始终不变。关闭文件后活跃文件句柄及头部为0，目录句柄1；正常卸载后4次均 idle、active=0、文件/目录/操作均0、retained_snapshot_resources=null，FD及goroutines回到基线。RSS未返回启动值，活跃后段趋稳、逻辑资源释放，有限观察无明确泄漏证据；非无限期无泄漏证明。CPU点采样不足以衡量真实均值或峰值。P2持续活跃负载专项有限 PASS/CLOSED，不重复该30分钟样本；并非持续 Navidrome 播放、生产规模、BT吞吐或真实多版本收藏验收，P2整体与E04仍HOLD。不归档原始私人路径、文件名、标签或全量日志。

2026-12-05 Owner P2 双发行版有限现场验收，沿用 macOS ARM64 固定候选 5f8e0f74e4511debe52e152fdc0f83bbc73455d4。两根明确授权完成写入的真实同专辑发行版本；首次 Owner 确认发行归属、碟轨、固定来源和收藏事实，P2_EDITION_ASSOCIATION_PASS independent=true cross_edition_rejected=true history=true rescan_identity=true collection_counts=true。A 封面采用跳过，B 采用实际目录封面。首次挂载后脚本读取 published 而正式 API 字段为 published_snapshot，KeyError 中断，P2_EDITION_PROCESS_EXIT normal=true；不据此认定产品挂载缺陷。续验经 Owner 明确选择原独立工作库和两授权根，复用首次关联 PASS 与已保存的映射，复核收藏统计；基线 files=23 bytes=818715272（首次哈希基线未持久化）。A tracks=10 discs=1 source_kind=rip holding=held；B tracks=11 discs=1 source_kind=digital holding=held，均为 Owner 确认事实，非标签推断。最终 P2_EDITION_EVIDENCE roots=2 archives=2 releases=2 tracks_a=10 tracks_b=11 discs_a=1 discs_b=1 held=2 collection_counts=true edit_isolated=true restored_virtual_sha256=true frames_equal=true cover_b_restored=true cover_a_unchanged=true source_unchanged_resume=true normal_unmount=true；P2_EDITION_PROCESS_EXIT normal=true。仅依据 Owner 回传终端证据，不独立远程核验；真实双发行版、固定来源、编辑隔离、收藏及 B 封面恢复专项有限 PASS/CLOSED，不重跑同一样本。原件哈希保护仅自续验基线起；A 封面采用未验、真实多碟（均单碟）、真实重复副本不误计、离线/移动、生产规模及持续播放器未证，保留 NOT_RUN/按需现场验证，不将合成回归冒充实测，不降低既有首版验收要求。P2 已执行双版本及持续活跃两项有限验收，不自动裁决完整 P2/V01–V08/E04。下一步为 P3 范围授权及剩余真实场景取舍由 Owner 确认。仅保留聚合证据，不提交私人路径、文件名、标签及完整日志。

2026-12-05 Owner 批准 P3 有限异盘恢复方案，实际生产规模恢复留待正式使用后，不人为构建大库。复用已正常退出的 P2 双发行版21轨独立库及固定候选 5f8e0f74e4511debe52e152fdc0f83bbc73455d4（darwin/arm64、Go 1.25.14、CGO=0、embedded_web=true、modified=false）。现场 diskutil 物理映射确认原管理库 disk0（APFS，Physical Store disk0s2）、异盘备份及恢复 disk6（HFS+ disk6s1）、两原件根 disk7（APFS，Physical Store disk7s2）；盘号仅为本次观察。脚本首轮过严依赖 diskutil 可选属性而停止，第二轮 Python SQLite 连接未显式关闭导致占用检查停止；修正物理清单/Physical Store 映射、显式关闭连接，不放松占用和异盘保护，不修改产品。v3 P3_BACKUP_PASS schema=25 database_bytes=692224 logical_tables=36 separate_physical_disk=true backup_s=0.024 copy_s=0.002 verify_s=0.011 external_verify_s=0.010；P3_RESTORE_PASS logical_tables=36 integrity=true foreign_keys=true restored_s=0.019。HFS+ 挂载点 HTTP 500，服务端 MFMount mount(8) returned 69、error_type=fskit.mfMountError，正常进程退出；不能仅据此断言 HFS+ 不支持。续验复用原/异盘已验证备份对及同一 HFS+ 恢复库，复核36张业务表，改用新建独立 APFS 挂载点，P3_VIRTUAL_PASS tracks=21 frames_equal=true exact_size=true collection=true cover_bytes=1 mount_s=0.25 virtual_bytes=817574959 normal_unmount=true；P3_PROCESS_EXIT normal=true。P3_EVIDENCE files=23 source_bytes=818715272 archives=2 releases=2 tracks=21 logical_tables=36 separate_physical_disk=true source_db_unchanged_resume=true backup_unchanged_resume=true restored_management_equal=true source_unchanged_resume=true normal_unmount=true。原库/备份/原件字节保护以续验基线为准，首次备份与恢复 PASS 复用 Owner 回传证据。证明有限真实管理库异盘备份/恢复及虚拟重建，非原音频容灾、生产规模、断电、真实在线中断或 HFS+ 挂载通过证据；耗时不可外推。保留 HFS+ 挂载失败及 APFS 成功对照，建议 macOS 优先使用已验证的 APFS 挂载点，不未经专项诊断修改后端。两原服务未被控制。P3 有限异盘专项 PASS/CLOSED，生产规模恢复按 Owner 批准延至正式使用后。E04 整体及正式发布仍需 Owner 裁决；不归档私人目录或原始日志。

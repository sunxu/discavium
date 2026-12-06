# Windows CI 耗时优化计划

状态：已完成五项有限优化验证及取舍，稳定提速仍待正常样本积累，2026-12-06。独立于 v0.2.0 业务主线，按实测收益逐项推进；不新增产品需求，不替换完整验收。

## 1. 实测基线

基线为 GitHub Actions 已完成的 Windows Job（含 Job 内 setup/cleanup，不含排队及 scope Job；#153 首轮整个 workflow Linux 失败但 Windows Job 成功）。固定代码与 runner 波动尚未做控制实验，以下是观测分布，不是因果对照。

| Run | Windows Job(s) | setup-go | setup-node | 无前端产物回归 | 前端构建 | Go测试/构建与并行工具安装 |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| 47554734551 | 159 | 28 | 7 | 11 | 13 | 65 |
| 47556047772 | 218 | 29 | 18 | 24 | 17 | 95 |
| 47556640678 | 164 | 26 | 9 | 10 | 14 | 72 |
| 47557619775 | 172 | 27 | 8 | 14 | 15 | 74 |
| 47558343949 | 190 | 32 | 9 | 23 | 15 | 78 |
| 47558463074 | 214 | 42 | 29 | 15 | 12 | 79 |
| 47559175518 | 216 | 31 | 12 | 19 | 14 | 95 |
| 中位数 | 190 | 29 | 9 | 15 | 14 | 78 |

最新整合 Run 47559175518：Go 缓存命中约190 MiB（198770794 B），restore 日志约26s；npm 缓存约23 MiB。archive 包实跑86.896s（另三个最近样本63.667/70.972/71.252s）；TestBackupV24CompatibleRestore 13.89s、TestPublicVirtualCapacityBoundary 10.21s、TestMetadataMigrationFromV9 9.58s、V8 5.69s；四项共39.37s（archive 包内，不能与整个 Go 步骤重复相加）。C3 实挂8.64s，实挂与候选包及漏洞扫描仍保留。#148 重叠区间曾缩短，但 Job 总耗时未稳定改善；安装结束日志为缓冲后打印，不能据此推算实际安装开始/结束。#156 Run 47559948495 Windows 88s 失败在 gofmt，先做19s setup-node、14s 无前端回归和14s 前端构建；失败耗时不纳入成功基线。

## 2. 优化顺序与验收

| 增量 | 实施动作 | 验收/预期 |
| --- | --- | --- |
| W01 前置失败门槛和留证（P0） | 将现有 gofmt/模块锁检查提前到 setup-go 后、setup-node/前端构建前；保留原检查。Windows 日常脚本分别记录 Go test/vet/build、WinFsp/FLAC 安装起止、GOMODCACHE/GOCACHE 体积（按需，不做每轮昂贵递归统计）、runner CPU/磁盘/缓存命中。记录 archive 包及慢测试。 | 成功路径检查完全相同，失败更早；不宣称成功 Job 固定提速。保留手动交付冷构建。 |
| W02 降低磁盘竞争（P0） | 在同一固定 commit、相同 runner 类型和缓存条件下，比较现有安装重叠与串行；优先一对受控测量，若有收益再结合后续3–5个正常业务样本。可尝试安装与前端而非 SQLite 测试重叠；所有工具退出码及安装完成门槛不变。 | 以整个 Windows Job 而非局部时间选择方案；如无收益或存在工具探测竞态，回到串行。 |
| W03 archive 测试热点（P0） | 逐项读慢测试及共享全局状态，分清真实迁移、备份复制、数据库同步及夹具准备耗时。优先将无关的重复 fixture INSERT 合并为事务、避免重复生成同样的静态输入；仅在隔离数据库/路径/全局状态安全、磁盘无竞争时试验有限并行（2个），保留版本迁移校验、真实数据库与100000边界、恢复重建、原件哈希、所有测试数量及断言。 | 优先降低 archive 包中位时间；目标节省10–25s是待测假设，不能削弱持久化语义或用内存库替代真实备份。 |
| W04 缓存和重复编译（P1） | 实测模块与编译缓存单独恢复成本和编译收益，比较现有联合缓存与分别按平台/Go/锁定依赖隔离的缓存；检查历史不可变缓存导致新增代码重编译。尝试在无前端回归和正式构建之间复用有效编译产物，不取消无前端模式；npm ci 和 lock 校验保留。 | 只接受全 Job 净收益，避免每个 commit 保存大缓存造成额外传输。冷构建继续禁用 Go 缓存。 |
| W05 消除过期 CI（P1，独立） | 同一 PR 新 HEAD 取消过期运行；main push、手动候选独立，不取消有效交付验收。 | 降低等待与浪费，不计入单次 Job 提速；明确最终 HEAD 的完整结果。 |

W01–W04 每次只改变一个主要变量；仅在收益证据支持时合并。W05 可独立实现，不以其冒充提速。禁止通过删减测试、仅在 Linux 执行 Windows 专属断言、缓存测试结果、禁用数据库耐久性/系统安全功能、取消原生实挂或漏洞扫描来达成目标。未选择大规格/自托管 runner，涉及额外费用或环境信任变更另行批准。

## 3. 衡量标准

- 成功 Windows Job 基线中位190s（n=7，范围159–218s）。第一目标：可比正常暖缓存样本至少5次，中位≤150s，最大≤190s；第二目标：中位≤120s，仅当瓶颈验证支持，不承诺90s。记录全 workflow 排队至结束另作指标。
- 记录固定 HEAD、runner、缓存命中/大小、各阶段耗时、测试数量/marker、是否与安装重叠；冷启动/失败样本另列，不混入暖成功样本。
- 每个变更必须完整三平台 CI 通过，Windows D03、C3、原生包隔离验证、govulncheck、旧数据库恢复及业务测试仍执行；人工 workflow_dispatch 冷交付不降级。
- 若收益不稳定（正常样本中位未改善至少10%或明显增加资源争用/失败），回滚该优化，保留可复用测量；不要为了跑分无限重试。保留业务主线优先级；本计划不触及生产部署、私人档案或挂载。

## 4. 五项优化实际执行与裁决

Owner 已授权日常 PR 公共逻辑去重、FLAC 固定发布包缓存、WinFsp 安装包缓存、安装调度及 Go 缓存优化。逐项留证，不强制采用无净收益的改动。

| 项目 | 证据 | 裁决 |
| --- | --- | --- |
| 公共 SQLite 逻辑 | #165 首个工作流字符串截断、无实际测试Job，修复HEAD 808bac0b40fa0b0e07cbc24693728586c4818dcf，CI 47564566339 Linux85s/macOS41s/Windows110s；Linux 四项实际 PASS，Windows Go test34s、备份/导入/D03/C3/漏洞仍通过 | MERGED b06bb499f9387a9129155f7857eeacff9a0d5818。仅PR非Linux明确排除 TestMetadataBatchList、TestMetadataBatchNumbers、TestMountReleaseSelection、TestPublicVirtualCapacityBoundary，Linux及main push/手动交付全量；新增测试默认全平台 |
| FLAC 固定二进制 | #164 CI47563925763 首轮冷下载3.975s、解压及执行校验6.499s；#165、#168和#166第二轮实际缓存命中，ZIP校验3–7ms | MERGED cad1423e3fb3f5bd87b54d10ede9460c011d6060；仅缓存原版ZIP，每次验证SHA256并重新解压、检查flac --version和metaflac，不信任任意解压缓存。 |
| WinFsp MSI | #164 冷下载6.012s/MSI4.148s；#166第二轮暖校验0.551/0.640s，MSI4.121/4.184s，实挂全通过 | 同#164；每次校验官方原MSI SHA256，按原参数真实安装，拒绝需重启，绝不复用安装状态。 |
| 工具调度 | #160 旧Go重叠162s/串行170s；#166旧Go重叠121s/前端重叠236s；#166新固定包同HEAD 5d48cc243968077f8c360d96d68cd00b4bae39be / CI47564733290 双暖包命中，Go重叠152s/前端重叠168s，Go test58/62s、archive52.960/57.841s，完整Windows验收通过 | KEEP 现有Go重叠，实验#160/#166关闭不合并；没有净收益支持切换。 |
| Go 缓存 | #167 固定HEAD ffeaa32ca1d1372a71ea9ac19d57f710e51d2dc2，CI47564186778 联合暖142s、分离冷199s（建立缓存，非可比暖样本），同HEAD第2次分离双命中146s。联合setup-go25s；分离setup-go5s+模块恢复18s（137179065B）+编译恢复3s（62306549B）=26s，联合包198770794B。Go test51/47s，完整Windows验收通过 | KEEP 现有联合Go缓存，不合并分离配置，实验#167关闭；暖运行无净收益。 |

W01 #158 先检查及独立计时已合并。W03 #161 迁移夹具、#162 备份夹具事务化通过三平台，#162 Windows141s，V24备份测试0.27s（#161 11.57s），archive37.200s；真实旧版升级、恢复、原件哈希及断言不变。#164 冷Windows147s、main冷174s（不同cache scope，main独立建立缓存），缓存原始发布包总约3.46MB。#165 Windows110s、两个包实际cache_hit=True，较原七样本中位190s少80s（42.1%），单次观测而非稳定收益或归因。#168 未应用#165分层的分支完整Windows171s，再次证明runner波动。

上游发布校验依据：[WinFsp v2.2](https://github.com/winfsp/winfsp/releases/tag/v2.2)、[FLAC releases](https://github.com/xiph/flac/releases)，对应Chocolatey 2.2.26323/1.3.4 同版本校验值。手动交付禁用Go与原始包缓存，保留完整测试、原生挂载、候选包验证及漏洞扫描。五项优化工作均已执行、验证并形成裁决（3项采用，2项不采用），不意味着已经达到稳定150s/120s门槛。#165合并后main全量CI47564830623及业务#168合并整合CI47565001391需独立核查。W05过期CI取消不属于Owner本次指定五项，暂不改变。

## 5. macOS Common Job（Owner 2026-12-06 方案授权）

独立于业务，#190 已合并。保留原 `scope` / `test` Job ID 与三原生矩阵，增加 macos-15 ARM64 的 `common-test`，四个执行单元只依赖 scope、并行，不共享候选程序。Common 运行 gofmt、真实嵌入前端构建、四项精确白名单和两套真实浏览器。Linux 浏览器旧步骤已迁移；三平台模块锁、前端无产物及实际构建、Go 其余测试/vet/build、原生 FLAC、适用 D03/C3、Windows 固定原包/校验/重叠、候选包/实际链接许可/实际二进制漏洞扫描及手动上传均保留。只有测试夹具临时目录 realpath 兼容性修复，无业务/依赖变更。

### C01–C03 实际证据

- 旧基线 main 47567900528，原方案日志内 Job 区间 Linux95.8/macOS49.9/Windows136.5s；API Job start→complete 含准备清理为99/52/138s，scope12s。近期可比但未控制变量的 main 47606978880：scope13s，Linux110/macOS62/Windows163s，Workflow约180s，累计348 runner秒。
- #190 初始 HEAD 2f33d1c454276073f83a075d926154d3efc78248 / 47608715987 文本替换正则损坏失败；修复 3e26c7df6c0d5333abb8c6b546581c57e54a1a12 / 47608775036 四项通过（十万6.83s），Common 浏览器 business.cjs:918 因 macOS 临时目录别名与规范路径不一致失败。只规范化 fixture 根，所有原断言保留；两失败样本不计成功性能。
- C02 HEAD bf2b1602b595d3d9e23167fb43ceb963909ce94c / CI47608961319 五 Job 全过，Common 91s，四项各实际 PASS（十万5.30s），35个真实浏览器 marker 与旧Linux基线一致，LOCAL_BACKUP_ACCEPTANCE_PASS、TestMusicBrainzPositiveBrowser 实际通过。Common 前端5s、四项8s、FLAC6s、测试构建2s、Chromium12s、浏览器38s。旧 Linux 浏览器仍在运行，原生 Linux103/macOS44/Windows169s。
- C03 HEAD 308a621c6b5f95cc6707e08fe87178c1e3e7f809 / CI47609175358 五 Job 全过（scope10/Common88/Linux54/macOS55/Windows182s）。实际 scope full=true full_native=false；Common TestMetadataBatchList、TestMetadataBatchNumbers、TestMountReleaseSelection、TestPublicVirtualCapacityBoundary 各一次 RUN/PASS，原生三平台四项均0，35个浏览器 marker 全部只在 Common。三平台 DELIVERY_NOTICES_PASS / V08_DELIVERY_CANDIDATE_PASS / DELIVERY_GO_VULN_SCAN_PASS，Linux/Windows D03/C3及适用独立FLAC断言保持。精确 diff 核查原生包和扫描、安装缓存、挂载步骤未变化。合并 fbc67c4b032e4cc59e2e0046ac27efd0857a2b25。

### C04 触发方式与实际主线

普通 PR/push scope 明确输出 full_native=false，三平台共享同一精确白名单 -skip，Common -run 且逐项 grep 实际 PASS，新增测试默认原生。手动 workflow_dispatch、数据库锁/打开/迁移/恢复/容量及相关元数据事务路径变化、无效SHA/未知事件/空diff/读取失败输出 full_native=true；三平台完整执行并各自确认四项实际 PASS，Common 不重复四项但浏览器必跑。缺失 full_native 保守全量原生。文档快通道继续 git diff --check，仅 scope。分类器用独立临时 Git 仓库实际验证文档、普通PR、普通push、普通+迁移、go.sum、容量边界、手动、空diff、未知事件九场景 PASS；不冒充真实手动冷候选运行。

| 实际成功 Run | 类型 | scope(s) | Common(s) | Linux(s) | macOS(s) | Windows(s) | 累计 runner(s) |
| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: |
| 47606978880 | 优化前main | 13 | — | 110 | 62 | 163 | 348 |
| 47608961319 | C02重复覆盖PR | 12 | 91 | 103 | 44 | 169 | 419 |
| 47609175358 | C03分层PR | 10 | 88 | 54 | 55 | 182 | 389 |
| 47609499623 | 合并后main | 13 | 90 | 52 | 57 | 147 | 359 |

main CI47609499623 对应实际合并SHA fbc67c4b032e4cc59e2e0046ac27efd0857a2b25 五 Job SUCCESS；scope普通分层；Common四项各实际一次、35个浏览器 marker，三原生四项/浏览器均0，原生包/许可/漏洞全部成功及适用实挂/解码保持。全 Workflow 创建至最后Job结束165s（包含scope和启动等待），较前次约180s少15s；累计359s较348s多11s（不等同费用，macOS计价/并发不同）。实际Go及npm缓存命中，Windows原始MSI/ZIP命中、校验通过且CI_WINDOWS_TOOLS_EXIT=0 GO_EXIT=0，Go test47s。Windows 147s单次达到第一目标，C03 PR182s仍波动；未取得3–5个自然可比暖样本，不认定稳定达标，不增加浏览器缓存或改平台。Common 90s不在本次关键路径。

合并前实际 GET branches/main protected=false，rulesets=[]，详细保护接口403且当前连接无配置权限；本次不冒充GitHub服务端强制保护。AGENTS 明确每个完整PR须五个实际Job同HEAD成功并查日志；仅真正文档scope允许合法跳过，不增聚合Job。管理员服务器端保护仍未配置/核验。当前连接无 workflow_dispatch 动作；最终手动冷候选仍 NOT_RUN，需在合适固定main由有权限操作者触发，不自动发布。优化已工程合并及主线成功，但 C04 的文档快通道（本证据PR实际核查）、手动冷候选和自然样本留证尚待完成。若新 Common 实际失败/取消/漏测，不允许合并；恢复原Linux浏览器和白名单分层后完整CI通过方可裁定回滚。

## 6. Common 精确白名单扩容（2026-12-06）

Owner 要求核查 archive/SQLite 相关重复执行。审阅实际测试源码后，#193 仅扩充平台无关业务语义的明确测试，不按整个包、文件名或前缀排除；不改变产品代码、SQLite 持久化、测试断言、原生交付及挂载。现有四项继续保留，新增 TestParentImpactPreview、TestParentImpactConfirmRestore、TestMetadataBatchCovers、TestEffectiveMetadata、TestMetadataBatchPreview、TestMetadataModes、TestMetadataBatchConfirm、TestReleaseBatchSourceRestoration、TestMusicBrainzFieldPreview、TestReleaseBatchAggregateBound、TestCoverValidation。涉及重新打开管理库的部分业务语义测试只在普通非敏感变更分层，原生仍保留独立迁移、MetadataFields/MetadataRestore/ReleaseRelations/IndependentReleaseCore/CoverStorage、N03/N04备份凭据、文件身份/扫描与虚拟文件测试等。

CI_COMMON_TESTS 是唯一15项名单，派生同一精确 -run/-skip；Common 与全量原生模式均逐项核对 PASS 恰一次。任意 internal/archive、internal/musicbrainz、internal/flac、internal/virtualmount 路径变化均全量原生；go.mod/go.sum、虚拟接口/挂载 ID 等原敏感触发、手动候选及无法确定范围仍全量，新增测试默认原生。保留 Common 浏览器。实际本地 Bash 片段验证15个精确名称、近似后缀不误排、8个保留名称及13个路径分类，不能替代实际手动候选验收。

#193 HEAD 44ff0affdb7c56de5e60eec7f49a8bae96b895ac / CI47610932829 五 Job 成功：scope5/Common108/Linux46/macOS62/Windows141s。Common Job145960258539 15项各一次 RUN/PASS、35浏览器 marker，N04_BATCH_SOURCE_PASS/N04_BATCH_BOUND_PASS；原生三平台15项0次，19项重点保留测试逐项PASS（迁移、历史、备份、原件/文件身份及虚拟读取），原生候选/许可/漏洞与适用D03/C3实际挂载通过。Windows Job145960258561 archive25.029s/Go test31s，缓存原始MSI/ZIP校验成功且工具/Go退出0。前次main 47609499623 为 archive39.769s/Go test47s/Job147s，新增11项当时各测试报告之和6.31s，不能将总差值全部归因于去重。Common 逻辑步骤10s、Job108s，未成为本轮关键路径；自然暖样本仍不足以宣称稳定提速。合并 f8ccba1a3dd4cffd59d257bf596e9e1e8e54e2a3，main CI47611209516 五Job实际成功（scope8/Common118/Linux79/macOS63/Windows134s），Common 15项各一次及35浏览器标记，原生15项均0、原生包/许可/漏洞及适用实挂通过；Windows archive30.504s/Go test37s。两轮分层成功，不宣称稳定提速。暂不继续扩大至整个 archive 或移除迁移/备份及文件系统测试，避免牺牲原生证据。服务端保护与手动候选权限边界不变。

## 7. W03 有限并行配对裁决（2026-12-06）

#195 HEAD 43ed29f550f58d8abb79b05c85576c984074f239 / CI47611746913 / Job145962765150 SUCCESS（203s）。实际同 Windows Runner、同编译测试二进制，临时仅为15项隔离测试加入可选择的t.Parallel，当前15项Common排除范围保持，三对交替串行/并发2：19014/19061、18802/19536、18867/20084ms；六次65顶级PASS/9 SKIP完全一致，实验组15项实际PAUSE。中位额外734.5ms（3.91%），三组无收益，未达预定≥2s且≥10%且三组均改善门槛，KEEP_SERIAL。普通CI47611746859成功，关闭不合并。可能有磁盘竞争，未独立证明原因；不扩大并发、不改变SQLite耐久性或原生覆盖。无前端产物构建与正式嵌入内容不同，保留两模式，尚无受控重复编译优化收益证据。

## 8. Windows CI 优化任务书 v2.0（2026-12-06）

Owner 批准 W06→W07→W08；不重复历史 W01–W05、工具调度、缓存拆分、公共15项扩容。阶段0 main 14e6a9e7a510084260dc0f345d14d0e3ecf9a92a、无开放PR；#228 main CI47651549023 SUCCESS（scope13/Common102/Linux83/macOS51/Windows182s；Windows go setup26、no-web10、compile/test92、candidate7、binary scan2s），PR CI47651239433 Windows169/Common115s。历史普通样本 CI47610932829 PR141/Common108s、47611209516 main134/Common118s；不同业务版本，不用这些值声称受控净提速。任务书基线 CI47644858955 Windows170、workflow181s，candidate7s、PASS→下一步约4.93s。服务端 GET branches/main protected=false、rulesets=[]、详细 protection 403 Resource not accessible by integration；未获管理员配置权限，AGENTS 五Job实际核查仍为合并门槛，不冒充强制服务端保护。当前连接无 workflow_dispatch 调用，手动冷候选实际 NOT_RUN。

| 任务 | 状态 | PR/证据 | 裁决 |
| --- | --- | --- | --- |
| W06 | PASS | #230 HEAD52331d182123343a2aa5623a88ea1dd9b9ec7689 CI47653025795；main8d5100e68f6642b1102bdfd398d5f681c9dbe712 CI47653313187 SUCCESS | 仅 finally clearTimeout，保留真实 exit、SIGINT/5s/SIGKILL及全部包断言。隔离 Node22.16.0 Linux 正常真实子进程6.9ms/整个进程0.18s、忽略SIGINT超时5013.7ms/实际SIGKILL，整个5.10s。三平台实际包/许可/漏洞PASS；Windows candidate7→2s，PASS→下一步0.123s（基线4.93s），Linux0.018/macOS0.044s。 |
| W07 | PASS_LIMITED / KEEP | #231 首个HEAD f4f622d 工作流字符串替换异常，纠正固定423e90a77036fb31f75763b8c415322e5d380c75 CI47653450958；main991dce4cc07388b6e50ad8ce08398e5752e515a6 CI47653717323 SUCCESS | 普通 Common 前置真实 no-web 503/未知API404、文件缺失/干净源码及精确PASS marker；原生委托专项、正式前端和所有其余验收保留。全量原生分支由#233/#232实际证实；初步全Workflow改善但Windows净收益不稳定，后续自然暖样本继续测量，不承诺18s。 |
| W08 | PASS_LIMITED | #233 HEADb8c2e5ced4851e833b42a514faa40b7ab8e91ab8 CI47653844076；main39309665f429af3c9c15717b3c49ae1482458e4e CI47654152004 SUCCESS；#234 32f3188b0f26bbb39a045b4e87c5ea1bf9e7ff4c CI47654241750 SUCCESS，关闭不合并 | 未知路径默认全量。逐文件核查仅5个现有浏览器组件（index.css/ui/common/named-picker/collection）与2个既有隔离外部资料测试 client_test/service_test 为普通；测试本身仍原生三平台。archive/音乐资料产品/CUE/FLAC/虚拟挂载/SQL/构建/CI/未知均全量，增删/重命名保守全量；不扩大15项名单。真实分类器19场景PASS，普通实际#234、敏感#233/#232实际五Job通过，手动仅分类模拟。 |
| W09 | HOLD | #233 Windows archive49.183s，TestLocalCandidateBoundedTop5 3.83s/FiniteAcceptance1.90s；已读实际夹具 | P0 手动及保护缺口尚未闭合；普通性能稳定性仍不足，先不改测试，保留候选夹具事务化可能性，后续按条件最多2–3个。 |
| W10 | KEEP | 既有联合142/分离146s暖样本；W06/W07/W08旧锁联合200019547B | 不重复拆分，当前restore约15–23s；新x/text冷样本必须另计，无新机制证据不启动。 |

### API 实际暖样本与性能边界

以下 Windows runner windows-2025 x64；前四项旧Go锁实际200019547B/原始工具包缓存3455975B 命中。Workflow 采用 run_started_at→updated_at（成功Run），Job 采用 started_at→completed_at；不加并行时间。

| Run | 模式 | Windows(s) | Common(s) | Workflow(s) |
| --- | --- | ---: | ---: | ---: |
| 47653025795 | W06 普通 PR | 125 | 105 | 145 |
| 47653313187 | W06 普通 main | 151 | 121 | 169 |
| 47653450958 | W07 普通 PR | 123 | 96 | 134 |
| 47653717323 | W07 普通 main | 152 | 109 | 161 |
| 47653844076 | W08 敏感 PR | 132 | 103 | 见Run API |
| 47654152004 | W08 敏感 main | 178 | 97 | 187 |
| 47654241750 | W08 普通隔离PR（不合并） | 158 | 129 | 177 |
| 47653523979 | 新x/text冷PR，不计暖收益 | 257 | 131 | 270 |
| 47654206667 | x/text整合PR，不混入旧锁对照 | 144 | 108 | 156 |

W07 旧锁相邻普通 PR/主线对比：Windows 125→123、151→152；全Workflow145→134、169→161；no-web 原生9/12s→委托0，但后续 compile/test44/49→56/69，archive34.033/37.643→35.092/44.047s，不能把局部步骤省时等同净收益。#234 普通实际Common 15项及 no-web marker，三原生委托专项、精确排除原名单、仍执行 N03_SESSION_CACHE_PASS、正式候选/许可/漏洞及适用实挂；Windows archive46.651s。W08 敏感 #233 三原生各15项、各 CI_NO_WEB_PASS、Common 浏览器与候选均通过，main 完整成功。旧锁 W07+W08 普通观测123/152/158中位152（n=3含1个实验，非三个自然样本）；全量132/178中位155（n=2，跨事件）。不能认定普通110–120秒或全量145–160秒稳定达标；W06 有明确因果证据，W07 暂保留完整覆盖下初步workflow改善，W08 安全分类收益优先。后续自然可比暖样本不足，不为凑数反复重跑。实际新依赖冷CI独立；不将 Windows257→144 全部归因优化。P0 工程变更已合并，功能覆盖普通/敏感已实测，实际手动冷交付、服务端保护及稳定性 HOLD；无发布、部署、额外付费资源或安全配置变更。

## 9. 实际手动冷交付功能验收（2026-12-06）

Owner 触发 [CI47654957244](https://github.com/sunxu/discavium/actions/runs/47654957244)，event=workflow_dispatch，固定 main e036654d063cffcf9b585b43b98b94266276c3cf，五 Job SUCCESS；Workflow181s，scope6s/Common116s/Linux105s/macOS96s/Windows170s。scope19场景PASS，Common浏览器PASS，三个原生实际CI_NO_WEB_PASS、CI_NATIVE_COMMON_LOGIC_PASS count=15、V08_DELIVERY_CANDIDATE_PASS、DELIVERY_NOTICES_PASS、DELIVERY_GO_VULN_SCAN_PASS；Linux/Windows D03/C3实际通过，macOS真实挂载未执行。Windows 候选步骤仍2s，冷样本不与普通暖CI直接比较。

实际 API artifacts（为 GitHub artifact 包摘要，非内层候选ZIP摘要）：

| 平台 | Artifact ID | 字节数 | SHA-256 |
| --- | ---: | ---: | --- |
| Linux AMD64 | 15989847311 | 10855243 | 3a4b8dc44665c1c85baa2db8d37c15c19434049a6e51be71373b6704d64d66f3 |
| Windows AMD64 | 15989743903 | 11161583 | 049cf97758fb6c93fc9fb12e08352c6be63e62a762c99b2b177880688e069963 |
| macOS ARM64 | 15989643170 | 10596966 | 88bcb32f9e867b7543f5d8ad92238d2eb2b38d504a0db9c9b0db211f69d53575 |

W06/W07/W08 与 P0 手动冷交付功能验收 PASS，取代第8节的 NOT_RUN/HOLD；性能稳定目标未证明，继续自然样本，不为凑数重跑，W09 HOLD/W10 KEEP。分支保护是工程安全增强而非本版本前置条件；暂不配置或新增 ci-gate，AGENTS 已有实际 CI 复核仍须执行。未发布 Release 或部署。返回 v0.3.0 主线。

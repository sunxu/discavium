# FUSE 后端有限实验

Owner 授权的独立实验；关联 R-003、R-011、R-401、R-407 与 ADR 0001。只比较 cgofuse v1.6.0 和 Go-FUSE v3 固定伪版本 3bfb9cc9eb57。Go 1.25.x；固定直接依赖，首次由 CI 解析传递依赖并上传 go.sum 作为留证（不代表已有验证）。不修改正式架构、不引入产品依赖、不启动 MVP。

第一轮：三个系统编译；Linux 若 /dev/fuse 及权限可用，顺序执行两个后端的 100×1000 和平铺 100000 文件挂载，固定数据、8 并发 stat、两轮、固定随机读、只读打开及不存在文件、卸载；输出时间、进程 RSS、线程、FD、日志。两套适配用各自 API，目录缓存和请求合并行为不完全相同，性能仅为整体原型比较，不是隔离 CGO 开销。合成字节不是 FLAC；不测试 PCM、版本更新、长期泄漏、GUI、普通用户安装或真实 NAS。后续仅对通过第一轮的后端补真实设备和 FLAC 验证。

无法安装构建依赖、无法挂载、测试失败均单独记录，不以编译通过代替挂载通过。macOS 和 Windows 托管 Runner 第一轮仅编译，不改变系统安全策略、不安装运行时内核驱动进行挂载。macOS cgofuse 构建尝试安装 macFUSE SDK；若环境阻止，则记录构建阻塞。Linux 挂载失败不得标记 PASS。未验证平台和能力保持未验证；实验不合并主线，待 Owner 审阅结果。

## 第二轮：桌面平台挂载冒烟

第一轮固定运行 [47172050643](https://github.com/sunxu/discavium/actions/runs/47172050643)，六个构建及 Linux 挂载任务全部成功。Linux 10 万文件、8 并发：cgofuse 四轮 stat 22.919 s，Go-FUSE 19.591 s；分层枚举 481/864 ms，平铺 424/872 ms；记录的 VmHWM 最大 28328/105204 kB，采样线程最大 20/10。两套原型不同的 inode、目录枚举、缓存机制及固定执行顺序不支持隔离 CGO 开销或作普适性能结论；第二轮并非严格热缓存。原始证据 [Linux artifact](https://github.com/sunxu/discavium/actions/runs/47172050643/artifacts/15759387889)。

第二轮在独立分支尝试 Windows 两后端 WinFsp 及 macOS Go-FUSE FSKit 真实挂载，复用合成目录和固定字节。仅安装官方签名运行依赖，不降低 macOS 启动安全策略、不绕过扩展批准、不打开 Windows 测试签名模式。若环境需人工批准或安装失败，结果保留失败/阻塞；不推定后端不支持真实设备。Windows Runner 测试不代表非管理员用户安装或普通用户挂载已经验证。macOS cgofuse 仍保留真实设备专项（不尝试默认 kext 路线）。不启动 Linux 更大规模压测、FLAC、GUI 或正式产品开发。

## 第二轮结果及唯一待解阻塞

固定运行 [47173187836](https://github.com/sunxu/discavium/actions/runs/47173187836)，提交 `5c2d014b8020`。Windows Server 2025 + WinFsp 2.2.26323，cgofuse 与 Go-FUSE 均无 CGO 构建并通过实际挂载、根目录及单子目录枚举、100 个固定文件的属性/随机读取/EOF、写入打开拒绝、不存在路径及卸载验证。就绪耗时分别约 219、203 ms，独立 Runner 单次记录，不作性能优劣依据。证据：[cgofuse](https://github.com/sunxu/discavium/actions/runs/47173187836/artifacts/15758308311)、[Go-FUSE](https://github.com/sunxu/discavium/actions/runs/47173187836/artifacts/15757683869)。

macOS 15.8.2 arm64，macFUSE 5.5.0 安装、Go-FUSE 无 CGO 编译成功，实际挂载阶段退出 1：`fskit: macFUSE FSKit extension is not approved`。判定环境 BLOCKED（原 CI 任务仍为 failure），不是后端功能 PASS 或已证明不支持。证据：[macOS](https://github.com/sunxu/discavium/actions/runs/47173187836/artifacts/15759202739)。不重复相同托管 Runner，不降低系统启动安全策略、不绕过扩展授权。

下一步只在可交互的真实 Mac 上验证 Go-FUSE FSKit；使用已批准 macFUSE 5.3.0+（本轮安装版本 5.5.0），普通用户运行。若尚未批准，由设备所有者在系统设置 → 通用 → 登录项与扩展 → 文件系统扩展中启用 macFUSE，必要时先打开其注册应用；不启用传统 kext 或降低安全策略。以下命令以已安装 Go 1.25.14 或兼容 Go 版本、Python 3 及已授权框架为前提：

```bash
git clone --branch experiment/fuse-desktop-smoke --single-branch https://github.com/sunxu/discavium.git discavium-fuse-test
cd discavium-fuse-test
git checkout --detach 5c2d014b8020b14a710f1a7c033243dac751de1e
cd experiments/fuse-compare
mkdir -p evidence
CGO_ENABLED=0 go build -mod=mod -tags gofusebackend -o probe .
go version -m probe | tee evidence/build.txt
python3 desktop_smoke.py ./probe evidence/result.json
```

提交 evidence/result.json 与 evidence/result.mount.log（可脱敏绝对路径）供审阅。若挂载通过，再针对实际 FLAC 合成、版本更新及缓存一致性验证；若失败，先定位具体原因。当前两个候选均保留，Go-FUSE 为优先验证对象，ADR 0001、正式 main 与 MVP 授权均不变。实验尚未证明普通用户安装、完整只读写保护、GUI、长期资源稳定性或生产可用性。

## macOS 本地验证结果（Owner 提供，2026-12-04）

环境：macOS 26.6.2 (25G83) arm64，macFUSE 5.5.0；沿用上述实验。初次挂载 `mount(8) returned 69`，系统日志显示扩展启动失败（ExtensionKit Code=2 / NSCocoaErrorDomain Code=4099），pluginkit 最初仅列出 3 个 Apple 模块。重新注册 macfuse.app 后，两个 macFUSE 模块及正确 Parent Bundle 出现。随后 Owner 提供如下成功结果（去除本机绝对路径，重复 JSON 只计一次）：

```json
{
  "platform": "macOS-26.6.2-arm64-arm-64bit-Mach-O",
  "status": "PASS",
  "phase": "complete",
  "mount_ms": 816.3161249976838
}
```

按现有 desktop_smoke.py 通过标准，覆盖实际挂载、目录枚举、100 个文件属性/固定字节随机读取、EOF、写入打开拒绝、不存在路径及卸载。此为 Owner 提供的本地运行证据，不是 CI 结果；未独立核实本机二进制哈希、构建信息或完整日志，不将重复输出视为独立运行。注册修复后通过支持环境异常判断，但不单独证明 ExtensionKit 故障的唯一根因。原 macOS 托管 CI 仍为失败/授权阻塞。部署须明确 FSKit 注册、授权与挂载故障诊断，不将无 CGO 等同无运行依赖。

阶段结论：Go-FUSE v3 三平台基础编译及挂载已有证据（Linux/Windows CI，macOS Owner 本地），优先进入有限正确性验证；cgofuse macOS 实挂未验证。后续重点为分轨 FLAC 动态标签合成、随机读取及 PCM 一致性，随后验证已打开句柄与新打开文件的版本及内核缓存边界（尤其 FSKit 通知限制）。不据此判定生产就绪或全面性能胜出；尚未验证长时稳定性、GUI、完整写保护及其他 macOS 版本。保留 ADR 0001、正式 main 及 MVP 暂停状态，等待进一步实验及 Owner 选型确认。

## 第三轮：FLAC 核心正确性（待 CI）

仅对 Go-FUSE v3 继续实验；复用现有挂载适配器及卸载控制。实验核心为 Go `io.ReaderAt` 动态头部 + 源压缩帧，固定源与元数据快照，不在挂载中物化完整文件。独立输出仅供外部解码器校验。真实合成样本为 44.1 kHz/16 bit、96 kHz/24 bit 双声道；替换标题及 RGB8 PNG 封面，保留 STREAMINFO、SEEKTABLE 与原始帧，检查精确文件大小、跨头部/帧边界及 EOF，8 并发固定随机读取，原始 PCM 和源文件字节不变。未知/复杂元数据类型、整轨 CUE、源外部变化及生产标签策略不在本轮范围。

三平台运行纯 Go 核心单元测试；Linux 真实 FLAC 独立解码（flac CLI）及挂载测试。Windows/macOS 仅核心测试及构建，不将其视为挂载 FLAC 已通过。暂不测试缓存更新、长期资源、SQLite；待本轮证据通过后再推进。原有桌面冒烟及正式架构不变。

## 第三轮结论与第四轮边界

固定运行 [47178366885](https://github.com/sunxu/discavium/actions/runs/47178366885)，提交 ad6b9a47bd09，四任务全通过。两种真实 FLAC（44100/16、96000/24 双声道）在 Linux 上独立解码、挂载、每组 305 偏移读取、PCM、压缩帧及原件不变均 PASS；原头 8458 B，虚拟头 263 B，压缩帧完全一致。[原始证据](https://github.com/sunxu/discavium/actions/runs/47178366885/artifacts/15759849500)。macOS/Windows 只验证纯 Go 核心测试及编译。

第四轮仅验证固定原件、同路径发布不同元数据大小的两个不可变 FLAC 版本。候选机制：版本化 inode、原句柄保留旧 inode，零属性/目录 TTL、Open 请求 DIRECT_IO；不构建通用版本管理或缓存系统。控制指令 next 只切换预生成头部引用。Linux/Windows 实挂后保留旧句柄，发布后 3 秒内要求路径属性及新打开文件指向新版本，交错随机读取、完整字节、fstat、SEEK_END/EOF、独立解码及原件保护均须通过。3 秒是实验可见性上限，不是产品需求或承诺；Windows 平台固定缓存不保证遵守 Go TTL/DIRECT_IO。macOS 仅编译；后续经授权环境实测。若失败，定位具体平台缓存/文件语义，不扩大业务实现。不覆盖源文件外部修改、连续多版本、目录重命名、长期资源或 GUI；不启动 MVP。

### 第四轮首次运行及测试修正

[47179709481](https://github.com/sunxu/discavium/actions/runs/47179709481)（ade7719b24a6）：Linux 23 项检查全部 PASS，旧/新大小 353255/386024 B，可见时间约 50.47 ms（含轮询）；macOS 编译及核心回归 PASS，挂载未执行。Windows 编译、WinFsp 与 flac 安装均通过，但测试准备阶段 CreateProcess 返回 WinError 206，原因是 32778 字符标题加其他参数超过命令行长度限制，未进入挂载阶段，分类 TEST_BLOCKED 而非版本语义失败。保留原运行记录；仅将合成标题重复次数 4096 调整至 2048（仍有 16385 B 长度差），两个平台重新执行同一套检查，不变更实现、依赖或 3 秒可见窗口。不宣称 Windows 已通过。

### 第四轮真实 Windows 属性问题及有限诊断

[47180256489](https://github.com/sunxu/discavium/actions/runs/47180256489)（368c5cab393e）：Linux 回归 PASS（旧/新 353255/369640 B，约 50.74 ms）；Windows 完成真实挂载，旧初始读取、新路径大小（约 1016 ms）、新完整读取及全部交错读取通过，旧句柄 fstat 失败，后续检查未执行。[Windows 原始证据](https://github.com/sunxu/discavium/actions/runs/47180256489/artifacts/15761744318)。未记录实际错误大小，不能确认是返回新版、零值或其他值。固定上游 WinFsp 适配层源码中 FileInfoTimeout=1000 ms，FileContext 按句柄分配，getFileInfo 转发到对应节点；存在内核同路径属性共享的可能，尚未证实。

本轮仅增加 LOOKUP/GETATTR/OPEN 日志、Python fstat 与 Windows GetFileSizeEx 对照，以及同一 Runner 两组独立运行（原基线、发布时 NotifyEntry）。失败后额外观察 1.2 秒缓存自然过期，不替代原始验收，不修改 3 秒可见窗口或版本读取要求。若通知组通过仍需独立回归；若失败，停止盲目调整缓存，评估平台机制和明确降级方案，等待 Owner 决策。macOS 挂载一致性仍未验证。正式产品不变。

### 第四轮诊断收口：HOLD（2026-12-04）

固定运行 [47181382202](https://github.com/sunxu/discavium/actions/runs/47181382202)（c7204f3fec22）：Linux 回归 PASS，macOS 核心/编译 PASS、挂载未执行；Windows 基线和 NotifyEntry 两组均 FAIL。旧/新版本正确大小 353255/369640 B，路径新版本可见时间分别 1016/46 ms（单次含轮询）。两组在首次双句柄属性查询时 fstat 与原生 GetFileSizeEx 均报告旧=新=369640 B；等待 1.2 s 后先查询旧句柄，二者均报告 353255 B。旧、新读取及交错字节校验通过；日志 LOOKUP/OPEN/GETATTR 中各版本对应大小正确，NotifyEntry 返回成功。证据：[Windows artifact](https://github.com/sunxu/discavium/actions/runs/47181382202/artifacts/15764020127)，[Linux artifact](https://github.com/sunxu/discavium/actions/runs/47181382202/artifacts/15763401177)。现象强烈支持 Windows/WinFsp 同路径属性缓存共享，未追踪驱动内部具体代码；不是 Python 单独错误，亦不能泛化为所有 WinFsp 版本/后端均失败。后续 EOF 等因原验收提前终止，不能判 PASS。

正式需求 docs/requirements/VIRTUAL_LIBRARY.md D52、D176、§9.4 要求旧打开句柄精确大小、元数据及字节快照、新打开读取已发布版本。当前 Go-FUSE v3 + WinFsp 固定版本不满足该条件，不能通过取消 fstat 或只检查 PCM 关闭问题。主动失效或等待缓存过期均未解决。按约定停止无证据的缓存参数反复试验；不启动资源稳定性/SQLite 实验作为替代验收，不修改 main/ADR，不推进 MVP。

待 Owner 决策：优先考虑按文件延迟发布（管理数据编辑即时保存，虚拟文件在相关打开句柄安全释放后才发布新版本；须验证平台实际 Cleanup/Close、并发打开/发布、缓存和可见时延，不能宣称已经实现）。该方案改变发布时机，需明确认可，不能默认为通过原即时切换测试。若必须在旧句柄存续期间同路径即时发布不同长度版本，则先做有限上游机制核查和 cgofuse 同口径对照，必要时评估支持的原生机制；不预设能修复，也不维护自建驱动 fork。版本化路径或固定容量元数据为备选，有路径稳定性/任意长度限制，不默认采用。macOS 实际版本行为仍待验证。最终选型 HOLD，Go-FUSE 仍是有基础证据的候选，既有 ADR 0001 不变。

## 第五轮：旧句柄失效候选（Owner 授权有限实验，2026-12-04）

授权仅为候选实验，不改变 D52/D176/§9.4 或 ADR 0001。沿用原分轨 FLAC、两个版本、同路径、版本化 inode、零 TTL 与 DIRECT_IO。原子发布后，旧节点后续进入的 GETATTR/OPEN/READ 返回 EIO（已进入的读取允许完成旧字节；不能返回混合字节），不再向属性缓存提交旧大小。使用现有 NotifyEntry 加速发布，不以通知成功代替正确性；FSKit 实际支持待验证。旧 OS 句柄不会被强制关闭。

Linux 与 Windows 对元数据增长、缩短分别真实挂载。发布 ACK 后立即要求旧句柄有效区间读取显式错误（不得成功返回旧/新字节或假 EOF）；旧句柄持续打开，跨两次 1.2 s 缓存过期，交错探测旧属性、旧读取、新属性、路径大小、新随机读取、新 SEEK_END/EOF 及新打开完整字节。旧属性允许 OS 明确报错或返回已发布版本大小（缓存可能绕过用户态回调，不承诺旧 fstat 必然报错），不得成功返回过时大小或污染新属性。独立 PCM、原件不变、卸载仍需通过。3 秒路径可见窗口保持不变，不代表发布瞬间所有 OS 缓存已刷新。macOS CI 仅编译与核心回归。尚未测试并发发布、已进入回调竞态、GUI/播放器及长期资源；不把候选语义 PASS 等同原快照要求 PASS。保留原失败证据和原实验分支。若失败，保留实际诊断，不调整验收条件。

### 第五轮结果：候选语义 Linux/Windows PASS（2026-12-04）

固定运行 [47183682937](https://github.com/sunxu/discavium/actions/runs/47183682937)，提交 0e91d63cb541，3/3 CI 任务通过。Linux/Windows 各增长与缩短一组（353255↔369640 B），每组 46/46 检查通过，共 184 项。各组七次旧有效区间读取均明确报错；Linux 旧属性均 EIO，Windows 首次旧属性与新属性均为已发布大小，1.2/2.4 秒后旧属性 fstat/GetFileSizeEx 失败（原生 1117），新属性始终正确。新字节、EOF、PCM、原件及卸载 PASS。新版本可见单次约 Linux 50.6–50.8 ms、Windows 47 ms（含轮询）。[Linux 证据](https://github.com/sunxu/discavium/actions/runs/47183682937/artifacts/15764786420)、[Windows 证据](https://github.com/sunxu/discavium/actions/runs/47183682937/artifacts/15764386857)、[macOS 核心/编译](https://github.com/sunxu/discavium/actions/runs/47183682937/artifacts/15763063517)。

macOS 实挂仍未验证，FSKit 不支持目录项通知的限制需保留，不能将 Linux/Windows PASS 推广到 macOS。Owner 可在已授权 macFUSE 5.5.0 环境，使用固定提交构建运行（需 Go、Python 3、flac CLI；不重复安装/注册已正常的 macFUSE）：

```bash
git fetch origin experiment/flac-stale-handle
git checkout --detach 0e91d63cb541a1c11688b23e0a8da61a0bbe8ee2
cd experiments/fuse-compare
mkdir -p evidence
CGO_ENABLED=0 go build -mod=mod -tags gofusebackend -o probe .
go version -m probe | tee evidence/stale-build.txt
python3 version_smoke.py ./probe evidence/stale-grow.json --invalidate --notify
python3 version_smoke.py ./probe evidence/stale-shrink.json --invalidate --notify --shrink
```

提交两个 JSON 和对应 mount.log；NotifyEntry 错误按实际记录，不能忽略任何验收失败。候选未测试并发发布竞态、播放器行为或长期资源。D52/D176/§9.4 未修订，原快照语义仍 HOLD，候选通过不等于正式变更批准。下一步独立执行有限资源重复负载测量，不将其作为解决 macOS 或版本语义风险的替代证据。

## 第六轮：有限重复负载与资源稳定性（待 CI）

复用第一轮 Linux bench.py 与完全相同的 10 万文件分层/平铺 fixture，只增加可选轮数、每轮并发打开读取以及空闲后 /proc 采样；不修改 Go-FUSE 文件系统实现。Go-FUSE 单后端，每种目录形态各 10 轮 8 并发全量 stat（合计 200 万次）、每轮 1000 个文件的打开/随机读取/完整读取/EOF（合计 2 万个打开读取），每轮 5 秒空闲，最后 20 秒空闲；记录耗时、P50/P95/P99、VmRSS/VmHWM、Threads、FD、卸载结果。保留原件无关合成 fixture，不把固定字节测量当作真实音乐大库或动态版本泄漏证明。资源趋势仅用于识别明显持续增长或句柄未释放，暂不预设未经测量的性能阈值，也不把短时 PASS 当作长期无泄漏。macOS 旧句柄候选实挂与正式 D52 变更仍独立待决。SQLite 后续单独验证，不启动 MVP。

## 第六轮结果与第七轮：统一安全重挂载有限实验（2026-12-04）

资源运行 [47184424351](https://github.com/sunxu/discavium/actions/runs/47184424351) PASS；Linux 10 万文件每形态 10 轮，合计 200 万 stat 与 2 万打开读取，最终 RSS 分层 119396 KiB、平铺 110968 KiB；FD 20，线程 12/11，最终 20 s 空闲无下降但无明显线性增长。原始证据 [15763598201](https://github.com/sunxu/discavium/actions/runs/47184424351/artifacts/15763598201)。非长期泄漏证明。统一重挂载设计已通过 [PR #22](https://github.com/sunxu/discavium/pull/22) 合入 main 840b66e8d459。新实验从该 main 建独立分支，复用冻结的 Go-FUSE/FLAC 核心文件，不合入实验历史或产品代码。

第七轮仅验证同进程同路径 A→B（增长/缩短），两虚拟文件中 unchanged 始终复用同一预生成 flacView 引用，管理侧 prepare 不修改当前挂载。普通文件 Open/Release gate 阻止忙碌刷新并拒绝 draining 中的新 Open；Linux 正常 fusermount3 -u、macOS syscall.Unmount(path,0)，不调用会先关闭通道并尝试强制卸载的 FSKit Unmount；Windows gate 排空后才调用 WinFsp Unmount（该调用本身并非安全卸载保证）。打开旧文件时刷新必须拒绝，旧内容继续可读；关闭后正常卸载，注入一次确定性失败（不模拟真实 OS 挂载错误），保持未挂载状态及待发布 B，重试同路径挂载，检查新/未改文件完整字节、大小、随机读取、EOF、PCM、原件与卸载。无强制卸载成功判定。只验证普通文件 fixture，不证明目录/mmap/隐含 OS 句柄或并发发布竞态的安全性。复用的是已生成内存视图，不是持久化缓存或真实 10 万首属性索引；实际派生属性存储未冻结。macOS 托管 CI 核心/编译，实挂需 Owner 已批准 FSKit 本机。

本地复用固定测试构建后执行 `python3 remount_smoke.py ./probe evidence/remount-grow.json` 和 `python3 remount_smoke.py ./probe evidence/remount-shrink.json --shrink`。不启用动态版本切换。失败保留证据，不降低验收，不启动 MVP。

### 第七轮结果：Linux/Windows PASS，macOS 待实挂（2026-12-04）

固定运行 [47190261142](https://github.com/sunxu/discavium/actions/runs/47190261142)，b47ab265d3c3，3/3 CI 成功；Linux/Windows 各增长及缩短一组，各 53/53 检查通过，共 212 项。日志均显示同一进程 A 挂载→打开文件时 REFRESH_REFUSED EBUSY→旧内容保持→正常卸载→注入失败 pending=B→同路径 B 挂载；新旧长度 353255↔369640 B，未改文件复用 a 内存视图、大小、字节、EOF、PCM、原件及最终卸载通过。[Linux](https://github.com/sunxu/discavium/actions/runs/47190261142/artifacts/15767167520)、[Windows](https://github.com/sunxu/discavium/actions/runs/47190261142/artifacts/15768620906)、[macOS 编译](https://github.com/sunxu/discavium/actions/runs/47190261142/artifacts/15766734599)。macOS 仅核心/编译，仍需本机真实挂载。

```bash
git fetch origin experiment/fuse-safe-remount
git checkout --detach b47ab265d3c398b6bf57592efc4a85b23f13a6a9
cd experiments/fuse-compare
mkdir -p evidence
CGO_ENABLED=0 go build -mod=mod -tags gofusebackend -o probe .
go version -m probe | tee evidence/remount-build.txt
python3 remount_smoke.py ./probe evidence/remount-grow.json
python3 remount_smoke.py ./probe evidence/remount-shrink.json --shrink
```

不重复调试动态发布，不把 gate 普通文件测试等同于所有 OS 句柄、目录/mmap 安全证明。故障注入验证状态恢复而非真实系统挂载故障，缓存仅为同进程引用复用；具体持久属性实现待确认。继续独立 SQLite 无 CGO 驱动有限实验，正式 Go+cgofuse ADR、MVP 暂停不变。

### 第七轮 macOS Owner 实挂补证：三平台有限实验 PASS（2026-12-04）

Owner 提供 macOS 26.6.2 arm64 两组本地运行 JSON 及日志，增长 353255→369640 B、缩短反向，均 53/53 PASS。增长 PID 80146、缩短 PID 80174，各自 A/B 会话保持同一 PID；均显示 PENDING_B、REFRESH_REFUSED resource busy、SESSION_UNMOUNTED、REFRESH_FAILED pending=B injected=true、SESSION_READY version=B reused_unchanged=true。完整字节、大小、随机范围、EOF、未变视图、PCM、原件、退出及挂载消失均通过。结合 Linux/Windows CI，共六组 318/318 项检查通过；macOS 为 Owner 提供的本机证据，不是托管 CI 实挂，未独立核验二进制或 build.txt。既往 FSKit 动态发布失败保留，不再构成会话重挂载的实验阻塞。普通文件 gate、注入失败及内存引用复用的范围不变；未验证目录/mmap/隐藏句柄、真实 OS 挂载失败、并发编辑发布、真实播放器和长期负载。统一重挂载设计已合入 main，实验代码不合入产品，ADR 0001 不变。

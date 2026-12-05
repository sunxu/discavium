# 第五阶段 E04 实际使用验收

状态：P3 21轨真实管理库有限异盘恢复及重建 PASS；P2 真实双发行版21轨及基础收藏有限 PASS；P2 真实15轨持续活跃负载有限 PASS；P1 macOS 候选安装及同 Schema 隔离升级回退有限 PASS；真实单碟备份恢复、真实双根登记有限 PASS；macOS 十万首隔离合成源真实 OS 挂载 PASS（§5.1）；E04 已执行专项有限 CLOSED（Owner 批准首版工程有限收口），完整验收未证项及正式发布仍 HOLD。依据 ROADMAP 已批准 E04，复用既有验收，不重新裁剪 V01–V09。工程基线 dfe810679dea28da8ad7e4d15b0d5d0d2a62894f（E03 收口）；验收准备 PR #93（main e560d70e62be，CI 47479784046 三平台通过）只扩展测试证据和文档，不增加生产功能、依赖或迁移。实测必须记录实际部署 HEAD、Go/平台及挂载驱动版本；未获得证据的断言不标 PASS。

## 1. 已有证据与剩余差距

| 范围 | 可复用的有限证据 | 仍待验证 |
| --- | --- | --- |
| V01 | 16 文件、10 FLAC 的真实单碟及 34 文件、2 设备观察值的真实双根前后 SHA-256 / 路径一致；CI 重复扫描、离线/缺失、任务栅栏 | 生产规模样本、未完成写入在真实环境的观察边界 |
| V02/V03 | 已有独立双核心、标签、封面、来源历史、批次恢复 CI 和真实样本；Owner 曾确认实际页面 | E02 连续确认流程的真实使用成本，实际多发行版本，不能以单碟代表所有业务 |
| V04/V06 | 独立 FLAC 解码、原帧/PCM、随机/EOF、属性、只读及安全重挂载；已有实际三平台挂载 | 真实更大曲库与持续资源、实际故障恢复边界；已有工程上限不是生产容量 |
| V05 | E02 明确分类/持有/历史、离线、部分原抓覆盖及统计，合成 fixture 回归 | 用户实际收藏分类与独立档案确认、避免副本误计；真实样本不自动认定来源 |
| V07 | 既有三平台实际挂载及 Owner Finder/播放器有限确认；最新 Linux/Windows/macOS 读取并行扫描 | 实际音乐服务及名称/版本、完整播放/跳转/重新扫描；真实 BT 做种并行 |
| V08 | E01 备份恢复/旧版本兼容、Owner 真实单碟临时库恢复（含收藏历史）、E02 连续操作、E03 配置诊断及 Web 扫描回归 | 实际管理库独立恢复、长期资源、使用者操作体验；遗留任务状态与实际进程退出区分 |

不重做 V09 已暂缓的能力；上述有限证据不等于完整长期 A 项或首版 PASS。实际性能阈值、可接受资源曲线及观察时长在得到实际规模、硬件、并行负载后确定，不用合成样本外推生产 SLA。

## 2. Owner 第一次操作（有限 PASS，留档，不重复执行）

从项目仓库根目录执行。确认工作区无未提交变更后使用 main 最新提交，记录 `git rev-parse HEAD`、`go version`、`uname -srm`、`flac --version`、实际 FSKit/平台驱动版本。不要强制切换或覆盖本机工作区。沿用已授权 `DISCAVIUM_ACCEPT_ROOT`（原单碟样本）；不扩展扫描范围。

```bash
test "$(git branch --show-current)" = main && test -z "$(git status --porcelain)" || { echo "请先确认 main 分支及干净工作区"; exit 1; }
git pull --ff-only origin main
git rev-parse HEAD
go version
uname -srm
flac --version
test -d "$DISCAVIUM_ACCEPT_ROOT" || { echo "请设置已授权的单碟样本目录"; exit 1; }
CGO_ENABLED=0 go test -mod=readonly -count=1 -v ./internal/archive -run '^TestLocalBackupAcceptance$'
DISCAVIUM_TEST_MOUNT=1 CGO_ENABLED=0 go test -mod=readonly -count=1 -v ./internal/virtualmount -run '^TestRealMountAcceptance$'
```

执行前确认在项目 main 分支且无本地变更；如不是，先自行保留工作再更新，不自动 reset。真实样本专项用独立临时库，包含以前的虚拟/元数据专项及新恢复；要求 LOCAL_BACKUP_ACCEPTANCE_PASS（collection_history、source_sha256_unchanged、virtual_rebuilt 为 true），实挂要求 E03_SCAN_READ_REGRESSION_PASS 和 D03_REAL_MOUNT_ACCEPTANCE_PASS。此处再次实挂是由于根 inode 修复后的适用回归，非机械重跑旧阶段。测试不使用现有服务的挂载点或管理库。若失败，保留错误，不强制卸载、不修改原件。仅回传聚合 PASS/FAIL 与工具版本，错误中私人路径自行脱敏。

### 2.1 2026-12-05 Owner 回传证据

- TestLocalBackupAcceptance：PASS，5.33 s（包测试 5.984 s）。16 文件、271061102 B、10 曲目；manifest、schema、history、collection_history、cover_bytes、links、virtual_rebuilt、source_sha256_unchanged 全 true。元数据及虚拟音频子专项全部通过；原始/虚拟音频逻辑字节 270733287/271741675。
- LOCAL_VIRTUAL_SNAPSHOT_ACCEPTANCE_PASS：冷/暖快照 16/12 ms，原始/虚拟帧读取 102/150 ms，属性复用、共享封面、句柄释放均 true。此前同样本 14/11/100/148 ms；单次观察无明显退化，不外推生产吞吐或资源 SLA。
- TestRealMountAcceptance：PASS，0.52 s（包测试 0.973 s）。os=darwin；E03_SCAN_READ_REGRESSION_PASS（scan_retry_identity、published_read_bytes 全 true）；D03_REAL_MOUNT_ACCEPTANCE_PASS 全部断言 true。
- 证据来自 Owner 终端回传，首次输出未附版本；后续双根验收同时补录 HEAD、Go、Darwin、FLAC（见 §3.1），驱动版本仍缺。未独立核验前两项执行瞬间版本，不要求重新运行已通过专项。临时管理库恢复与现有生产库恢复分别验收。

## 3. 新授权样本与实际服务

双根测试只接收两个明确授权的独立、已写入完成的小样本根，合计不超过 200 个普通文件和 4 GiB；不自动扩大到全盘。优先不同物理卷；设备观察数量仅作现场观测，不证明物理设备全局身份。macOS/Linux 使用冒号分隔（路径本身不能含冒号），Windows 使用分号。初始样本可与原单碟相同，第二根须额外授权。

```bash
DISCAVIUM_ACCEPT_ROOTS="$DISCAVIUM_ACCEPT_ROOT:/absolute/authorized/second/album" CGO_ENABLED=0 go test -mod=readonly -count=1 -v ./internal/archive -run '^TestLocalMultiRootAcceptance$'
```

要求 MULTI_ROOT_ACCEPTANCE_PASS，核对实际 files/bytes/observed_devices，重复扫描、跨根临时归组、重启、原件字节及路径一致。真实更大范围和更长时间仍需事前确认，不用扩大现有测试限制替代授权。

### 3.1 2026-12-05 Owner 双根现场证据（有限 PASS）

- TestLocalMultiRootAcceptance：PASS，1.56 s（包测试 2.196 s）。roots=2，observed_devices=2，files=34，bytes=667490669，repeat_scans=true，group_members=2，restart=true，source_sha256_unchanged=true。两个明确授权根均通过；设备观察值不能证明物理设备全局身份，不归档私人路径，不代表全库或跨根虚拟播放。
- HEAD e560d70e62be7c376e8f98398b9ac76f2071a91b；Go 1.27.0 darwin/arm64；Darwin 25.6.0 arm64；FLAC 1.5.0。Owner 终端回传，驱动具体版本未提供。已有专项无需重复。

### 3.2 实际音乐服务与 BT（待 Owner）

实际音乐服务需要明确软件与版本、平台、已部署/可测试情况；已有播放器名称及版本也补录，不重做既有全部播放验证。在独立挂载点及明确选定的少量真实发行版，记录库扫描、标签、封面、时长、完整播放、跳转、再扫描结果，管理编辑只在测试库；忙碌时不强制刷新。BT 仅在已经完成且正常做种的明确样本观察并行：记录客户端版本、任务实际状态和上传是否继续、Discavium 重新扫描/管理编辑/虚拟读取及原件前后哈希、失败和资源曲线。不得控制 BT 客户端，不主动重新校验或暂停任务，不扫描未授权下载根；瞬时稳定的预分配文件仍不能证明下载完成，发现未完成写入保留 HOLD。

### 3.3 实际使用阻塞与最小修复（专项 CLOSED）

Owner 回传 15 首全部挂载、Navidrome 识别虚拟标题与 15 首、59:21、344.78 MB，播放/跳转/切歌正常，BT 任务无异常。版本、实际实例隔离配置、上传流量与最终 SHA-256 尚未取证。管理标签修改后正常刷新返回 409；Navidrome 退出后 active=1 不释放，音频资源为零，lsof 无输出。不能据此认定 FSKit 泄漏或外部引用不存在。

分类诊断版在本机真实目录枚举 20 轮、D03/E03 通过；复用原验收管理库与 Navidrome 后，停止播放及退出实例均复现 operations=0、file_handles=0、directory_handles=1。Owner 进一步在同一隔离挂载上调用非强制 unmount(path, 0)：真实目录 FD 持有时 errno=16 EBUSY；关闭 FD 后仍残留 1 个目录引用，但系统正常卸载成功。证明本次目录计数不足以区分实际占用；未证明 FSKit 或 go-fuse 的底层通知缺陷。

最小修复限定 macOS FSKit 平台会话：排空仍原子拒绝新打开与临时操作；文件句柄或临时操作非零仍拒绝；仅剩目录引用时交给非强制系统卸载判定，EBUSY 保留旧会话并恢复访问，成功且旧服务确认停止后才发布新快照/释放预约；超时仍 uncertain。目录枚举及定位也受临时操作栅栏。Linux/Windows 仍拒绝全部活动引用。不清零、不强制卸载、不新增依赖或管理接口。真实回归及原件保护已取得下述证据；仅故障专项 CLOSED，E04 整体 HOLD。

2026-12-05 Owner 回传修复版原验收库标题编辑刷新、正常卸载均通过；BT_SOURCE_UNCHANGED_PASS（本轮前后 SHA-256 清单一致）。固定 HEAD 8d8bea508108555098c71de2bbf03da242257f0e 本机 TestRealMountAcceptance PASS（0.59 s，包测试 1.534 s）：E04_DIRECTORY_LIFECYCLE_PASS repeated_walks=20 active=0；E03_SCAN_READ_REGRESSION_PASS；E04_FSKIT_DIRECTORY_DRAIN_PASS real_fd_busy=true old_snapshot_preserved=true residual_directory_refresh=true；D03_REAL_MOUNT_ACCEPTANCE_PASS 全部断言 true。CI 47488750007 三平台成功，Linux/Windows 实挂通过；PR #96 已合并，main 07d205c334fa2cd74d31a5c8356130678e220346。故障专项 CLOSED；不证明上游引用消失，不将 BT 做种正常等同实际并发上传。

### 3.4 剩余现场证据

优先复用原验收管理库及 Navidrome 测试实例，检查当前生效封面；若缺失，从已确认来源采用有效图片或由 Owner 明确选择图片上传，核对虚拟 FLAC 的 PICTURE 字节与管理封面一致，再确认实际服务识别。已通过的播放、跳转、切歌、刷新/卸载不重复全面验收。仍需记录 Navidrome/BT/驱动版本、真实上传状态、资源观察及生产管理库独立恢复；没有实际上传证据则保留差距。不得扩大授权扫描范围。

2026-12-05 Owner 回传 E04_COVER_BYTES_PASS tracks=15，管理封面 SHA-256 与全部虚拟 FLAC 的前封面图片字节一致，并确认 Navidrome 专辑封面正常显示；版本 Navidrome 0.58.0 darwin arm64。Owner 随后回传 E04_REAL_LIBRARY_RESTORE_PASS：按独立备份、验证、正常解除旧测试挂载、隔离恢复和新端口/挂载点的流程，发行版与封面 JSON、虚拟文件完整 SHA-256 清单比较通过。现场仅见验收实例，未建立独立生产规模库；备份介质实际设备身份、清单具体计数及收藏/历史逐项对照未回传，不外推异盘容灾或生产规模。原件保护此前 BT_SOURCE_UNCHANGED_PASS，封面与恢复后如需最终确认则复用同一基准。

## 4. 实际备份与资源

实际验收管理库已完成上述有限恢复及 §5.2 P3 真实21轨异盘恢复验证，不再重复；独立生产规模库尚无现场证据，Owner 已批准留待正式使用后。后续生产验收时 Owner 先明确实际管理目录、独立备份存储及恢复父目录，确认可用磁盘空间；以不覆盖现有库和挂载为硬约束。使用已实现 -backup / -verify-backup / -restore-backup，不复制原始音频，不从运行中单独复制 .db。恢复到新目录；旧挂载安全状态不明则拒绝恢复，绝不强制卸载。使用不同端口和独立挂载点启动恢复副本，核对发行/收藏/关联/标签/封面及实际虚拟字节，对源库不编辑、不替换。CLI 启动配置另行记录（未自动持久化），恢复对照使用同一命名模式。

资源观察：实际规模、活动任务、扫描与播放器操作、BT 状态明确后再确定观察时段；记录实际进程 RSS/CPU、句柄数及 /api/system/diagnostics 的 Go heap、图片/头部逻辑字节、活跃句柄、goroutine；比较空闲基线、持续使用、关闭句柄后和正常卸载后。Go Sys/逻辑资源不是 RSS。不要在观察过程中自动调高上限或增加后台轮询服务；用真实数据决定阈值。失败、挂载不明、源变化或资源持续异常均保留 HOLD。

### 4.1 2026-12-05 恢复实例资源观察（有限 PASS）

Owner 提供 resource-observation.jsonl，121 条完整 JSON，14:56:25.326123 至 15:26:32.243344，1806.917 秒；Darwin arm64、Go 1.27.0、gomaxprocs=16、隔离端口 18592、schema 25 WAL；服务运行时间 216→2021 秒，全部采样 service=ok、database/mount available、mounted、无 error/pending。RSS 51168→51872 KiB（+704 KiB，+1.38%，亦为峰值）；Go Heap 15324856→11289528 B（范围 10144872–15417088）；Go Sys 41158920→41191688 B；FD 恒 11；goroutine 9→10、峰 21；CPU 119 次 0%、另 0.1%/0.3%。音频 active/header bytes 恒 0；图片恒 1 张、82408 B；目录引用恒 1，未累积，与已知 FSKit 行为一致但不独立证明根因。121 次均无扫描/快照准备，未采到音频活跃句柄，不能证明持续负载或正常卸载后资源释放；RSS 小幅增长不外推长期无泄漏。仅判 15 轨恢复实例小规模低负载观察有限 PASS，实际并发上传、持续播放/扫描、生产规模及卸载后证据仍 HOLD；不重复无负载观察，不归档完整私人日志。

## 5. 首版差距审查（2026-12-05，DRAFT）

审查基线 `4012a1ea6a78257bbc11840dcf757bbff62ceac6`。以 ROADMAP 的 V01–V09 和 ACCEPTANCE §3 为权威边界，复用既有 STATUS、专项与 CI 证据，核对当前模块及 HTTP/CLI/Web 入口。此为定向源码审查，不是逐行安全审计，不执行新测试，不对现场服务作变更；未获证据的完整 V 项保持 HOLD。

| 范围 | 已有实现及证据 | 剩余差距与最短路径 |
| --- | --- | --- |
| V01 | scan.go、rebind.go、move.go、groups.go、verification.go；授权根、重复扫描、身份/版本/位置、归组及按需校验；真实双根有限 PASS | scan.go 前后身份/大小/mtime 检查不能识别瞬时稳定的预分配文件；保留未完成写入的安全边界，先确认实际使用流程，不猜测完成状态。跨根及归组已有 CLI，Web 欠账归 V08。生产规模、异常存储及实际离线复验按需取证。 |
| V02 | release_http.go、association_http.go、release_relations.go、tag_confirm.go；双核心、独立对象、人工关联解除及录入凭据，合成双碟和真实单碟证据 | 真实多碟、多版本及未确认目标操作证据不足；复用现有功能有限验收。关联选择欠账归 V08，不新增自动识别。 |
| V03 | metadata_fields/effective/adopt/batch 系列、cover.go/cover_source.go；真实元数据、恢复、15 轨实际封面一致 | 核心能力不重做；cover-panel.tsx 仍手填成员/版本/位置/曲目 ID，metadata-panel.tsx 仍保留显式来源选择流程，优化归 V08。 |
| V04 | flac/view.go、virtual_track.go、virtual_attributes.go、virtual_snapshot.go；独立解码、随机/并发/EOF、模拟超 4 GiB、真实样本与资源释放证据 | 大文件已有合成范围测试，不机械重做；真实曲库规模及读取性能待测。先解决 V06 容量与性能证据，不改引擎。 |
| V05 | collection.go、collection_http.go、collection.tsx；明确来源/持有事实、历史及独立统计，现有 CI | 实际收藏分类及副本不误计证据不足；小样本使用现有操作，未知保持未知，不开发实体收藏/交易/愿望。 |
| V06 | virtual_snapshot.go、virtual_config.go、virtualmount；只读快照、稳定 ID 后缀、number-title/title-only、三平台安全重挂，FSKit 专项 CLOSED | 当前硬上限 100 发行版 / 1000 曲目；ACCEPTANCE §3 建议 10 万虚拟文件合成规模，尚非冻结要求。需 Owner 先确认实际目标规模，再测量现有快照准备、DB 查询、目录属性、读取、刷新、内存；只按证据调整上限或热点。不可无条件删除上限。命名及配置易用性归 V08。 |
| V07 | 三平台实挂，Navidrome 0.58.0、真实封面/刷新/卸载及 BT 原件哈希 | BT 做种共存不等于实际并发上传；补客户端/驱动版本、实际上传状态及有限资源观察，不人为制造网络负载或控制 BT。完整播放时长、其他版本支持及生产负载不外推。 |
| V08 | Web 五入口、概览诊断、发行搜索、录入凭据连续确认、已登记根扫描/取消/重试、CLI 配置及备份；实际管理库恢复 PASS | main.tsx 只有五入口，系统配置在概览只读诊断；CLI 才能新建授权根、归组及成员变更，release-operations.tsx 仍手填 Artist/发行组/普通关联 ID，cover-panel.tsx 同上。E02 已实现的录入凭据选择、挂载发行搜索和原因提示不重做。优先打通首次登记→明确归组→发行录入→封面→挂载的最小连续操作，复用 Store/API，保持显式授权及固定版本。系统设置入口、配置应用/重启说明、备份恢复入口及安装交付按实际首版要求审定。 |

### 建议执行顺序（待 Owner 裁决，不自动授权开发）

1. 当前 E04：完成已启动的资源观察，补最终原件哈希与 BT/驱动环境证据；不重启、替换或扩大正在观察的实例。若无真实上传，不视为通过。
2. 首版容量门槛：确认用户实际拟挂载发行版/曲目数及可接受构建/刷新时间；以既有测试能力作分级测量。10 万为既有建议，不直接当 SLA；若 100/1000 不满足使用需求，只对可复现瓶颈实施最小变更。
3. 首版实际操作闭环：将既有 UI-01–06 欠账按当前已实现内容去重；优先新根授权及档案成员操作、普通关联/艺术家/封面候选选择，复用现有边界和服务方法；不建立第二套业务模型，不为布局统一重写前端。保留高级易用性事项。
4. 交付核对：README 已有构建、驱动及 CLI 使用说明，CI 有三平台 Go 构建/测试，当前未见正式发行产物工作流；确认支持版本矩阵、许可证、版本号、安装/升级/回退手册及发布方式后再执行。无 Owner 发布授权不创建 release/tag，不新增自动更新服务。
5. 真实多碟、多版本、收藏事实及大规模/生产库证据按实际部署需求有限补验；已有 PASS 不重跑。V09 明确暂缓项保持原状，不因差距增加范围。

当前所有优先级为审查建议，不改变 ROADMAP 已批准范围或 A 项候选参数。正式发布仍需 Owner 确认收口与验收差距处理。

### 5.1 单挂载点 100000 首容量核查（目标 APPROVED，方案待测）

当前生产限制仍为 100 release / 1000 track。源码已确认：virtual_snapshot.go 逐 release 枚举及逐 track plan；virtual_attributes.go 对暖属性也打开现场并事务复核；Prepare 内 Validate，Manager.start 再 Validate，Refresh 在停止旧会话前另作 Validate。Store 单连接；node.go 为每个文件/目录构建内存节点及 persistent inode；Refresh 同时保留旧、新快照；JSON 快照摘要全量序列化；HTTP status/preview 全量文件和问题、2 分钟请求期限，普通 status 15 秒写期限；Web Contents 全量渲染、发行选择硬限 100；CLI mount 复用 parseFileIDs 的 500 项限制，不能仅提高两个常量。打开音频仍按需，现有 128 活跃文件、64 MiB 图片/头部预算各自独立于目录规模，不把逻辑预算当总 RSS。

阶段 C0（本增量仅测试）：复用 TestVirtualAttributeCache 的合法 Store/固定来源操作，100/1000 轨（10 轨/发行版）分别测 cold/warm/Validate 及文件清单 JSON 字节、Go heap；同一合成源被明确关联，不能外推独立磁盘文件或独立解码。另复用 buildTree 和 gofs.NewNodeFS 测 1000/10000/100000 条合成目录文件的构建、inode 注册及完整目录枚举、随机分布属性、资源与归还；非 OS 实挂，不是容量通过。两个专项默认跳过，以 DISCAVIUM_TEST_CAPACITY=1 显式启用；不访问用户曲库、现有管理库或挂载，不调整产品限制。不设任意性能 PASS 阈值，记录固定 HEAD、硬件、Go、平台及测量值。

```bash
DISCAVIUM_TEST_CAPACITY=1 CGO_ENABLED=0 go test -mod=readonly -count=1 -v -timeout 30m ./internal/archive -run '^TestVirtualCapacityBaseline$'
DISCAVIUM_TEST_CAPACITY=1 CGO_ENABLED=0 go test -mod=readonly -count=1 -v -timeout 10m ./internal/virtualmount -run '^TestVirtualTreeCapacity$'
```

2026-12-05 Owner 回传 C0 两专项 PASS（Store 3.24 s / 包 3.955 s；目录树 0.10 s / 包 0.529 s），对应 PR #100 的测试输出，未回传独立 git HEAD/本次工具环境。CI 47492658787 三平台成功（默认跳过规模专项）。实测：

| Store 曲目/发行版 | cold ms | warm ms | validate ms | JSON bytes | Heap 前/双快照后 bytes |
| --- | ---: | ---: | ---: | ---: | ---: |
| 100/10 | 117 | 114 | 33 | 26289 | 2229528/2637216 |
| 1000/100 | 1183 | 1145 | 330 | 268413 | 2427120/5100496 |

| 内存树曲目 | build ms | inode ms | walk ms | Heap 前/索引后 bytes | active |
| --- | ---: | ---: | ---: | ---: | ---: |
| 1000 | 0 | 0 | 0 | 2312296/2919408 | 0 |
| 10000 | 3 | 1 | 1 | 3612952/9755864 | 0 |
| 100000 | 36 | 19 | 18 | 16592904/77779592 | 0 |

C0 CLOSED（有限基线）：100→1000 Store 基本线性，暖快照仅比冷快照快约 3.2%，额外 Validate 占单次冷准备约 28% 的量级（Prepare 本身已含 Validate，不重复累计）。仅作线性风险估算，100000 冷准备约 118 秒、另一次 Validate 约 33 秒，初次挂载可能超现有 HTTP 120 秒；未实际测量 100000 Store，不视为性能预测或 SLA。内存树十万条新增约 58.35 MiB、构建/注册/遍历合计 73 ms；不含真实 OS、完整快照、音频、刷新峰值，保留现有目录树。下一步 C1 先测量逐轨计划/派生属性阶段及热点，避免依据共享单源夹具直接猜测独立源 I/O 或删除安全复核。当前不改变生产容量、资源预算、超时或 API。

C1：根据 C0 找最大耗时；优先复用 SQL/索引与已存在依赖缓存、删除有证明等价的重复工作，或按批次读/写；不能用过期依赖、跨会话长事务、放宽源现场检查换速度。按 1k→10k→100k 分级，固定有界发行选择，独立短 FLAC 源和管理关系夹具，控制样本磁盘开销；测冷/暖/局部修改、超限、取消、故障回滚及刷新时峰值。选择合理发行版数量并保留曲目硬界；100000 个单轨发行版是否需要支持、实际分布待测试，不擅自限制真实目标。

C1 首个诊断增量：复用 C0 的 TestVirtualCapacityBaseline，增加 DISCAVIUM_TEST_CAPACITY_DETAIL=1 模式（1000 曲目 / 100 发行版，分别一个共享源与 1000 个独立普通文件，同样合成短 FLAC 字节，不使用硬链接，不代表真实内容分布）。保留原 C0 默认场景及断言。通过正式方法分段记录逐轨 plan、投影、暖属性准备，再额外探测登记+现场打开和生效元数据/封面读取；对照探针与主阶段有重叠，不相加为快照总耗时。验证依赖、路径、精确尺寸、暖属性复用和固定来源一致；不修改生产代码，不添加性能日志或全局缓存。需取得 CAPACITY_PHASE_PROFILE 两条后再决定最小优化，不预判 SQL、磁盘或事务的单一根因。

```bash
DISCAVIUM_TEST_CAPACITY=1 DISCAVIUM_TEST_CAPACITY_DETAIL=1 CGO_ENABLED=0 go test -mod=readonly -count=1 -v -timeout 30m ./internal/archive -run '^TestVirtualCapacityBaseline$'
```

2026-12-05 Owner 固定 HEAD aed7802d503c8184669c1cef7b7e7632d37f23b4 的 PR #102 正确性专项 PASS、CI 47494107763 成功；共享源 cold/warm/validate=1319/1161/326 ms，独立源 1308/1143/322 ms；plan=343/334，warm_attr=501/492，site=111/110 ms。相比 PR #101 无稳定有效收益，单次冷耗时增幅不能证明稳定退化。NO_PROMOTE，PR #102 关闭未合并；保留分支证据。C1 下一增量从 main 独立开始，仅在原有 Validate 只读事务内一槽复用公共发行版/碟片的元数据、模式、来源及署名；同一发行版署名复用既有投影规则。所有跨事务检查、来源关系、现场打开、属性提交、最终核验、快照内容与生产上限不变。补同一事务缓存/无缓存完整计划对照与父级修改后的新事务校验；不跨事务缓存。先测收益，再决定是否将同一读取方式用于有界批量计划准备，不增加持久缓存或通用查询框架。

2026-12-05 Owner 固定 HEAD 8f0c7e2276713218d2418dcd9cea66b43ea353ef 的 #103 专项 PASS（7.73 s，包 8.243 s）；CI 47494824564 三平台成功，已合并（185fe872b022）。1000 轨共享源 cold/warm/validate=1044/1048/242 ms，独立源=1126/1083/242 ms；相对 #101 Validate 下降 26.2%/26.7%，暖快照下降 7.1%/6.3%，其他阶段基本不变。保留该优化。下一增量复用同一事务父级读取方式，以最多 16 轨一个短只读事务批量准备完整计划，事务结束后逐轨走原有现场检查和属性提交前完整计划复核；最终 Validate 不变，预期错误仍逐轨列明，其他错误和取消终止准备。批次上限是初始工程值，不是最终性能结论；增加批量与单轨完整计划对照、父级修改后重新读取、超限及取消回归。原容量夹具跨多个发行版/批次并检查精确快照和复用。未调整生产 100/1000 限制，不跨事务缓存、不批量写属性、不预建新框架。待同口径复测与 CI，再决定是否继续处理逐轨属性准备或进入分级扩容。

2026-12-05 Owner 固定 HEAD 8cadd86c299b251964a8f4c96184b83cdb50b8d3 的 #104 专项 PASS（7.39 s，包 8.063 s），CI 47495142901 三平台成功，合并 a407f9cf5c35。1000 轨共享源 cold/warm/validate=957/960/240 ms，独立源=959/967/247 ms；相对 #101 独立源冷/暖累计下降17.8%/16.3%，相对 #103 冷/暖下降14.8%/10.7%；保留16轨批次。结束千轨微优化。

下一增量：显式隔离 10000 轨 / 1000 发行版 / 10000 独立普通短合成 FLAC 源，复用既有 Store 夹具和正式快照内部实现；仅私有调用传递 1000/10000 上限，同一快照 Validate 使用相同曲目上限。公开 API/CLI/Web 100/1000 限制不变，不引入生产配置开关。记录 fixture、冷/暖/Validate、文件清单、双快照 heap、完整索引唯一性/固定独立源、32 个分布抽样虚拟文件完整读取和原帧字节、单发行版标题修改（10 重算、9990 复用、旧快照字节保持、旧候选拒绝发布）、超限/取消、原件内容不变与句柄归还。短合成源不宣称独立解码、真实音频性能或 OS 实挂。采用固定10轨/发行版分布作为首轮试验值，不冻结最终发行版数；本次不是10万容量 PASS。待 CI 和 Owner 实测。

```bash
DISCAVIUM_TEST_CAPACITY=1 DISCAVIUM_TEST_CAPACITY_SCALE=10000 CGO_ENABLED=0 go test -mod=readonly -count=1 -v -timeout 30m ./internal/archive -run '^TestVirtualCapacityBaseline$'
```

2026-12-05 Owner 固定 HEAD 0807b2ab67814c99e81d6442539bf0049b2339e9 的 #105 万轨专项 PASS（38.80 s，包39.391 s），CI 47495531192 三平台成功，已合并 af31abd06524。10000轨/1000发行版/10000独立短合成源：setup=4436 ms，cold/warm/validate=10481/10238/2569 ms，JSON=2830119 B（4 ms），Heap前/双快照后=4460856/30966344 B；32抽样=2 ms；局部修改准备=10277 ms，recomputed=10/reused=9990，旧快照、原件字节、超限及预取消均PASS，active=0。相对#104千轨独立组 cold/warm/validate 增长约10.93/10.59/10.40倍，暂未显示明显非线性，停止千轨微优化，直接验证十万完整Store快照。局部复用仍需全量准备核验，未宣称增量发布。Heap为GC后两时点差异，非峰值RSS。

下一增量仅扩展同一显式规模测试为100000（10000发行版/100000独立普通短合成源），保留10000模式、同口径全部断言、私有有界快照及相同Validate上限，不改生产代码、公开100/1000限制、资源预算、CLI、HTTP、Web或实际挂载。不新增夹具体系，不提前优化；记录真实测量后再决定C2接口期限/选择及分页路径。十万规模模式耗时与内存尚未知；若失败记录实际阶段及错误，不强行继续。需本地临时目录可用空间、足够内存及非生产压力环境。此次为完整Store快照，不是OS实挂或独立PCM解码。

```bash
DISCAVIUM_TEST_CAPACITY=1 DISCAVIUM_TEST_CAPACITY_SCALE=100000 CGO_ENABLED=0 go test -mod=readonly -count=1 -v -timeout 30m ./internal/archive -run '^TestVirtualCapacityBaseline$'
```

2026-12-05 Owner 固定 HEAD 03289fe88350e2cdc63519fc0c8832004766fd91 的十万首专项 PASS（TestVirtualCapacityBaseline/scale100000=422.68 s，包423.238 s），PR #106 CI 47496129200 的 ubuntu-24.04、macos-15、windows-2025 全成功，已合并 main 46b2c9508dc6。隔离夹具 100000 tracks / 10000 releases / 100000 独立普通短合成 FLAC 源；setup=67320 ms；cold/warm/Validate=108659/105734/26944 ms；JSON 清单=29200146 B /45 ms；Heap GC 后前/持有双快照=22776904/281760288 B（非 RSS 峰值）；32 首完整虚拟读取=2 ms；单发行版标题修改后候选准备=103951 ms，recomputed/reused=10/99990；旧快照字节不变、旧候选拒绝发布、原件字节不变、超限/取消正确、句柄=0。相对万首 10000/1000/10000 实测，cold/warm/Validate/refresh 倍数=10.37/10.33/10.49/10.12，接近线性。此为短合成源、独立文件的完整 Store 快照路径验收，不代表独立 PCM 解码、真实 OS 挂载、真实媒体服务器或 BT 并行。

**C1 CLOSED（有限 Store 容量证据）**：100000 首完整 Store 快照已通过；不再做更大 Store 微基准或声称全产品容量 CLOSED。局部修改虽仅重算 10 首，仍需完整候选准备约104秒；快照发布/刷新成本仍是全量量级。Heap 指标是 GC 后双快照 Go Heap，不是进程峰值 RSS；测试未同时构建真实 OS 目录树，也未验证真实文件大小/读取/PCM。不能直接把 281.8 MB 当生产内存预算。

**C2 必须解决的实测产品接口差距**（当前生产仍100 release / 1000 track）：
1. POST /api/virtual-mount/preview、GET /api/virtual-mount 和 mount 成功响应当前返回完整 files/issues；100k JSON 文件清单约29.2 MB。Web Contents 对完整数组一次性渲染，不能用于十万首；改为摘要+有界分页，复用现有 after/limit 风格，不全量 DOM。
2. 当前 HTTP 显式 mountContext/WriteDeadline=2分钟；首挂载至少包含一次 108.659s Prepare（内部已 Validate）及 Manager.start 再次 26.944s Validate，基线合计约135.6s；Refresh 在 Prepare 后还显式 Validate 并在 start 再 Validate，粗略合计约162.5s，尚不含卸载/OS 启动开销。2分钟不够。先保持完整安全核验，按实测确定同步请求预算并回归取消/状态未知；若无法给出可靠同步上限，再提出最小有界异步方案，不先建任务平台。
3. UI 发行选择硬限100；CLI --mount-release-ids 使用逗号参数且最多500；HTTP JSON body 1 MiB；服务普通 WriteTimeout=15s（显式 mountContext 当前覆盖为2分钟）。不能仅提高两个 Store 常量；应先明确 release count 分布、请求传输、分页和选择确认。
4. 十万首基线只验证10000发行版/每版10轨。Owner 已批准以100000发行版/每版1轨作为首版容量目标分布；专项通过前仍不调整公开限制，且需结合 C2 请求/分页设计确定发布方式。

**发行版极端分布专项（Owner 回传有限 Store PASS）**

目标分布：100000 首 / 100000 个发行版 / 每个发行版 1 首 / 100000 个独立普通短合成 FLAC 源。复用 `TestVirtualCapacityBaseline`、现有 Store 建立/扫描/来源确认流程及正式快照内部实现；只在测试内把 `maxReleases` 和 `maxTracks` 设为 100000，不改公开 API、CLI、Web、生产资源预算或现场挂载。

专项必须记录 fixture、cold/warm/Validate、JSON 清单、双快照 Go Heap、32 首分布抽样完整虚拟读取及压缩帧字节。修改一个发行版标题后，预期只重算该发行版的 1 首、其余 99999 首复用；旧快照字节保持、旧快照拒绝发布、下一快照体现新路径；发行版数量超限、曲目数量超限、取消、原件字节不变及资源句柄归还均须通过。测试还必须证明公开 `PrepareVirtualSnapshot` 仍按当前生产 100/1000 限制拒绝该集合。

```bash
DISCAVIUM_TEST_CAPACITY=1 DISCAVIUM_TEST_CAPACITY_SCALE=100000 DISCAVIUM_TEST_CAPACITY_LAYOUT=one-track-per-release CGO_ENABLED=0 go test -mod=readonly -count=1 -v -timeout 30m ./internal/archive -run '^TestVirtualCapacityBaseline$'
```

仅用于验证发行版分布带来的 Store 查询、计划与刷新成本；短合成源不代表独立 PCM 解码、真实音频大小、OS 实挂、媒体服务器或 BT 并行。若运行超时/资源不足，记录实际阶段和环境，不放宽安全核验、不改生产上限。即使专项 PASS，也需与 C2 分页、请求体和同步/异步生命周期一起审查后，才确定公开发行版上限；不单独把 Store 私有参数变成产品能力。
2026-12-05 Owner 回传 #108 极端分布专项 PASS（对应上轮指定 main `ad7874f1f86470bb7cae1dc0f6e35116b7424a38`，此次输出未单独回传 git HEAD/硬件/工具版本）：100000 曲目/100000 发行版/100000 独立普通短合成源，每版1首。setup=64630ms，cold/warm/Validate=130497/129695/38685ms，JSON=29400056B（39ms），GC后Heap前/双快照=23469056/283955288B，32首抽样=2ms，局部修改准备=129218ms，重算1/复用99999，old_snapshot/source_bytes_unchanged/release_limit_rejected/track_limit_rejected/canceled=true，active=0；测试507.01s、包508.029s。相对每版10首组冷/暖/Validate/刷新约1.20/1.23/1.44/1.24倍。C1 极端分布有限证据完成，不宣称真实 OS 或生产容量。首挂载准备及额外核验估算169.182s，刷新准备及两次额外核验206.588s（用本次refresh），均不含OS动作。

**C2 分页增量（候选，待 CI）**：保留生产100发行版/1000曲目、2分钟同步预算与原CLI/请求体限制。状态及挂载成功响应移除全量files/issues，提供file_count/issue_count；release_ids暂保留兼容。已发布内容 GET /api/virtual-mount/published/{snapshot_id}/files 或 /issues；预览POST返回snapshot_id/stats，内容 GET /api/virtual-mount/previews/{snapshot_id}/files 或 /issues。沿用 after/limit（默认100、最多500），曲目ID递增，Web每页50项；原快照文件路径顺序及ID不变。分页绑定明确快照ID，刷新期间拒绝查询而非长等，旧发布ID不可混入新快照。预览仅保留单槽、10分钟失效，管理写入/挂载生命周期/新预览清理；失效代数防止旧准备结果回填；预览不用于实际发布，挂载仍完整准备和核验。普通状态查询使用非阻塞TryStatus。合成十万记录分页覆盖不代表Store/OS实挂。下一增量才处理请求体、CLI文件输入、Web明确批量选择、同步预算和公开上限；全部边界回归通过前不开放100000/100000。

C2.1 分页增量 #109 最终 HEAD 085d76807205，CI 47503546967 Ubuntu/macOS/Windows 成功，合并 037d04b436da；十万条合成分页、HTTP、发布ID和浏览器/实挂回归通过。未改容量上限。

**C2.2 大选择输入增量（待 CI）**：普通发行版搜索和明确批量选择共享 SQL 条件；GET /api/virtual-mount/selection?q=... 一次读取固定、按ID排序的明确集合，超限拒绝、不截断。Web 可用全部搜索结果替换选择、清空、逐轨发行版勾选；Set 保存选择，摘要只显示数量，容量读取服务端现有 release_limit。新增 CLI -mount-release-ids-file，JSON 正 int64 数组，无重复、无混用、4MiB 上限，原逗号500限制不变。仅 preview/mount 请求解码放宽4MiB，其他管理请求仍1MiB；生产100/1000、2分钟预算均不变。新增十万长ID文件解析测试、搜索等价/超限测试、请求体隔离及浏览器选择回归；真实十万挂载仍不在本增量。后续生命周期和统一容量上限另行收口，状态中 release_ids 暂保留，开放十万前改为有界摘要并审查调用方。

C2.2 #110 最终 HEAD a8f192b64a44，CI 47504756116 三平台成功，合并 3db53f56a350；长ID文件/请求、搜索等价及拒绝、Web选择和实挂回归通过。当前100/1000限制不变。

**C2.3 生命周期增量（待 CI）**：以极端分布 Store 实测估算首挂载169.182s、刷新206.588s（未计OS），采用同步工作预算300s及额外5s响应写入余量；普通HTTP期限不变，继承客户端取消。挂载管理POST单槽立即拒绝竞争请求，Manager公开动作TryLock而非排队；启动/刷新/检查/卸载保持原始源核验、发布前Validate和正常卸载规则。刷新在准备及验证完成后、旧会话卸载之前确认取消；若OS已实际完成动作，则记录真实状态，不假设回滚。管理写入脏代数原子递增，准备过程中新增写入不被旧检查清除且不等待Manager长锁。HTTP状态改release_count，内部仍保留明确ID用于刷新；Web错误后读取实际状态，不自动重试。5分钟仅工程预算，非实挂SLA；CI有限回归及后续C3实测仍必要。未开放十万公开限制。

C2.3 #111 最终 HEAD 67df4def53945，CI 47505212976 Ubuntu/macOS/Windows 全成功，合并 3a9d17ee6732；期限、取消、竞争请求、脏代数及实挂/浏览器回归通过。C2.3 CLOSED。

**C2.4 统一容量开放（候选，待 CI）**：公开 Store 硬上限统一100000发行版/100000曲目；Web从状态读取 release_limit、CLI及批量选择沿用同一常量、诊断同时报告两个上限。曲目限制含不可用曲目。常规CI增加轻量真实数据库边界：十万发行版/十万曲目明确集合完整、超过发行版/曲目上限拒绝、搜索结果超限整体拒绝；HTTP十万长ID请求进入Store查找而非参数拒绝，十万零一拒绝；CLI文件十万接受、十万零一拒绝。既有显式完整容量夹具改用公开Prepare入口，保留旧私有限界诊断用例；不要求Owner重复已通过的C1测试，不宣称十万实挂。README更新使用方式。待CI成功后方可合并代码硬上限；C3使用真实OS挂载、独立解码及完整枚举验证整条正式路径。不得据代码上限直接发布产品或升级运行中实例。

C2.4 #112 HEAD 72a2244afe78、CI 47505712593 三平台 PASS，合并 a2ce438a7f39。公开100000发行版/100000曲目硬界启用；真实数据库边界、CLI/HTTP/诊断及浏览器/小样本实挂通过。C2 CLOSED，未部署现有实例。

**C3：十万真实 OS 挂载（macOS 专项 PASS，Linux/Windows 完整规模待验）**

- 新增默认跳过的 `TestRealMountCapacity`，复用正式登记、明确音频关联、HTTP 路由及 Manager/平台后端；与 D03 一样用独立 flac 工具生成并验证 PCM。仅临时隔离库及合成短音频（100000 个独立普通文件，内容相同，不是十万不同录音；每发行版1首）。不读取用户全库。smoke=32 曲目，不能替代 100000。
- 使用真实 loopback TCP、原 HTTP 服务器读写期限、正式300s挂载工作预算。实际选择/挂载后分页取得完整清单，OS 枚举十万唯一文件及精确大小；32 首包含首末与固定种子随机抽样，验证压缩帧、独立 PCM、跨头部/帧/EOF ReadAt。实际打开文件并修改发行版，通过 HTTP 验证忙碌刷新/卸载拒绝且旧新打开句柄保持字节；关闭后正常刷新，旧分页失效，单轨路径/内容变化且其他轨保持，重新完整枚举，读写打开与扫描根拒绝、正常卸载、原件逐文件字节一致及资源归还。
- 记录 fixture、挂载、枚举、采样、忙碌刷新、刷新、重新枚举、卸载阶段耗时；2s 采样 OS RSS 和 Go Heap/Sys（测试进程含夹具、清单、HTTP 客户端，非独立服务绝对峰值；采样不是连续高水位）。资源/时延 SLA 未设；300s 是现有工程预算。失败不延长请求预算、不削减安全检查、不强制卸载；正常卸载未确认时保留隔离目录。C3_REAL_MOUNT_PASS 必须带 mode=100000、tracks/releases/independent_sources=100000 才可作为该平台容量证据。
- CI Linux/Windows 在已有真实挂载依赖安装后增加同一用例 smoke（32首）；macOS FSKit 及完整100000专项需实际授权平台执行，记录 OS/驱动/flac/Go 版本及固定 HEAD。单平台合成容量 PASS 不替代真实曲库媒体服务器、BT 并行、其他平台或长期生产资源验收。

```bash
DISCAVIUM_TEST_REAL_CAPACITY=100000 CGO_ENABLED=0 go test -mod=readonly -count=1 -v -timeout 60m ./cmd/discavium -run '^TestRealMountCapacity$'
```

不扫描/复制用户全库；C3 先在隔离合成源上完成实际挂载。媒体服务器、BT 并行及真实曲库长期资源仍按 §3–4 的明确现场授权收口。未验差距不宣称通过。

### C3 实测证据（2026-12-05）

PR #113 固定 HEAD `5d44104c1238484c177dc41ac832daed599a49a4`，CI [47506883976](https://github.com/sunxu/discavium/actions/runs/47506883976) 三平台成功，合并 main `7f81fc7fe4ca89e0b1ffc60106ccd017c277a67d`。Linux/Windows 实际 OS smoke 均32首、32独立源、32独立PCM，枚举/尺寸/旧会话/局部修改/只读/扫描栅栏/原件/正常卸载全 true、active=0；macOS CI 跳过真实 smoke。Linux mount/walk/refresh/unmount=125/3/135/1ms，Windows=780/31/377/15ms；均为小规模CI证据，不作跨平台性能排名。

Owner 回传同一 main 完整终端结果：Go 1.27.0 darwin/arm64、Darwin 25.6.0 arm64、FLAC 1.5.0；临时卷可用29GiB（94%已用，df显示值），驱动具体版本未回传。未归档私人路径。macOS smoke=32曲目/发行版/独立文件，source_bytes=121792，setup=66ms，mount/walk/sample/busy_refresh/refresh/refresh_walk/unmount=453/105/187/53/307/92/23ms，RSS样本2，采样RSS/Heap/Sys峰值=51593216/13169408/36735240B，测试1.33s、包1.955s，全部断言通过。

macOS 完整专项 mode=100000：100000曲目、100000发行版、100000独立普通短编码 FLAC 来源（相同合成音频内容、非十万不同录音），source_bytes=380600000，32首独立PCM抽样。固定实测：

| 阶段 | ms |
| --- | ---: |
| 夹具建立 | 98724 |
| 首次 HTTP 挂载 | 175011 |
| 分页及完整 OS 枚举 | 295412 |
| 32首抽样 | 224 |
| 忙碌刷新拒绝 | 180932 |
| 正常 HTTP 刷新 | 240283 |
| 刷新后再次完整 OS 枚举 | 285355 |
| 正常卸载 | 44388 |

C3_REAL_MOUNT_PASS：exact_size/unique/old_session/local_edit/read_only/scan_guard/source_unchanged/normal_unmount=true，active=0；测试1334.69s、包1334.972s。RSS采样616次，采样峰值RSS=1424179200B、Heap=1117891512B、Go Sys=1412341832B（约1.33/1.04/1.32GiB，不相加）。采样含测试夹具、HTTP客户端、完整清单及服务，不是独立服务或连续高水位，也未证明持续负载、生产峰值或卸载后RSS回落。

**裁决：C3 macOS 隔离合成源十万首实际 OS 容量 PASS。** 首挂载175.011s、刷新240.283s均在现有300s工作预算内（余124.989s/59.717s）；单次实测不形成SLA，不改预算、不删安全核验、不重复Store微基准。两次完整分页与目录枚举约295/285s、忙碌拒绝约181s、正常卸载44.388s，均为已知使用体验观察项；尚未独立拆分分页、OS枚举、准备和卸载开销，不凭单次数据推定瓶颈。若实际使用证明忙碌拒绝成本妨碍操作，优先核查可安全提前拒绝的文件/操作句柄，最终排空、Validate及FSKit目录引用规则不得放宽。

当前 C0/C1/C2 CLOSED；C3 macOS完整规模 PASS，Linux/Windows smoke PASS，完整规模未验；不以小样本或合成源外推生产吞吐。E04 整体 HOLD：真实 BT 并发上传、实际持续负载资源与版本记录、真实多版本/收藏事实、独立生产规模恢复及跨平台完整容量仍按原有差距处理。首版主线下一建议为 §5 第3项 Web 最小操作闭环，先去重现有能力和缺口、由 Owner 确认实施范围，不自动扩大扫描或新增功能；正式发布仍须授权。

### V08 最小操作闭环（Owner 已批准，2026-12-05）

Owner 在 macOS 十万首 C3 PASS 后批准转入现有首版 V08 最小操作闭环。不改变 UI-01–06 原始欠账编号、不扩展 V01–V08 或启动 V09。按授权根登记/扫描、档案创建及成员、关联对象选择、封面与元数据、系统配置/备份恢复入口、安装交付顺序收口；每个增量沿用已有 Store、安全规则与浏览器回归，重大架构变化及现场操作另行确认。C3 不重复；E04 整体仍 HOLD。

第一增量（待 CI）：Web 输入明确授权绝对根路径并确认后，POST /api/storages/scan 复用 Store.Scan；新增与已登记扫描共享单执行槽、取消及持久任务栅栏，沿用 Host/Origin/写意图和请求解码。拒绝未确认、相对路径、管理目录及重叠授权根；不自动发现磁盘、不自动归组、不修改原件。新登记失败须读取实际状态；相同根重试沿用身份。换路径重绑暂保留现有 CLI，不扩展本次范围。浏览器回归由原 CLI 首次扫描改为明确 Web 授权并实际登记，保留后续重扫及原件保护断言。

UI-A #115 HEAD f144927155d7、CI 47511981916 三平台成功，合并 b77f84851573；实际 Chromium V08_BROWSER_ROOT_PASS、重扫及实挂回归 PASS。新增根登记和扫描完成，重绑仍 CLI。

UI-B（待 CI）：Web 新建逻辑档案、按已登记存储/相对目录筛选文件、跨页明确选择最多500个原始文件、批量确认、查看成员历史及解除指定成员记录。POST /api/archives、/api/archives/{id}/members、/api/archives/{id}/members/{member}/end；复用 CreateGroup/AddMembers，解除按关系ID固定目标，旧请求不得结束重建关系。来源和持有事实仍未知，目录不决定归属，不改原件、不自动建立发行关系。与标签审核复用同一成员表及状态，已有选中审核来源时禁用成员编辑；变更后重新读取成员，错误后先核实状态。实际浏览器替代原 CLI 建档及成员操作，覆盖重启、历史和原件保护，保留后续录入/关联回归；无迁移及依赖。
 
UI-B #116 HEAD 05aa4d187806、CI 47512905721 三平台成功，合并 09fa5c885ac5；V08_BROWSER_ARCHIVE_PASS（Web建档、明确成员、历史、重启及原件保护）实际通过。

UI-C.1（待 CI）：艺术家、发行组、录音现有列表支持 q 字面子串搜索、原有ID游标分页及同名身份区分；不改写入接口。复用一个按需展开的选择组件到标签审核、发行/曲目署名、原始署名采用、发行组归属和录音关系。ID为只读选择结果，仍需原业务确认；不按名字自动关联或合并。发行组清除后仍须确认。HTTP覆盖同名/字面通配符/分页/空结果/超长条件，浏览器验证艺术家选择真实录入及来源采用；后续补手工固定音频来源的逐级选择。不重写发行版搜索、已审核凭据快捷流程或现有事务。
 
UI-C.1 #117 HEAD 6c9fabb2adf3、CI 47513353496 三平台成功，合并 c4b7393d43ee；三类命名实体查询边界与浏览器艺术家选择/录入回归通过。UI-C.2（待 CI）：复用档案关系、成员列表与现有文件列表，增加 original_file_id 的固定身份分页筛选（不与目录筛选混用），Web 依次选择有效档案关系、活动成员、当前登记版本；非 FLAC 或未解析版本不可选，切换上级清除下级，确认入口仍由 ConfirmTrackAsset 核查完整分轨、有效关系、当前观察及内容冲突。已审核凭据快捷入口保留并限制为对应档案关系；档案归属 ID 改只读选择结果。测试覆盖固定身份筛选、替换后旧身份不指向新版本、分页、浏览器逐级选择及清除、非FLAC禁用和重复确认。登记观察不证明现场可播放。封面来源及其现场验证留待 UI-D；无迁移、新依赖、部署或自动绑定。

UI-C.2 #118 HEAD 297e5dcd7351、CI 47516652871 三平台成功，合并 80a9b167ea6bf；V08_BROWSER_FIXED_SOURCE_PASS 及完整 Chromium 回归通过，修复同级刷新 key 冲突，重复确认实际返回同一关系 ID。UI-C CLOSED。UI-D.1 候选：已确认曲目音频关系及录入凭据选择原始标签和内嵌图来源，固定版本详情定位原始文件并复用分页，目录图片仅从有效档案归属/录入凭据及活动成员中选择；切换清空旧位置和描述，ID只读，原采用校验与历史保留；待CI。候选图片描述与已生效原图显示保留，未新增原图预览端点。

UI-D.1 #119 HEAD 59b9718ac518、CI 47517278571 三平台成功，合并 4901b93fac1e；V08_BROWSER_METADATA_SOURCE_PASS 与完整 Chromium 回归通过。UI-D.2 候选：复用既有封面读取/范围/现场/大小及完整解码校验，单张候选实际原图只读预览，不保存图或历史；采用仍重新核查并比对预览 SHA-256，已有调用兼容。仅允许同源页面图片 blob 显示，切换释放 URL；待CI。不转码、不增加缓存或迁移。

UI-D.2 #120 HEAD 967c9476c49c、CI 47518572731 三平台成功，合并 11f365ba33a0；V08_BROWSER_COVER_PREVIEW_PASS、实际 Chromium 及挂载状态/原件保护回归通过。UI-D 最小闭环 CLOSED。UI-E.1 候选：系统设置入口复用既有脱敏诊断，校验端口及 VirtualConfig 启动参数草稿，提供明确人工应用选项；不写配置、不自动重启、不失效快照。UI-E.2 再补 E01 备份验证及隔离恢复入口，待CI。

UI-E.1 #121 HEAD e87c1238548b、CI 47519211855 三平台成功，合并 6a88a59716c4；V08_BROWSER_CONFIG_PASS 及完整 Chromium 回归通过。UI-E.2 候选：复用 E01 一致性备份、严格验证及独立恢复；Web 只接受当前可信管理目录内 backup-* 名称，候选有清单不等同验证，恢复重验摘要、固定 restores/restore-* 新目录，拒绝跨范围及链接，不自动切换库、重启或改变挂载状态。单槽同步5分钟，CLI保留异盘及独立父目录。实际生产规模与异盘容灾仍 HOLD，待CI。

UI-E.2 #122 HEAD 4c73086354f4、CI 47519906918 三平台成功，合并 0399326dd429；V08_BROWSER_BACKUP_PASS 及完整 Chromium/实挂/备份恢复回归通过，UI-E CLOSED。UI-F 候选：真实构建提交及 Web/CGO 识别、复用现有三平台构建的临时候选包和 SHA-256 清单、隔离服务/重启/备份 smoke，明确安装升级回退步骤；待CI。未确定许可证、签名/公证、正式版本及支持矩阵，未获得正式发布授权，不创建 tag/Release，不自动安装或升级；实际设备升级回退和其余 E04 仍 HOLD。

UI-F #123 最终 HEAD ce970d31c588448d6afb4ca1c6f32dcf568e5371，CI 47524522804 三平台成功，合并 main 5f8e0f74e4511debe52e152fdc0f83bbc73455d4。首轮 CI 47522018969 因 Vite 清理受 Git 管理的输出占位文件导致 vcs.modified=true 而拒绝候选包；移除输出目录受管文件、上级忽略规则及占位 embed 后，中间 CI 47523207466 三平台通过；修正工作流替换错误后最终 CI 验证无前端源码构建、正式干净构建、实际二进制运行、重启、备份、内嵌页面与字节。V08_DELIVERY_CANDIDATE_PASS 三平台；实际 PR 合并测试提交 e167e6d0cb6ead47c8f453debd719a7ebade16f6，候选 artifact ID darwin-arm64=15934236963、linux-amd64=15934282001、windows-amd64=15934248340，七天临时保留。Linux 实际 Chromium 与 Linux/Windows 实挂及32轨回归通过；macOS CI 不宣称实挂或实际浏览器通过。UI-F 交付工程 CLOSED，UI-A–F 最小闭环 CLOSED，完整 V01–V08、E04 和正式发布仍 HOLD。

### 5.2 首版最终差距复核与现场验收计划

固定工程基线 `5f8e0f74e4511debe52e152fdc0f83bbc73455d4`，以 ROADMAP 首版 V01–V09、ACCEPTANCE §3 和上述实测为准。本节替代 §5 历史审查的现状与建议顺序，不改权威范围或既有断言；仅为定向核查与有限计划，不是全仓逐行审计。V08 六类入口及 UI-A–F 最小闭环已合并，以下为剩余现场证据和已知边界，完整首版仍 HOLD。

| 首版范围（原 A 编号见 ACCEPTANCE §3） | 已取得的可复用证据 | 剩余判据 / 状态 |
| --- | --- | --- |
| V01 | 真实 16 文件单碟及 34 文件双根/2设备观察，重复扫描、归组、重启及原件保护；CLI 同身份换路径、人工移动、按需 SHA-256，Web 根授权/档案成员通过 | 真实异常/离线恢复及实际身份变化按需核验；同目录身份换路径已实现，跨设备或不明身份不自动继承；不能证明瞬时稳定预分配文件已完成，实际只授权完成写入样本。全库实际规模 NOT_RUN |
| V02 | 双核心、固定版本、独立实体及人工关系/解除/历史，合成双碟 Chromium，真实单碟有限 PASS | 真实双发行版（同专辑10/11轨、各单碟）、固定来源、跨版拒绝及修正历史有限 PASS；真实多碟 NOT_RUN |
| V03 | C01–C04 合成回归、真实标签/恢复、15轨封面字节及实际服务识别，UI-D 来源选择/只读预览 | 真实双发行版编辑隔离、虚拟完整哈希恢复、B 实际目录封面恢复且 A 不变有限 PASS；A 封面采用跳过；其他已过断言不重复 |
| V04/V06 | 正式分轨 FLAC 原帧/独立 PCM、精确属性、安全重挂、FSKit 修复；C1/C2、macOS 100000 发行版/100000 曲目独立合成源实挂及 Linux/Windows 32轨 smoke | 真实15轨30分钟活跃负载有限 PASS；生产曲库性能、Linux/Windows 完整规模（按 Owner 正式支持范围决定），未证明生产 SLA；不再微优化或重跑已通过 macOS 十万首 |
| V05 | E02 事实/历史/分类/离线/重复位置统计合成回归，真实单碟收藏历史恢复 | 真实双发行版抓轨/数字及持有事实独立统计有限 PASS；未知分类、真实副本不重复计及离线不丢事实现场 NOT_RUN（既有合成回归保留） |
| V07 | 三平台实挂、Navidrome 0.58.0 darwin arm64 真实15轨扫描/标签/封面/播放/跳转/刷新/卸载有限 PASS；BT_SOURCE_UNCHANGED_PASS，Owner 确认原件保护专项 CLOSED | macFUSE 5.5.0 已补录（P1 环境，不反推历史运行）；15轨持续活跃虚拟读取有限 PASS（非持续播放器验收）；其他支持环境仍待核验，不要求 BT 实际上传窗口或客户端版本，不宣称上传性能已验 |
| V08 | UI-A–F 最小闭环，Linux 实际 Chromium，三平台候选二进制、独立库重启/备份；真实15轨恢复有限 PASS；121次约30分钟低负载观察有限 PASS | P1 macOS 实际候选安装及同 Schema 隔离升级/回退有限 PASS；15轨持续活跃负载/正常卸载后资源有限 PASS；21轨有限异盘恢复及36张业务表一致、虚拟重建 PASS；实际生产规模恢复延至正式使用后，其他实际支持环境及跨 Schema 迁移现场证据仍待核验；不得用低负载观察或 CI smoke 替代。HOLD |
| V09 | 明确暂缓 | 不启动，不将其他未验项改为 V09 |

**当前未发现必须先新增产品功能才能开展下一轮现场验收的确定阻塞。** 不把未知证据当新功能缺口；实际出现可复现缺陷再最小修复。保留原有未完成写入识别限制、同设备别名/硬链接观察局限、跨设备重绑安全拒绝、忙碌拒绝时间观察及实际支持矩阵未确定。普通操作不要求手填内部 ID；同身份路径重绑、外部备份路径及明确升级仍保留 CLI 安全入口。

#### 现场验收最短路径（待 Owner 确认，非已授权执行）

按依赖分为三组，允许对真实小样本合并取证；不得未经授权扩大根或操作正在运行实例。

1. **P1：macOS 候选安装及隔离升级回退。** 优先复用已授权15轨验收库和此前独立备份，不用生产库。候选包只取已通过 CI 的固定 SHA；若取 main push 构建，核对其实际 revision 与 main SHA。先验 SHA-256 和 `-version`，新空管理目录、独立端口启动检查六入口及运行配置，正常退出。使用旧兼容程序对既有验收库备份、校验，恢复两个独立副本（升级与回退）；严格按 INSTALL_UPGRADE.md，不覆盖活跃库、不修改旧备份、不强制卸载。新程序在独立副本核对已有发行/关联/收藏/历史及虚拟字节；旧程序只打开其兼容副本，验证回退；不重复全套15轨播放。回传旧/新版本、平台/驱动、备份/恢复摘要及验收对照、正常退出结果，失败不切换。若无可用旧程序或隔离库，标 NOT_RUN，不声称升级通过。
2. **P2：真实多版本、收藏事实及持续负载。** 优先复用既有15轨验收库及 Navidrome 0.58.0 测试服务；Owner 另行明确已完成写入且允许读取的真实多碟或多发行版本及收藏分类样本，无相应样本则保留未验。用独立管理库及挂载点记录明确关系/固定版本、编辑隔离、真实收藏事实与副本统计；不人为制造收藏或移动、拔插原件。同身份换路径仅在实际发生且获明确授权时验。持续负载独立观察完成样本重扫、管理编辑、实际虚拟读取/播放及前后原件路径、字节和大小；取 RSS/CPU/FD、诊断 heap/handles/header/image/goroutine，覆盖基线、持续活跃期间、关闭句柄及正常卸载后。建议初次30分钟（Owner 按实际负载确认，非冻结阈值）；无活跃采样不判资源 PASS。既有30分钟低负载观察不重复。BT 原件保护专项已有限收口，不人为制造上传或等待实际上传，不控制客户端。
3. **P3：生产规模恢复及支持范围。** Owner 确认实际管理库、异盘备份介质及独立恢复父目录、可用空间、实际负载与可接受运行时间；先验证，不覆盖或重启原实例。沿用 E01 与 §4，比较独立恢复库关系、历史、收藏、封面、虚拟重建及原件保护；记录实际规模、备份/恢复时长、介质身份及资源，未证不宣称异盘容灾。Linux/Windows 完整十万首是否为本轮正式验收目标，由 Owner 确认支持版本与测试机器后复用 TestRealMountCapacity 现有专项，不新增容量工具。正式许可证、版本号、分发与签名策略另行确认；不创建 tag/Release。

P1 现场只读预检（macOS ARM64，先下载已通过的候选包并解压到独立可信程序目录；未授权不执行启动或恢复）：

```sh
uname -srm
pkgutil --pkgs | grep -i macfuse || true
shasum -a 256 ./discavium
./discavium -version
cat manifest.json
```

核对 manifest.sha256、revision、modified=false、embedded_web=true、cgo_enabled="0"；从系统实际安装信息补 macFUSE/FSKit 版本。不得关闭系统安全机制。P1 正式启动/升级/退出命令依 [INSTALL_UPGRADE.md](INSTALL_UPGRADE.md) 和现场明确路径；禁止使用现有生产挂载点、空白变量或未授权目录。回传聚合信息而非绝对私人路径、文件名、私密标签或完整日志。现场实际使用通过后再由 Owner 裁决完整 V01–V08、第五阶段与正式发布；任何缺项保留 HOLD。

#### P1 现场验收结果（CLOSED，有限证据）

2026-12-05 Owner 实际 P1：候选 main 5f8e0f74e4511debe52e152fdc0f83bbc73455d4，push CI 47525265075 三平台成功，macOS ARM64 artifact 15934259588。现场 -version revision 一致、modified=false、Go 1.25.14、darwin/arm64、CGO=0、embedded_web=true，Darwin 25.6.0、macFUSE core/preferencepane 5.5.0。旧程序实际 SHA-256 a96b5340a9e14720d7b8df0115b404af507101039a369863819247230c83324f，Go 构建记录 revision=d1afcb04cbad3f43d25a4dc8e2db7e68c96736b2、modified=true、CGO=0，不将其视为该提交的干净构建。首轮候选校验及独立空库六入口人工 PASS；升级挂载请求 409，脚本未预建 macOS 所需空目录，未保存响应正文，修订脚本后成功，不修改产品路径保护。失败工作区保留，续验报告 previous_mount_absent=true、previous_service_not_observed=true；新建两个独立恢复副本，复用首次 Web PASS。Owner 回传 P1_ACCEPTANCE_PASS candidate_sha256=true version=true fresh_web=true isolated_upgrade=true rollback=true management_equal=true virtual_tracks=15 virtual_sha256_equal=true backup_unchanged=true normal_unmount=true；P1_SCHEMA before=25 candidate=25 rollback=25。备份不变以续验基线为准；只证明实际旧/新二进制在同 Schema 的隔离验收库兼容与回退，未发生跨 Schema 迁移，未控制原有实例、未切换生产库，未声称全量字段或生产规模恢复。P1 有限现场 CLOSED；不重跑。

#### P2 BT 原件保护验收口径（Owner 裁决）

2026-12-05 Owner 明确 BT 验收以原件不被修改为核心，不要求真实上传窗口或特定客户端版本。依据既有 BT_SOURCE_UNCHANGED_PASS、实际扫描/管理编辑/虚拟读取及只读边界，BT 原件保护专项有限 PASS、CLOSED；路径、字节及大小不变仍为硬约束，不主动暂停、校验或控制 BT，不扫描未完成写入或未授权根。实际 BT 上传吞吐没有测量，不宣称完全无磁盘 I/O 竞争；持续负载、资源及生产规模证据独立保留 HOLD。此前要求实际上传及客户端版本的历史计划由本裁决替代，不删改历史实测，不扩大 V09。

#### P2 持续活跃负载（CLOSED，有限证据）

2026-12-05 Owner P2 有限现场验收（固定候选 5f8e0f74e4511debe52e152fdc0f83bbc73455d4，darwin/arm64、Go 1.25.14、CGO=0、embedded_web=true、modified=false）：Owner 确认已授权且完成写入的 E04 根1个，17个原始文件、361769707字节；报告重扫、独立备注编辑恢复、77次完整读取（15轨）、累计1873973513字节、原件不变、正常卸载及进程退出均 PASS。核对完整364条 JSONL：基线1、活跃356、句柄关闭3、卸载后4；总观察1830.77秒，首末活跃采样间1795.24秒，间隔中位5.05秒；356次活跃采样均为2个文件/资源句柄。全部采样数据库可用、挂载诊断可用、has_error=false；运行中扫描数均0，重扫成功来自 Owner 终端报告，5秒采样未捕获扫描执行过程，不宣称持续并发扫描压力已证。RSS KiB 首20496/峰56112/末56016，活跃最后59次均56048；HeapAlloc 字节首3077928/峰21789584/末10990848，Go Sys 字节首12667144/末37112072、后20分钟稳定；FD 首11/活跃峰21/末11，goroutines 首7/活跃峰21/末7；活跃头部1073–1744字节，共享图片1个82408字节始终不变。关闭文件后活跃文件句柄及头部为0，目录句柄1；正常卸载后4次均 idle、active=0、文件/目录/操作均0、retained_snapshot_resources=null，FD及goroutines回到基线。RSS未返回启动值，活跃后段趋稳、逻辑资源释放，有限观察无明确泄漏证据；非无限期无泄漏证明。CPU点采样不足以衡量真实均值或峰值。P2持续活跃负载专项有限 PASS/CLOSED，不重复该30分钟样本；并非持续 Navidrome 播放、生产规模、BT吞吐或真实多版本收藏验收，P2整体与E04仍HOLD。不归档原始私人路径、文件名、标签或全量日志。

#### P2 真实双发行版及基础收藏（CLOSED，有限证据）

2026-12-05 Owner P2 双发行版有限现场验收，沿用 macOS ARM64 固定候选 5f8e0f74e4511debe52e152fdc0f83bbc73455d4。两根明确授权完成写入的真实同专辑发行版本；首次 Owner 确认发行归属、碟轨、固定来源和收藏事实，P2_EDITION_ASSOCIATION_PASS independent=true cross_edition_rejected=true history=true rescan_identity=true collection_counts=true。A 封面采用跳过，B 采用实际目录封面。首次挂载后脚本读取 published 而正式 API 字段为 published_snapshot，KeyError 中断，P2_EDITION_PROCESS_EXIT normal=true；不据此认定产品挂载缺陷。续验经 Owner 明确选择原独立工作库和两授权根，复用首次关联 PASS 与已保存的映射，复核收藏统计；基线 files=23 bytes=818715272（首次哈希基线未持久化）。A tracks=10 discs=1 source_kind=rip holding=held；B tracks=11 discs=1 source_kind=digital holding=held，均为 Owner 确认事实，非标签推断。最终 P2_EDITION_EVIDENCE roots=2 archives=2 releases=2 tracks_a=10 tracks_b=11 discs_a=1 discs_b=1 held=2 collection_counts=true edit_isolated=true restored_virtual_sha256=true frames_equal=true cover_b_restored=true cover_a_unchanged=true source_unchanged_resume=true normal_unmount=true；P2_EDITION_PROCESS_EXIT normal=true。仅依据 Owner 回传终端证据，不独立远程核验；真实双发行版、固定来源、编辑隔离、收藏及 B 封面恢复专项有限 PASS/CLOSED，不重跑同一样本。原件哈希保护仅自续验基线起；A 封面采用未验、真实多碟（均单碟）、真实重复副本不误计、离线/移动、生产规模及持续播放器未证，保留 NOT_RUN/按需现场验证，不将合成回归冒充实测，不降低既有首版验收要求。P2 已执行双版本及持续活跃两项有限验收，不自动裁决完整 P2/V01–V08/E04。下一步为 P3 范围授权及剩余真实场景取舍由 Owner 确认。仅保留聚合证据，不提交私人路径、文件名、标签及完整日志。

#### P3 有限异盘恢复及重建（CLOSED，有限证据）

2026-12-05 Owner 批准 P3 有限异盘恢复方案，实际生产规模恢复留待正式使用后，不人为构建大库。复用已正常退出的 P2 双发行版21轨独立库及固定候选 5f8e0f74e4511debe52e152fdc0f83bbc73455d4（darwin/arm64、Go 1.25.14、CGO=0、embedded_web=true、modified=false）。现场 diskutil 物理映射确认原管理库 disk0（APFS，Physical Store disk0s2）、异盘备份及恢复 disk6（HFS+ disk6s1）、两原件根 disk7（APFS，Physical Store disk7s2）；盘号仅为本次观察。脚本首轮过严依赖 diskutil 可选属性而停止，第二轮 Python SQLite 连接未显式关闭导致占用检查停止；修正物理清单/Physical Store 映射、显式关闭连接，不放松占用和异盘保护，不修改产品。v3 P3_BACKUP_PASS schema=25 database_bytes=692224 logical_tables=36 separate_physical_disk=true backup_s=0.024 copy_s=0.002 verify_s=0.011 external_verify_s=0.010；P3_RESTORE_PASS logical_tables=36 integrity=true foreign_keys=true restored_s=0.019。HFS+ 挂载点 HTTP 500，服务端 MFMount mount(8) returned 69、error_type=fskit.mfMountError，正常进程退出；不能仅据此断言 HFS+ 不支持。续验复用原/异盘已验证备份对及同一 HFS+ 恢复库，复核36张业务表，改用新建独立 APFS 挂载点，P3_VIRTUAL_PASS tracks=21 frames_equal=true exact_size=true collection=true cover_bytes=1 mount_s=0.25 virtual_bytes=817574959 normal_unmount=true；P3_PROCESS_EXIT normal=true。P3_EVIDENCE files=23 source_bytes=818715272 archives=2 releases=2 tracks=21 logical_tables=36 separate_physical_disk=true source_db_unchanged_resume=true backup_unchanged_resume=true restored_management_equal=true source_unchanged_resume=true normal_unmount=true。原库/备份/原件字节保护以续验基线为准，首次备份与恢复 PASS 复用 Owner 回传证据。证明有限真实管理库异盘备份/恢复及虚拟重建，非原音频容灾、生产规模、断电、真实在线中断或 HFS+ 挂载通过证据；耗时不可外推。保留 HFS+ 挂载失败及 APFS 成功对照，建议 macOS 优先使用已验证的 APFS 挂载点，不未经专项诊断修改后端。两原服务未被控制。P3 有限异盘专项 PASS/CLOSED，生产规模恢复按 Owner 批准延至正式使用后。E04 整体及正式发布仍需 Owner 裁决；不归档私人目录或原始日志。

最终 V01–V08 适用验收追踪及 Owner 2026-12-05 裁决见 [首版交付终审](FIRST_EDITION_REVIEW.md)。macOS ARM64 有限实际使用，Linux/Windows 工程预览；真实多碟、副本、离线及移动等在实际使用中补验，未证仍 NOT_RUN/HOLD；进入交付准备；不重复已通过 P1/P2/P3 有限验收或容量专项，不操作现有 BT/生产服务。

#### 并行工程终审收口（有限证据）

#127 最终 CI 47530120217 三平台成功，合并 main 2b594f3611236fc9233cc70d575e0905d8bacd23；TestVirtualPathWindowsDeviceNames 三平台 PASS，Linux/Windows 32轨 C3_REAL_MOUNT_PASS 覆盖保留设备名实际 OS 枚举、读取/独立 PCM、刷新、旧快照、原件保护及卸载。三平台现有 TestBackupV24CompatibleRestore PASS，证明24→25隔离恢复迁移、旧库及备份字节保护；P1 现场只证明25→25，不外推生产跨版本迁移。详见 STATUS 的首版工程终审记录。本轮定向终审有限 CLOSED，不等于完整安全审计或首版最终验收；实际多版本/收藏、持续活跃资源、生产规模恢复、支持范围与正式交付仍依 §5.2，不因 CI 通过而自动收口。

## 6. 停止条件

§2、§3.1–4.1 取得有限现场证据，C0–C2 及 UI-A–F 工程已收口。§5.2 P1 已取得有限现场 PASS 并收口；BT 原件保护专项有限 CLOSED；P2 持续活跃负载专项有限 CLOSED；P2 双发行版及基础收藏专项有限 CLOSED；P3 有限异盘恢复专项 CLOSED，生产规模恢复按 Owner 批准延后；Owner 已批准首版工程及第五阶段有限 CLOSED，未覆盖真实场景在实际使用中补验，macOS ARM64 有限实际使用、Linux/Windows 工程预览。进入许可证、依赖、版本及分发准备；未验不标 PASS，完整验收及正式发布仍 HOLD；不启动发行发布、生产迁移或全库导入。

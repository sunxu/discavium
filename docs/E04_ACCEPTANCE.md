# 第五阶段 E04 实际使用验收

状态：真实单碟备份恢复、macOS 最新实挂回归、真实双根登记有限 PASS；E04 整体 HOLD。依据 ROADMAP 已批准 E04，复用既有验收，不重新裁剪 V01–V09。工程基线 dfe810679dea28da8ad7e4d15b0d5d0d2a62894f（E03 收口）；验收准备 PR #93（main e560d70e62be，CI 47479784046 三平台通过）只扩展测试证据和文档，不增加生产功能、依赖或迁移。实测必须记录实际部署 HEAD、Go/平台及挂载驱动版本；未获得证据的断言不标 PASS。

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

实际验收管理库已完成上述有限恢复验证，不再重复；独立生产规模库尚无现场证据。后续生产验收时 Owner 先明确实际管理目录、独立备份存储及恢复父目录，确认可用磁盘空间；以不覆盖现有库和挂载为硬约束。使用已实现 -backup / -verify-backup / -restore-backup，不复制原始音频，不从运行中单独复制 .db。恢复到新目录；旧挂载安全状态不明则拒绝恢复，绝不强制卸载。使用不同端口和独立挂载点启动恢复副本，核对发行/收藏/关联/标签/封面及实际虚拟字节，对源库不编辑、不替换。CLI 启动配置另行记录（未自动持久化），恢复对照使用同一命名模式。

资源观察：实际规模、活动任务、扫描与播放器操作、BT 状态明确后再确定观察时段；记录实际进程 RSS/CPU、句柄数及 /api/system/diagnostics 的 Go heap、图片/头部逻辑字节、活跃句柄、goroutine；比较空闲基线、持续使用、关闭句柄后和正常卸载后。Go Sys/逻辑资源不是 RSS。不要在观察过程中自动调高上限或增加后台轮询服务；用真实数据决定阈值。失败、挂载不明、源变化或资源持续异常均保留 HOLD。

## 5. 停止条件

§2 与 §3.1 已取得 Owner 有限 PASS；下一步由 Owner 明确 §3.2–4 的实际软件、BT 环境及备份目标，补录驱动版本。无现场授权/数据不推断或伪造 PASS；不启动发行发布、生产迁移或全库导入。记录证据及未验差距后，由 Owner 决定是否收口第五阶段。

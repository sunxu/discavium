# Discavium 候选程序安装、升级与回退

本说明适用于已发布预览版及待验收候选程序。第二个公开预览 [v0.2.0-beta.1](https://github.com/sunxu/discavium/releases/tag/v0.2.0-beta.1) 已发布；首版 [v0.1.0-beta.1](https://github.com/sunxu/discavium/releases/tag/v0.1.0-beta.1) 保留用于 Schema 25 独立回退。macOS ARM64 有限实际使用，Linux/Windows AMD64 工程预览，未签名或 macOS 公证。项目许可为 PolyForm Noncommercial 1.0.0。不要直接覆盖生产实例，后续发布及实际切换仍须 Owner 授权。

## 1. 识别候选产物

正式预览版从上述 Release 下载对应平台 ZIP 和 SHA256SUMS.txt，先核对 ZIP 外层摘要，再核对包内 manifest 和实际二进制；未发布的验收候选从可信仓库 Go CI 手动 Run workflow 的成功运行下载 `discavium-candidate-<os>-<arch>-<sha>` artifact。候选包包括单个原生可执行文件、`manifest.json`、本说明、`LICENSE`、`THIRD_PARTY_NOTICES.md` 和 `third-party-licenses/` 原许可与清单；旧候选包不一定含后者。日常纯文档变更仅轻量检查，其他变更保留完整 CI 但不上传交付包；手动构建强制完整 CI 和漏洞扫描。CI 的实际 checkout 可能是 PR 合并测试提交而非 PR HEAD；以 manifest.revision、二进制 `-version` 和对应 CI 日志核对。只接受自己信任的仓库与运行；SHA-256 证明字节一致，不证明签名或作者身份。

- macOS / Linux：`shasum -a 256 discavium`（Linux 也可用 `sha256sum discavium`）；解压后若无执行权限，`chmod u+x discavium`；执行 `./discavium -version`。
- Windows PowerShell：`Get-FileHash .\discavium.exe -Algorithm SHA256`，执行 `.\discavium.exe -version`。

核对 manifest 中的 sha256、bytes、os、arch、revision、CGO=0、embedded_web=true、modified=false。仅从可信 CI 取得候选包。不要为绕过系统安全告警禁用 Gatekeeper 或签名验证。Go、Node 和 FLAC 测试工具不是运行单文件管理服务的依赖；实际挂载仍需要对应系统驱动。

CI 当前仅验证 Ubuntu 24.04、macOS 15、Windows Server 2025 runner 的原生架构；实际架构以 manifest 为准。Linux 使用 FUSE3（fuse3、/dev/fuse、普通用户访问权限）；macOS 使用兼容 FSKit 的 macFUSE、已授权扩展和系统权限；Windows 使用 WinFsp（CI 2.2.26323）。先确认现有驱动及版本，不自动安装或升级系统驱动，不在管理员/root 权限下默认运行管理服务。macOS CI 不证明 FSKit 实挂；当前真实挂载证据见 E04。

## 2. 首次启动（独立测试库）

解压到原件目录之外的新程序目录，另建独立空管理目录（不要在原始音乐、BT 或虚拟挂载点中创建）。默认端口 18590；若已有实例，使用其他未占用端口，例如 18591。只监听 loopback。

macOS / Linux 示例：

```sh
mkdir -p "$HOME/.discavium-candidate"
./discavium -data-dir "$HOME/.discavium-candidate" -port 18591
```

Windows PowerShell 示例：

```powershell
New-Item -ItemType Directory -Path "$HOME\.discavium-candidate"
.\discavium.exe -data-dir "$HOME\.discavium-candidate" -port 18591
```

打开 http://127.0.0.1:18591/ 。系统设置中核对构建提交、迁移版本、启动配置、服务状态及内嵌 Web。由 Owner 明确授权根后再扫描；无自动挂载、自动导入或自动重绑。测试完正常卸载（如有）后 Ctrl+C 停止，确认进程退出；不强制卸载或杀死使用中的服务。

### v0.7.0 独立空库（开发中，未发布）

Owner 于 2026-12-11 批准 RD05 使用 Schema 38 独立空库，采用独立 `application_id=0x44535638`，拒绝包括 v0.7.0 开发候选 Schema 37（`0x44535637`）在内的旧管理库与备份。正式稳定发布前不承担旧库迁移；仅用户主动选择目录并扫描。不迁移、不覆盖旧库，不修改历史资产头或校验和。使用独立管理目录、端口及挂载点；同版本重启、备份及独立恢复仍须实际验收。回退使用旧程序与原目录。正式发布和本地切换需独立批准。

### v0.6.0 独立空库及回退（Owner 已批准）

v0.6.0 使用新的独立空管理目录、新端口及独立挂载点；Schema 37 保留，但 application_id 为 `0x44535636`，拒绝 v0.5.0（`0x44535635`）及更早数据库和备份。不要用旧目录启动新版，不读取、迁移、导入或恢复旧管理数据。首次启动为空库；仅在用户主动选择档案目录并启动扫描后读取指定原件。新版正常重启保留自身数据；新版备份只在独立的新恢复目录恢复，不覆盖旧库或旧备份。回退时正常卸载并停止 v0.6.0，再使用原 v0.5.0 程序及原管理目录；不复制新版库到旧目录。两版程序、数据目录及备份均保持原样，不自动部署或切换。下方历史迁移步骤不适用于 v0.5 → v0.6。

### v0.5.0 起点（Owner 已批准）

v0.5.0 必须使用独立的新管理目录、新端口及独立挂载点，不升级旧管理数据库。保留旧程序、旧目录及备份；用户自行重新登记，不删除或替换原件。不将新版程序指向旧库或旧备份。新版自身的备份与独立恢复仍须实际验证；旧版本使用其对应 tag 的文档与程序。以下升级步骤仅适用于历史已明确支持升级的版本，不适用于 v0.4 → v0.5。

## 3. 升级前保护（必须先确认）

1. 记录当前二进制 `-version`（旧程序无该参数时记录实际已知提交及哈希）、独立管理目录、启动参数、端口、挂载点、驱动及当前库迁移版本。保留旧二进制及配置。
2. 暂停管理写入、等待扫描和备份结束；停止实际播放器/音乐服务使用，正常卸载。确认状态为未挂载、无忙碌或 uncertain；失败则停止升级，不强制卸载。BT 原件保持不变。
3. 正常停止旧服务，确认进程已退出。用兼容当前库的旧程序执行 `-data-dir <当前管理目录> -backup`，再 `-verify-backup <返回的备份目录>`。复制整个已验证目录到独立可信存储，重新验证。禁止单独复制运行库的 .db 或删除 WAL。
4. 用旧程序将升级前备份 `-restore-backup <已验证备份> -restore-parent <独立已存在父目录>`；保留此可供旧程序启动的独立回退库。父目录不得与原件或备份重叠；旧挂载状态不明拒绝。不要覆盖任何现有管理库。
5. 用候选程序启动另一独立恢复副本（新端口、独立挂载点），验证迁移、发行/收藏/关系/元数据/封面历史、必要虚拟文件和原件字节。失败则保留证据，旧库不启动新程序、不自动替换。确认候选及回退验证都通过后，才由 Owner 决定真实切换；未授权时保持原实例不变。

## 4. 失败回退

正常卸载并停止候选实例，保持原始库、新库、备份及证据；用旧程序及其兼容的升级前独立恢复库，在明确独立端口/挂载点核对后人工切换。不要将旧二进制直接打开已迁移的新库，也不要将备份原地覆盖现有库；升级后产生的管理写入不会自动进入旧备份，须由 Owner 决定后续处置。原件不移动、不删除、不重编码。

## 5. 证据边界

CI 候选包检查只证明该原生二进制、内嵌 Web、临时管理库启动及重启、版本和字节核对；现有 Store/CLI/真实挂载回归另行保留。2026-12-05 P1 已在 macOS ARM64、Darwin 25.6.0、macFUSE 5.5.0 完成候选包实际安装、独立空库六入口及 15 轨验收库同 Schema 25 升级/回退，虚拟字节一致、正常卸载；不代表跨 Schema 实际迁移、其他设备或生产库切换已验收。详细证据见 E04 §5.2。Linux/macOS 实挂须预先创建独立、规范、已存在的空目录；Windows 依 WinFsp 路径规则，不复用现有挂载点。P3 现场21轨管理库从内置 APFS 备份至独立 HFS+ 物理磁盘并恢复，36张业务表一致；HFS+ 上挂载点曾发生 FSKit mount(8) returned 69，保留 HFS+ 恢复库改用独立 APFS 挂载点后21轨读取及正常卸载 PASS。macOS 建议优先采用已验证的 APFS 挂载点；不据单次对照断言 HFS+ 全部不兼容。详见 E04 §5.2；不是生产规模或原始音频容灾证明。Owner 已批准 macOS ARM64 有限实际使用、Linux/Windows 工程预览；项目许可证已确定为 [PolyForm Noncommercial 1.0.0](../LICENSE)，v0.1.0-beta.1 的第三方许可文件与候选包完整性已经核验，Owner 批准公开预览分发并明确暂不签名/公证。未获独立授权不自动部署、升级或发布后续版本。

2026-12-06 v0.2.0 阶段5隔离跨版本专项：使用固定首版发布源码实际生成 Schema 25 合成业务库，新版 31 独立恢复及旧版 25 独立回退均通过；35 张旧业务表既有列和一首虚拟文件字节一致，旧库、备份、原件不变。见 [#185 专项 CI](https://github.com/sunxu/discavium/actions/runs/47607624052) 与 STATUS。此证据补充跨 Schema 迁移验证，但不代替实际发布二进制、生产实例或现场 FSKit 升级/回退；仍按上述独立副本及 Owner 授权步骤操作。

2026-12-06 v0.2.0 macOS 现场跨版本补充验收（Owner 实际终端回传）：P1_V020_ACCEPTANCE_PASS，Darwin 25.6.0 arm64、macFUSE 5.5.0，固定公开首版 9238c65c52a2601291ba15ef7063a19131fe8842 与冻结候选 010373776a77b43134becb1fbf40f9e1ba0e8b63，ZIP及二进制身份核验通过。已授权 E04 独立样本（17个原始文件、15首FLAC）实际25→31升级及25→25独立回退，34张旧业务表既有字段一致；35张核验表含挂载保留表，备份中历史保留由正式恢复核验旧挂载目录状态及身份后仅在恢复副本清理，原备份不变，不允许手工删除或重建目录绕过。内嵌Web资源、管理API、15首实挂虚拟文件SHA-256一致、原件不变、正常卸载均通过。此次补足冻结候选真实macOS现场跨Schema证据，不代表生产库切换、其他设备或无限规模验证。待Owner独立批准发布及实际切换。

2026-12-06 v0.3.0 V312 隔离跨版本专项：[CI47673015076](https://github.com/sunxu/discavium/actions/runs/47673015076) 使用真实发布 v0.2.0-beta.2 Linux AMD64 ZIP（SHA256 b80dff49c19267f6432d5109521562d8242eb2793a4676b49fb64998efd799c8），旧程序建Schema31业务夹具、校验备份并分别建立独立前向/回退副本，新版固定main 25c011918a8ee05b87cf78b61c5e64e35037911b 的实验源码构建升级33，43张旧业务表既有字段与旧投影一致；旧程序在回退副本31启动通过。新库真实复合及HTOA确认再备份隔离恢复，历史收据、五个虚拟文件投影及快照ID一致，旧库/旧备份/音频和CUE原件不变。此有限结果不代替冻结候选ZIP、真实生产库、现场macOS或真实播放器验收；仍须保持旧库和独立回退副本、禁止旧程序打开已迁移库、实际切换须Owner授权。

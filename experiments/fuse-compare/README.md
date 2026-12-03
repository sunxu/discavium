# FUSE 后端有限实验

Owner 授权的独立实验；关联 R-003、R-011、R-401、R-407 与 ADR 0001。只比较 cgofuse v1.6.0 和 Go-FUSE v3 固定伪版本 3bfb9cc9eb57。Go 1.25.x；固定直接依赖，首次由 CI 解析传递依赖并上传 go.sum 作为留证（不代表已有验证）。不修改正式架构、不引入产品依赖、不启动 MVP。

第一轮：三个系统编译；Linux 若 /dev/fuse 及权限可用，顺序执行两个后端的 100×1000 和平铺 100000 文件挂载，固定数据、8 并发 stat、两轮、固定随机读、只读打开及不存在文件、卸载；输出时间、进程 RSS、线程、FD、日志。两套适配用各自 API，目录缓存和请求合并行为不完全相同，性能仅为整体原型比较，不是隔离 CGO 开销。合成字节不是 FLAC；不测试 PCM、版本更新、长期泄漏、GUI、普通用户安装或真实 NAS。后续仅对通过第一轮的后端补真实设备和 FLAC 验证。

无法安装构建依赖、无法挂载、测试失败均单独记录，不以编译通过代替挂载通过。macOS 和 Windows 托管 Runner 第一轮仅编译，不改变系统安全策略、不安装运行时内核驱动进行挂载。macOS cgofuse 构建尝试安装 macFUSE SDK；若环境阻止，则记录构建阻塞。Linux 挂载失败不得标记 PASS。未验证平台和能力保持未验证；实验不合并主线，待 Owner 审阅结果。

## 第二轮：桌面平台挂载冒烟

第一轮固定运行 [47172050643](https://github.com/sunxu/discavium/actions/runs/47172050643)，六个构建及 Linux 挂载任务全部成功。Linux 10 万文件、8 并发：cgofuse 四轮 stat 22.919 s，Go-FUSE 19.591 s；分层枚举 481/864 ms，平铺 424/872 ms；记录的 VmHWM 最大 28328/105204 kB，采样线程最大 20/10。两套原型不同的 inode、目录枚举、缓存机制及固定执行顺序不支持隔离 CGO 开销或作普适性能结论；第二轮并非严格热缓存。原始证据 [Linux artifact](https://github.com/sunxu/discavium/actions/runs/47172050643/artifacts/15759387889)。

第二轮在独立分支尝试 Windows 两后端 WinFsp 及 macOS Go-FUSE FSKit 真实挂载，复用合成目录和固定字节。仅安装官方签名运行依赖，不降低 macOS 启动安全策略、不绕过扩展批准、不打开 Windows 测试签名模式。若环境需人工批准或安装失败，结果保留失败/阻塞；不推定后端不支持真实设备。Windows Runner 测试不代表非管理员用户安装或普通用户挂载已经验证。macOS cgofuse 仍保留真实设备专项（不尝试默认 kext 路线）。不启动 Linux 更大规模压测、FLAC、GUI 或正式产品开发。

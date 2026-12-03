# SQLite 无 CGO 有限实验

基于已合入统一重挂载设计的 main 840b66e8d459 独立建立，不与 FUSE 实验混合。SQLite 及数据库 Schema 仍为 DRAFT；本实验不选择正式驱动或批准产品开发。候选固定 modernc.org/sqlite v1.39.1（非最新版本声明），Go 1.25.14、CGO_ENABLED=0；依赖及实际 SQLite 版本由 CI 留证。

三平台运行真实本地临时数据库，而非仅交叉编译。10 万条合成源记录/派生属性，单写连接、最多四读连接、WAL、每连接外键及 busy_timeout；验证旧读事务的快照、20 条属性增量变化与 99980 条未变化属性、回滚、外键约束、四并发 8000 次查询与单写 100 次更新、关闭重开、quick_check。记录耗时和连接数。批量加载属性到普通 Go map 仅为候选访问模式；不声称实现真实 FUSE 属性缓存、真实依赖失效、数据库灾难恢复或性能 SLA。数据库本地文件，不验证网络共享。正式 DB 选型、Schema、持久化派生属性及具体参数仍需 Owner 决策。MVP 继续暂停。

## 第八轮结果：三平台 PASS（2026-12-04）

固定 [CI 47191320527](https://github.com/sunxu/discavium/actions/runs/47191320527)，af67ce34020f，3/3 实际运行成功。构建记录 CGO_ENABLED=0，modernc.org/sqlite v1.39.1，SQLite 3.50.4，WAL。每平台 100000 源记录及属性记录，20 条更新、99980 条不变，旧读事务快照、回滚、外键、8000 次读与 100 次写、4 读/1 写连接、重开及 quick_check 均通过。

| 平台 | 初始化 100000 行 ms（两表） | 首次/再次加载属性 ms | 更新 20 行 ms | 并发读写 ms |
| --- | ---: | ---: | ---: | ---: |
| Linux amd64 | 1063 | 90/93 | 1 | 75 |
| macOS arm64 | 859 | 94/90 | 6 | 75 |
| Windows amd64 | 932 | 115/111 | 5 | 431 |

证据：[Linux](https://github.com/sunxu/discavium/actions/runs/47191320527/artifacts/15767413107)、[macOS](https://github.com/sunxu/discavium/actions/runs/47191320527/artifacts/15767936364)、[Windows](https://github.com/sunxu/discavium/actions/runs/47191320527/artifacts/15767801789)。单次 CI、设备不同，不比较平台性能或承诺 SLA；再次加载仍是全表属性读取，并非增量读取，未测试真实 FLAC 长度计算、依赖失效、长期 WAL 管理、断电恢复、产品 Schema。SQLite/驱动与持久化派生属性仍待 Owner 明确批准；不将测试版本直接固定为生产版本。实验收口，MVP 暂停。

# SQLite Schema 第一轮设计（DRAFT）

日期：2026-12-04。基于 [核心数据设计 §5](DATA_DESIGN.md) S01–S07（APPROVED）、ADR 0003、36 R / 203 D / 31 A。仅提出关系表、必要键、约束、索引和事务边界。不是完整 DDL、可执行迁移或首版功能清单；表名和具体列仍待审阅。已批准业务规则优先，发现冲突须提交 Owner。没有启动 MVP、没有创建业务数据库或增加实验。

## 1. 共用约束

- 单 SQLite 本地管理库，WAL、短事务、外键每连接启用、写入串行化、有界读连接池。生产 SQLite 版本与参数待确定。
- 长期身份用 INTEGER PRIMARY KEY AUTOINCREMENT；纯派生项及关联可用组合键/普通整数键。禁止显式重用历史身份；备份恢复保留序列及引用。AUTOINCREMENT 本身不阻止手工插入历史 ID，导入和迁移还须遵循 S01。库身份独立保存；跨库导入按来源库及对象映射，不直接复用目标库主键。
- 使用明确外键、必要 CHECK 和 UNIQUE，未知允许 NULL。多列约束不依靠 NULL 相等，适用唯一规则用部分唯一索引。涉及关联语义、证据充分性、路径规范、采样范围及循环等跨行规则，由普通 Go 事务逻辑检查；不把数据库外键当作证据真实性证明。
- 记录业务身份、版本和变更历史；有持久引用的主对象不级联删除证据或收藏事实。清理纯派生记录可用明确删除规则，所有原件均只读，数据库删除不触发原件删除。

## 2. 表组及关键字段（候选命名）

以下为第一轮必要关系，非完整字段目录或固定表数。ID 均为内部标识；各表所需历史、状态、来源、时间和完整字段后续按具体业务补齐。关联表名称示例不意味着引入通用实体注册表。

### 2.1 发行资料与音乐结构（S02）

| 候选表 | 关键列及约束 |
| --- | --- |
| artist, release_group, release, work, recording | 各自独立 id；release.group_id 可空；标题、名称不是唯一身份 |
| disc | id, release_id NOT NULL, original_number, position_key 可空；已确认规范位置在 release 内唯一 |
| release_track | id, disc_id NOT NULL, original_number, position_key 可空；已确认规范位置在 disc 内唯一 |
| track_recording | track_id, recording_id, ordinal, 可选适用范围；同一录音可重复收录，以关联位置区分 |
| work_part, recording_work, track_work | 明确父子或关联外键、有序关系；组成禁止循环，不约束为单一树 |
| release_relation | from_release_id, to_release_id, relation_kind, evidence；按关系类型去重和限制循环 |
| 各对象署名/角色关系 | 所属对象 FK、artist_id、ordinal、实际署名、连接语、角色；按实际署名表达，多角色不重复计入艺术家身份 |

制造变体、平台产品、收录关系与语言名称保留独立语义；具体属性及表归属后续按 D70–D82/D96–D110 细化，不创建强制 Mastering 或通用实体表。

### 2.2 原始档案、观察版本及存储（S03）

| 候选表 | 关键列及约束 |
| --- | --- |
| archive | id, source_kind（抓轨/数字/未知）, 获取及来源事实；不依赖 release |
| original_file | id, 登记身份与类型；不依赖当前位置、哈希 |
| archive_member | archive_id, original_file_id, 成员用途、来源、范围；共享成员须有证据 |
| content_version | id, original_file_id, 观察长度、观察证据、版本身份；UNIQUE(original_file_id,id) 供组合外键 |
| storage_location | id, 存储根身份、当前可用性；根路径与设备证据独立 |
| storage_binding | storage_id, 根路径、设备证据、有效期；保留跨平台重绑历史 |
| file_location | id, storage_id, relative_path, path_key, retired_at；规范活动路径在同一根内唯一 |
| location_binding | id, location_id, original_file_id, version_id 可空, observation/validity, ended_at；每位置最多一个当前绑定；组合 FK 防止将其他文件版本绑定到本文件 |
| audio_asset | id, content_version_id, start_frame/end_frame（同步采样帧，半开区间）；未知范围不能作为可读资产 |
| audio_structure | content_version_id, parser_version, 解析状态、规格、实际总帧数、适用格式首帧偏移及范围；不可将 PCM 帧与压缩字节偏移混用 |
| scan_run, scan_observation | 存储/范围、结果、完成性、位置观察；中断、掉线或权限失败不确认缺失 |

同路径替换必须新观察，依据证据决定新版本还是新登记身份。只有经独立验证的同登记身份和内容才允许建立健康副本；同哈希不全局 UNIQUE。版本历史不承诺旧字节仍存在。音频资产暂用单文件范围，保留未来有序跨文件组合的扩展点，不开发整轨合成。

### 2.3 关联、验证与外部来源（S01/S04）

| 候选表组 | 核心约束 |
| --- | --- |
| archive_release_link | archive_id, release_id, 实际归属范围、状态、确认方式及历史；不强制全档案唯一 release |
| track_asset_link | track_id, asset_id, relation_kind（归属/精确复用/替代）, 范围、状态、确认方式、技术有效性；按语义分别表达 |
| 录音/作品识别关联 | 实际对象的显式 FK；候选与确认分离，不由文件一致推导发行身份 |
| file_verification, audio_verification | 实际版本/资产范围、算法、版本、参数、结果、有效性；文件与 PCM 校验不混用 |
| source_evidence、具体关联的证据引用及修订历史 | 保留来源、适用范围、原始值、规则及依据；不同业务表用明确 FK 关联，不建任意对象边的通用图系统 |
| source_namespace, source_instance, external_object | 资料库与访问实例分开；external_object UNIQUE(namespace_id,object_kind,external_id) |
| 各适用内部对象的外部映射关系 | external_object_id + 具体内部对象 FK + 证据、状态；不强制一对一 |

精确复用必须记录可信且独立的目标参考；证明能力、确认及技术有效性分开。替代播放授权独立于候选关系。规则阈值、证据记录的具体拆分及枚举待进一步设计；不能仅通过存在 FK 或非空证据字段自动确认。凭据不写入普通证据或日志。

### 2.4 元数据、图片及覆盖（S05）

标准字段按所属对象用类型化列/结构，原始观测和外部候选值保留来源及原值；人工覆盖与来源选择分别维护。多值、有序署名、语言名称按业务关系表示。自定义描述字段才使用受限类型 JSON；不以 JSON 替代核心关系。

| 候选表组 | 核心约束 |
| --- | --- |
| 原始元数据观测 | content_version_id、解析版本、原始值（含未知标签）、适用范围 |
| 外部字段证据/选择 | external_object、来源证据、具体对象与字段、适用范围，保留冲突和选定依据 |
| 各对象的人工覆盖 | 具体对象 FK、字段、操作与类型化值；未设置/继承、显式值、明确清除分离；历史留存 |
| artwork_blob, artwork_link | 内容身份及管理文件引用；用途、来源、对象关联、顺序与输出参数独立；原件引用不修改原件 |
| 歌词及分析 | 实际录音/资产与范围、版本、语言或算法等适用依赖 |

字段归属与继承白名单、四层的具体物理表和字段类型目录尚未冻结。避免通用 EAV 主存储，也不能因采用类型化字段而丢失字段级证据。人工清除不触发低优先级回填；恢复继承保留变更历史。生效值是派生结果，不覆盖原始或外部资料。共享图片清理须保护所有权威引用及活跃挂载依赖。

### 2.5 收藏事实（S06）

physical_copy（id, release_id 可空, 实体持有与制造/品相信息）、实际获取与处置历史、archive 的独立来源及持有事实、collection_goal（固定范围或结构化条件、满足规则）、适用的目标范围与历史快照。交易记录可关联多个副本，未知单件成本不虚构。暂不建 CollectionEntry；同版多个真实副本不去重，副本位置不增加 Archive 数；收藏、六维完整性、四类覆盖及可用性不合并为单状态。详细字段及统计公式待设计。

### 2.6 虚拟曲库（S07）

| 候选表 | 关键列及约束 |
| --- | --- |
| virtual_view | id, 选择条件、路径模板、输出配置及相关版本；视图独立 |
| virtual_output_config | id, 输出映射及规则版本；与显示及选源规则分离 |
| virtual_file_attr | (view_id,output_key) 复合键；目标身份、选定 asset/version、范围、输出依赖标识、精确 header_bytes/payload_bytes/virtual_size、有效性 |
| mount_config | id, 挂载路径/范围及配置；当前实际挂载状态由运行时核验，不从旧持久标记推定 |
| 派生依赖的必要引用 | 以具体 Release/Track/Asset/图片/配置及版本定位影响；不新增通用依赖图表 |

output_key 为稳定视图输出身份，不是展示路径；同一视图多个入口/角色须区分。附属资料、原样透传和 FLAC 合成采用适用属性，不能强制套用同一帧公式。已发布目录和不可变数据引用由 Go 内存快照保持，不为每次挂载创建完整头部或音频副本，不用长读事务维持快照。属性依赖由业务关系与规范化依赖标识共同检查；全库 revision 只用于发布状态，不作为逐文件唯一失效条件。

## 3. 关键 SQL 约束示例（非完整迁移）

以下仅说明 §2 的关键不变量，省略父表及完整列。尚未执行或验证，不应直接用于产品数据库。

```sql
CREATE TABLE content_version (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    original_file_id INTEGER NOT NULL REFERENCES original_file(id),
    byte_length INTEGER CHECK (byte_length >= 0),
    UNIQUE (original_file_id, id)
);

CREATE TABLE file_location (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    storage_id INTEGER NOT NULL REFERENCES storage_location(id),
    relative_path TEXT NOT NULL,
    path_key TEXT NOT NULL,
    retired_at TEXT
);
CREATE UNIQUE INDEX uq_location_active_path
    ON file_location(storage_id, path_key)
    WHERE retired_at IS NULL;

CREATE TABLE location_binding (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    location_id INTEGER NOT NULL REFERENCES file_location(id),
    original_file_id INTEGER NOT NULL REFERENCES original_file(id),
    version_id INTEGER,
    ended_at TEXT,
    FOREIGN KEY (original_file_id, version_id)
        REFERENCES content_version(original_file_id, id)
);
CREATE UNIQUE INDEX uq_location_current_binding
    ON location_binding(location_id) WHERE ended_at IS NULL;

CREATE TABLE audio_asset (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    content_version_id INTEGER NOT NULL REFERENCES content_version(id),
    start_frame INTEGER,
    end_frame INTEGER,
    CHECK (
        (start_frame IS NULL AND end_frame IS NULL)
        OR (start_frame IS NOT NULL AND end_frame IS NOT NULL
            AND start_frame >= 0 AND end_frame > start_frame)
    )
);
```

补充约束：规范路径须由平台规则和授权范围校验，不能用全平台统一 lower() 替代；跨根别名与硬链接不由路径唯一索引解决。版本长度/总帧范围、有效副本、父项退休和当前绑定的关系在写事务内核查。未知 version_id 不证明内容身份。已知采样边界须小于等于实际总帧数，避免溢出。选择可读视图时要求实际依赖有效。

## 4. 初始索引及查询边界

| 查询 | 建议索引方向 |
| --- | --- |
| 发行结构导航 | release(group_id), disc(release_id,position_key), release_track(disc_id,position_key)；已知位置部分唯一 |
| 档案成员/反查 | archive_member(archive_id,original_file_id) 及反向查询索引 |
| 版本/资产/位置 | content_version(original_file_id), audio_asset(content_version_id), location_binding(original_file_id,version_id) 及当前路径唯一索引 |
| 归属及选源 | archive_release_link(release_id,状态), track_asset_link(track_id,语义,状态) 及资产反查 |
| 外部映射及证据 | 外部命名空间唯一键、实际对象 FK、依赖版本的反查 |
| 派生属性及刷新 | virtual_file_attr(view_id,output_key) 主键；源/目标及输出配置影响范围的必要反查 |

避免与主键、唯一键覆盖重复的索引；具体索引在最终 SQL 和真实查询计划中核定。优先按常用查询与外键反查需求建立，不提前引入独立搜索服务或全字段索引。FUSE 的高频 Read/Getattr 不走逐文件 SQL；挂载准备时批量获取有效属性及不可变依赖。

## 5. 事务及生命周期

1. 扫描与登记：授权范围观察，短事务提交文件/位置/版本；昂贵哈希与 PCM 在事务外执行，结果提交前核对实际依赖。只有完整适用范围扫描才更新缺失事实。
2. 元数据编辑：同一写事务保存人工修改与历史、更新影响范围的依赖标识或待核查标记；不修改当前挂载快照，不写原件。
3. 派生计算：读取一致候选版本及依赖，事务外计算精确属性，再在短写事务核对依赖后保存。发生竞争则重新核查受影响项；不可将不一致属性发布。
4. 挂载发布：固定一致候选快照及其引用；正常卸载后挂载该快照，成功才标记运行中版本。若有更新编辑，保留待刷新状态；失败不伪报新版本，恢复/重试遵循虚拟曲库 §9.4。不得跨系统卸载/挂载持有数据库事务。进程恢复时核实真实挂载状态。
5. 纠错/删除：事务内更新关联、保护历史及证据，重新核查影响范围；不级联销毁实际收藏或删除原件。对派生缓存可重建、管理资料不可误清理。

## 6. 迁移与恢复

采用版本化 SQL，建议单一 schema_migrations 记录版本与迁移校验值；不可将未完成迁移标记成功。迁移前验证数据库/管理图片一致性备份，升级期间暂停业务写入及必要的发布操作；能事务化的迁移在事务内执行，不能事务化的操作单独设计恢复策略。失败保留有效旧数据或明确恢复态；不默认支持任意版本降级。WAL 数据库不得只复制主 db 文件冒充一致备份；采用经过验证的一致性备份机制，具体工具、版本兼容与恢复测试另行设计。原始音乐不进入默认管理数据备份。依赖表增删及重建派生索引遵循 S01–S07。

## 7. 审阅门槛

- T01：确认候选表分组、核心外键、路径/当前位置/版本约束及未知范围表达。
- T02：确认关联证据、元数据字段及覆盖的具体物理模型；不提前冻结完整字段清单。
- T03：确认虚拟属性依赖标识、快照准备/发布协议及索引边界。
- T04：确认迁移、备份恢复和实际删除/历史规则。

T01–T04 均 DRAFT。以现有 A-017/A-019/A-023/A-024/A-026/A-027/A-028/A-030 场景审查，下一轮优先收口 T01，再按实际依赖细化；不新增独立测试平台。完整 SQL、字段类型、枚举、迁移脚本和产品实现未创建，SQL 示例未执行，MVP 暂停。

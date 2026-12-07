# SQLite 物理设计参考（DRAFT，暂停细化）

2026-12-04。依据 [DATA_DESIGN §5](DATA_DESIGN.md) 已批准的 S01–S07、[ADR 0003](decisions/0003-sqlite-and-derived-attributes.md)。Owner 同意有限收敛：本文仅保留有复用价值的物理设计候选，不是完整 Schema、首版范围、迁移脚本或开发授权。首版范围已确认，待 Owner 另行授权前继续暂停细化；历史完整草案保留于 PR #25 的 Git 历史。业务约束以原需求及已批准决策为准。

## 1. 候选表组（不冻结表数）

概念独立不等于必须独立建表。以下候选按实际业务闭环选择和设计；表名与拆分不是必须交付的清单。

| 领域 | 候选物理表达 | 权威约束 |
| --- | --- | --- |
| 发行资料 | artist、release_group、release、disc、release_track、recording、work；有序录音/作品/署名及发行关系 | S02；R-301/R-203 |
| 档案与音频 | archive、original_file、archive_member、content_version、audio_asset、audio_structure；扫描观察按需保存 | S03；R-101–R-105 |
| 存储 | storage_location、file_location；根绑定及位置绑定历史可独立建表或采用更简单的等效表达 | S03；D144–D163 |
| 关联及证据 | archive_release_link、track_asset_link；具体录音/作品关联、文件/PCM 验证及来源证据引用 | S04；R-201/R-302 |
| 外部资料 | source_namespace、source_instance、external_object、具体对象映射（外部身份组合键） | S01/S04；R-202 |
| 元数据 | 类型化核心字段、适用对象覆盖/来源选择、原始观测、共享图片及其关联；具体物理拆分按需要 | S05；R-203/R-204 |
| 收藏 | physical_copy、archive 的获取/持有事实及历史、collection_goal；交易/范围快照按需要细化 | S06；R-303/R-304 |
| 虚拟曲库 | virtual_view、输出配置、virtual_file_attr、mount_config；配置拆分按实际场景 | S07；R-401–R-408 |

物理候选关键点：release.group_id 可空；disc/release_track 各自明确父键，可靠规范位置按所属范围去重；content_version 与 original_file 关联；audio_asset 绑定实际版本与采样帧范围；外部对象使用 (namespace_id,object_kind,external_id) 唯一键。virtual_file_attr 候选键为 (view_id,output_key)，值包含目标与源身份、依赖标识、适用范围、精确 header_bytes/payload_bytes/virtual_size；原样透传、附属资料及其他格式按实际映射处理，不能套用 FLAC 帧公式。具体规则引用 S01–S07，不复制业务定义。

## 2. 关键 SQL 约束示例（仅参考，未执行）

以下保留原草案中有价值的组合外键、部分唯一索引、空值及采样范围约束。省略父表及其他字段；file_location/location_binding 的拆分只是可选表达，不作为确定表结构。应用层仍须核验路径语义、实际内容身份、证据有效性和跨行范围。长期 ID 分配遵循 S01；AUTOINCREMENT 本身不阻止显式插入已删除的 ID。SQL 示例不作为迁移脚本。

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

规范路径不能用全平台统一 lower() 处理；活动路径唯一不解决跨根别名、硬链接或来源归属。若采用其他物理结构，必须保持等效约束。历史与删除规则见 S01/S03/S04/S06。

## 3. 查询、事务与迁移参考

| 实际查询场景 | 候选索引方向 |
| --- | --- |
| 发行导航 | 父键、有效规范位置 |
| 档案、位置、资产反查 | 成员双向关联、内容版本、当前路径和绑定 |
| 归属及选源 | 目标/资产外键、关联语义和状态 |
| 外部资料及证据 | 外部组合身份键、实际关联外键及依赖版本 |
| 虚拟属性 | 视图/输出身份、实际源与目标/配置依赖反查 |

除正确性所需约束外，索引以真实查询及查询计划为依据，不重复主键覆盖的索引。事务及运行约束统一引用 [ADR 0003](decisions/0003-sqlite-and-derived-attributes.md)、[S07](DATA_DESIGN.md) 和 [虚拟曲库 §9.4](requirements/VIRTUAL_LIBRARY.md#94-快照缓存与附属资料)。物理设计时落实昂贵计算在事务外、结果提交前重核依赖、不跨系统挂载持有数据库事务；不重复规定发布语义。迁移采用已批准的版本化 SQL，候选 schema_migrations 记录版本与校验值；一致备份与恢复遵循 [管理与运维 §9.4](requirements/MANAGEMENT.md#94-备份恢复迁移及生命周期)。WAL 下不得只复制主数据库文件冒充一致性备份。具体迁移与恢复方案按授权、实际需要设计和验证。

### v0.2.0 N01.3 实施增量（026）

仅追加 `archive_creation`：以请求键为主键、档案 ID 外键及唯一约束，保存请求内容 SHA-256、确认时间与创建时凭据 JSON（档案、成员记录 ID、固定位置/身份/版本三元组）。JSON 是历史确认凭据，不替代活动成员关系或当前文件观察；不存私有绝对路径、不作为新关系来源。创建档案、成员及凭据在同一短事务，旧迁移保持不变；同键同内容返回旧凭据，不重放后来解除的关系；同键异内容拒绝。既有 24/25 备份兼容边界保留，恢复仅在隔离副本升级；新增测试验证凭据重启/恢复，旧迁移兼容测试仍使用当前迁移总数。生产升级及真实原件核验不属于本次代码授权。

### v0.2.0 N02 实施增量（027）

追加 `local_match_confirmation`：独立主键、唯一请求键、请求 SHA-256、档案归属关系外键、确认时间、历史凭据 JSON，按归属与 ID 分页索引。候选证据以固定成员/版本、登记观察、源标签摘要及目标发行字段/有序署名/完整有界碟轨结构生成 SHA-256；比较在一致读事务，确认在写事务重算。证据过期、来源冲突、跨发行版或同一归属既有不同固定来源拒绝；归属、明确所选轨的既有音频资产/关联和凭据同时提交或回滚。凭据记录确认时值、固定源和关系 ID，不代表活动关系或物理音频验证；同键重放不复活已解除关系，只读历史分页及详情可追溯。旧迁移不修改，备份升级及隔离恢复复用现有能力；生产升级仍需单独授权。

### v0.5.0 统一外部确认与身份（028–030 当前全新初始化）

本版不迁移旧库。028–030 的当前定义替换旧版四张 MusicBrainz 专用表：`external_confirmation` 保存来源、操作、全局唯一请求键、摘要、目标发行、许可、确认时间及收据；`external_identity` 保存来源/对象类型/外部 ID、真实内部外键、确认凭据及解除时间，活动精确身份按来源与类型唯一，发行活动绑定同一来源双向唯一。导入与绑定共用身份约束，绑定解除不删除收据或采用历史。字段历史统一 `external_request_key`，当前仅允许引用同发行的采用凭据；现有业务 API/界面消费者同步调整，不建兼容层。现有 MB 业务事务、缓存快照、幂等、恢复、字段管理值与投影代际继续复用；精确发行绑定保持发行级失效。Discogs 结构使用合成约束反例，正式确认写入仅允许 MusicBrainz CC0；Master 不等同 ReleaseGroup，不存伪造 Track 身份。实际 Discogs 联网及永久采用 HOLD。

以下三个小节保留 v0.2 历史说明，不代表当前 v0.5 Schema 或迁移支持。

### v0.2.0 N03 核心资料导入候选（028，历史）

追加 `musicbrainz_import`（唯一请求键及摘要、外部发行 MBID、内部发行 ID、确认时间、不可变凭据 JSON）、`musicbrainz_created_identity`（固定命名空间 musicbrainz、对象类型、外部 ID、有真实外键的内部身份、创建凭据）。后者仅记录经确认的新资料导入产生的可复用身份；不强制其他人工映射或整个业务模型一一对应。Artist、ReleaseGroup、Release、Track、Recording 分离；Medium 仅采用来源明确 position，非 MBID。来源类型化白名单、获取时间和 CC0-1.0 许可及实际投影保存在历史凭据；搜索分数/补充数据/封面不保存。多个厂牌目录号保留证据、不折叠，暂不支持字段及部分结构不猜测。

新发行导入使用现有实体与署名、录音关系事务原语，不按同名合并；只复用既有已导入同类型同 MBID 且名称未变化的身份，冲突拒绝，旧人工值不更新。来源快照摘要与明确请求键同事务验证，已有凭据允许无缓存离线重放；未确认不创建任何资料，新请求重复发行 MBID 拒绝。新导入不建立档案归属、实际持有、音频资产或固定源。临时查询缓存与管理事实分离；本增量仅 Store 核心，后续入口须使用服务端当前受控详情快照，不信任客户端自报来源值。旧迁移不变；隔离恢复与原件保护回归待 CI。

### v0.2.0 N03 字段明确采用候选（029）

追加 `musicbrainz_field_adoption`（唯一请求键、规范化请求摘要、内部发行外键、外部发行 MBID、确认时间及不可变凭据）。既有 `metadata_change.musicbrainz_request_key` 可空外键仅引用该凭据；不建立另一套生效值。预览限制已明确导入并绑定相同发行 MBID 的对象，按标题、日期、厂牌、目录号比较；包含源获取时间、白名单原始值、既有管理值、模式及两类历史修订，确认事务内重算令牌。只采用明确选择且可采用的字段；低精度、未知、多值歧义拒绝，清除状态须明确解除；未选及身份关系不变。事务内通过原类型化写入生成历史并附来源引用，凭据记录实际历史 ID；同键同内容离线重放、同键异内容拒绝，不改后来人工值。现有字段恢复和批次恢复保留来源引用，生效预览区分 musicbrainz/manual/raw_tag；已清除字段不输出活动来源。未绑定手工发行版的外部身份确认不在本增量；HTTP/UI 尚待接入。旧迁移不修改，备份恢复及全平台验收待 CI。

### v0.2.0 N03 既有发行版明确身份绑定候选（030）

追加 `musicbrainz_release_binding`：不可变审核凭据、内部发行 ID、外部发行 MBID、确认及解除时间、唯一请求键/摘要。仅本版的明确精确发行身份，活动关系在双方唯一且与已导入精确身份互斥；不规定长期一般映射一一对应，不合并实体。比较读取既有发行、署名、有界完整登记碟轨（50碟/100轨）及白名单外部详情，事务内重算审核令牌，包含发行字段历史和关联修订。绑定本身不采用字段、不创建碟轨/音频/档案关系；解除仅终止活动关联，已采用值及历史保留，同键重放不重新激活。四个标量字段采用复用029，令牌增加活动绑定ID以拒绝解除/重绑后的旧审核。只读历史按ID分页、证据独立读取。当前Store核心，后续明确HTTP/UI确认，旧迁移不变。

## 4. 后续按需设计（非连续评审门槛）

T01–T04 保留为检查事项，不再作为首版范围确定前依次开展的全量设计任务。

| 编号 | 随实际业务闭环核查 |
| --- | --- |
| T01 | 该闭环必需的表、字段、外键与数据约束 |
| T02 | 所需的关联证据、元数据覆盖及来源表示 |
| T03 | 实际派生属性、必要索引及发布协议 |
| T04 | 与本次变更有关的迁移、保护历史及恢复 |

首版范围以 [V01–V09](ROADMAP.md#首版建设范围-v01v09approved) 为准；等待 Owner 另行开发授权，再以实际业务闭环同步设计必要 Schema、模块、接口和验收。沿用既有 A 编号，不建立新验收体系，不预设全量字段、全部表、通用框架或额外实验。已批准的长期需求及数据不变量不变。本文收敛完成后停止进一步细化，MVP 继续暂停。

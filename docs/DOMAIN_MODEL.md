# 领域模型

状态：DRAFT。本文定义讨论用的业务概念，不代表已确定的数据库表、字段或 API。

## 1. 管理对象

| 对象 | 含义 |
| --- | --- |
| Artist | 艺术家、乐团及其他参与人员 |
| ReleaseGroup | 对同一专辑或作品发行集合的抽象归类，不直接代表某个发行版 |
| Release | 具体发行版本，包含国家、日期、厂牌、目录号、介质等可用证据 |
| Disc | 某个发行版中的碟片或其他介质单元 |
| ReleaseTrack | 某个发行版中的曲目位置与标题 |
| Recording | 抽象录音实体；录音关系不等于母带或数字文件完全相同 |
| AudioAsset | 实际音频资产；可表示完整文件或待确认的采样范围 |
| Archive | 原始音乐档案及相关 CUE、LOG、扫描图、校验记录等 |
| StorageLocation | 原始文件所在的存储位置及可用状态 |
| Artwork | 图片及其用途、来源和关联 |
| Metadata | 描述性信息及其来源、人工修正和投影规则 |
| CollectionEntry | 收藏事实或愿望，与具体发行版或档案关联 |
| VirtualFile | 由原件与元数据组合生成的展示对象，可重新构建 |

## 2. 候选关系

```mermaid
erDiagram
    RELEASE_GROUP ||--o{ RELEASE : includes
    RELEASE ||--o{ DISC : contains
    DISC ||--o{ RELEASE_TRACK : contains
    RECORDING o|--o{ RELEASE_TRACK : identifies
    RELEASE_TRACK }o--o{ AUDIO_ASSET : references
    ARCHIVE }o--o{ AUDIO_ASSET : includes
    STORAGE_LOCATION ||--o{ AUDIO_ASSET : locates
    RELEASE ||--o{ COLLECTION_ENTRY : relates
    RELEASE }o--o{ ARTWORK : uses
    AUDIO_ASSET ||--o{ VIRTUAL_FILE : projects
```

图中仅展示主要关系，基数尚待确认；例如同一资产的多份物理副本、合集的多重归类、整轨虚拟分轨等仍需进一步讨论。

## 3. 关键区别

- 一首曲目不等同于一个文件，整轨文件可能包含多个曲目。
- 相同录音、相同 PCM、相同文件及相同发行版是不同判断，不能互相替代。
- 拥有某发行版的实体唱片、拥有可播放音频、拥有该版完整且已校验的原抓是独立事实。
- 原始档案、编辑后的标签及虚拟文件不能互相覆盖。
- 外部服务标识符是来源关联，不应直接假定不同服务的实体可以一一对应。

## 4. 首轮需要确认的问题

1. 管理核心是具体发行版、原始档案，还是两者并列？
2. 如何认定发行版、专辑归类和不同母带之间的关系？
3. 如何定义完整原抓、数字收藏、实体收藏及待收藏状态？
4. 原件来源不明或无法匹配发行版时，如何登记并逐步补全？
5. 相同音频的多个副本及多个发行版关联如何管理？
6. 整轨、多碟和盒装如何表达？

本模块确认后再进入扫描、元数据和收藏流程细化。不在本阶段生成 SQL Schema。

# 技术架构

## 1. 技术决策

| 内容 | 选择 | 状态 |
| --- | --- | --- |
| 开发语言 | Go | APPROVED |
| 文件系统接口 | cgofuse | APPROVED |
| 原始音轨与标签、图片 | 独立保存，动态组合 | APPROVED |
| 数据库 | SQLite | DRAFT |
| 前端 | Web UI，候选 React + TypeScript + Vite | DRAFT |
| UI 组件 | 候选 shadcn/ui、Tailwind CSS | DRAFT |
| 部署 | 单 Go 服务，候选 embed 静态前端资源 | DRAFT |
| 仓库结构 | 单仓库、按职责组织 | DRAFT |

Go 与 cgofuse 决策依据见 [ADR 0001](decisions/0001-go-and-cgofuse.md)。

## 2. 候选逻辑架构（DRAFT）

```mermaid
flowchart TD
    UI["Web 管理界面"] --> API["Go 管理服务"]
    API --> DOMAIN["档案、发行版、元数据与收藏管理"]
    DOMAIN --> DB["候选 SQLite 与图片存储"]
    DOMAIN --> ARCHIVE["只读原始档案"]
    DB --> AUDIO["音频格式适配"]
    ARCHIVE --> AUDIO
    AUDIO --> VFS["只读分段读取引擎"]
    VFS --> MOUNT["cgofuse"]
    MOUNT --> CLIENT["现有播放器与文件管理器"]
```

优先采用单进程模块化结构，避免在需求未确认前引入微服务、额外消息队列或复杂缓存。

外部元数据来源须可扩展，不与核心领域模型绑定（R-010，见 [元数据管理需求](requirements/METADATA.md)）。候选实现为统一的来源适配边界，复用字段归一化、证据留存及冲突处理能力；具体接口、注册与扩展方式仍为 DRAFT，不预设动态插件机制或固定提供商列表。

## 3. 虚拟文件引擎（DRAFT）

- 使用有界的字节区间表示新文件，数据来源包括动态头部、独立图片和原始音频范围。
- 候选核心接口为 Go 标准库 `io.ReaderAt`，使用 64 位偏移量。
- 首先验证 FLAC：保留必要的结构元数据与原始音频帧，重建标签和图片块，验证合成结果合法。
- 已打开文件应保持一致的映射快照；元数据变更后的文件大小、目录及缓存行为需要专项验证。
- 原件或存储位置不可用时，应显式返回错误，不以错误音轨或无声数据替代。

整轨 FLAC 的 CUE 分轨不等同于任意字节切片，需要单独验证采样边界及容器合法性。

## 4. 平台兼容（DRAFT）

| 平台 | 候选运行依赖 |
| --- | --- |
| Linux | FUSE / libfuse |
| macOS | macFUSE 或经验证的 FUSE-T |
| Windows | WinFsp |

必须在真实环境中验证挂载、随机读取、缓存刷新、卸载和播放器兼容性。编译通过不等于挂载通过。具体驱动版本及构建矩阵尚未确定。

## 5. 数据与安全边界（DRAFT）

原始档案仅以只读方式访问。元数据、图片及业务关联应作为可备份的持久资产；虚拟文件为派生视图，不额外存储完整音频副本。

数据库 Schema、API、目录命名和缓存策略待业务需求及技术验证确认后再设计。不提前冻结实现细节。

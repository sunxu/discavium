# 项目当前状态

更新日期：2026-12-03

## 1. 当前阶段

M0：项目初始化与需求细化。项目基础文档作为讨论基线；尚未授权业务功能开发。

## 2. 已确认

- 项目名称：Discavium；仓库：[sunxu/discavium](https://github.com/sunxu/discavium)。
- Go + cgofuse。
- 原始音乐档案不可由管理操作修改；原始音轨与新增标签、图片独立保存，通过 FUSE 提供组合文件。
- 双核心、独立管理、按需关联（R-004）：发行版与原始音乐档案均可独立存在，详见 [领域模型](DOMAIN_MODEL.md)。
- 独立分支开发、PR 审核后合并 main。
- 简体中文解释与注释规范，英文标识符和 Conventional Commits，保持机器契约兼容。

## 3. 已建立的文档

- [开发规范](../AGENTS.md)
- [项目愿景](VISION.md)、[总体需求](REQUIREMENTS.md)、[领域模型](DOMAIN_MODEL.md)
- [技术架构](ARCHITECTURE.md)、[开发路线](ROADMAP.md)、[验收标准](ACCEPTANCE.md)
- [Go 与 cgofuse 技术决策](decisions/0001-go-and-cgofuse.md)

## 4. 未确认或未验证

- 领域模型的具体对象定义、关联基数、发行版匹配及收藏状态定义（双核心原则已确认）。
- 第一版功能范围、支持的音频格式和优先级。
- SQLite、Web UI、前端组件及部署细节。
- 三个平台的真实挂载、FLAC 合成及播放器兼容性尚未实测。
- 开源许可证待确认；当前尚无业务代码、CI 或可发布构建。

## 5. 唯一下一项需求任务

细化 [领域模型](DOMAIN_MODEL.md) 中的核心业务与管理对象：

双核心原则已确认。下一步优先讨论专辑（ReleaseGroup）、具体发行版（Release）、录音（Recording）、发行版音轨（ReleaseTrack）及音频资产（AudioAsset）的区别与关系，再细化原始档案、收藏事实和关联证据。明确相同音频关联多个发行版与完整原抓拥有状态的区别。

输出为经 Owner 确认的业务规则及需求状态更新。完成后进入原始档案管理需求讨论。

技术验证如需并行推进，应单独获得授权。不得擅自扩大范围。

## 6. 交接要求

新 Agent 首先阅读 [AGENTS.md](../AGENTS.md)、本文件和当前任务涉及的需求及决策记录。以远端 main 为基线；完成任务后更新本文件中的有效状态、验证结果及下一步，具体提交 SHA 由 PR 和 Git 历史留存。

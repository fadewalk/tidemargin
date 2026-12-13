# Changelog

## v0.6.0 — 2026-12-13

### Changed

- 项目更名为 **TideMargin**：GitHub 仓库、Go module、二进制、环境变量前缀（`TIDEMARGIN_*`）、默认数据库文件名同步更新。
- README 精简为产品入口；API、部署、安全、快速开始拆到独立文档。
- 新增 VitePress 文档站与中英文双语页面，准备 GitHub Pages 部署。
- 架构图改用 Archify 从源码生成，提供浅色/深色 SVG 和交互式 HTML。
- 前端品牌标记与登录页版本展示更新；`Version` 升级到 `0.6.0`。

### Fixed

- 清理旧品牌在文档、配置、指标示例和截图中的残留。
- 文档中 API 端点改为单一来源，避免 README 与架构文档漂移。

## v0.5.0 — 2026-12-13

### Added

- 本地账号：首次初始化管理员、bcrypt（cost 12）、密码策略、重置密码。
- LDAP / AD 登录：服务 bind + 用户 bind、首次登录自动落库、`TIDEMARGIN_LDAP_ADMIN_USERS` 管理员名单。
- 会话：HttpOnly Cookie、12 小时 / 记住 7 天、停用与重置密码撤销会话、过期清理。
- RBAC：`admin` / `editor` / `viewer`，权限点覆盖数据源、资源、设置、用户、评审、审计。
- 用户与权限页：账号管理、角色矩阵、审计日志。
- 审计事件：登录、初始化、用户变更、评审状态变更。
- 评审持久化：`reviews` 表、证据快照、影响评估、时间线。
- 评审 API：创建、编辑、删除草稿；提交、批准、拒绝、执行、撤回、重开。
- 评审前端：新建/编辑抽屉、资源多选、审批意见、状态动作。
- 写请求同源 Origin 校验；最后一个启用管理员保护。
- 登录页与深色品牌视觉；中文名头像取单字。

### Changed

- `Version` 升级到 `0.5.0`。
- 评审列表/详情/总览/报告改为 SQLite 优先，不再依赖 demo 评审。
- README、架构、数据模型、路线图更新到 v0.5。

### Security

- 密码只存 bcrypt hash；会话只存 token 的 SHA-256。
- LDAP bind 密码只从环境变量读取。
- 首次初始化仍需在受信网络完成；setup token 列入 v0.6。

## v0.4.0

- SQLite 管理台：数据源、资源目录、实例设置。
- Connector Registry：能力、Descriptor、configFields、scopes、健康检查。
- 配置化接入表单、动态 reload、多数据源。
- 深色 / 浅色主题与响应式布局。

## v0.3.0

- `capacity.yaml` 多源配置、证据链、失败降级。
- Prometheus / VictoriaMetrics 连接器与 30 天回填。

## v0.2.0

- 容量水位、余量、预测与评审形态验证。

## v0.1.0

- 初始原型。

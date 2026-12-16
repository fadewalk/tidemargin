# 路线图

## 原则

- 每个里程碑只验证一个假设，不堆功能。
- 先“能跑、能看懂”，再“能接、能审、能管”。
- 任何阶段都不做监控、CMDB、账单、自动扩缩容执行器。

## M0 · 形态验证（已完成）

**假设**：容量评审作为一个独立产品形态，比“又一个 dashboard”更有辨识度。

已交付：

- 单二进制 Go 服务 + 内嵌 React 前端。
- 总览、资源列表、资源详情、评审列表、评审详情、周报、数据源页面。
- 跨 5 个域（K8s / VM / Redis / MySQL / Ceph）的合成资源。
- 水位、余量天数、数据质量、可回收、what-if、证据链。
- 评审覆盖 draft / pending / approved / rejected / executed。

验证方式：找 3 个 SRE 看 10 分钟，问两个问题——“你看得懂吗？”“你会用它替代周报吗？”

## M1 · 可接入（v0.3，已完成）

**假设**：一个团队能用现有 Prometheus + 一份 binding，在 30 分钟内看到自己的容量评审，而不是只看合成数据。

已交付：

- Prometheus / VictoriaMetrics 只读连接器，30 天、1h 步长，按天聚合 P95/Max。
- `Connector` 契约、健康检查、超时、错误回退。
- `internal/live` 的 7 个 binding，覆盖 K8s namespace、K8s cluster、VM、Redis、MySQL、Ceph。
- `/api/sources` 数据源页：来源、覆盖资源、最近同步、健康状态。
- `/metrics`：TideMargin 自身的水位/余量/用量指标。
- 本地 Prometheus 30 天回填脚本 `deploy/prometheus/gen_seed.py`。
- 深浅双主题，`?theme=light` 可直接切换。
- `capacity.yaml` 配置驱动：多数据源、资源清单、window/step、阈值、安全余量、凭据环境变量。
- 多 Prometheus / VictoriaMetrics 源并行接入；查询失败时资源显式变为 `unknown`，不回退合成值。
- 配置校验与单测：未知字段、重复 id、未知 source、非法阈值、窗口/步长。

## M2 · 可管理（v0.4，已完成）

**假设**：用户不需要编辑 YAML，也能在页面完成“接数据源 → 建资源 → 看水位 → 调设置”的闭环。

已交付：

- **SQLite store**：`sources` / `resources` / `settings` 三张表，WAL、外键、启动迁移、空库 YAML 导入。
- **Connector Registry**：`metrics` / `inventory` / `ownership` 能力、Descriptor、configFields、scopes、健康检查、stable/planned 状态。
- **动态 Provider**：保存 source/resource 后 `Reload()`，不重启进程；删除 source 自动解绑资源。
- **数据源管理**：接入、编辑、停用、删除、测试连接；连接器目录；密钥只存环境变量名。
- **资源管理**：增删改查、分域筛选、指标绑定、阈值/安全余量/目标余量、归属与标签。
- **实例设置**：组织名、刷新间隔、默认主题、默认目标余量、数据保留；手动刷新缓存。
- **前端设计系统**：深浅主题、响应式侧栏、Drawer、Toast、ConfirmDialog、配置化表单。
- **管理 API**：connections / resource-specs / settings / admin reload；4xx 校验与 409 冲突。
- **测试**：store CRUD、registry health、managed provider reload、管理 API 集成。

## M3 · 可评审、可管理身份（已完成）

**假设**：评审工作流和“谁能批”是留存的关键，而不是图表。

已交付：

- **评审持久化**：`reviews` 表；标题、状态、发起人、审批人、截止日、摘要、动作、影响、资源、证据、时间线。
- **评审状态机**：draft → pending → approved / rejected → executed；支持撤回、重开；批准/拒绝需 `reviews:approve`。
- **评审前端**：新建/编辑抽屉、资源多选、影响评估、审批意见、删除、状态动作、时间线。
- **本地账号**：首次初始化管理员、bcrypt、密码策略、重置密码、停用/删除。
- **LDAP / AD**：环境变量配置、服务 bind + 用户 bind、首次登录自动落库、admin 名单。
- **RBAC**：`admin` / `editor` / `viewer`；权限点覆盖数据源、资源、设置、用户、评审、审计。
- **会话**：HttpOnly Cookie、12h / 7d、停用与重置密码撤销会话、过期清理。
- **用户与权限页**：账号管理、角色矩阵、审计日志。
- **审计**：登录、初始化、用户变更、评审状态变更。
- **安全边界**：写请求同源 Origin 校验；最后一个 admin 保护。
- **测试**：auth 生命周期、RBAC、LDAP 配置、评审状态机、API 集成、前端 build。

验收：

- 评审从创建到执行的完整链路可演示（已通过本地实测与自动化测试）。
- 3 个外部团队部署，至少 1 个团队连续用 4 周（待社区验证）。
- 有 5 个以上外部 issue 被处理（待社区验证）。

## M4 · 可运营（v0.9，进行中）

- [x] `resource_snapshots`：每日聚合、保留策略生效、趋势与预测使用历史数据。
- [x] `tasks`：每日快照任务、失败重试、任务状态与运行历史。
- [x] 周报导出 Markdown/HTML；报告页提供导出入口。
- [x] 周报定时生成、归档与 Webhook 推送（飞书 / Slack / 通用 JSON）。
- [x] 快照小时、周报小时、周报开关与 Webhook 配置在线修改。
- [x] 任务历史保留条数与自动清理策略（`taskHistoryLimit`，默认 500）。
- [ ] PostgreSQL store 适配。
- [ ] LDAP group → role 映射、审批组、OIDC / SSO。
- [x] 首次初始化令牌（`TIDEMARGIN_SETUP_TOKEN` 或启动日志随机令牌）与登录失败限流。
- [x] Helm chart、GHCR 多架构镜像、Docker / Compose 实机验证与一键 demo（`docker-compose.demo.yml`）。
- [ ] 3 个外部团队部署验证；把真实反馈转成 issue。

## M5 · 可扩展（可选）

- K8s / CMDB / 云监控 adapter：先做 3 个高价值源，不铺 100 个。
- Connector SDK：Go 静态注册保持默认，独立进程 + gRPC 作为可选扩展。
- 多租户。
- 容量预算与季度规划视图。
- 社区治理：CONTRIBUTING、good first issue、release cadence。

## 个人品牌配套

项目不是孤立存在的，配套内容按同一主线展开：

1. 《容量管理不是监控大盘：为什么预测是商品，评审才是产品》
2. 《水位、余量、证据：一个跨域容量模型的设计》
3. 《从 YAML 到管理台：一个容量系统的 v0.4 工程复盘》
4. 《为什么我没有直接用 DuckDB：SQLite 在运维管理台里的边界》
5. 《Prometheus 能预测，为什么企业还需要容量评审》
6. 《给容量系统加上身份：本地账号、LDAP 与 RBAC 的取舍》

每篇都指向 repo 的具体文件和可运行 demo，不做纯观点输出。

## 成功指标

| 指标 | 3 个月 | 6 个月 |
|---|---|---|
| GitHub stars | 50 | 150 |
| 外部部署（issue/邮件自报） | 3 | 10 |
| 真实 adapter 需求 | 2 | 5 |
| 周报被实际使用 | 1 个团队 | 3 个团队 |
| 维护时间 | < 4h/周 | < 6h/周 |

## 止损条件

出现任一情况，收缩范围，不硬撑平台：

- 两次公开发布 + 三篇文章后，没有外部团队部署。
- 维护时间连续 4 周超过 8h/周。
- 接入成本主要耗在每家 CMDB 定制，而非通用模型。
- 商业化产品推出轻量免费版且覆盖核心场景。

收缩方向：保留 `capacity` 算法库 + `tidemargin report` CLI，放弃 Web 平台，把方法论写成系列文章。**个人品牌不一定需要一个平台，但需要一个可验证的作品。**

## 非目标（全阶段）

- 通用监控/日志/告警。
- CMDB 主数据管理。
- 云账单/FinOps 计费。
- 自动扩缩容执行（HPA/KEDA/Karpenter 的替代品）。
- 大而全的“一体化运维平台”。

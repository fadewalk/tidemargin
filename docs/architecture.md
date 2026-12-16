# 架构与集成

![TideMargin 架构：React SPA、Go API、认证与 RBAC、任务运行器、周报归档与 Webhook、容量评审、SQLite、连接器注册表、Prometheus](/architecture-light.svg)

> 上图由 [Archify](https://github.com/tt-a1i/archify) 基于仓库源码生成；浅色/深色 SVG 在 `docs/public/`，也可以打开[交互式架构图](/architecture-explorer.html)。

## 当前实现

目标：从“一份 YAML 的容量 demo”走到“可管理、可接入、可持久化、可审批的容量管理台”，同时保留单二进制和失败可见这两条底线。

```text
cmd/tidemargin
  ├── internal/model        Resource / Review / Evidence / SourceConfig / ResourceSpec / Settings
  ├── internal/capacity     水位、余量、数据质量、可回收
  ├── internal/config       capacity.yaml 解析、默认值与校验（导入用）
  ├── internal/store        SQLite schema、CRUD、校验、SeedFromConfig
  ├── internal/connector    Connector 契约、Registry、Descriptor、健康检查、Prometheus adapter
  ├── internal/live         从 store 构建 Provider、binding、快照、reload 与失败降级
  ├── internal/demo         合成数据 Provider，兼作只读 fallback
  ├── internal/auth         bcrypt / 会话 / LDAP / RBAC / 用户管理 / 审计
  ├── internal/api          公开认证 API、只读 API、管理 API、评审工作流（net/http，无框架）
  └── web                   React + Vite + TS + ECharts
        └── dist            构建后通过 go:embed 打进二进制
```

特点：

- 单二进制，前端内嵌，刷新任意路由不 404。
- SQLite 是运行期事实源：数据源、资源目录、设置都落库；`capacity.yaml` 只在空库时导入一次。
- 一个 Provider 可同时接入多个 Prometheus / VictoriaMetrics 源，资源按 `sourceId` 绑定。
- 查询失败时资源变为 `unknown`，不伪造水位；只有 demo 模式才保留合成值并标注来源。
- `/api/health` 和 `/api/connections` 显示每个源的覆盖资源、同步时间和 `ok/degraded/error/disabled`。
- 认证默认开启：本地账号 + LDAP，Cookie 会话，RBAC 三角色；写请求校验同源 Origin。
- 深浅双主题；默认由设置决定，可被 `?theme=light|dark` 或顶栏按钮覆盖。

### 数据流

`capacity.yaml` 只在空库时导入 SQLite。运行期由 `live.Provider` 从 store 读取数据源与资源目录，按 binding 构建连接器并拉取指标；结果形成 `Dataset`，供总览、周报、资源详情和评审复用。管理台保存后调用 `Provider.Reload()`，无需重启进程。

关键点：**资源目录和指标是两条线**。Prometheus 只回答“用了多少”，总量、分配量、归属来自 SQLite 里的资源目录；两者通过 resource id 绑定。

### 存储

SQLite（`modernc.org/sqlite`，纯 Go，`CGO_ENABLED=0` 可构建）：

```text
sources(id, name, kind, url, username_env, password_env, timeout, options, enabled, created_at, updated_at)
resources(id, name, domain, type, org_*, owner, total, allocated, unit, tags, threshold_*,
          safety_margin, source_id, query, window, step, created_at, updated_at)
settings(key, value)
users(id, username, display_name, email, password_hash, role, source, enabled, last_login_at, ...)
sessions(token_hash, user_id, created_at, expires_at, last_seen_at, user_agent, ip)
reviews(id, title, status, owner, reviewer, created_at, due_date, summary, action,
        resource_ids, impact, evidence, timeline, updated_at)
resource_snapshots(resource_id, date, p95, max, used, total, allocated, water_level, level,
                   headroom_days, data_quality, recorded_at)
task_runs(id, kind, trigger, status, started_at, finished_at, duration_ms, resources, message)
report_archives(id, title, period, generated_at, summary, markdown, html,
                delivery_status, delivery_message)
audit_events(id, at, actor_id, actor_name, action, target, detail)
```

- `sources.options` 是连接器专属参数的 JSON map；稳定字段（URL、认证、超时）之外的新参数不需要加列。
- 密钥只存环境变量名（`username_env` / `password_env`），从不存明文；LDAP bind 密码只从环境变量读取。
- 密码只存 bcrypt hash；会话只存 token 的 SHA-256，不存明文 token。
- 删除 source 会把绑定资源的 `source_id` 和 `query` 清空，资源保留为 inventory-only。
- 评审的 `resource_ids` / `impact` / `evidence` / `timeline` 以 JSON 存在 `reviews` 行内；当前版本不单独建 event 表，保证删除/编辑评审时时间线一致性。
- 迁移在启动时执行；v0.4 旧库会自动补 `sources.options` 列，并创建认证与评审表。

为什么不是 DuckDB：TideMargin 的主库是配置和资源目录，属于高频小事务 CRUD；SQLite 的 WAL、单文件备份和纯 Go 驱动更贴合。DuckDB 适合批量列式分析，未来可以作为历史快照/报表的可选分析引擎，而不是管理台主库。切换 PostgreSQL 的边界留在 `internal/store`，API 与页面不直接依赖 SQLite。

### Connector Registry

`internal/connector/registry.go` 是静态注册表，不依赖插件运行时：

```go
type Descriptor struct {
    Kind         string
    Name         string
    Vendor       string
    Description  string
    Status       string // stable | beta | planned
    Capabilities []Capability
    ConfigFields []ConfigField
    Scopes       []Scope
    Docs         string
}

type Factory func(model.SourceConfig) (Connector, error)
```

- **能力声明**：`metrics` / `inventory` / `ownership`。一个连接器可以只提供其中一类事实。
- **配置 schema**：`ConfigField` 描述字段类型、必填、默认值、帮助文本；前端据此渲染接入表单。
- **Scope**：在接入前展示需要的只读权限，避免第一次查询才发现缺 token scope。
- **健康检查**：`Registry.Test` 构建临时 connector 调 `Health`，不污染运行中的 Provider 缓存。
- **稳定/规划分离**：`planned` 连接器在目录中可见、可解释，但 `Build` 会明确报错，不返回半成品。

为什么不学 Keep 做 Python 动态 import：TideMargin 是单 Go 二进制，静态注册换来更小的打包、审计和供应链面。Keep 的 `BaseProvider` 与 AlertDto / incident / webhook 耦合很深，直接搬会污染容量领域模型；我们只借 provider 元数据、schema、scope、health、registry 这些工程形式。

### API

HTTP API 按公开认证、容量读取、评审工作流、连接器管理、用户与审计分组。完整端点、权限和 curl 示例见 [API](./api.md)。

评审状态机：

```text
draft ──submit──> pending ──approve──> approved ──execute──> executed
  ▲                  │  │
  │                  │  └──reject──> rejected ──reopen──> draft
  └──────withdraw────┘
```

`/metrics` 让 TideMargin 自己也能被 Prometheus 抓取，便于监控“容量系统的容量”。

### 启动

```bash
# 默认：SQLite + 空库首次导入 capacity.example.yaml
./bin/tidemargin

# 指定数据库与地址
./bin/tidemargin -addr :8787 -db ./data/tidemargin.db

# 显式导入（仅空库）
./bin/tidemargin -addr :8787 -db ./tidemargin.db -config capacity.yaml

# 前端分离开发
go run ./cmd/tidemargin -addr :8787 -web ./web/dist
```

`-prometheus` / `-prometheus-user` / `-prometheus-password` 已 deprecated：运行期数据源改由管理台配置，凭据仍从环境变量读取。

### 构建

```bash
make build   # 先构建 web，再 go build（embed dist）
./bin/tidemargin
```

`web/dist` 保留一个占位 `index.html`，因此即使没构建前端，`go build ./...` 也能通过。

## 连接器契约

```go
type Connector interface {
    ID() string
    Kind() string
    Health(ctx context.Context) error
}

type MetricsConnector interface {
    Connector
    QueryRange(ctx context.Context, q RangeQuery) (RangeResult, error)
}

type InventoryConnector interface {
    Connector
    Discover(ctx context.Context) ([]model.ResourceSpec, error)
}
```

`InventoryConnector` 预留给 K8s/CMDB/云资源发现；当前 stable 连接器实现 `MetricsConnector`。

- 一个 binding 必须解析出一条序列；多序列直接报错，避免把多个 Pod/集群的比率相加。
- 查询窗口对齐到 step 边界；否则 Prometheus 的 range evaluation 会因 5 分钟 lookback 取不到整点样本。
- 结果按 UTC 天聚合 P95/Max，并记录 `samples / expected` 作为数据质量。
- 详见 [数据源与连接器](data-sources.md)。

## v0.7–v0.8 运营化

### 历史快照与保留（已落地）

水位不再只活在数据源的 30 天窗口里：

- `resource_snapshots`：每个资源每天一条 P95 / Max / 用量 / 水位 / 判定 / 数据质量，主键 `(resource_id, date)`。
- 采集器在成功查询后 upsert 当天及窗口内的日点；同一个事务按 `settings.retentionDays` 清理过期日期，重复刷新不会重复计数。
- 读取时把持久化快照与实时序列合并，再重算增速、预测和余量天数；资源详情页展示最近 8 条快照和完整保留范围。
- 数据源暂时不可用时，历史证据保留在 `series` 中，但当前水位保持 `unknown`，不会把旧值当作现状。
- `GET /api/resources/{id}/snapshots?days=` 提供逐日历史，供周报和外部审计复用。

![资源详情的历史快照与证据链](/screenshots/resource-detail.png)

### 任务运行与报表（v0.9 已落地）

容量系统有自己的运行面，而不是只靠页面请求触发计算：

- `task_runs` 记录每次任务的 `kind / trigger / status / started_at / finished_at / duration_ms / resources / message`。快照与周报、手动运行和定时调度写同一张表，不靠日志猜。
- `internal/tasks.Runner` 只依赖 `Provider.Refresh` 与任务存储两个窄接口；HTTP 的“立即运行”和调度器复用同一条执行链路。快照小时由 `settings.snapshotHour` 提供，保存后下一次 tick 生效。
- 快照调度器每分钟检查一次，服务器本地时间到 `snapshotHour` 后运行；当天已有成功记录则跳过，服务在时间点之后重启且当天没有成功记录会补跑一次；失败最多重试 3 次，2s/4s 退避。
- 周报由独立的 `reportScheduler` 负责，不与快照任务共用锁。每周一 `reportHour` 后检查本周是否已有成功记录；服务在周一之后启动会补跑一次。生成后先写 `report_archives`，再按配置推送 Webhook；推送失败不会丢失报告，任务会标记失败并重试。
- Webhook 支持飞书、Slack 和通用 JSON。数据库只存环境变量名（`reportWebhookEnv`），URL 从进程环境读取；未配置时只归档、不推送。
- 运行使用 `TryLock`，同一类任务并发触发返回 `409`，不会让两个任务同时写同一份数据。
- 周报按当前 ISO 周生成，`GET /api/report.md` / `.html` 输出当周内容；`GET /api/reports` 提供历史归档，`/api/reports/{id}/markdown|html` 下载归档原文。

![任务中心：调度状态、保留策略与运行历史](/screenshots/tasks.png)

![任务与报告设置：调度时间、周报开关与 Webhook 环境变量](/screenshots/settings-automation.png)

### 数据可信度（v0.10 已落地）

这一版不加页面，专门修“数字看起来对、其实不对”的地方：

- **未完整日**：当天桶的样本天然偏少。采集按桶内时间跨度小于 20 小时标记 `partial`，趋势拟合前剔除尾部 partial，至少保留两个完整日；只有 partial 可用时增速归零，不猜。
- **趋势分类**：`growthTrend` 分 rising / flat / falling，`HeadroomDays` 在持平/回落时停在 365 但不再对外宣称“余量 365 天”，周报、表格、导出统一显示“持平”“回落”。
- **覆盖率**：周报记录 `coverage` 与 `incomplete`。低于 70% 或全部失败时摘要前置警告，结论第一条要求先修数据源，避免数据源全挂时输出“0 个高风险”的假绿灯。
- **严格入参**：what-if 与所有写接口使用 `DisallowUnknownFields`，未知字段返回 400 而不是静默忽略。
- **有界审计**：`task_runs` 完成后按 `settings.taskHistoryLimit`（默认 500，50–5000）裁剪，保存设置时立即清理。
- **时区可见**：`/api/health` 返回 `timezone` / `timezoneOffsetMinutes` / `timezoneId`；镜像装 `tzdata` 并默认 `TZ=Asia/Shanghai`，容器里“02:00”不再默认是 UTC。

### 下一步

- PostgreSQL store，支撑多实例部署。
- LDAP group → role 映射、审批组、OIDC / SSO。
- 绑定模板库与评审包导出。

### 接入顺序

1. K8s API / kube-state-metrics：自动发现 namespace/cluster，读 requests/limits。
2. CMDB adapter：蓝鲸 CMDB、NetBox、CSV，补 group/project/env/module/owner。
3. 云监控：CloudWatch / Azure Monitor / GCP，按云资源池取指标。
4. MySQL / Redis / Ceph：优先复用 exporter，不重复造采集。
5. ITSM：评审通过后创建变更单，回写执行结果。

### 身份增强

- LDAP group → role 映射，替代手工维护 `TIDEMARGIN_LDAP_ADMIN_USERS`。
- 审批组：按项目/域指定审批人，而不是只有 admin 能批。
- OIDC / OAuth2 登录，适配企业 SSO。
- LDAP group → role 映射，减少手工维护管理员名单。

## 集成点

| 系统 | 方式 | 说明 |
|---|---|---|
| Prometheus / VictoriaMetrics | HTTP API | 只读，按 binding 取数 |
| CMDB（蓝鲸 / NetBox / 自研） | adapter | 同步 resource → org/owner 映射 |
| K8s | API / kube-state-metrics | 发现 namespace、requests、limits |
| 飞书 / Slack | webhook | 周报、待审批提醒 |
| ITSM / Jira | webhook / API | 评审通过后创建变更单 |
| Grafana | 链接 | 详情页跳原始 dashboard，不重复造图 |

## 安全

- **只读优先**：不写任何被监控系统；评审执行不直接调用扩容 API。
- **不存凭据**：连接器只保存环境变量名；LDAP bind 密码只从环境变量读；Secret 由部署环境注入。
- **最小权限**：Prometheus 只读账号；K8s 只读 ClusterRole；LDAP 只读查询账号。
- **会话安全**：bcrypt cost 12；HttpOnly + SameSite=Lax Cookie；HTTPS 下自动 `Secure`；停用账号/重置密码撤销全部会话；写请求校验 Origin。
- **权限边界**：`view` / `sources:manage` / `resources:manage` / `settings:manage` / `users:manage` / `reviews:write` / `reviews:approve` / `audit:read`。
- **首次初始化**：`/api/auth/setup` 仅在用户表为空时可用，且要求一次性初始化令牌（`TIDEMARGIN_SETUP_TOKEN` 或启动日志随机令牌，缺失/错误返回 `403 setup_token_invalid`）；初始化完成后入口自动关闭。
- **登录限流**：同一账号 + 连接来源 IP 5 分钟内失败 5 次返回 `429` 与 `Retry-After`；不信任 `X-Forwarded-For`，计数存内存并在成功登录后清零该账号。
- **审计**：登录、用户变更、评审状态变更写入 `audit_events`；审计表 append-only，当前没有删除接口。
- **评审时间线**：状态变更通过 API 状态机追加；草稿编辑也会追加“更新评审草稿”，不会静默改写历史。
- **多租户**：当前不做，避免过早复杂化。
- **CORS**：默认不放开 `*`；需要跨域时显式配置来源。

## 技术选型理由

- **Go 标准库**：路由用 Go 1.22 的 `GET /path/{id}` 模式，不需要框架。
- **单二进制 + embed**：容量系统的部署环境通常保守，少一个依赖少一个故障点。
- **SQLite 起步**：单机可跑，后续换 Postgres 只换 Store 实现。
- **静态 Connector Registry**：编译期注册，部署简单，供应链可控；不适合做第三方插件市场，但适合 3～10 个高价值连接器。
- **React + ECharts**：评审文档需要好的排版和图表；ECharts 对中文和时间序列更友好。
- **CSS 变量 + 语义类**：深浅主题只换变量，不引入 Tailwind 的构建复杂度。

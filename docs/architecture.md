# 架构与集成

## 当前版本（v0.5）

目标：从“一份 YAML 的容量 demo”走到“可管理、可接入、可持久化、可审批的容量管理台”，同时保留单二进制和失败可见这两条底线。

```text
cmd/waterline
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

```text
capacity.yaml ──import（仅空库）──┐
                                  ▼
                             SQLite store
                           （sources / resources / settings / users / sessions / reviews / audit）
                                  │
                                  ├──> live.Provider ──> Dataset ──> API / SPA
                                  │         │
                                  │         ├── Connector Registry
                                  │         │     ├── prometheus (stable)
                                  │         │     ├── victoriametrics (stable)
                                  │         │     └── kubernetes / cmdb / cloud / exporter (planned)
                                  │         └── Evidence ──> Overview / Report / Review
                                  │
                                  ├──<── 管理 API：source / resource / settings / users CRUD
                                  ├──<── 评审 API：draft → pending → approved / rejected → executed
                                  └──<── auth.Service：登录、会话、RBAC、审计
```

关键点：**资源目录和指标是两条线**。Prometheus 只回答“用了多少”，总量、分配量、归属来自 SQLite 里的资源目录；两者通过 resource id 绑定。管理台保存后调用 `Provider.Reload()`，无需重启进程。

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
audit_events(id, at, actor_id, actor_name, action, target, detail)
```

- `sources.options` 是连接器专属参数的 JSON map；稳定字段（URL、认证、超时）之外的新参数不需要加列。
- 密钥只存环境变量名（`username_env` / `password_env`），从不存明文；LDAP bind 密码只从环境变量读取。
- 密码只存 bcrypt hash；会话只存 token 的 SHA-256，不存明文 token。
- 删除 source 会把绑定资源的 `source_id` 和 `query` 清空，资源保留为 inventory-only。
- 评审的 `resource_ids` / `impact` / `evidence` / `timeline` 以 JSON 存在 `reviews` 行内；当前版本不单独建 event 表，保证删除/编辑评审时时间线一致性。
- 迁移在启动时执行；v0.4 旧库会自动补 `sources.options` 列，并创建 v0.5 新表。

为什么不是 DuckDB：Waterline 的主库是配置和资源目录，属于高频小事务 CRUD；SQLite 的 WAL、单文件备份和纯 Go 驱动更贴合。DuckDB 适合批量列式分析，未来可以作为历史快照/报表的可选分析引擎，而不是管理台主库。切换 PostgreSQL 的边界留在 `internal/store`，API 与页面不直接依赖 SQLite。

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

为什么不学 Keep 做 Python 动态 import：Waterline 是单 Go 二进制，静态注册换来更小的打包、审计和供应链面。Keep 的 `BaseProvider` 与 AlertDto / incident / webhook 耦合很深，直接搬会污染容量领域模型；我们只借 provider 元数据、schema、scope、health、registry 这些工程形式。

### API

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/health` | 健康检查，返回 mode / storage / managed / sources / version |
| GET | `/api/auth/status` | 初始化状态、登录状态、LDAP 是否启用 |
| POST | `/api/auth/setup` | 首次创建管理员（仅用户表为空） |
| POST | `/api/auth/login` | 本地或 LDAP 登录，写入 HttpOnly Cookie |
| POST | `/api/auth/logout` | 注销并删除会话 |
| GET | `/api/auth/me` | 当前用户与权限点 |
| GET | `/api/overview` | KPI、热力图、高风险、待决策、可回收 |
| GET | `/api/resources?domain=&level=&q=` | 资源列表 |
| GET | `/api/resources/{id}` | 资源详情（series / forecast / evidence） |
| GET | `/api/reviews?status=` | 评审列表（SQLite 持久化） |
| GET | `/api/reviews/{id}` | 评审详情，含资源、证据、时间线 |
| POST | `/api/reviews` | 创建评审草稿 |
| PUT/DELETE | `/api/reviews/{id}` | 编辑/删除草稿 |
| POST | `/api/reviews/{id}/transition` | 提交、批准、拒绝、执行、撤回、重开 |
| GET | `/api/report` | 周报 |
| GET | `/api/sources` | 运行期数据源、覆盖资源、最近同步、健康状态 |
| GET | `/api/connectors` | 连接器目录、能力、配置 schema、scope |
| GET/POST | `/api/connections` | 数据源列表 / 接入 |
| GET/PUT/DELETE | `/api/connections/{id}` | 数据源详情 / 更新 / 删除 |
| POST | `/api/connections/test` | 使用未保存配置测试连接 |
| POST | `/api/connections/{id}/test` | 测试已保存连接 |
| GET/POST | `/api/resource-specs` | 资源目录列表 / 新建 |
| GET/PUT/DELETE | `/api/resource-specs/{id}` | 资源目录详情 / 更新 / 删除 |
| GET/PUT | `/api/settings` | 实例设置 |
| POST | `/api/admin/reload` | 手动重建 Provider 缓存 |
| POST | `/api/what-if` | 扩容/增长沙盘 |
| GET/POST | `/api/users` | 用户列表 / 创建 |
| PUT/DELETE | `/api/users/{id}` | 更新 / 删除用户 |
| POST | `/api/users/{id}/password` | 重置本地密码 |
| GET | `/api/audit?limit=` | 审计日志 |
| GET | `/metrics` | Waterline 自身指标（资源水位/余量/用量） |

`/metrics` 让 Waterline 自己也能被 Prometheus 抓取，便于监控“容量系统的容量”。

### 启动

```bash
# 默认：SQLite + 空库首次导入 capacity.example.yaml
./bin/waterline

# 指定数据库与地址
./bin/waterline -addr :8787 -db ./data/waterline.db

# 显式导入（仅空库）
./bin/waterline -addr :8787 -db ./waterline.db -config capacity.yaml

# 前端分离开发
go run ./cmd/waterline -addr :8787 -web ./web/dist
```

`-prometheus` / `-prometheus-user` / `-prometheus-password` 已 deprecated：运行期数据源改由管理台配置，凭据仍从环境变量读取。

### 构建

```bash
make build   # 先构建 web，再 go build（embed dist）
./bin/waterline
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

## v0.6 方向

### 历史快照与保留

评审已经持久化。下一步是让水位也有历史：

- `resource_snapshots`：按日水位、证据、数据质量，支撑趋势与保留策略。
- `tasks`：每日 02:00 聚合前一天数据；幂等键 `(resource_id, date)` + upsert。
- `settings.retentionDays` 真正驱动清理任务，而不是只保存值。
- 周报：周一 08:00 生成，输出 Markdown/HTML，推送飞书/Slack。

### 接入顺序

1. K8s API / kube-state-metrics：自动发现 namespace/cluster，读 requests/limits。
2. CMDB adapter：蓝鲸 CMDB、NetBox、CSV，补 group/project/env/module/owner。
3. 云监控：CloudWatch / Azure Monitor / GCP，按云资源池取指标。
4. MySQL / Redis / Ceph：优先复用 exporter，不重复造采集。
5. ITSM：评审通过后创建变更单，回写执行结果。

### 身份增强

- LDAP group → role 映射，替代手工维护 `WATERLINE_LDAP_ADMIN_USERS`。
- 审批组：按项目/域指定审批人，而不是只有 admin 能批。
- OIDC / OAuth2 登录，适配企业 SSO。
- 首次初始化 token 或仅 loopback 限制，降低抢注风险。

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
- **首次初始化**：`/api/auth/setup` 仅在用户表为空时可用；生产部署应先在本机完成初始化，或加反向代理访问控制。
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

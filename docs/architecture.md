# 架构与集成

## 当前版本（v0.3）

目标：验证“容量评审”形态，同时证明它可以接真实指标，而不是只跑合成数据。

```text
cmd/waterline
  ├── internal/model        Resource / Review / Evidence / DataSource / Dataset
  ├── internal/capacity     水位、余量、数据质量、可回收
  ├── internal/config       capacity.yaml 解析、默认值与校验
  ├── internal/connector    Connector 契约 + Prometheus/VictoriaMetrics adapter
  ├── internal/live         多数据源 Provider、binding、快照与失败降级
  ├── internal/demo         合成数据 Provider，兼作 fallback
  ├── internal/api          HTTP API（net/http，无框架）
  └── web                   React + Vite + TS + ECharts
        └── dist            构建后通过 go:embed 打进二进制
```

特点：

- 单二进制，前端内嵌，刷新任意路由不 404。
- `capacity.yaml` 声明资源、总量、阈值、归属、数据源和查询；新增资源不改 Go 代码。
- 一个 Provider 可同时接入多个 Prometheus / VictoriaMetrics 源，资源按 `source` 绑定。
- 配置模式查询失败时资源变为 `unknown`，不伪造水位；demo 模式才保留合成值并标注 `sourceId=demo`。
- `/api/health` 和 `/api/sources` 显示每个源的覆盖资源、同步时间和 `ok/degraded/error`。
- 只读 API；demo 阶段无鉴权。
- 深浅双主题；默认深色，可用 `?theme=light` 或顶栏按钮切换。

### 数据流

```text
capacity.yaml ──resources──┐
                            ├──> live.Provider ──> Dataset ──> capacity.Evaluate
Prometheus / VictoriaMetrics ─┘         │                         │
  (one or more sources)                 │                         ├──> Overview
                                        └── Evidence ─────────────┴──> Report / Review
```

关键点：**资源目录和指标是两条线**。Prometheus 只回答“用了多少”，总量、分配量、归属来自资源目录；两者通过 resource id 绑定。

### API

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/health` | 健康检查，返回 mode / sources / version |
| GET | `/api/overview` | KPI、热力图、高风险、待决策、可回收 |
| GET | `/api/resources?domain=&level=&q=` | 资源列表 |
| GET | `/api/resources/{id}` | 资源详情（series / forecast / evidence） |
| GET | `/api/reviews?status=` | 评审列表 |
| GET | `/api/reviews/{id}` | 评审详情 |
| GET | `/api/report` | 周报 |
| GET | `/api/sources` | 数据源、覆盖资源、最近同步、健康状态 |
| GET | `/metrics` | Waterline 自身指标（资源水位/余量/用量） |
| POST | `/api/what-if` | 扩容/增长沙盘 |

`/metrics` 让 Waterline 自己也能被 Prometheus 抓取，便于监控“容量系统的容量”。

### 启动

```bash
# 配置模式（推荐）：资源、数据源、查询都来自 YAML
./bin/waterline -addr :8787 -config capacity.yaml -refresh 30s

# 演示模式：合成资源目录 + 单个 Prometheus overlay
./bin/waterline -addr :8787 -prometheus http://127.0.0.1:9090

# 演示模式可选 Basic Auth
./bin/waterline -prometheus https://prom.example.com \
  -prometheus-user readonly \
  -prometheus-password "$PROM_PASSWORD"
```

配置模式不会回退到合成数据：YAML 写错、环境变量缺失或查询失败都会显式报错/标红。
演示模式才会在 Prometheus 健康检查失败时回退到 demo 数据，方便先看界面。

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
    QueryRange(ctx context.Context, q RangeQuery) (RangeResult, error)
}
```

- 一个 binding 必须解析出一条序列；多序列直接报错，避免把多个 Pod/集群的比率相加。
- 查询窗口对齐到 step 边界；否则 Prometheus 的 range evaluation 会因 5 分钟 lookback 取不到整点样本。
- 结果按 UTC 天聚合 P95/Max，并记录 `samples / expected` 作为数据质量。
- 详见 [数据源与连接器](data-sources.md)。

## v0.4（下一步）

### 配置驱动（v0.3 已完成）

`capacity.yaml` 已替代硬编码 binding：

- `sources`：数据源 id、name、kind、URL、超时、认证环境变量名。
- `resources`：总量、分配量、归属、阈值、安全余量，以及可选的 `source + query + window + step`。
- 只有清单、没有 `source` 的资源是合法的 inventory-only 资源，水位为 `unknown`。
- 配置加载使用 `KnownFields(true)`，拼错字段会直接失败，不会静默落默认值。

### 存储

SQLite 起步，表：

- `resources`
- `resource_snapshots`（resource_id, date, metric, p95, p99, max, level, headroom_days, quality）
- `evidence`（snapshot_id, query, window, step, samples, expected）
- `reviews`
- `review_events`（append-only）

### 任务

- 每日 02:00 聚合前一天数据（cron 或内置 scheduler）。
- 幂等：`(resource_id, date, metric)` 唯一键 + upsert。
- 失败重试 3 次，保留任务状态表。
- 周报：周一 08:00 生成，输出 Markdown/HTML，推送飞书/Slack。

### 接入顺序

1. K8s API / kube-state-metrics：自动发现 namespace/cluster，读 requests/limits。
2. CMDB adapter：蓝鲸 CMDB、NetBox、CSV，补 group/project/env/module/owner。
3. 云监控：CloudWatch / Azure Monitor / GCP，按云资源池取指标。
4. MySQL / Redis / Ceph：优先复用 exporter，不重复造采集。
5. ITSM：评审通过后创建变更单，回写执行结果。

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

- **只读优先**：不写任何被监控系统。
- **不存凭据**：连接器用环境变量、CLI 参数或 Secret，不写入仓库。
- **最小权限**：Prometheus 只读账号；K8s 只读 ClusterRole。
- **审计**：Review 状态变更 append-only。
- **多租户**：v0.4 之前不做，避免过早复杂化。
- **CORS**：默认不放开 `*`；需要跨域时显式配置来源。

## 技术选型理由

- **Go 标准库**：路由用 Go 1.22 的 `GET /path/{id}` 模式，不需要框架。
- **单二进制 + embed**：容量系统的部署环境通常保守，少一个依赖少一个故障点。
- **SQLite 起步**：单机可跑，后续换 Postgres 只换 Store 实现。
- **React + ECharts**：评审文档需要好的排版和图表；ECharts 对中文和时间序列更友好。
- **CSS 变量 + 语义类**：深浅主题只换变量，不引入 Tailwind 的构建复杂度。

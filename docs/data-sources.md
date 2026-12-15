# 数据源与连接器

## 先划边界：指标源只回答“用了多少”

容量评审需要三类事实，它们通常不在一个系统里：

| 事实 | 回答的问题 | 典型来源 |
|---|---|---|
| 指标 | 实际用了多少、峰值多少、涨得多快 | Prometheus、VictoriaMetrics、云监控、exporter |
| 资源目录 | 总量多少、分配多少、属于哪个集群/池 | SQLite、K8s API、CMDB、云资源 API |
| 归属 | 谁负责、哪个项目/环境/模块 | SQLite、CMDB、K8s labels、服务目录 |

TideMargin 不要求一个数据源同时提供三类事实。连接器只负责把外部事实归一化成 `Resource / Point / Evidence`，水位、余量、评审由模型层计算。

这也是它和“再接一个 Grafana 数据源”的区别：Grafana 数据源产出图，TideMargin 连接器产出**可引用的证据**。

## 当前契约

连接器拆成三个层次，避免让只提供指标的 adapter 被迫实现库存发现：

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

type RangeQuery struct {
    Query string
    Start time.Time
    End   time.Time
    Step  time.Duration
}

type RangeResult struct {
    Points     []model.Point // 已按天聚合的 P95 / Max
    Samples    int           // 实际样本数
    Expected   int           // 期望样本数
    ComputedAt time.Time
}
```

约束：

- **一个 binding 只解析出一条序列。** 聚合写在 PromQL 里（`sum` / `avg` / `max by (...)`），连接器不替用户猜。
- **只读。** 不写被监控系统，不触发扩容，不修改 CMDB。
- **凭据不进仓库。** 数据库只保存环境变量名；Secret 由部署环境注入。
- **失败可见。** 查询失败会把资源标为 `unknown`，数据源标为 `degraded/error`；只有 demo 模式才回退到合成数据并在页面标注。
- **能力可组合。** `metrics` / `inventory` / `ownership` 是三种能力；K8s/CMDB 这类源可以只提供后两种。

### 为什么不把多条序列相加

把多个 Pod 的 CPU ratio 相加，会得到 300%、500% 这种“看起来像水位、实际没有物理意义”的数字。把多个集群的磁盘使用率相加同样错误。容量结论必须可解释，所以连接器宁可报错，也不做隐式聚合。

## Connector Registry

`internal/connector/registry.go` 用静态注册表把连接器元数据暴露给管理台：

```go
type Descriptor struct {
    Kind         string        // prometheus / victoriametrics / kubernetes / http-inventory ...
    Name         string
    Vendor       string
    Description  string
    Status       string        // stable | beta | planned
    Capabilities []Capability  // metrics | inventory | ownership
    ConfigFields []ConfigField // 前端据此渲染配置表单
    Scopes       []Scope       // 接入前展示只读权限
    Docs         string
}

type Factory func(model.SourceConfig) (Connector, error)
```

管理台接入流程：

1. `GET /api/connectors` 拉取目录与字段 schema。
2. 用户选择 stable 或 beta 连接器，前端按 `configFields` 渲染表单（text/url/password/select/toggle），按 `group` 分段。
3. `POST /api/connections/test` 构建临时 connector 并 `Health`，返回逐步检查结果。
4. 保存后写入 SQLite，`Provider.Reload()` 重建运行期 catalog。
5. `GET /api/connections` 返回源状态、覆盖资源、最近同步和备注。

为什么不做 Python 动态 import：TideMargin 是单 Go 二进制，静态注册换来更小的打包、审计和供应链面。Keep 的 `BaseProvider` 与 AlertDto / incident / webhook 耦合很深，直接搬会污染容量领域模型；我们只借 provider 元数据、schema、scope、health、registry 这些工程形式。

## Prometheus / VictoriaMetrics

两者都暴露 `/api/v1/query_range`，因此一个 adapter 覆盖：

```text
GET /api/v1/query_range?query=...&start=...&end=...&step=1h
```

当前实现：

- 每个资源可在资源表单中声明 `window` 和 `step`，缺省 30 天 / 1 小时。
- 按 UTC 天分桶，计算每日 P95 和 Max。
- `samples / expected` 作为数据质量；缺失样本不写成 0。
- 一个 Provider 可配置多个 Prometheus / VictoriaMetrics source，资源通过 `sourceId` 选择。
- Basic Auth 可选，凭据只从环境变量读取；超时默认 12 秒。
- 连接器专属参数保存在 `options` JSON 中，新增字段不需要改表。

### 一个真实的坑：窗口必须对齐 step

Prometheus 的 range query 在 `start + n*step` 处求值，并带 5 分钟 lookback。如果 `start=16:32`、`step=1h`，而样本落在整点 `17:00`，每次求值都离样本约 30 分钟，整段查询会返回空。

所以连接器会把 `start` 向下、`end` 向下对齐到 step 边界，并在测试里固定这个行为。这不是 Prometheus 的 bug，而是调用方必须遵守的求值语义。

## Kubernetes：只做资源发现，不伪装成指标

`kubernetes` 连接器实现 `InventoryConnector`，它回答“有哪些命名空间、各自被允许用多少”，不回答“现在用了多少”。这个边界是有意的：metrics-server 只有瞬时值，没有 30 天历史，用它算 P95 会得到一个看似精确、实际无法复核的数字。

配置项：

| 字段 | 说明 |
|---|---|
| `url` | API Server 地址；集群内可留空，默认 `https://kubernetes.default.svc` |
| `passwordEnv` | 持有 Bearer Token 的环境变量名；留空则读取 ServiceAccount token |
| `cluster` | 集群标识，参与资源 ID（`<cluster>-<namespace>`）与归属回退 |
| `insecure` | 跳过 TLS 校验，仅实验环境 |
| `timeout` | 单次请求超时，默认 10s |

读取范围只有两个：`namespaces:list` 与 `resourcequotas:list`。`Health` 打 `/version`，能同时证明网络可达与 Token 被接受。

容量天花板的取法：

1. 优先找名为 `tidemargin-capacity` 且带 `requests.cpu` 的配额；
2. 否则取第一个带 `requests.cpu` 的配额；
3. 再否则用 `requests.memory` / `limits.memory` 兜底，按 GiB 换算后仍标 GB（容量计算只用比值）；
4. 完全没有配额时 `total=0` 并打 `no-quota`，**不编造总量**；
5. 单个命名空间配额读取失败打 `quota-unreadable`；**全部失败时整体报错**，避免把 403 变成“所有命名空间都没配额”的假数据。

归属与域的回退顺序：`tidemargin.io/owner` 标签 → 同名注解 → `owner` 标签 → `team` 标签 → “未标注”；`tidemargin.io/{group,project,env,module}` 决定 `org`，缺失时回退到集群标识与命名空间名。系统命名空间（`kube-system` 等）会被打上 `system` 标签，导入时默认不勾选。

导入流程：

![从 Kubernetes 发现命名空间：多选、配额来源与无配额标记](/screenshots/discovery.png)

```text
GET  /api/connections/{id}/discover   → 候选规格 + 已有的本地 ID / 外部身份
POST /api/connections/{id}/import     → 服务端重新 Discover，按 externalId 对账后写入
```

导入后的资源保留 `origin:<连接ID>` 标签，但 `sourceId` 为空：它出现在资源水位里，数据质量显示“未接入指标”，水位为 `unknown`，直到有人给它绑定 PromQL。这一步不能省，否则容量页会出现“有总量、没使用率、却看起来像有水位”的资源。

## 通用清单 / CMDB：映射而不是适配

`http-inventory` 连接器面向所有“能返回 JSON 列表”的 CMDB 与资产系统。它不包含任何厂商代码：列表地址、分页方式、ID 与容量字段、归属字段都由操作者声明。蓝鲸、NetBox、自研平台只是同一套映射的不同配置。

关键约定：

- **`externalId` 是身份。** 上游改名不改身份，重复发现只会更新同一行；本地 ID 被异主资源占用时拒绝覆盖并报告冲突。
- **已分配不是已使用。** CMDB 的 `allocated` 只用于展示，水位仍来自指标绑定。
- **明确不做厂商插件。** 特殊签名、非 JSON 协议、嵌套展开留待真实需求出现。

完整字段说明、对账矩阵与运维规范见 [CMDB 与资产清单接入](/cmdb-integration)。

## 多源路线

| 数据源 | 提供 | 协议/方式 | 状态 |
|---|---|---|---|
| SQLite 资源目录 | 资源、归属、阈值、查询绑定 | 内置 | 已接入 |
| Prometheus / VictoriaMetrics | 指标 | `/api/v1/query_range` | 已接入 |
| Kubernetes API | 资源目录（命名空间 + 配额） | `/api/v1`，只读 | 已接入（发现） |
| kube-state-metrics | 指标 | PromQL | 规划 |
| CMDB / 资产清单（任意 REST/JSON） | 资源目录 + 归属 + 负责人 | 声明式字段映射 | 已接入（beta） |
| 云监控（CloudWatch / Azure Monitor / GCP） | 指标 | 各家 API | 规划 |
| MySQL / Redis / Ceph exporter | 指标 | Prometheus 协议 | 规划；优先复用现有 exporter |
| 存储管理 API | 池容量、配额 | 厂商 API | 规划 |
| ITSM / 变更系统 | 评审执行结果 | Webhook / API | 规划 |

原则：**能通过 Prometheus 协议接的，就不再写一套私有采集。** 只有资源目录和归属这类 Prometheus 不擅长的事实，才单独做 adapter。

## 与 Gengfu / KeepHQ 的异同

Gengfu 是 KeepHQ 的二开，二者共享一套很成熟的连接器范式。把两者放在一起看，容易误以为“都是接数据源”，但对象和时序完全不同。

### 对象不同

| | Gengfu / Keep | TideMargin |
|---|---|---|
| 核心对象 | 告警/事件（Alert） | 资源/水位（Resource / Review） |
| 数据形态 | 离散事件流 | 周期数值快照 |
| 触发方式 | 推送 webhook 或定时拉取 | 定时查询时间窗 |
| 归一化目标 | `AlertDto` | `Resource + Point + Evidence` |
| 去重 | fingerprint + 部分/完全去重 | 按 `(resource, date)` 幂等 upsert（规划） |
| 富化 | mapping rule 补业务属性 | SQLite/CMDB/labels 补归属，证据随结论走 |
| 工作流 | incident、指派、协作 | 容量评审、审批、执行、复核 |
| 失败模式 | 漏告警、重复告警、风暴 | 缺样本、口径错误、预测失真 |

Keep 的 `BaseProvider` 定义了 `validate_config`、`validate_scopes`、`_query`、`_format_alert`、`_get_alerts`、`setup_webhook`、`pull_topology`，并用 `PROVIDER_CATEGORY`、`PROVIDER_TAGS`、`FINGERPRINT_FIELDS`、`PROVIDER_SCOPES` 描述 provider。它把 100 多个外部系统统一成告警，这是事件接入的正确答案。

TideMargin 的 `Connector` 更窄：只做 `Health` 和 `QueryRange` 两件事。它不需要 webhook、fingerprint、incident，因为容量评审处理的是“过去 30 天的第 95 百分位”，不是“此刻发生了一次什么”。

### 可以借鉴的部分

1. **Provider 注册表**：每个数据源有 id、kind、能力、scope、健康状态，前端可枚举。
2. **配置校验前置**：连接前先校验 URL、认证、scope，不要等查询时才报错。
3. **统一 DTO + 字段映射**：外部字段不直接泄漏到领域模型；用 mapping 补 org/owner。
4. **健康与降级**：连接器失败不能拖垮整个页面，要标注 stale/degraded。
5. **source 元数据**：每条结论都记录来自哪个数据源、哪个查询、哪个窗口。

### 不该照搬的部分

- **告警 fingerprint / 去重 / incident 工作流**：容量评审没有“同一个告警重复出现”的概念。
- **100+ provider 的广度**：容量场景先做 3～5 个高价值源，比铺 100 个浅适配更有用。
- **webhook 优先**：容量数据是拉取的周期快照，不是推送事件。
- **把资源目录塞进指标源**：Prometheus 不是 CMDB，标签缺失时应在资源目录层解决。

一句话：**Gengfu 把“发生了什么”接进来，TideMargin 把“还剩多少、什么时候用完、该不该批”算出来。** 两者可以共享连接器工程经验，但不共享领域模型。

## YAML 作为一次性导入

v0.3 的 `capacity.yaml` 仍然保留，但 当前运行期事实源是 SQLite。`-config` 只向空库导入：

```yaml
version: 1

sources:
  - id: prometheus-prod
    name: 生产 Prometheus
    kind: prometheus
    url: https://prometheus.example.com
    timeout: 12s
    usernameEnv: TIDEMARGIN_PROM_USER
    passwordEnv: TIDEMARGIN_PROM_PASSWORD

resources:
  - id: payments-api
    name: payments-api
    domain: k8s
    type: namespace
    org:
      group: 示例集团
      project: 支付
      env: prod
      module: payments-api
    owner: 交易平台组
    total: 320
    allocated: 286
    unit: vCPU
    safetyMargin: 0.9
    source: prometheus-prod
    query: |
      sum(rate(container_cpu_usage_seconds_total{cluster="prod-payments-k8s",namespace="payments-api"}[5m]))
      /
      sum(kube_pod_container_resource_requests{cluster="prod-payments-k8s",namespace="payments-api",resource="cpu"})
      * 100
    window: 30d
    step: 1h
    threshold:
      low: 40
      high: 80
      targetHeadroomDays: 30
```

规则：

- `resources` 是主键；`source` 可以省略，省略时是 inventory-only，水位为 `unknown`。
- `query` 必须返回一条序列；需要多 Pod/多实例聚合时，在 PromQL 里写 `sum` / `avg` / `max by`。
- `usernameEnv` / `passwordEnv` 只写变量名；变量缺失时启动直接失败，不静默匿名查询。
- 未知字段、重复 id、未知 source、非法阈值都会在导入时失败，不会写入半份数据。
- 导入后，后续修改请走管理台；再次启动不会用 YAML 覆盖数据库。

这样新增资源，或新增同协议的 Prometheus / VictoriaMetrics 数据源，可以在页面完成；新增协议仍需在 `internal/connector` 注册 adapter。

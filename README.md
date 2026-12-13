# Waterline

**容量评审，像代码一样可审阅。**

Waterline 是一个跨域容量水位与评审系统：把物理机、虚拟机、K8s、Redis、MySQL、Ceph 的容量放进同一套模型，回答三个问题——**还能撑几天、谁负责、下一步做什么**——并把这个判断变成一份可审批、可审计的评审记录。

它不是又一个 Grafana 大盘，也不是 FinOps 账单系统。

![容量总览](docs/screenshots/overview.png)

## 为什么做

容量管理最容易掉进的坑，是把“监控”当成“容量”：

- Prometheus 能告诉你 CPU 现在是 78%，但它不告诉你这 78% 属于谁、还能撑几天、扩 40 个 Pod 够不够。
- 时序预测能算出“三周后到 90%”，但它不告诉你“这周该不该批、批多少、批完谁复核”。
- K8s 工具只懂 K8s，DCIM 只懂机柜，FinOps 只懂账单；而真实企业的容量是跨域的。

Waterline 的判断是：**预测是商品，评审不是。** 所以它把产品重心放在四件事上：

1. **跨域归一**：计算、存储、缓存、数据库用同一套水位语言表达。
2. **余量优先**：主指标是“还能撑几天”，不是“使用率是多少”。
3. **证据链**：每个结论都能回到查询、时间窗、样本覆盖和阈值。
4. **评审闭环**：扩容/回收/迁移不是改一个 YAML，而是一份有审批、有影响、有复盘记录的评审。

## 核心概念

| 概念 | 含义 |
|---|---|
| Resource | 一个容量承载对象：集群、命名空间、VM、Redis 实例、MySQL 集群、Ceph 池 |
| Water Level | 指标源返回的 P95 使用率，落在低/正常/高三段水位的位置 |
| Headroom | 按当前增速与安全余量，距离可用上限还有多少天 |
| Evidence | 产生结论的查询、窗口、步长、样本覆盖 |
| Review | 一次容量变更提案：动作、影响、证据、审批、时间线 |
| Data Source | 指标或资源目录的来源；一个资源可以由“指标源 + 资源目录”共同描述 |
| Role | `admin` / `editor` / `viewer`，决定能看什么、能改什么、能批什么 |

## v0.5 已具备

### 容量与评审

- **跨域水位**：CPU、内存、磁盘、Redis、MySQL、Ceph、GPU、MQ、对象存储和自定义域统一建模。
- **余量优先**：P95 水位、日均增速、安全余量共同推导“还能撑几天”。
- **证据链**：每条结论保留查询语句、窗口、步长、样本覆盖和阈值，可独立复算。
- **评审闭环**：草稿 → 待审批 → 已批准 / 已拒绝 → 已执行；创建、提交、审批、执行、删除全部落审计。
- **影响评估**：成本变化、风险变化、交付周期、证据置信度随评审一起审阅。
- **容量沙盘**：扩容/增长 What-if，输入目标水位直接算需要多少资源。
- **周报**：按域聚合水位、余量与待决策项，支持打印/导出 PDF。

### 接入与管理

- **SQLite 内置库**：数据源、资源目录、用户、会话、评审、审计、实例设置持久化；默认 `waterline.db`，可用 `-db` 或 `WATERLINE_DB` 指定。
- **配置化接入**：连接器由服务端 Descriptor 描述，前端动态渲染表单；新增连接器不需要写专用页面。
- **Connector Registry**：`metrics` / `inventory` / `ownership` 能力声明，连接健康检查，stable / planned 状态。
- **数据源管理**：接入、编辑、停用、删除、测试连接；密钥只保存环境变量名。
- **资源管理**：增删改查、跨域水位、指标绑定、阈值、安全余量、归属与标签。
- **实例设置**：组织名称、刷新间隔、默认主题、默认目标余量、数据保留；可手动刷新缓存。
- **深浅主题与响应式管理台**：总览、资源、评审、周报、数据源、设置、用户与权限。

### 身份与权限

- **本地账号**：bcrypt（cost 12）密码哈希，密码最少 10 位；首次启动在浏览器完成管理员初始化。
- **LDAP / AD**：服务账号 bind + 用户 DN 二次 bind 验证密码；首次登录自动落库，默认 `viewer`。
- **会话**：HttpOnly Cookie，默认 12 小时；“记住 7 天”可延长到 7 天；停用账号或重置密码会撤销全部会话。
- **RBAC**：`admin` / `editor` / `viewer` 三角色，权限点覆盖数据源、资源、设置、用户、评审、审计。
- **用户管理**：创建、编辑、停用、删除、重置密码；最后一个启用管理员不可降级/停用/删除。
- **审计日志**：登录、初始化、用户变更、评审状态变更全部记录，管理员可查。
- **Origin 校验**：所有写请求校验同源，降低 CSRF 风险。

![登录](docs/screenshots/login.png)

## 界面

| 总览（浅色） | 总览（深色） |
|---|---|
| ![总览](docs/screenshots/overview.png) | ![深色总览](docs/screenshots/overview-dark.png) |

| 容量评审 | 评审详情 |
|---|---|
| ![评审列表](docs/screenshots/reviews.png) | ![评审详情](docs/screenshots/review.png) |

| 新建评审 | 用户与权限 |
|---|---|
| ![新建评审](docs/screenshots/review-form.png) | ![用户与权限](docs/screenshots/users.png) |

| 资源详情 | 数据源接入 |
|---|---|
| ![资源详情](docs/screenshots/resource.png) | ![数据源](docs/screenshots/sources.png) |

| 实例设置 | 新增资源 |
|---|---|
| ![设置](docs/screenshots/settings.png) | ![资源表单](docs/screenshots/resource-form.png) |

## 快速开始

要求：Go 1.22+、Node 20+。

```bash
make build
./bin/waterline
# open http://localhost:8787
```

首次启动会用项目根目录的 `capacity.example.yaml` 初始化空库，所以第一屏不是空壳；随后会要求创建第一个管理员账号。**请先在本机完成初始化，再把实例暴露到网络**，否则任何能访问实例的人都可能抢注首个管理员。

之后所有变更写入 `waterline.db`，YAML 不再覆盖它。

指定数据库路径与监听地址：

```bash
./bin/waterline -addr :8787 -db ./data/waterline.db
```

从显式配置导入（仅空库）：

```bash
cp capacity.example.yaml capacity.yaml
# 编辑 sources[].url 与 resources[].query
./bin/waterline -addr :8787 -db ./waterline.db -config capacity.yaml
```

配置模式仍保留，用于评审前的一次性拓扑导入；运行期的数据源、资源和设置以 SQLite 为准。

### Docker

```bash
docker build -t waterline .
docker run --rm -p 8787:8787 -v waterline-data:/data waterline
```

镜像内数据库路径为 `/data/waterline.db`。

### 本地 Prometheus 演示数据

```bash
python3 deploy/prometheus/gen_seed.py > /tmp/waterline-seed.om
promtool tsdb create-blocks-from openmetrics /tmp/waterline-seed.om /tmp/waterline-prom-data
prometheus \
  --config.file=deploy/prometheus/prometheus.yml \
  --storage.tsdb.path=/tmp/waterline-prom-data \
  --web.listen-address=127.0.0.1:9090
```

### 开发模式

```bash
# terminal 1
go run ./cmd/waterline -addr :8787 -web ./web/dist

# terminal 2
cd web && npm install && npm run dev
# open http://localhost:5173
```

## 账号与权限

| 能力 | admin | editor | viewer |
|---|:---:|:---:|:---:|
| 查看总览 / 资源 / 评审 / 报告 | ✓ | ✓ | ✓ |
| 接入与修改数据源 | ✓ | ✓ | — |
| 新增与修改资源 | ✓ | ✓ | — |
| 修改实例设置 | ✓ | — | — |
| 创建、编辑、提交、执行评审 | ✓ | ✓ | — |
| 批准 / 拒绝评审 | ✓ | — | — |
| 用户与权限管理 | ✓ | — | — |
| 查看审计日志 | ✓ | — | — |

### 本地账号

首次启动且用户表为空时，`/api/auth/status` 返回 `setupRequired: true`，页面进入初始化流程。初始化完成后，本地账号走 bcrypt 校验；本地账号**不会**回退到 LDAP，避免目录故障时被误认证。

### LDAP / AD

全部通过环境变量配置，密钥不落库：

```bash
export WATERLINE_LDAP_URL="ldaps://ldap.example.com:636"
export WATERLINE_LDAP_BIND_DN="cn=waterline,ou=services,dc=example,dc=com"
export WATERLINE_LDAP_BIND_PASSWORD="***"
export WATERLINE_LDAP_BASE_DN="ou=people,dc=example,dc=com"
export WATERLINE_LDAP_USER_FILTER="(uid={username})"
export WATERLINE_LDAP_DISPLAY_ATTR="cn"
export WATERLINE_LDAP_EMAIL_ATTR="mail"
export WATERLINE_LDAP_ADMIN_USERS="alice,bob"
./bin/waterline
```

可选：`WATERLINE_LDAP_START_TLS=true`、`WATERLINE_LDAP_INSECURE_SKIP_VERIFY=true`（仅测试）、`WATERLINE_LDAP_TIMEOUT=8s`。

LDAP 用户首次登录时自动创建本地映射，默认 `viewer`；`WATERLINE_LDAP_ADMIN_USERS` 中的用户名首次登录时默认 `admin`。后续角色调整在“用户与权限”页面完成。

## 数据源，而不是“只支持 Prometheus”

Prometheus / VictoriaMetrics 只是第一批真实 adapter。容量模型不绑定任何单一数据源：

| 数据源 | 提供 | 状态 |
|---|---|---|
| SQLite 资源目录 | 资源、归属、阈值、查询绑定 | 已接入 |
| Prometheus / VictoriaMetrics | 指标 | 已接入（可多源） |
| K8s API / kube-state-metrics | 资源目录 + 指标 | 规划 |
| CMDB（蓝鲸 / NetBox / 自研） | 归属 + 负责人 | 规划 |
| 云监控（CloudWatch / Azure / GCP / 阿里云） | 指标 | 规划 |
| MySQL / Redis / Ceph exporter | 指标 | 规划，优先复用现有 exporter |
| ITSM / 变更系统 | 评审执行结果 | 规划 |

关键设计：

- **连接器是元数据驱动的**：服务端返回 `configFields` / `scopes` / `capabilities`，前端渲染配置表单；新增连接器只注册 Descriptor 与 Factory。
- **一个 binding 只解析出一条序列**。聚合写在 PromQL 里，连接器不做隐式求和。
- **指标源只回答“用了多少”**；总量、分配量、归属来自资源目录。
- **查询窗口对齐 step**，否则 Prometheus 的 5 分钟 lookback 会让整段查询返回空。
- **缺样本不等于 0**，失败时水位是 `unknown`，不是 0，也不是示例值。
- **连接器参数可扩展**：稳定字段之外，连接器专属配置保存在 `options` JSON 中，不需要每次加一列。

与 Gengfu / KeepHQ 的关系：借鉴了 provider 元数据、配置 schema、scope 检查、健康检查和注册表这些工程范式；没有搬 AlertDto、incident、webhook、去重或 Python 动态 import。Waterline 是 Go 静态注册表，领域模型保持容量语义。

详见 [数据源与连接器](docs/data-sources.md)。

## 为什么是 SQLite，不是 DuckDB

开发期主库选 SQLite：

- 管理台是高频小事务：改一条数据源、加一个资源、保存设置；SQLite 的 WAL + 单连接足够稳，备份就是一个文件。
- 纯 Go 驱动 `modernc.org/sqlite` 不需要 CGO，`CGO_ENABLED=0` 单二进制仍是部署底线。
- 指标时间序列留在 Prometheus / VictoriaMetrics；Waterline 只存资源目录、配置、用户、评审和审计元数据，不把时序塞进本地分析库。
- DuckDB 的强项是大批量列式扫描，不是频繁小写入和事务型 CRUD；未来做历史快照分析、容量报表导出时，可以作为可选分析引擎，而不是现在的底座。

后续切换 PostgreSQL 的边界已经留在 `internal/store`：API 和页面不直接依赖 SQLite。

## 架构

```text
capacity.yaml ──import──┐
                        ▼
                   SQLite store ──> live.Provider ──> Dataset ──> API / SPA
                        ▲                 │
                        │                 ├── Connector Registry
                        │                 │     ├── prometheus (stable)
                        │                 │     ├── victoriametrics (stable)
                        │                 │     └── kubernetes / cmdb / cloud / exporter (planned)
                        │                 └── Evidence ──> Overview / Report / Review
                        │
             auth.Service ──> users / sessions / roles / audit
                        │
                 设置 / 资源 / 数据源 / 评审 CRUD
```

```text
cmd/waterline/        入口，SQLite 启动、YAML 导入、HTTP 服务与 SPA fallback
internal/model/       Resource / Review / Evidence / SourceConfig / User / Session / Audit
internal/capacity/    水位、余量、数据质量算法
internal/store/       SQLite schema、CRUD、用户/会话/评审/审计、从 YAML 导入
internal/auth/        bcrypt、会话、LDAP、RBAC、用户管理、审计
internal/connector/   Connector 契约、Registry、Descriptor、健康检查、Prometheus adapter
internal/live/        从 store 构建 Provider、动态 reload、失败降级
internal/api/         公开认证 API、只读 API、管理 API、评审工作流
web/                  Vite + React + TypeScript + ECharts
docs/                 定位、数据模型、架构、数据源、路线图
deploy/prometheus/    本地 Prometheus 配置与 30 天回填脚本
```

当前是单二进制、前端内嵌、本地优先。认证默认开启；只有显式跳过 `WithAuth` 的嵌入式用法才会进入无鉴权 demo 模式。详细设计见 [架构与集成](docs/architecture.md)。

## API

公开：

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/health` | 健康检查，返回 mode / storage / managed / version |
| GET | `/metrics` | Waterline 自身指标 |
| GET | `/api/auth/status` | 初始化状态、登录状态、LDAP 是否启用 |
| POST | `/api/auth/setup` | 首次创建管理员（仅用户表为空时） |
| POST | `/api/auth/login` | 本地或 LDAP 登录 |
| POST | `/api/auth/logout` | 注销并删除会话 |

需要登录：

| 方法 | 路径 | 权限 |
|---|---|---|
| GET | `/api/auth/me` | 登录用户 |
| GET | `/api/overview` | `view` |
| GET | `/api/resources?domain=&level=&q=` | `view` |
| GET | `/api/resources/{id}` | `view` |
| GET | `/api/report` | `view` |
| GET | `/api/reviews?status=` | `view` |
| GET | `/api/reviews/{id}` | `view` |
| POST | `/api/reviews` | `reviews:write` |
| PUT/DELETE | `/api/reviews/{id}` | `reviews:write`（仅草稿） |
| POST | `/api/reviews/{id}/transition` | `reviews:write`；批准/拒绝还需 `reviews:approve` |
| GET | `/api/sources` | `view` |
| GET | `/api/connectors` | `view` |
| GET | `/api/connections` | `view` |
| POST/PUT/DELETE | `/api/connections...` | `sources:manage` |
| POST | `/api/connections/test` | `sources:manage` |
| POST | `/api/connections/{id}/test` | `sources:manage` |
| GET | `/api/resource-specs` | `view` |
| POST/PUT/DELETE | `/api/resource-specs...` | `resources:manage` |
| GET/PUT | `/api/settings` | `view` / `settings:manage` |
| POST | `/api/admin/reload` | `sources:manage` |
| POST | `/api/what-if` | `view` |
| GET/POST | `/api/users` | `users:manage` |
| PUT/DELETE | `/api/users/{id}` | `users:manage` |
| POST | `/api/users/{id}/password` | `users:manage` |
| GET | `/api/audit?limit=` | `audit:read` |

评审状态机：

```text
draft ──submit──> pending ──approve──> approved ──execute──> executed
  ▲                  │  │
  │                  │  └──reject──> rejected ──reopen──> draft
  └──────withdraw────┘
```

## 路线图

- **v0.1**：容量评审形态验证，合成数据，单二进制。
- **v0.2**：Prometheus/VictoriaMetrics 连接器、30 天回填、深浅主题。
- **v0.3**：`capacity.yaml` 多源配置、证据链、失败降级。
- **v0.4**：SQLite 管理台、Connector Registry、配置化接入/资源/设置、动态 reload。
- **v0.5（当前）**：本地账号 + LDAP + RBAC、用户管理、审计日志、评审持久化与审批状态机、评审前端。
- **v0.6**：PostgreSQL 适配、历史快照与保留策略、周报导出、Helm、K8s/CMDB adapter。
- **v0.7（可选）**：Connector SDK、多租户、审批组映射、执行器集成。

详见 [docs/roadmap.md](docs/roadmap.md)。

## 非目标

- 不做通用监控、日志、告警平台。
- 不做 CMDB 主数据管理；CMDB 是输入，不是替代品。
- 不做云账单/FinOps 计费系统。
- 不做自动扩缩容执行器；Waterline 输出评审和建议，执行交给现有自动化。

## 安全

- 首次初始化请在受信网络或本机完成，完成后再暴露端口。
- 生产环境请在前面加 HTTPS 反向代理；会话 Cookie 在 HTTPS 下自动带 `Secure`。
- LDAP bind 密码只通过环境变量传入，不写入数据库。
- 发现安全问题请走 [SECURITY.md](SECURITY.md) 的私下报告流程，不要直接开公开 issue。

## 文档

- [产品定位与市场空缺](docs/positioning.md)
- [数据模型与算法](docs/data-model.md)
- [架构与集成](docs/architecture.md)
- [数据源与连接器](docs/data-sources.md)
- [路线图](docs/roadmap.md)

## License

Apache-2.0。见 [LICENSE](LICENSE)。

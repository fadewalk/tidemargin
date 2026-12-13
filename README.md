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
| Water Level | `used / total` 落在低/正常/高三段水位的位置 |
| Headroom | 按当前增速，距离可用上限还有多少天 |
| Evidence | 产生结论的查询、窗口、步长、样本覆盖 |
| Review | 一次容量变更提案：动作、影响、证据、审批、时间线 |
| Data Source | 指标或资源目录的来源；一个资源可以由“指标源 + 资源目录”共同描述 |

## 界面

| 总览（浅色） | 资源详情 |
|---|---|
| ![总览](docs/screenshots/overview.png) | ![资源详情](docs/screenshots/resource.png) |

| 容量评审 | 容量周报 |
|---|---|
| ![评审](docs/screenshots/review.png) | ![周报](docs/screenshots/report.png) |

| 数据源 |
|---|
| ![数据源](docs/screenshots/sources.png) |

深色主题：

![深色总览](docs/screenshots/overview-dark.png)

## 快速开始

要求：Go 1.22+、Node 20+。

```bash
make build
./bin/waterline
# open http://localhost:8787
```

默认使用合成数据，零外部依赖。配置模式（推荐）：

```bash
cp capacity.example.yaml capacity.yaml
# 编辑 sources[].url 和 resources[].query，指向你的数据源
./bin/waterline -addr :8787 -config capacity.yaml -refresh 30s
```

配置模式不会回退到合成数据：YAML 写错、凭据环境变量缺失或查询失败都会显式报错/把资源标为 `unknown`。

快速看真实指标（合成资源目录 + 单 Prometheus overlay）：

```bash
./bin/waterline -addr :8787 -prometheus http://127.0.0.1:9090 -refresh 30s
```

这个演示模式才会在 Prometheus 健康检查失败时回退到合成数据，并在顶栏和“数据源”页标注。

本地 Prometheus 的 30 天回填：

```bash
python3 deploy/prometheus/gen_seed.py > /tmp/waterline-seed.om
promtool tsdb create-blocks-from openmetrics /tmp/waterline-seed.om /tmp/waterline-prom-data
prometheus \
  --config.file=deploy/prometheus/prometheus.yml \
  --storage.tsdb.path=/tmp/waterline-prom-data \
  --web.listen-address=127.0.0.1:9090
```

开发模式（前后端分离，Vite 代理 `/api`）：

```bash
# terminal 1
go run ./cmd/waterline -addr :8787 -web ./web/dist

# terminal 2
cd web && npm install && npm run dev
# open http://localhost:5173
```

## 数据源，而不是“只支持 Prometheus”

Prometheus / VictoriaMetrics 只是第一个真实 adapter。容量模型不绑定任何单一数据源：

| 数据源 | 提供 | 状态 |
|---|---|---|
| `capacity.yaml` | 资源目录 + 归属 + 查询绑定 | 已接入 |
| Prometheus / VictoriaMetrics | 指标 | 已接入（可多源） |
| K8s API / kube-state-metrics | 资源目录 + 指标 | 下一步 |
| CMDB（蓝鲸 / NetBox / 自研） | 归属 + 负责人 | 下一步 |
| 云监控（CloudWatch / Azure / GCP） | 指标 | 规划 |
| MySQL / Redis / Ceph exporter | 指标 | 规划，优先复用现有 exporter |
| ITSM / 变更系统 | 评审执行结果 | 规划 |

关键设计：

- **资源目录来自 YAML**：新增 namespace/VM/Redis 不需要改 Go 代码。
- **一个 binding 只解析出一条序列**。聚合写在 PromQL 里，连接器不做隐式求和。
- **指标源只回答“用了多少”**；总量、分配量、归属来自资源目录。
- **查询窗口对齐 step**，否则 Prometheus 的 5 分钟 lookback 会让整段查询返回空。
- **缺样本不等于 0**，配置模式失败时水位是 `unknown`，不是 0，也不是示例值。

详见 [数据源与连接器](docs/data-sources.md)，包括与 Gengfu / KeepHQ 的 provider 设计对比。

## 和 FinOps 的区别

FinOps 回答“这笔钱该算到谁头上”，Waterline 回答“这个资源还能撑多久、现在该不该动”。

Waterline 可以把成本变化作为评审的 `impact.costDelta`，但不做账单采集、分摊和对账。两者在“资源回收”上有交集，但不是同一个产品。

## 架构

```text
capacity.yaml ──resources──┐
                            ├──> live.Provider ──> Dataset ──> capacity.Evaluate
Prometheus / VictoriaMetrics ─┘         │                         │
  (one or more sources)                 │                         ├──> Overview
                                        └── Evidence ─────────────┴──> Report / Review
```

```text
cmd/waterline/        入口，HTTP 服务与 SPA fallback
internal/model/       领域模型：Resource / Review / Evidence / DataSource / Dataset
internal/capacity/    水位、余量、数据质量算法
internal/config/      capacity.yaml 解析、默认值与校验
internal/connector/   Connector 契约 + Prometheus/VictoriaMetrics adapter
internal/live/        多数据源 Provider、binding、快照与失败降级
internal/demo/        合成数据 Provider，兼作 fallback
internal/api/         HTTP API
web/                  Vite + React + TypeScript + ECharts
docs/                 定位、数据模型、架构、数据源、路线图
deploy/prometheus/    本地 Prometheus 配置与 30 天回填脚本
```

当前是单二进制、前端内嵌、只读 API、demo 阶段无鉴权。详细设计见 [架构与集成](docs/architecture.md)。

## API

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/health` | 健康检查，返回 mode / sources / version |
| GET | `/api/overview` | KPI、热力图、高风险、待决策、可回收 |
| GET | `/api/resources?domain=&level=&q=` | 资源列表 |
| GET | `/api/resources/{id}` | 资源详情 |
| GET | `/api/reviews?status=` | 评审列表 |
| GET | `/api/reviews/{id}` | 评审详情 |
| GET | `/api/report` | 周报 |
| GET | `/api/sources` | 数据源与健康状态 |
| GET | `/metrics` | Waterline 自身指标 |
| POST | `/api/what-if` | 扩容/增长沙盘 |

## 路线图

- **M0（已完成）**：可运行的 demo，7 个页面，合成数据，单二进制。
- **M1（v0.3，进行中）**：Prometheus/VictoriaMetrics 连接器、数据源页、30 天回填、深浅主题、`capacity.yaml` 多源配置已完成；SQLite、K8s/CMDB adapter、周报导出待完成。
- **M2（v0.4）**：更多 adapter、what-if 沙盘、RBAC、审批流、Helm。
- **M3（可选）**：Connector 插件 API、多租户、容量预算。

详见 [docs/roadmap.md](docs/roadmap.md)。

## 非目标

- 不做通用监控、日志、告警平台。
- 不做 CMDB 主数据管理；CMDB 是输入，不是替代品。
- 不做云账单/FinOps 计费系统。
- 不做自动扩缩容执行器；Waterline 输出评审和建议，执行交给现有自动化。

## 文档

- [产品定位与市场空缺](docs/positioning.md)
- [数据模型与算法](docs/data-model.md)
- [架构与集成](docs/architecture.md)
- [数据源与连接器](docs/data-sources.md)
- [路线图](docs/roadmap.md)

## License

Apache-2.0。见 [LICENSE](LICENSE)。

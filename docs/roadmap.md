# 路线图

## 原则

- 每个里程碑只验证一个假设，不堆功能。
- 先“能跑、能看懂”，再“能接、能审”。
- 任何阶段都不做监控、CMDB、账单、自动扩缩容执行器。

## M0 · 形态验证（已完成）

**假设**：容量评审作为一个独立产品形态，比“又一个 dashboard”更有辨识度。

已交付：

- 单二进制 Go 服务 + 内嵌 React 前端。
- 7 个页面：总览、资源列表、资源详情、评审列表、评审详情、周报、数据源。
- 跨 5 个域（K8s / VM / Redis / MySQL / Ceph）的 14 个合成资源。
- 水位、余量天数、数据质量、可回收、what-if、证据链。
- 6 条评审覆盖 draft / pending / approved / rejected / executed。

验证方式：找 3 个 SRE 看 10 分钟，问两个问题——“你看得懂吗？”“你会用它替代周报吗？”

## M1 · 可接入（v0.3，进行中）

**假设**：一个团队能用现有 Prometheus + 一份 binding，在 30 分钟内看到自己的容量评审，而不是只看合成数据。

已完成：

- Prometheus / VictoriaMetrics 只读连接器，30 天、1h 步长，按天聚合 P95/Max。
- `Connector` 契约、健康检查、超时、错误回退。
- `internal/live` 的 7 个 binding，覆盖 K8s namespace、K8s cluster、VM、Redis、MySQL、Ceph。
- `/api/sources` 数据源页：来源、覆盖资源、最近同步、健康状态。
- `/metrics`：Waterline 自身的水位/余量/用量指标。
- 本地 Prometheus 30 天回填脚本 `deploy/prometheus/gen_seed.py`。
- 深浅双主题，`?theme=light` 可直接切换。
- `capacity.yaml` 配置驱动：多数据源、资源清单、window/step、阈值、安全余量、凭据环境变量。
- 多 Prometheus / VictoriaMetrics 源并行接入；配置模式失败时资源显式变为 `unknown`，不回退合成值。
- 配置校验与单测：未知字段、重复 id、未知 source、非法阈值、窗口/步长。

待完成：

- SQLite store + 资源/评审写操作 + append-only timeline。
- K8s / node_exporter / redis_exporter 三个 adapter 的自动发现。
- 每日聚合任务、时区、失败重试。
- 周报导出（Markdown/HTML）与飞书 webhook。
- 连接器集成测试（docker-compose 起 Prometheus）。
- Dockerfile 实机验证、Helm chart。

验收：

- `docker run` + 一份示例配置，30 分钟内看到真实水位。
- 至少 3 个 adapter 有集成测试。
- 算法有 golden file：固定输入 → 固定输出。
- README quickstart 从零走一遍不超过 10 分钟（不含拉镜像）。

## M2 · 可评审（v0.4，12 周）

**假设**：评审工作流是留存的关键，而不是图表。

- MySQL / Ceph adapter。
- what-if 沙盘：加节点、扩容、迁移三种场景。
- RBAC：viewer / owner / reviewer / admin。
- 评审模板：扩容、回收、迁移、观察。
- 审批流：飞书/Slack 卡片、通过/拒绝、due date。
- 审计日志导出。
- Helm chart。
- 多集群/多环境视图。

验收：

- 3 个外部团队部署，至少 1 个团队连续用 4 周。
- 评审从创建到执行的完整链路可演示。
- 有 5 个以上外部 issue 被处理。

## M3 · 可扩展（可选）

- Connector 插件 API（Go plugin 或独立进程 + gRPC）。
- CMDB adapter：蓝鲸 CMDB、NetBox、CSV。
- 多租户 / SSO。
- 容量预算与季度规划视图。
- 社区治理：CONTRIBUTING、good first issue、release cadence。

## 个人品牌配套

项目不是孤立存在的，配套内容按同一主线展开：

1. 《容量管理不是监控大盘：为什么预测是商品，评审才是产品》
2. 《水位、余量、证据：一个跨域容量模型的设计》
3. 《从 0 到 1 做一个容量评审系统：技术选型与踩坑》
4. 《为什么我不建议把企业内部的容量平台直接开源》
5. 《Prometheus 能预测，为什么企业还需要容量评审》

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
- 商业化产品（嘉为/华为）推出轻量免费版且覆盖核心场景。

收缩方向：保留 `capacity` 算法库 + `waterline report` CLI，放弃 Web 平台，把方法论写成系列文章。**个人品牌不一定需要一个平台，但需要一个可验证的作品。**

## 非目标（全阶段）

- 通用监控/日志/告警。
- CMDB 主数据管理。
- 云账单/FinOps 计费。
- 自动扩缩容执行（HPA/KEDA/Karpenter 的替代品）。
- 大而全的“一体化运维平台”。

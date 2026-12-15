# 数据模型与算法

## 设计原则

1. **资源是一等公民**：先有 resource，再有 metric；不是先有 dashboard。
2. **组织维度不可缺**：没有 owner 的容量只是数字，不是责任。
3. **证据随结论走**：每个水位快照都带 query / window / samples。
4. **缺失不等于 0**：无数据是 `unknown`，不是 `low`，也不是 `high`。
5. **计算与存储分开**：vCPU 和 TB 不合成一个假指标。

## 实体

### Resource

| 字段 | 说明 |
|---|---|
| `id` | 稳定标识，建议 `<domain>:<cluster>:<namespace>` |
| `name` | 展示名 |
| `domain` | 开放字符串；内置 `k8s` / `vm` / `redis` / `mysql` / `ceph` / `gpu` / `mq` / `object`，也可自定义 |
| `type` | `cluster` / `namespace` / `vm` / `instance` / `pool` |
| `org` | group / project / env / module |
| `owner` | 负责人，来自 CMDB 或标签 |
| `total` | 名义容量（nameplate） |
| `allocated` | 已分配（requests / quota / 预留） |
| `used` | 由 `total × waterLevel / 100` 换算出的使用量 |
| `unit` | vCPU / GB / TB / IOPS / connections |
| `waterLevel` | 指标查询返回的 P95 使用率（百分比，0–100） |
| `level` | low / normal / high / unknown |
| `headroomDays` | 按当前增速距离可用上限的天数 |
| `growthPerDay` | 日增速（与 unit 一致） |
| `growthTrend` | rising / flat / falling，由最近 7 天斜率判定；持平与回落时余量不可当预测读 |
| `dataQuality` | good / partial / stale / unknown（未接入指标） |
| `threshold` | low / high / targetHeadroomDays |
| `safetyMargin` | 可用容量比例，默认 0.9，可按资源覆盖 |
| `evidence` | query / window / step / samples / computedAt |
| `series` | 实时查询窗口的日聚合 P95 / max，读取时会与持久化快照合并；当天未走完的点带 `partial` |
| `forecast` | 未来 14 天外推（虚线，不是承诺） |
| `sourceId` | 该资源的指标来自哪个数据源；合成数据为 `demo` |
| `sourceKind` | `prometheus` / `victoriametrics` / `synthetic` / `inventory` / `k8s` / `cmdb` … |

### ResourceSnapshot

每日一条，主键 `(resource_id, date)`。快照是趋势、预测和周报的共同证据，不依赖数据源当前是否在线。

| 字段 | 说明 |
|---|---|
| `resourceId` / `date` | 资源与 UTC 日期 |
| `p95` / `max` | 当日 P95 与峰值水位 |
| `used` / `total` / `allocated` | 采集时的用量与容量口径 |
| `waterLevel` / `level` | 快照时的水位与 low / normal / high 判定 |
| `dataQuality` | 快照采集时的 good / partial / stale；当天未走完的桶记为 partial |
| `recordedAt` | 写入时间 |

### TaskRun

一次任务的运行记录。快照与周报、手动运行与定时调度共用，不把“有没有跑”留给日志。

| 字段 | 说明 |
|---|---|
| `id` | `TR-YYYYMMDD-HHMMSS-XXXX` |
| `kind` | `snapshot_daily` / `report_weekly` |
| `trigger` | `manual` / `scheduler` |
| `status` | `running` / `success` / `failed` |
| `startedAt` / `finishedAt` | 开始与结束时间 |
| `durationMs` | 耗时，毫秒 |
| `resources` | 快照为资源数；周报为进入高风险明细的资源数 |
| `message` | 人类可读的结果、归档编号或失败原因 |

任务运行器先写 `running`，再做实际工作，最后写 `success` / `failed`。快照任务的 `TryLock` 保证同一时刻只有一个快照在跑；周报使用独立调度器，避免慢 Webhook 阻塞快照。快照按 `settings.snapshotHour` 触发，当天已有成功记录时跳过；周报在同一 ISO 周内到达 `settings.reportHour` 即检查，本周已有成功记录时跳过（周一没跑、周中重启会补上）。表内只保留最近 500 条，避免长期运行把库撑大。

调度时间一律按进程本地时区解释，容器部署需显式设置 `TZ`。

### ReportArchive

周报在生成时的可下载副本。先归档再推送，推送失败不会丢正文。

| 字段 | 说明 |
|---|---|
| `id` | `WR-YYYY-Www`，同一 ISO 周重跑会覆盖 |
| `title` / `period` | 标题与周区间 |
| `generatedAt` | 生成时间，RFC3339 |
| `summary` | 周报摘要 |
| `markdown` / `html` | 归档原文，供下载与打印 |
| `deliveryStatus` | `not_configured` / `pending` / `sent` / `failed` |
| `deliveryMessage` | 推送结果或配置提示 |

### Review

| 字段 | 说明 |
|---|---|
| `id` | `CR-YYYYMMDD-HHMMSS-XXXX` |
| `status` | draft / pending / approved / rejected / executed |
| `owner` / `reviewer` | 发起人 / 审批人 |
| `createdAt` / `dueDate` / `updatedAt` | 创建、截止、更新时间 |
| `action` | scale_up / reclaim / migrate / observe |
| `resourceIds` | 影响的资源，最多 50 个 |
| `impact` | costDelta / riskDelta / leadTime / confidence |
| `evidence` | 从关联资源去重后生成的 Evidence 快照 |
| `timeline` | 创建、更新、提交、批准、拒绝、执行的事件流 |

评审状态机：

```text
draft ──submit──> pending ──approve──> approved ──execute──> executed
  ▲                  │  │
  │                  │  └──reject──> rejected ──reopen──> draft
  └──────withdraw────┘
```

- 只有 `draft` 可编辑、删除；`pending` 之后必须保留审批记录。
- `approved` / `rejected` 需要 `reviews:approve`（默认仅 admin）。
- 批准/拒绝会写 reviewer、时间线与 `audit_events`，但不直接调用任何扩容 API。

### User

| 字段 | 说明 |
|---|---|
| `id` | 本地用户 ID |
| `username` | 登录名，大小写不敏感唯一 |
| `displayName` / `email` | 展示名 / 邮箱 |
| `passwordHash` | bcrypt hash；JSON 永不返回 |
| `role` | `admin` / `editor` / `viewer` |
| `source` | `local` / `ldap` |
| `enabled` | 停用后不能登录，且删除全部会话 |
| `lastLoginAt` | 最近成功登录时间 |

最后一个启用的 admin 不能被降级、停用或删除；本地账号不会回退到 LDAP 认证。

### Session

| 字段 | 说明 |
|---|---|
| `token_hash` | 会话 token 的 SHA-256；明文只在 Cookie 中 |
| `user_id` | 所属用户，删除用户级联删除会话 |
| `created_at` / `expires_at` / `last_seen_at` | 创建、过期、最近活动 |
| `user_agent` / `ip` | 登录端信息，用于审计排查 |

默认 12 小时；登录时勾选“记住 7 天”延长到 7 天。HttpOnly、SameSite=Lax，HTTPS 下自动 `Secure`。

### AuditEvent

| 字段 | 说明 |
|---|---|
| `at` | 发生时间 |
| `actor_id` / `actor_name` | 操作者 |
| `action` | `auth.login` / `user.create` / `review.approved` 等 |
| `target` | 被操作对象 ID |
| `detail` | 可读说明 |

审计是 append-only；当前不提供删除接口。

### Evidence

| 字段 | 说明 |
|---|---|
| `query` | PromQL 或连接器查询 |
| `window` | 30d / 14d / 7d |
| `step` | 1h / 5m |
| `samples` | 实际样本数 |
| `expected` | 期望样本数 |
| `computedAt` | 计算时间 |

### DataSource

| 字段 | 说明 |
|---|---|
| `id` | 数据源标识，如 `prometheus-local` |
| `name` | 展示名 |
| `kind` | `prometheus` / `victoriametrics` / `synthetic` / `config` / `k8s` / `cmdb` |
| `role` | `metrics` / `inventory` / `ownership` |
| `url` | 只读地址（凭据不落库、不落仓库） |
| `status` | `ok` / `degraded` / `error` / `disabled` |
| `resources` | 覆盖的资源数 |
| `lastSync` | 最近一次成功查询时间 |
| `note` | 口径说明或降级原因 |

### SourceConfig / ResourceSpec / Settings

管理台的写入模型与只读领域模型分开：

| 类型 | 用途 | 关键字段 |
|---|---|---|
| `SourceConfig` | 一个可编辑的数据源 | id / name / kind / url / usernameEnv / passwordEnv / timeout / options / enabled |
| `ResourceSpec` | 一个可编辑的资源目录项 | id / externalId / name / domain / type / org / owner / total / allocated / unit / tags / threshold / safetyMargin / sourceId / query / window / step |
| `Settings` | 实例级偏好 | orgName / refreshSeconds / defaultTheme / retentionDays / defaultHeadroomDays / snapshotHour / reportHour / weeklyReportEnabled / reportWebhookEnv / reportWebhookKind |

`SourceConfig.options` 保存连接器专属字段（如 cluster、region、tokenEnv），稳定字段仍保留独立列，便于列表和健康检查。密钥只保存环境变量名，不保存明文。

`ResourceSpec` 是“运营者拥有的定义”，`Resource` 是“一次查询产生的结果”。两者分离，查询失败只影响 Resource 的 `level/dataQuality`，不会破坏资源目录。

### Dataset

一次快照的完整输入：

| 字段 | 说明 |
|---|---|
| `resources` | 资源列表（已合并指标与目录） |
| `reviews` | 评审列表 |
| `report` | 周报 |
| `sources` | 本次参与的数据源及状态 |
| `mode` | `demo` / `prometheus+demo` / `prometheus-degraded` / `config` / `config+metrics` / `config-degraded` |

`Dataset` 让“数据从哪来”和“怎么算”解耦：同一个水位算法可以跑在合成数据、Prometheus、或未来的多源组合上。

## 多源合并规则

1. **资源目录是主键**：resource id 由 SQLite 资源目录（或一次性导入的 YAML）决定，指标源不能凭空创建资源。
2. **一个资源一个 metrics binding**：binding 命中且样本足够时，用真实 P95/Max 计算水位。
3. **管理/配置模式不静默填充**：查询失败或样本不足时，资源变为 `unknown`，`sourceId` 仍是目标数据源；绝不把失败写成 0 或沿用示例值。
4. **demo 模式保留展示数据**：只有合成数据 Provider 会在查询失败时保留示例值，并标注 `sourceId=demo` 与降级原因；正式管理台不启用。
5. **一个 binding 一条序列**：多序列必须先在 PromQL 聚合，连接器不做隐式求和。
6. **证据跟随覆盖**：`evidence.query/window/step/samples/expected` 必须来自实际 binding，不能沿用其他资源的查询。

## 水位算法

### 1. 日聚合

对每个资源、每个指标，按天取：

- `p95`：用于趋势判断，去掉 5% 尖刺。
- `max`：用于识别突发；报告里保留，不参与趋势。

> 为什么不用均值：均值会把夜间低峰和白天高峰抹平，容量评审会系统性低估风险。
>
> 为什么不全用 max：单点尖刺会让所有资源都“高水位”，失去区分度。P95 做主判断，max 做风险提示。

### 2. 水位

连接器查询返回的是**使用率百分比**（例如 CPU ratio × 100），不是原始用量：

```text
waterLevel = last.p95
used       = total * waterLevel / 100
```

因此资源表单里的 PromQL 必须把结果归一化成 0–100 的百分比，并在查询末尾 `* 100`。原始用量（核、GB、TB）由 `total` 和百分比换算，避免每个连接器各自定义“总量”口径。

分级：

```text
low     : waterLevel < lowThreshold      (默认 40)
normal  : lowThreshold <= waterLevel <= highThreshold (默认 80)
high    : waterLevel > highThreshold
unknown : 无有效样本 / total <= 0
```

### 3. 余量（headroom days）

```text
usable      = total * safetyMargin        (默认 0.9，即保留 10%)
headroom    = (usable - used) / growthPerDay
headroom    = clamp(headroom, 0, 365)
```

- `growthPerDay` 来自最近 7 天 P95 的线性回归斜率，并按 `total` 换算成与 `unit` 一致的单位。
- `growthPerDay <= 0.01` 视为平坦，余量记为 365（“> 365 天”）。
- `used >= usable` 记为 0。
- 365 不是“无限”，是“一年内不需要动作”。

> 安全余量是策略，不是物理常数。核心系统可能保留 30%，互联网业务可能只保留 5%。当前实现支持按 resource 的 `safetyMargin` 覆盖，缺省 0.9，并可在实例设置里改默认目标余量。

### 4. 数据质量

```text
coverage = samples / expected
good     : coverage >= 0.95
partial  : 0.60 <= coverage < 0.95
stale    : coverage < 0.60
```

规则：

- `stale` 的资源不参与水位判定，`level = unknown`。
- `partial` 的资源参与判定，但在 UI 标注“置信度中等”。
- 任何情况下，缺失样本不得写成 0。

### 5. 可回收

```text
reclaimable = max(0, allocated - used * 1.3)
```

只对 `level = low` 的资源计算，保留 30% 峰值缓冲。回收建议必须附“缩容后观察 48 小时”的验证条件。

## Review 生命周期

```text
draft ──提交──> pending ──批准──> approved ──执行──> executed
                   │
                   └──拒绝──> rejected
```

约束：

- `pending` 允许“资源目录-only”的资源没有指标证据，但 UI 会显式标注无数据，不能把缺失当 0。
- `approved` 必须有 reviewer 和 dueDate；批准/拒绝人写入 reviewer。
- `executed` 表示运维已在变更系统确认执行；当前 TideMargin 不保存执行结果字段，也不调用扩容 API。
- 状态变更通过 API 状态机追加 timeline；审计表 `audit_events` 是 append-only，当前没有删除接口。

## 为什么 Review 是核心

容量管理的失败，通常不是“算错了”，而是：

- 没人知道这个资源归谁。
- 没人记得当初为什么批了 200 核。
- 扩容后没人复核，水位继续涨。
- 审计时拿不出“为什么”的证据。

Review 把这些组织问题变成结构化数据：谁、什么时候、基于什么证据、做了什么决定、结果如何。**这比多一个图表重要。**

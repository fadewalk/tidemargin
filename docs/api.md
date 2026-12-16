# API

TideMargin 的 API 是 JSON over HTTP，默认同源、Cookie 会话认证。除公开端点外，所有请求都要求有效会话；写请求还要求同源 `Origin`。

- 基地址：`http://localhost:8787`
- 内容类型：`application/json`
- 认证：`tidemargin_session` HttpOnly Cookie
- 权限：`view`、`sources:manage`、`resources:manage`、`settings:manage`、`users:manage`、`reviews:write`、`reviews:approve`、`audit:read`

## 认证

| 方法 | 路径 | 权限 | 说明 |
|---|---|---|---|
| GET | `/api/health` | 公开 | 健康检查，返回 mode / storage / managed / version / timezone / timezoneOffsetMinutes / timezoneId |
| GET | `/metrics` | 公开 | TideMargin 自身 Prometheus 指标 |
| GET | `/api/auth/status` | 公开 | 初始化状态、是否需要初始化令牌（`setupTokenRequired`）、登录状态、LDAP 是否启用 |
| POST | `/api/auth/setup` | 仅空用户表 | 创建第一个管理员，需带 `setupToken` |
| POST | `/api/auth/login` | 公开 | 本地或 LDAP 登录；同账号 + 来源 IP 5 分钟内失败 5 次后返回 `429` 与 `Retry-After` |
| POST | `/api/auth/logout` | 登录 | 注销并删除会话 |
| GET | `/api/auth/me` | 登录 | 当前用户与权限点 |

首次初始化（令牌来自启动日志的 `setup token: ...`，或 `TIDEMARGIN_SETUP_TOKEN` / `-setup-token` 指定的值）：

```bash
curl -i -c cookies.txt -X POST http://localhost:8787/api/auth/setup \
  -H 'Content-Type: application/json' \
  -d '{"username":"admin","displayName":"平台管理员","password":"change-me-please","setupToken":"<setup-token>"}'
```

令牌缺失或错误返回 `403` 与 `setup_token_invalid`；用户表非空后该接口一律返回 `409`。

登录：

```bash
curl -i -c cookies.txt -X POST http://localhost:8787/api/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"username":"admin","password":"change-me-please","remember":true}'
```

后续请求带上 `-b cookies.txt`。会话默认 12 小时；`remember: true` 延长到 7 天。登录失败按“账号 + 连接来源 IP”计数，5 分钟内失败 5 次后返回 `429` 与 `Retry-After`（秒）；限流基于内存，重启清零。

## 容量与报表

| 方法 | 路径 | 权限 | 说明 |
|---|---|---|---|
| GET | `/api/overview` | `view` | KPI、热力图、高风险、待决策、可回收 |
| GET | `/api/resources?domain=&level=&q=` | `view` | 资源列表，可按域、水位、关键字过滤 |
| GET | `/api/resources/{id}` | `view` | 资源详情，含 series / forecast / evidence |
| GET | `/api/resources/{id}/snapshots?days=90` | `view` | 每日容量快照、保留天数与首末日期 |
| GET | `/api/report` | `view` | 当前 ISO 周周报 JSON |
| GET | `/api/report.md` | `view` | 周报 Markdown 下载 |
| GET | `/api/report.html` | `view` | 周报独立 HTML（打印/邮件） |
| POST | `/api/what-if` | `view` | 扩容 / 增长沙盘 |

```bash
curl -b cookies.txt 'http://localhost:8787/api/resources?domain=kubernetes&level=high'
```

`headroomDays` 是由 P95 水位、日均增速和安全余量推导的估算值，不是 SLA 承诺。`evidence` 保留查询、窗口、步长、样本覆盖和计算时间，便于复算。

`growthTrend` 取 `rising` / `flat` / `falling`，由最近 7 天的斜率判定。持平和回落时 `headroomDays` 会停在 `365`，前端与报告改为显示“持平”“回落”，不要把它当作真实余量。上升趋势但增速极慢时才会出现 `> 365 天`。

`series` 里当天仍在累积的点带 `partial: true`；这类点不参与斜率拟合，避免半日样本把增长算成下降。

`/api/resources/{id}/snapshots` 不传 `days` 时使用实例设置里的保留天数；返回的 `points` 按日期升序。快照由采集器在成功查询后写入，重复刷新会覆盖同一天，不会重复计数。响应里的 `partialDate` 指向尚未走完的日期，该日的 `dataQuality` 记为 `partial`。

`POST /api/what-if` 使用严格解码：请求体出现未定义字段会返回 `400` 与字段名，不会静默忽略后继续给结论。

## 任务与导出

| 方法 | 路径 | 权限 | 说明 |
|---|---|---|---|
| GET | `/api/tasks?limit=50` | `view` | 最近任务运行记录，含 `snapshot_daily` 与 `report_weekly` |
| POST | `/api/tasks/run` | `resources:manage` | 立即运行 `snapshot_daily` 或 `report_weekly` |
| GET | `/api/reports?limit=20` | `view` | 周报历史归档（不含正文） |
| GET | `/api/reports/{id}` | `view` | 单个归档，含 Markdown / HTML 原文 |
| GET | `/api/reports/{id}/markdown` | `view` | 归档 Markdown 下载 |
| GET | `/api/reports/{id}/html` | `view` | 归档 HTML，适合打印或邮件 |
| GET | `/api/report.md` | `view` | 当前 ISO 周周报 Markdown |
| GET | `/api/report.html` | `view` | 当前 ISO 周独立 HTML 报告 |

手动运行与定时调度共用同一条任务链路；并发运行同一类任务返回 `409`。`task_runs` 完成后按 `taskHistoryLimit` 裁剪，默认保留最近 500 条。

- 每日快照：按实例设置 `snapshotHour`（默认 02:00，服务器本地时间）运行；服务重启后当天没有成功记录会补跑一次，失败最多重试 3 次。
- 周报：按 `reportHour`（默认 08:00）在每周一生成，先写 `report_archives`，再按 `reportWebhookKind`（`feishu` / `slack` / `json`）推送。Webhook 只保存环境变量名 `reportWebhookEnv`，URL 由进程环境注入；未设置时只归档、不推送。
- 周报推送失败不会丢失正文，归档仍可下载；任务标记失败并按 3 次退避重试。

![任务与报告设置：调度时间、周报开关与 Webhook 环境变量](/screenshots/settings-automation.png)

![周报历史归档与推送状态](/screenshots/reports-archive.png)

## 评审

| 方法 | 路径 | 权限 | 说明 |
|---|---|---|---|
| GET | `/api/reviews?status=` | `view` | 评审列表 |
| GET | `/api/reviews/{id}` | `view` | 评审详情，含资源、证据、时间线 |
| POST | `/api/reviews` | `reviews:write` | 创建评审草稿 |
| PUT | `/api/reviews/{id}` | `reviews:write` | 编辑草稿 |
| DELETE | `/api/reviews/{id}` | `reviews:write` | 删除草稿 |
| POST | `/api/reviews/{id}/transition` | `reviews:write` | 提交、批准、拒绝、执行、撤回、重开 |

创建：

```bash
curl -b cookies.txt -X POST http://localhost:8787/api/reviews \
  -H 'Content-Type: application/json' \
  -d '{
    "title": "payments-api 扩容 40 个 Pod",
    "summary": "按过去 14 天 P95 增速，现有余量不足 21 天；扩容后目标余量 90 天。",
    "action": "scale_up",
    "dueDate": "2026-12-31",
    "resourceIds": ["payments-api"],
    "impact": {
      "costDelta": "+¥3,200/月",
      "riskDelta": "降低",
      "leadTime": "2 天",
      "confidence": "中"
    }
  }'
```

`action`：`scale_up` / `reclaim` / `migrate` / `observe`。

状态变更：

```bash
curl -b cookies.txt -X POST http://localhost:8787/api/reviews/CR-20261213-101121-DE2F/transition \
  -H 'Content-Type: application/json' \
  -d '{"status":"pending","note":"提交审批"}'
```

状态机：

```text
draft ──submit──> pending ──approve──> approved ──execute──> executed
  ▲                  │  │
  │                  │  └──reject──> rejected ──reopen──> draft
  └──────withdraw────┘
```

批准和拒绝需要 `reviews:approve`，当前只有 `admin` 拥有。每次状态变更都会追加时间线并写审计。

## 数据源与连接器

| 方法 | 路径 | 权限 | 说明 |
|---|---|---|---|
| GET | `/api/sources` | `view` | 运行期数据源、覆盖资源、最近同步、健康状态 |
| GET | `/api/connectors` | `view` | 连接器目录、能力、配置 schema、scope |
| GET | `/api/connections` | `view` | 已保存连接列表 |
| POST | `/api/connections` | `sources:manage` | 新建连接 |
| GET/PUT/DELETE | `/api/connections/{id}` | `sources:manage` | 详情 / 更新 / 删除 |
| POST | `/api/connections/test` | `sources:manage` | 使用未保存配置测试 |
| POST | `/api/connections/{id}/test` | `sources:manage` | 测试已保存连接 |
| GET | `/api/connections/{id}/discover` | `view` | 读取上游资源候选（K8s 命名空间或通用清单） |
| POST | `/api/connections/{id}/import` | `resources:manage` | 按 `externalId` 对账写入选中的候选 |
| POST | `/api/connections/{id}/sync` | `resources:manage` | 全量对账：新增 / 更新 / 跳过，上游消失的对象标记 `stale` |
| POST | `/api/inventory/csv/preview` | `resources:manage` | 解析 CSV：返回列、自动映射建议、对账预览（不落库） |
| POST | `/api/inventory/csv/import` | `resources:manage` | 按映射把 CSV 全量对账写入，缺席旧行标记 `stale` |
| POST | `/api/admin/reload` | `sources:manage` | 手动重建 Provider 缓存 |

密钥不通过 API 写入。连接配置只保存环境变量名（如 `usernameEnv` / `passwordEnv`），实际值由部署环境注入。

发现接口返回 `{sourceId, discoveredAt, specs, existingIds, existingExternalIds}`：`existingIds` 是已占用的本地 ID，`existingExternalIds` 是已对账过的上游身份，前端据此区分“新增 / 将更新 / ID 冲突”。导入接口接受 `{ids: []}`（最多 500 个）并返回 `{created, updated, skipped[]}`。

同步接口返回 `{sourceId, syncedAt, created, updated, skipped[], markedStale[]}`：与导入共用对账逻辑，但遍历全部上游对象；带 `origin:<连接>` 且 `externalId` 以 `<连接>:` 开头、本次未出现的资源会被追加 `stale` 标签（不删除），重新出现时标签自动移除。

CSV 接口接受 `{csv, filename?, source?, mapping}`（`mapping` 含 `id,name,domain,type,total,allocated,unit,group,project,env,module,owner,tags`，均为列名）。`preview` 在未给 `mapping.id` 时只返回 `{columns, rowCount, suggestedMapping}`；给出后额外返回 `{sourceId, sourceName, specs, existingIds, existingExternalIds, markedStale, skippedRows[]}`。`import` 要求 `mapping.id`，返回 `{sourceId, sourceName, importedAt, created, updated, skipped[], markedStale, skippedRows[]}`。

导入有三条硬约束：**服务端重新执行 `Discover` 而不是相信前端提交的规格**，避免伪造总量；**身份按 `externalId` 对账**，上游改名更新同一行，本地 ID 被异主资源占用时拒绝覆盖并返回 `skipped[].reason`；**导入的资源不写 `sourceId`**，容量数字仍必须来自指标绑定，发现只补齐“资源从哪来”。

## 资源目录与设置

| 方法 | 路径 | 权限 | 说明 |
|---|---|---|---|
| GET/POST | `/api/resource-specs` | `view` / `resources:manage` | 资源目录列表 / 新建 |
| POST | `/api/resource-specs/batch-bind` | `resources:manage` | 按查询模板批量绑定指标源、查询、窗口与步长 |
| GET/PUT/DELETE | `/api/resource-specs/{id}` | `view` / `resources:manage` | 详情 / 更新 / 删除 |
| GET | `/api/settings` | `view` | 实例设置 |
| PUT | `/api/settings` | `settings:manage` | 更新实例设置 |

设置字段包括 `orgName`、`refreshSeconds`、`defaultTheme`、`retentionDays`、`defaultHeadroomDays`、`snapshotHour`、`reportHour`、`weeklyReportEnabled`、`reportWebhookEnv`、`reportWebhookKind`、`inventorySyncMinutes`（0 = 关闭，5–1440 分钟）、`taskHistoryLimit`（任务历史保留条数，50–5000，默认 500）。调度字段保存后下一次 tick 生效，不需要重启；降低 `taskHistoryLimit` 后保存会立即裁剪旧的 `task_runs`。

批量绑定接受 `{ids, sourceId, query, window?, step?}`：`query` 是含 `{{name}}` / `{{id}}` / `{{nativeId}}` / `{{externalId}}` / `{{group}}` / `{{project}}` / `{{env}}` / `{{module}}` / `{{owner}}` 的模板；必须至少包含一个占位符，数据源必须提供 `metrics` 能力。返回 `{sourceId, updated, ids, skipped[]}`，跳过项给出原因（资源不存在或字段校验失败）。

一个资源可以有指标绑定，也可以只有资源目录（inventory-only）。指标源只回答“用了多少”；总量、分配量、归属来自资源目录。

## 用户与审计

| 方法 | 路径 | 权限 | 说明 |
|---|---|---|---|
| GET/POST | `/api/users` | `users:manage` | 用户列表 / 创建 |
| PUT/DELETE | `/api/users/{id}` | `users:manage` | 更新 / 删除 |
| POST | `/api/users/{id}/password` | `users:manage` | 重置本地密码 |
| GET | `/api/audit?limit=` | `audit:read` | 审计日志 |

最后一个启用管理员不能被降级、停用或删除。停用账号或重置密码会撤销该用户全部会话。

## 错误

| 状态码 | 含义 |
|---|---|
| `400` | 请求体、字段或状态转换参数不合法 |
| `401` | 未登录或会话过期 |
| `403` | 已登录但缺少权限，或 Origin 校验失败 |
| `404` | 资源 / 评审 / 用户不存在 |
| `409` | 状态冲突，例如非法评审状态转换 |
| `503` | 需要 SQLite store 的写操作未启用 |

错误响应：

```json
{ "error": "只有管理员可以批准或拒绝评审" }
```

# API

JSON over HTTP, same-origin by default, authenticated with an HttpOnly cookie. Every endpoint except the public ones requires a session; writes also require a same-origin `Origin`.

- Base URL: `http://localhost:8787`
- Content type: `application/json`
- Cookie: `tidemargin_session`
- Permissions: `view`, `sources:manage`, `resources:manage`, `settings:manage`, `users:manage`, `reviews:write`, `reviews:approve`, `audit:read`

## Authentication

| Method | Path | Access | Purpose |
|---|---|---|---|
| GET | `/api/health` | public | mode, storage, managed, version, timezone, timezoneOffsetMinutes, timezoneId |
| GET | `/metrics` | public | TideMargin Prometheus metrics |
| GET | `/api/auth/status` | public | setup state, `setupTokenRequired`, session state, LDAP enabled |
| POST | `/api/auth/setup` | empty user table | create the first administrator; requires `setupToken` |
| POST | `/api/auth/login` | public | local or LDAP login; returns `429` + `Retry-After` after 5 failures for the same account + peer within 5 minutes |
| POST | `/api/auth/logout` | session | revoke the session |
| GET | `/api/auth/me` | session | current user and permissions |

First-run setup (the token comes from the startup log line `setup token: ...`, or from `TIDEMARGIN_SETUP_TOKEN` / `-setup-token`):

```bash
curl -i -c cookies.txt -X POST http://localhost:8787/api/auth/setup \
  -H 'Content-Type: application/json' \
  -d '{"username":"admin","displayName":"Platform admin","password":"change-me-please","setupToken":"<setup-token>"}'
```

A missing or wrong token returns `403 setup_token_invalid`; once the user table is non-empty the endpoint returns `409`.

```bash
curl -i -c cookies.txt -X POST http://localhost:8787/api/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"username":"admin","password":"change-me-please","remember":true}'
```

Sessions last 12 hours, or 7 days with `remember: true`. Failed logins are counted per account + connecting peer; after 5 failures within 5 minutes the endpoint returns `429` with `Retry-After` (seconds). Counters are in memory and reset on restart.

## Capacity

| Method | Path | Permission | Purpose |
|---|---|---|---|
| GET | `/api/overview` | `view` | KPIs, heatmap, top risks, pending reviews, reclaim |
| GET | `/api/resources?domain=&level=&q=` | `view` | filter the resource list |
| GET | `/api/resources/{id}` | `view` | series, forecast and evidence for one resource |
| GET | `/api/resources/{id}/snapshots?days=90` | `view` | daily snapshots, retention and date range |
| GET | `/api/report` | `view` | current ISO-week report JSON |
| GET | `/api/report.md` | `view` | Markdown report download |
| GET | `/api/report.html` | `view` | standalone HTML report for print/email |
| POST | `/api/what-if` | `view` | scale / growth scenario |

`headroomDays` is an estimate derived from P95 level, daily growth and safety margin, not an SLA guarantee. `evidence` keeps the query, window, step, sample coverage and computation time.

`growthTrend` is `rising`, `flat` or `falling`, derived from the last seven days of slope. When a resource is flat or falling, `headroomDays` stays pinned at `365` and the UI/report shows "flat" or "falling" instead; do not read it as a real forecast. `> 365 天` only appears for a rising resource that grows very slowly.

Points in `series` that are still accumulating carry `partial: true`. They are excluded from the slope fit so half a day of samples cannot turn growth into a decline.

`/api/resources/{id}/snapshots` uses the instance retention setting when `days` is omitted; `points` are ordered by date. The collector upserts one row per resource per day, so repeated refreshes do not duplicate history. `partialDate` marks the date that is still filling up, and that row is stored with `dataQuality: partial`.

`POST /api/what-if` decodes strictly: an unknown field returns `400` with the field name instead of being dropped silently and still producing a verdict.

## Tasks and exports

| Method | Path | Permission | Purpose |
|---|---|---|---|
| GET | `/api/tasks?limit=50` | `view` | recent runs, including `snapshot_daily` and `report_weekly` |
| POST | `/api/tasks/run` | `resources:manage` | run `snapshot_daily` or `report_weekly` now |
| GET | `/api/reports?limit=20` | `view` | weekly report archive (metadata only) |
| GET | `/api/reports/{id}` | `view` | one archive with Markdown / HTML bodies |
| GET | `/api/reports/{id}/markdown` | `view` | archived Markdown download |
| GET | `/api/reports/{id}/html` | `view` | archived HTML for print or email |
| GET | `/api/report.md` | `view` | current ISO-week Markdown |
| GET | `/api/report.html` | `view` | current ISO-week standalone HTML |

Manual and scheduled runs share the same task path. A concurrent run of the same task returns `409`. Finished runs trim `task_runs` to `taskHistoryLimit` newest rows (default 500).

- Daily snapshots run at `snapshotHour` (default 02:00 server-local), catch up once after a restart when today has no successful run, and retry a failed run up to three times.
- Weekly reports run on Monday at `reportHour` (default 08:00). The report is written to `report_archives` before delivery, then sent according to `reportWebhookKind` (`feishu` / `slack` / `json`). Only the environment variable name `reportWebhookEnv` is stored; the URL is injected at deploy time. With no URL, the report is archived without delivery.
- A webhook failure keeps the archived document downloadable and marks the task failed for the retry path.

![Task and report settings: schedule, weekly toggle and webhook env var](/screenshots/settings-automation.png)

![Weekly report archive and delivery status](/screenshots/reports-archive.png)

## Reviews

| Method | Path | Permission | Purpose |
|---|---|---|---|
| GET | `/api/reviews?status=` | `view` | list reviews |
| GET | `/api/reviews/{id}` | `view` | review detail, evidence and timeline |
| POST | `/api/reviews` | `reviews:write` | create a draft |
| PUT | `/api/reviews/{id}` | `reviews:write` | edit a draft |
| DELETE | `/api/reviews/{id}` | `reviews:write` | delete a draft |
| POST | `/api/reviews/{id}/transition` | `reviews:write` | submit, approve, reject, execute, withdraw, reopen |

```bash
curl -b cookies.txt -X POST http://localhost:8787/api/reviews \
  -H 'Content-Type: application/json' \
  -d '{
    "title": "Scale payments-api by 40 pods",
    "summary": "P95 growth leaves less than 21 days of headroom; target 90 days after the change.",
    "action": "scale_up",
    "dueDate": "2026-12-31",
    "resourceIds": ["payments-api"],
    "impact": {
      "costDelta": "+$450/month",
      "riskDelta": "lower",
      "leadTime": "2 days",
      "confidence": "medium"
    }
  }'
```

`action`: `scale_up` / `reclaim` / `migrate` / `observe`.

```text
draft ──submit──> pending ──approve──> approved ──execute──> executed
  ▲                  │  │
  │                  │  └──reject──> rejected ──reopen──> draft
  └──────withdraw────┘
```

Approval and rejection require `reviews:approve`, currently granted to `admin` only. Every transition appends to the timeline and writes an audit event.

## Sources, resources and settings

| Method | Path | Permission | Purpose |
|---|---|---|---|
| GET | `/api/sources` | `view` | runtime sources and health |
| GET | `/api/connectors` | `view` | connector catalog and config schema |
| GET/POST | `/api/connections` | `view` / `sources:manage` | list / create a source |
| GET/PUT/DELETE | `/api/connections/{id}` | `sources:manage` | read / update / delete |
| POST | `/api/connections/test` | `sources:manage` | test unsaved config |
| POST | `/api/connections/{id}/test` | `sources:manage` | test a saved source |
| GET | `/api/connections/{id}/discover` | `view` | list upstream resource candidates (Kubernetes or generic inventory) |
| POST | `/api/connections/{id}/import` | `resources:manage` | reconcile selected candidates by `externalId` |
| POST | `/api/connections/{id}/sync` | `resources:manage` | reconcile everything; tag vanished objects `stale` |
| POST | `/api/admin/reload` | `sources:manage` | rebuild the provider cache |
| GET/POST | `/api/resource-specs` | `view` / `resources:manage` | resource catalog |
| POST | `/api/resource-specs/batch-bind` | `resources:manage` | bind metrics source, query, window and step from a template across many resources |
| GET/PUT/DELETE | `/api/resource-specs/{id}` | `view` / `resources:manage` | one catalog entry |
| GET | `/api/settings` | `view` | instance settings |
| PUT | `/api/settings` | `settings:manage` | update settings |

Batch bind accepts `{ids, sourceId, query, window?, step?}` where `query` is a template using `{{name}}`, `{{id}}`, `{{nativeId}}`, `{{externalId}}`, `{{group}}`, `{{project}}`, `{{env}}`, `{{module}}` or `{{owner}}`; at least one placeholder is required and the source must advertise `metrics`. It returns `{sourceId, updated, ids, skipped[]}` with a reason per skipped row.

Settings include `orgName`, `refreshSeconds`, `defaultTheme`, `retentionDays`, `defaultHeadroomDays`, `snapshotHour`, `reportHour`, `weeklyReportEnabled`, `reportWebhookEnv`, `reportWebhookKind`, `inventorySyncMinutes` (0 = off, 5–1440 minutes) and `taskHistoryLimit` (50–5000, default 500). Schedule changes take effect on the next tick without a restart; lowering `taskHistoryLimit` prunes old `task_runs` rows as soon as settings are saved.

Credentials are not written through the API. A source stores environment variable names (`usernameEnv`, `passwordEnv`); the deployment injects the values.

Discovery returns `{sourceId, discoveredAt, specs, existingIds, existingExternalIds}`: `existingIds` are occupied local IDs, `existingExternalIds` are upstream identities already reconciled, which lets the UI separate new rows from updates and ID conflicts. Import takes `{ids: []}` (max 500) and returns `{created, updated, skipped[]}`.

Sync returns `{sourceId, syncedAt, created, updated, skipped[], markedStale[]}`. It shares reconciliation with import but walks every upstream object; a resource tagged `origin:<connection>` whose `externalId` starts with `<connection>:` and is missing from the response gets the `stale` tag (never deleted), and the tag clears when the object returns.

The CSV endpoints accept `{csv, filename?, source?, mapping}` where `mapping` holds column names for `id,name,domain,type,total,allocated,unit,group,project,env,module,owner,tags`. `preview` without `mapping.id` returns only `{columns, rowCount, suggestedMapping}`; with it, it adds `{sourceId, sourceName, specs, existingIds, existingExternalIds, markedStale, skippedRows[]}`. `import` requires `mapping.id` and returns `{sourceId, sourceName, importedAt, created, updated, skipped[], markedStale, skippedRows[]}`.

Three rules are deliberate: the server **re-runs `Discover` instead of trusting the submitted specs**, so a client cannot invent capacity; **identity is reconciled by `externalId`**, so a rename updates the same row and a local ID owned by a different upstream identity is rejected with `skipped[].reason`; and imported resources keep `sourceId` empty, so usage still has to come from a metrics binding.

## Users and audit

| Method | Path | Permission | Purpose |
|---|---|---|---|
| GET/POST | `/api/users` | `users:manage` | list / create users |
| PUT/DELETE | `/api/users/{id}` | `users:manage` | update / delete a user |
| POST | `/api/users/{id}/password` | `users:manage` | reset a local password |
| GET | `/api/audit?limit=` | `audit:read` | audit events |

The last enabled admin cannot be demoted, disabled or deleted. Disabling an account or resetting a password revokes all of its sessions.

## Errors

| Status | Meaning |
|---|---|
| `400` | invalid body, fields or transition |
| `401` | no session or expired session |
| `403` | missing permission or origin check failed |
| `404` | resource, review or user not found |
| `409` | state conflict |
| `503` | a write requires the SQLite store and it is unavailable |

```json
{ "error": "只有管理员可以批准或拒绝评审" }
```

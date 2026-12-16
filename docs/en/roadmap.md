# Roadmap

TideMargin is built in small, verifiable increments. Versions are released as Git tags and GitHub Releases; this page describes direction, not a promise of dates.

## Shipped

- **Capacity model**: cross-domain resources, P95 water level, headroom days, data quality, reclaim candidates.
- **Sources**: Prometheus / VictoriaMetrics, multi-source bindings, SQLite resource catalog, connector registry.
- **Management console**: overview, resources, reviews, weekly report, sources, settings, light and dark themes.
- **Identity**: local accounts, LDAP / AD, sessions, RBAC, user management, audit.
- **Review workflow**: persistent drafts, submit, approve/reject, execute, withdraw/reopen, timeline.
- **Daily snapshots**: per-resource P95/Max water level, retention enforcement, history-aware trend and forecast, and a resource history table.
- **Task operations**: a persisted task-run log, configurable daily snapshot hour with three retries, and a manual run path from the task center.
- **Report delivery**: dynamic ISO-week reports, scheduled Monday generation, archive with Markdown/HTML, and Feishu / Slack / generic-JSON webhooks.
- **Safe bootstrap**: one-time setup token (pinned via `TIDEMARGIN_SETUP_TOKEN` or generated and logged at startup) plus login failure throttling.
- **Kubernetes and demo**: Helm chart, multi-arch GHCR image, verified Docker/Compose setup and a one-command demo stack with seeded Prometheus.

## Next

### Operational depth

- PostgreSQL store implementation for multi-instance deployments.

### Connector depth

1. Kubernetes API / kube-state-metrics: discover namespaces and requests/limits.
2. CMDB adapters: BlueKing CMDB, NetBox.
3. Cloud monitoring: CloudWatch, Azure Monitor, GCP, Alibaba Cloud.
4. MySQL / Redis / Ceph: reuse existing exporters.
5. ITSM: create a change ticket after approval and write back the execution result.

### Identity depth

- LDAP group → role mapping.
- Approval groups by project/domain.
- OIDC / OAuth2 for enterprise SSO.

## Non-goals

- A general monitoring, logging or alerting platform.
- A CMDB master-data product; CMDB is an input.
- A cloud billing / FinOps system.
- An autoscaling executor; TideMargin produces the review and recommendation, execution stays in existing automation.

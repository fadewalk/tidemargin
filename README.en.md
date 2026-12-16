<div align="center">
  <img src="docs/public/logo.svg" width="76" alt="TideMargin logo">
  <h1>TideMargin</h1>
  <p><strong>Capacity review, not another capacity dashboard.</strong></p>
  <p>One model for VMs, Kubernetes, Redis, MySQL, Ceph and physical capacity:<br>how many days are left, who owns it, and what happens next — captured as an approvable, auditable review.</p>

  <a href="https://fadewalk.github.io/tidemargin/en/">Docs</a> · <a href="https://fadewalk.github.io/tidemargin/en/getting-started.html">Getting started</a> · <a href="https://fadewalk.github.io/tidemargin/en/architecture.html">Architecture</a> · <a href="https://github.com/fadewalk/tidemargin/releases">Releases</a> · <a href="README.md">简体中文</a>
</div>

## Why TideMargin

`TideMargin` combines tide level with a safety margin: the waterline you observe, and the headroom you still have.

Most capacity tools stop at monitoring:

- Prometheus tells you CPU is at 78%, but not who owns that 78%, how many days it buys, or whether 40 more pods is the right move.
- Forecasting can say “90% in three weeks”, but not “should this be approved, for how much, and who signs off”.
- Kubernetes tools only know Kubernetes; DCIM only knows racks; FinOps only knows bills. Real capacity is cross-domain.

TideMargin starts from a different premise: **forecasting is a commodity; review is not.** It focuses on four things:

1. **Cross-domain normalization** — compute, storage, cache and databases share one capacity language.
2. **Headroom first** — the primary metric is days left, not percent used.
3. **Evidence chain** — every conclusion links back to its query, window, sample coverage and thresholds.
4. **Review loop** — scaling, reclaiming and migration are decisions with impact, approval and an audit trail.

## Architecture

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/public/architecture-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="docs/public/architecture-light.svg">
  <img alt="TideMargin architecture: React SPA, Go API, auth and RBAC, review workflow, SQLite, connector registry, Prometheus" src="docs/public/architecture-light.svg" width="720">
</picture>

One binary, embedded frontend, SQLite by default. Metrics stay in Prometheus / VictoriaMetrics; TideMargin stores the resource catalog, reviews, users and audit events. Connectors expose a server-side descriptor so the UI can render configuration forms without a bespoke page.

Open the [interactive architecture explorer](https://fadewalk.github.io/tidemargin/architecture-explorer.html) for components, dependencies and source evidence.

## What it answers

| Question | Output |
|---|---|
| How many days are left? | P95 level + daily growth + safety margin → `headroomDays` |
| Can I trust this? | Query, window, step, sample coverage and thresholds as evidence |
| Who owns it? | Cross-domain group / project / env / module / owner |
| What next? | Scale / reclaim / migrate reviews with impact and approval timeline |

## Current capabilities

- **Capacity model**: CPU, memory, disk, Redis, MySQL, Ceph, GPU, MQ, object storage and custom domains.
- **Daily snapshots**: per-resource history persisted in SQLite with retention; trend and forecast use history so a source outage does not erase evidence.
- **Tasks and reports**: a task center with daily snapshot runs, weekly reports, retries and manual runs; reports are archived before webhook delivery and remain downloadable as Markdown or standalone HTML.
- **Sources**: multiple Prometheus / VictoriaMetrics instances; SQLite resource catalog; Kubernetes, generic inventory (CMDB) and CSV fallback import with discovery, full sync, scheduled reconciliation and `stale` marking, batch metric binding, configured by field mapping with no vendor lock-in.
- **Review workflow**: `draft → pending → approved / rejected → executed`, audited at every transition.
- **Identity**: local accounts, LDAP / AD, HttpOnly sessions, `admin / editor / viewer` RBAC, user and audit management.
- **Console**: overview, resources, reviews, weekly report, sources, settings, users and permissions; light and dark themes.

## Quick start

Requirements: Go 1.22+, Node 20+.

```bash
make build
./bin/tidemargin
# open http://localhost:8787
```

The first start imports `capacity.example.yaml` into a fresh database with example resources and prints a one-time setup token in the startup log (or pin it with `TIDEMARGIN_SETUP_TOKEN`), then asks you to enter that token and create the first administrator in the browser.

Docker / one-command demo:

```bash
docker build -t tidemargin .
docker run --rm -p 8787:8787 -v tidemargin-data:/data tidemargin

# or try the full demo: Prometheus with 30 days of synthetic metrics + TideMargin
docker compose -f docker-compose.demo.yml up -d --build
# open http://127.0.0.1:8787, setup token: tidemargin-demo
```

Kubernetes uses `deploy/helm/tidemargin`. See [deployment](https://fadewalk.github.io/tidemargin/en/deployment.html) for LDAP, reverse proxy, Helm and backups.

## Documentation

| Document | Contents |
|---|---|
| <a href="https://fadewalk.github.io/tidemargin/en/getting-started.html">Getting started</a> | Local run, first admin, Prometheus demo data |
| <a href="https://fadewalk.github.io/tidemargin/en/architecture.html">Architecture</a> | Control plane, data flow, storage, connector contract |
| [Data sources](https://fadewalk.github.io/tidemargin/en/data-sources.html) | Connector metadata, scopes, multi-source merge, failure behavior |
| [API](https://fadewalk.github.io/tidemargin/en/api.html) | Auth, resources, reviews, connectors, users and audit |
| [Identity and access](https://fadewalk.github.io/tidemargin/en/security.html) | Local accounts, LDAP, RBAC, sessions and audit |
| [Roadmap](https://fadewalk.github.io/tidemargin/en/roadmap.html) | Shipped capabilities and next milestones |

## Versioning

Versions live in Git tags and [GitHub Releases](https://github.com/fadewalk/tidemargin/releases); changes are recorded in [CHANGELOG](CHANGELOG.md). The README does not pin a version.

## Security and license

Put an HTTPS reverse proxy in front of production deployments, and finish admin setup before exposing the port. Report vulnerabilities privately per [SECURITY.md](SECURITY.md).

Apache-2.0, see [LICENSE](LICENSE).

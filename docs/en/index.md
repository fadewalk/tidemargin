---
layout: home
title: Capacity review, not another dashboard

hero:
  name: TideMargin
  text: Capacity review, not another dashboard
  tagline: One capacity language, headroom in days, an evidence chain, and an approval loop. Answer what is left, who owns it, and what happens next.
  image:
    src: /screenshots/overview.png
    alt: TideMargin capacity overview
  actions:
    - theme: brand
      text: Get started
      link: /en/getting-started
    - theme: alt
      text: Architecture
      link: /en/architecture

features:
  - icon: 🌊
    title: Cross-domain capacity
    details: VMs, Kubernetes, Redis, MySQL, Ceph and physical capacity share one Resource model instead of five disconnected views.
  - icon: ⏳
    title: Headroom first
    details: P95 level, daily growth and safety margin produce headroomDays — a metric closer to the decision than “78% used”.
  - icon: 🔍
    title: Evidence you can replay
    details: Every conclusion carries its query, window, step, sample coverage and thresholds.
  - icon: 🗂️
    title: Snapshots that persist
    details: Daily aggregates land in resource_snapshots, retention is enforced, and trend/forecast use history even when a source goes stale.
  - icon: 🗓️
    title: Tasks and reports
    details: Daily snapshot runs have status, retries and history; ISO-week reports export as Markdown or standalone HTML.
  - icon: ✅
    title: Review loop
    details: Scale, reclaim and migrate through draft → pending → approved / rejected → executed, with a complete timeline.
  - icon: 🔐
    title: Identity and access
    details: Local accounts, LDAP / AD, HttpOnly sessions, three-role RBAC, user management and audit logs.
  - icon: 🔌
    title: Metadata-driven connectors
    details: A connector descriptor declares capabilities, config fields and scopes; the UI renders the form.
---

<div class="tm-strip">
  <a href="./getting-started.html"><strong>Run it in 5 minutes</strong><span>One binary, SQLite, demo catalog included</span></a>
  <a href="./architecture.html"><strong>See the control plane</strong><span>SPA, API, auth, review, connectors and storage</span></a>
  <a href="./api.html"><strong>Automate a review</strong><span>Auth, resources, reviews, users and audit</span></a>
</div>

## Start here

TideMargin is not a bigger monitoring dashboard. It turns a capacity judgement into a reviewable record: **who owns the resource, what evidence supports the call, what action is proposed, who approved it, and when it was executed.**

A useful reading order:

1. [Getting started](./getting-started.md): run locally, create the first admin, connect Prometheus.
2. [Architecture](./architecture.md): why the resource catalog and metrics are two separate lines.
3. [API](./api.md): wire reviews into an existing change process.

> The project is under active development. Versions live in Git tags and GitHub Releases; this site does not pin a “latest version”.

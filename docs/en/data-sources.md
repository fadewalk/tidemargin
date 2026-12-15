# Data sources and connectors

## Boundary

A metric source answers only “how much is used”. Total capacity, allocation, ownership and thresholds come from the resource catalog in SQLite. Mixing those facts into Prometheus queries makes capacity impossible to audit.

## Current contract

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
```

`InventoryConnector` is implemented by the Kubernetes adapter and the generic HTTP inventory adapter; cloud discovery will use the same seam.

Rules:

- **One binding, one series.** Aggregation belongs in the query, not in a silent sum over multiple pods or clusters.
- **Align the window to the step.** Otherwise Prometheus range evaluation can return an empty result because of the 5-minute lookback.
- **Aggregate per UTC day** and compute P95/Max.
- **Record data quality** as `samples / expected`.
- **Never turn a missing sample into zero.** A failed query produces `unknown` with an error state.

## Metadata-driven configuration

Each connector registers a `Descriptor` with capabilities, config fields, required scopes and documentation. The frontend renders the form from that descriptor, so adding a connector does not require a new bespoke page.

Source rows store:

- stable fields: `url`, `timeout`, `enabled`;
- references to credentials: `usernameEnv`, `passwordEnv`;
- connector-specific options as a JSON map.

The database never stores the credential values.

## Current adapters

| Source | Provides | Status |
|---|---|---|
| SQLite resource catalog | resources, ownership, thresholds, query bindings | available |
| Prometheus | metrics | available, multi-source |
| VictoriaMetrics | metrics (Prometheus-compatible API) | available |
| Kubernetes API | inventory (namespaces + quotas) | available, discovery only |
| kube-state-metrics | metrics | planned |
| CMDB / inventory (any REST/JSON) | inventory + ownership | available (beta), declarative mapping |
| Cloud monitoring (CloudWatch / Azure / GCP / Alibaba Cloud) | metrics | planned |
| MySQL / Redis / Ceph exporters | metrics | planned, reuse existing exporters |
| ITSM / change systems | review execution result | planned |

## Generic inventory / CMDB: mapping, not adapters

The `http-inventory` connector targets any CMDB or asset system that can return a JSON list. It contains no vendor code: endpoint, paging, identity and capacity fields, and ownership paths are all declared by the operator. BlueKing, NetBox and in-house platforms are just different configurations of the same mapping.

Three rules matter:

- **`externalId` is identity.** A rename updates the same row; a local ID owned by a different upstream identity is rejected, never overwritten.
- **Allocated is not used.** CMDB allocation is display-only; water level still comes from metrics.
- **No vendor plugins.** Signing, non-JSON protocols and nested expansion wait for a real second need.

See [CMDB and inventory sources](/en/cmdb-integration) for the full field reference, reconciliation matrix and operating rules.

## Relationship to Gengfu / KeepHQ

TideMargin borrows engineering patterns — provider metadata, config schema, scope checks, health checks and a registry — but not the alert/incident domain model, webhook delivery, deduplication or Python dynamic imports. The registry is a Go static registry; the domain model stays capacity-specific.

The practical difference: KeepHQ is built around alert routing and incident workflows; TideMargin is built around a capacity decision and its evidence.

## Why not just use Prometheus + forecasting?

Prometheus can tell you a level and a trend. It cannot tell you who owns the resource, whether the capacity request is approved, what the cost/risk impact is, or which change ticket executed it. TideMargin keeps that decision layer separate from the metric layer.

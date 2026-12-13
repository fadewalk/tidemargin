package connector

import (
	"context"
	"time"

	"github.com/fadewalk/tidemargin/internal/model"
)

// RangeQuery asks a source for one metric over a time window.
type RangeQuery struct {
	Query string
	Start time.Time
	End   time.Time
	Step  time.Duration
}

// RangeResult is already normalized: daily P95/Max points plus the evidence
// needed to audit how they were produced.
type RangeResult struct {
	Points     []model.Point
	Samples    int
	Expected   int
	ComputedAt time.Time
}

// Connector is the narrow base contract. A connector is a facts adapter, not
// an alert pipeline: it discovers or measures, and it can always answer whether
// its upstream is reachable.
type Connector interface {
	ID() string
	Kind() string
	Health(ctx context.Context) error
}

// MetricsConnector reads a time series and returns evidence-backed points.
type MetricsConnector interface {
	Connector
	QueryRange(ctx context.Context, q RangeQuery) (RangeResult, error)
}

// InventoryConnector discovers resource specs (inventory + ownership). It is
// intentionally not implemented by Prometheus; keeping it separate prevents a
// metrics adapter from pretending to know who owns a host.
type InventoryConnector interface {
	Connector
	Discover(ctx context.Context) ([]model.ResourceSpec, error)
}

// Package connector defines the seam between Waterline and the systems that
// hold capacity facts. Prometheus is one implementation, not the model.
package connector

import (
	"context"
	"time"

	"waterline/internal/model"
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

// Connector is the minimal contract. Inventory, ownership and billing sources
// can implement different interfaces later; metrics sources share this one.
type Connector interface {
	ID() string
	Kind() string
	Health(ctx context.Context) error
	QueryRange(ctx context.Context, q RangeQuery) (RangeResult, error)
}

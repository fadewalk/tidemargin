// Package capacity contains the small set of calculations TideMargin treats as
// product logic: water-line classification, headroom projection and data
// quality. Everything else is plumbing.
package capacity

import (
	"math"

	"github.com/fadewalk/tidemargin/internal/model"
)

const (
	// SafetyMargin is the default fraction of nameplate capacity an operator
	// is willing to use before calling the resource full. 0.9 means "keep 10%
	// for failure domains, rolling upgrades and surprise". A resource can
	// override it in capacity.yaml.
	SafetyMargin = 0.9

	// MaxHeadroomDays caps "infinite" headroom so the UI stays honest.
	MaxHeadroomDays = 365

	// MinGrowthPerDay is the noise floor. Below this we treat the resource
	// as flat rather than projecting a fake exhaustion date.
	MinGrowthPerDay = 0.01
)

// Classify turns a water level into a decision band. It uses strict
// inequalities so that a value exactly on the low watermark is already
// "normal": the watermark is a boundary, not a target.
func Classify(waterLevel float64, t model.Threshold) model.Level {
	if waterLevel <= 0 || math.IsNaN(waterLevel) {
		return model.LevelUnknown
	}
	if waterLevel < t.Low {
		return model.LevelLow
	}
	if waterLevel > t.High {
		return model.LevelHigh
	}
	return model.LevelNormal
}

// Trend classifies a slope against the noise floor. A flat resource is not a
// resource with "365 days of headroom"; it simply is not growing, and the UI
// and the weekly report must say that instead of printing a capped number.
func Trend(slopePerDay float64) string {
	switch {
	case slopePerDay > MinGrowthPerDay:
		return model.TrendRising
	case slopePerDay < -MinGrowthPerDay:
		return model.TrendFalling
	default:
		return model.TrendFlat
	}
}

// HeadroomDays answers the only question an operator really asks: how many
// days until this resource reaches its usable ceiling at the current growth
// rate? It returns 0 when already full and MaxHeadroomDays when flat.
func HeadroomDays(total, used, growthPerDay float64) int {
	return HeadroomDaysWithMargin(total, used, growthPerDay, SafetyMargin)
}

// HeadroomDaysWithMargin is HeadroomDays with a per-resource safety margin.
// A zero or invalid margin falls back to the platform default so a missing
// config field cannot silently make a resource look safer than it is.
func HeadroomDaysWithMargin(total, used, growthPerDay, safetyMargin float64) int {
	if safetyMargin <= 0 || safetyMargin > 1 {
		safetyMargin = SafetyMargin
	}
	usable := total * safetyMargin
	if total <= 0 {
		return 0
	}
	if used >= usable {
		return 0
	}
	if growthPerDay <= MinGrowthPerDay {
		return MaxHeadroomDays
	}
	days := int(math.Floor((usable - used) / growthPerDay))
	if days > MaxHeadroomDays {
		return MaxHeadroomDays
	}
	if days < 0 {
		return 0
	}
	return days
}

// DataQuality grades sample coverage. A capacity system that silently turns
// missing data into zero is worse than no capacity system.
func DataQuality(samples, expected int) string {
	if expected <= 0 {
		return "stale"
	}
	ratio := float64(samples) / float64(expected)
	switch {
	case ratio >= 0.95:
		return "good"
	case ratio >= 0.6:
		return "partial"
	default:
		return "stale"
	}
}

// Reclaimable estimates how much allocation can be returned for a low-water
// resource without touching its observed peak. For non-container resources we
// fall back to the gap between allocation and usage.
func Reclaimable(r model.Resource) float64 {
	if r.Level != model.LevelLow || r.Allocated <= r.Used {
		return 0
	}
	// Keep a 30% buffer over the observed p95 before reclaiming.
	target := r.Used * 1.3
	if target >= r.Allocated {
		return 0
	}
	return math.Round((r.Allocated-target)*10) / 10
}

package capacity

import (
	"math"
	"testing"

	"github.com/fadewalk/tidemargin/internal/model"
)

func TestClassify(t *testing.T) {
	th := model.Threshold{Low: 40, High: 80}
	cases := []struct {
		level float64
		want  model.Level
	}{
		{0, model.LevelUnknown},
		{math.NaN(), model.LevelUnknown},
		{39.9, model.LevelLow},
		{40, model.LevelNormal},
		{80, model.LevelNormal},
		{80.1, model.LevelHigh},
	}
	for _, c := range cases {
		if got := Classify(c.level, th); got != c.want {
			t.Errorf("Classify(%v) = %q, want %q", c.level, got, c.want)
		}
	}
}

func TestHeadroomDays(t *testing.T) {
	cases := []struct {
		name         string
		total, used  float64
		growthPerDay float64
		want         int
	}{
		{"linear", 100, 50, 1, 40},
		{"already full", 100, 90, 1, 0},
		{"flat", 100, 10, 0.001, MaxHeadroomDays},
		{"zero total", 0, 0, 1, 0},
		{"over capacity", 100, 99, 10, 0},
		{"capped", 10000, 0, 0.02, MaxHeadroomDays},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := HeadroomDays(c.total, c.used, c.growthPerDay); got != c.want {
				t.Errorf("HeadroomDays(%v,%v,%v) = %d, want %d", c.total, c.used, c.growthPerDay, got, c.want)
			}
		})
	}
}

func TestHeadroomDaysWithMargin(t *testing.T) {
	if got := HeadroomDaysWithMargin(100, 50, 1, 0.8); got != 30 {
		t.Fatalf("margin 0.8 = %d, want 30", got)
	}
	if got := HeadroomDaysWithMargin(100, 50, 1, 1.5); got != 40 {
		t.Fatalf("invalid margin should fall back to default, got %d", got)
	}
}

func TestDataQuality(t *testing.T) {
	cases := []struct {
		samples, expected int
		want              string
	}{
		{100, 100, "good"},
		{95, 100, "good"},
		{94, 100, "partial"},
		{60, 100, "partial"},
		{59, 100, "stale"},
		{0, 0, "stale"},
	}
	for _, c := range cases {
		if got := DataQuality(c.samples, c.expected); got != c.want {
			t.Errorf("DataQuality(%d,%d) = %q, want %q", c.samples, c.expected, got, c.want)
		}
	}
}

func TestReclaimable(t *testing.T) {
	low := model.Resource{Level: model.LevelLow, Allocated: 100, Used: 50}
	if got := Reclaimable(low); got != 35 {
		t.Errorf("Reclaimable(low) = %v, want 35", got)
	}

	normal := low
	normal.Level = model.LevelNormal
	if got := Reclaimable(normal); got != 0 {
		t.Errorf("Reclaimable(normal) = %v, want 0", got)
	}

	tight := model.Resource{Level: model.LevelLow, Allocated: 60, Used: 50}
	if got := Reclaimable(tight); got != 0 {
		t.Errorf("Reclaimable(tight) = %v, want 0", got)
	}
}

func TestTrend(t *testing.T) {
	cases := []struct {
		slope float64
		want  string
	}{
		{1.2, model.TrendRising},
		{MinGrowthPerDay / 2, model.TrendFlat},
		{0, model.TrendFlat},
		{-MinGrowthPerDay * 2, model.TrendFalling},
	}
	for _, c := range cases {
		if got := Trend(c.slope); got != c.want {
			t.Errorf("Trend(%v) = %q, want %q", c.slope, got, c.want)
		}
	}
}

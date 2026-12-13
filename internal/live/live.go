// Package live overlays real metrics onto the demo inventory. It is a bridge,
// not the final architecture: inventory should eventually come from a CMDB,
// but keeping the resource catalog explicit makes the connector testable.
package live

import (
	"context"
	"math"
	"sync"
	"time"

	"waterline/internal/capacity"
	"waterline/internal/connector"
	"waterline/internal/demo"
	"waterline/internal/model"
)

// Provider collects one consistent snapshot and caches it briefly. A page
// render must not trigger 14 independent Prometheus queries with different
// evaluation times.
type Provider struct {
	conn    connector.Connector
	refresh time.Duration
	base    []model.Resource
	reviews []model.Review

	mu       sync.Mutex
	cached   *model.Dataset
	cachedAt time.Time
}

func New(conn connector.Connector, refresh time.Duration) *Provider {
	if refresh <= 0 {
		refresh = 30 * time.Second
	}
	return &Provider{
		conn: conn, refresh: refresh,
		base: demo.Resources(), reviews: demo.Reviews(),
	}
}

func (p *Provider) Snapshot(ctx context.Context) model.Dataset {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cached != nil && time.Since(p.cachedAt) < p.refresh {
		return *p.cached
	}
	ds := p.collect(ctx)
	p.cached = &ds
	p.cachedAt = time.Now()
	return ds
}

func (p *Provider) collect(ctx context.Context) model.Dataset {
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()

	resources := make([]model.Resource, len(p.base))
	copy(resources, p.base)
	byID := make(map[string]int, len(resources))
	for i, r := range resources {
		byID[r.ID] = i
	}

	now := time.Now().UTC()
	start := now.AddDate(0, 0, -30)
	liveCount := 0
	var lastErr error
	for _, b := range Bindings {
		i, ok := byID[b.ResourceID]
		if !ok {
			continue
		}
		res, err := p.conn.QueryRange(ctx, connector.RangeQuery{
			Query: b.Query, Start: start, End: now, Step: time.Hour,
		})
		if err != nil {
			lastErr = err
			continue
		}
		resources[i] = apply(resources[i], res, p.conn.ID(), p.conn.Kind())
		if len(res.Points) > 0 {
			liveCount++
		}
	}

	status := "ok"
	note := "只读查询 30 天、1h 步长的指标，按天聚合 P95/Max。"
	if lastErr != nil {
		status = "degraded"
		note = "部分查询失败，未成功的资源保留示例值：" + lastErr.Error()
	}

	sources := []model.DataSource{
		{
			ID: p.conn.ID(), Name: "Prometheus / VictoriaMetrics", Kind: p.conn.Kind(), Role: "metrics",
			Status: status, Resources: liveCount,
			LastSync: now.Format(time.RFC3339), Note: note,
		},
		{
			ID: "demo", Name: "示例资源目录", Kind: "synthetic", Role: "inventory",
			Status: "ok", Resources: len(resources) - liveCount,
			LastSync: now.Format(time.RFC3339),
			Note:     "未绑定指标的资源保留合成值，用于展示跨域模型；页面会标注数据来源。",
		},
	}

	mode := "prometheus+demo"
	if liveCount == 0 {
		mode = "prometheus-degraded"
	}

	return model.Dataset{
		Resources: resources,
		Reviews:   p.reviews,
		Report:    demo.ReportFor(resources, p.reviews),
		Sources:   sources,
		Mode:      mode,
	}
}

func apply(r model.Resource, res connector.RangeResult, sourceID, kind string) model.Resource {
	r.SourceID = sourceID
	r.SourceKind = kind
	r.Evidence = model.Evidence{
		Query:      queryFor(r, sourceID),
		Window:     "30d",
		Step:       "1h",
		ComputedAt: res.ComputedAt.Format(time.RFC3339),
		Samples:    res.Samples,
		Expected:   res.Expected,
	}
	r.UpdatedAt = res.ComputedAt.Format(time.RFC3339)

	if len(res.Points) == 0 {
		r.Level = model.LevelUnknown
		r.DataQuality = "stale"
		r.WaterLevel = 0
		r.Used = 0
		r.HeadroomDays = 0
		return r
	}

	r.Series = res.Points
	r.DataQuality = capacity.DataQuality(res.Samples, res.Expected)
	last := res.Points[len(res.Points)-1]
	r.WaterLevel = last.P95
	r.Used = math.Round(r.Total*last.P95/100*10) / 10

	slope := slopePerDay(res.Points, 7)
	r.GrowthPerDay = math.Round(r.Total*slope/100*10) / 10
	r.Forecast = forecast(res.Points, slope)
	r.Level = capacity.Classify(r.WaterLevel, r.Threshold)
	r.HeadroomDays = capacity.HeadroomDays(r.Total, r.Used, r.GrowthPerDay)
	if r.DataQuality == "stale" {
		r.Level = model.LevelUnknown
		r.HeadroomDays = 0
	}
	return r
}

// slopePerDay fits a least-squares line to the last n P95 points and returns
// percentage points per day. It is deliberately simple; the evidence carries
// the window so a reviewer can disagree with the projection.
func slopePerDay(points []model.Point, n int) float64 {
	if len(points) < 2 {
		return 0
	}
	if n > len(points) {
		n = len(points)
	}
	pts := points[len(points)-n:]
	var sumX, sumY, sumXY, sumXX float64
	for i, p := range pts {
		x := float64(i)
		y := p.P95
		sumX += x
		sumY += y
		sumXY += x * y
		sumXX += x * x
	}
	den := float64(n)*sumXX - sumX*sumX
	if math.Abs(den) < 1e-9 {
		return 0
	}
	return (float64(n)*sumXY - sumX*sumY) / den
}

func forecast(points []model.Point, slope float64) []model.Point {
	if len(points) == 0 {
		return nil
	}
	last := points[len(points)-1]
	lastDate, err := time.Parse("2006-01-02", last.Date)
	if err != nil {
		return nil
	}
	out := make([]model.Point, 0, 14)
	for i := 1; i <= 14; i++ {
		v := last.P95 + slope*float64(i)
		if v > 110 {
			v = 110
		}
		if v < 0 {
			v = 0
		}
		out = append(out, model.Point{
			Date: lastDate.AddDate(0, 0, i).Format("2006-01-02"),
			P95:  math.Round(v*10) / 10,
			Max:  math.Round(v*1.06*10) / 10,
		})
	}
	return out
}

func queryFor(r model.Resource, sourceID string) string {
	for _, b := range Bindings {
		if b.ResourceID == r.ID {
			return b.Query
		}
	}
	return "catalog:" + sourceID + ":" + r.ID
}

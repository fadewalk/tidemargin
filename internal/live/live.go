// Package live overlays measured metrics onto a resource catalog. The catalog
// can come from the built-in demo or from capacity.yaml; the evaluation model
// is identical. This is the seam where a new data source becomes useful without
// changing the API or the UI.
package live

import (
	"context"
	"fmt"
	"log"
	"math"
	"os"
	"sort"
	"sync"
	"time"

	"github.com/fadewalk/tidemargin/internal/capacity"
	"github.com/fadewalk/tidemargin/internal/config"
	"github.com/fadewalk/tidemargin/internal/connector"
	"github.com/fadewalk/tidemargin/internal/demo"
	"github.com/fadewalk/tidemargin/internal/model"
)

const (
	defaultWindow = 30 * 24 * time.Hour
	defaultStep   = time.Hour
)

// Source is one configured metrics system plus the resources it feeds.
type Source struct {
	ID           string
	Name         string
	Kind         string
	URL          string
	Capabilities []string
	Conn         connector.MetricsConnector
	// Connector keeps the full adapter so inventory-only sources can still be
	// health-checked even though they cannot answer range queries.
	Connector     connector.Connector
	InventoryOnly bool
	BuildErr      error
	Bindings      []Binding
}

// SnapshotSink is the narrow persistence seam used by the collector. It is
// deliberately an interface so the live package does not depend on SQLite and
// tests can provide an in-memory implementation.
type SnapshotSink interface {
	SaveResourceSnapshots(ctx context.Context, points []model.ResourceSnapshot, retentionDays int) error
	ListSnapshotSeries(ctx context.Context, days int) (map[string][]model.ResourceSnapshot, error)
}

// Provider collects one consistent snapshot and caches it briefly. A page
// render must not trigger N independent queries with different evaluation
// times.
type Provider struct {
	sources       []Source
	refresh       time.Duration
	base          []model.Resource
	reviews       []model.Review
	demoInventory bool
	inventoryID   string
	inventoryName string
	inventoryNote string
	loader        func() (SnapshotSpec, error)

	snapshots     SnapshotSink
	retentionDays int

	mu       sync.Mutex
	cached   *model.Dataset
	cachedAt time.Time
}

// SnapshotSpec is everything a reload needs to rebuild the provider.
type SnapshotSpec struct {
	Base          []model.Resource
	Reviews       []model.Review
	Sources       []Source
	DemoInventory bool
}

// New preserves the original single-Prometheus entry point. It keeps the demo
// resources and reviews, so the UI has something to show for unbound resources.
func New(conn connector.MetricsConnector, refresh time.Duration) *Provider {
	bindings := make([]Binding, 0, len(Bindings))
	for _, b := range Bindings {
		bindings = append(bindings, Binding{ResourceID: b.ResourceID, Query: b.Query})
	}
	return NewWithSources(demo.Resources(), demo.Reviews(), []Source{{
		ID: conn.ID(), Name: "Prometheus / VictoriaMetrics", Kind: conn.Kind(),
		Conn: conn, Bindings: bindings,
	}}, refresh, true)
}

// NewWithSources builds a provider from an explicit catalog. It is exported so
// tests and future CMDB adapters can supply inventory without YAML.
func NewWithSources(base []model.Resource, reviews []model.Review, sources []Source, refresh time.Duration, demoInventory bool) *Provider {
	if refresh <= 0 {
		refresh = 30 * time.Second
	}
	clean := make([]Source, 0, len(sources))
	for _, s := range sources {
		if s.Conn == nil && s.Connector == nil && s.BuildErr == nil {
			continue
		}
		if s.Name == "" {
			s.Name = s.ID
		}
		if s.Kind == "" {
			switch {
			case s.Conn != nil:
				s.Kind = s.Conn.Kind()
			case s.Connector != nil:
				s.Kind = s.Connector.Kind()
			}
		}
		bindings := make([]Binding, 0, len(s.Bindings))
		for _, b := range s.Bindings {
			if b.Window <= 0 {
				b.Window = defaultWindow
			}
			if b.Step <= 0 {
				b.Step = defaultStep
			}
			bindings = append(bindings, b)
		}
		s.Bindings = bindings
		clean = append(clean, s)
	}
	return &Provider{
		sources: clean, refresh: refresh, retentionDays: 90,
		base: cloneResources(base), reviews: append([]model.Review(nil), reviews...),
		demoInventory: demoInventory,
		inventoryID:   "config", inventoryName: "资源目录",
		inventoryNote: "清单与归属来自配置；未绑定指标的资源水位为 unknown。",
	}
}

// SetLoader makes the provider reloadable. The loader is called under the
// provider lock, so it may read the store but must not call Snapshot.
func (p *Provider) SetLoader(loader func() (SnapshotSpec, error)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.loader = loader
}

// Reload rebuilds the catalog from its loader and invalidates the cache.
func (p *Provider) Reload() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.loader == nil {
		return nil
	}
	spec, err := p.loader()
	if err != nil {
		return err
	}
	p.applySpec(spec)
	p.cached = nil
	p.cachedAt = time.Time{}
	return nil
}

// SetRefresh changes the snapshot cache TTL after settings are saved.
func (p *Provider) SetRefresh(d time.Duration) {
	if d <= 0 {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.refresh = d
	p.cached = nil
	p.cachedAt = time.Time{}
}

// SetSnapshotSink enables daily snapshot persistence and defines the read
// window used for the resource history chart.
func (p *Provider) SetSnapshotSink(sink SnapshotSink, retentionDays int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if retentionDays <= 0 {
		retentionDays = 90
	}
	p.snapshots = sink
	p.retentionDays = retentionDays
}

// SetSnapshotRetention applies a settings change without rebuilding sources.
func (p *Provider) SetSnapshotRetention(days int) {
	if days <= 0 {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.retentionDays = days
}

// SetInventoryDescriptor customizes the synthetic inventory row in the source
// list. Managed installations use it to say "SQLite" rather than "capacity.yaml".
func (p *Provider) SetInventoryDescriptor(id, name, note string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if id != "" {
		p.inventoryID = id
	}
	if name != "" {
		p.inventoryName = name
	}
	if note != "" {
		p.inventoryNote = note
	}
}

func (p *Provider) applySpec(spec SnapshotSpec) {
	clean := make([]Source, 0, len(spec.Sources))
	for _, s := range spec.Sources {
		if s.Conn == nil && s.Connector == nil && s.BuildErr == nil {
			continue
		}
		if s.Name == "" {
			s.Name = s.ID
		}
		if s.Kind == "" {
			switch {
			case s.Conn != nil:
				s.Kind = s.Conn.Kind()
			case s.Connector != nil:
				s.Kind = s.Connector.Kind()
			}
		}
		bindings := make([]Binding, 0, len(s.Bindings))
		for _, b := range s.Bindings {
			if b.Window <= 0 {
				b.Window = defaultWindow
			}
			if b.Step <= 0 {
				b.Step = defaultStep
			}
			bindings = append(bindings, b)
		}
		s.Bindings = bindings
		clean = append(clean, s)
	}
	p.sources = clean
	p.base = cloneResources(spec.Base)
	p.reviews = append([]model.Review(nil), spec.Reviews...)
	p.demoInventory = spec.DemoInventory
}

// NewFromConfig turns capacity.yaml into a provider. It creates one read-only
// connector per configured source; credentials are resolved from environment
// variables, never from the YAML file itself.
func NewFromConfig(cfg *config.Config, refresh time.Duration) (*Provider, error) {
	if cfg == nil {
		return nil, fmt.Errorf("nil config")
	}
	sourceByID := make(map[string]Source, len(cfg.Sources))
	for _, cs := range cfg.Sources {
		user, err := envValue(cs.UsernameEnv)
		if err != nil {
			return nil, fmt.Errorf("source %s: %w", cs.ID, err)
		}
		pass, err := envValue(cs.PasswordEnv)
		if err != nil {
			return nil, fmt.Errorf("source %s: %w", cs.ID, err)
		}
		timeout, err := cs.TimeoutDuration()
		if err != nil {
			return nil, fmt.Errorf("source %s: %w", cs.ID, err)
		}
		conn := connector.NewPrometheus(connector.PrometheusConfig{
			ID: cs.ID, URL: cs.URL, Username: user, Password: pass, Timeout: timeout,
		})
		sourceByID[cs.ID] = Source{ID: cs.ID, Name: cs.Name, Kind: cs.Kind, Conn: conn}
	}

	base := make([]model.Resource, 0, len(cfg.Resources))
	for _, cr := range cfg.Resources {
		r := model.Resource{
			ID: cr.ID, Name: cr.Name, Domain: model.Domain(cr.Domain), Type: cr.Type,
			Org: model.Org{
				Group: cr.Org.Group, Project: cr.Org.Project, Env: cr.Org.Env, Module: cr.Org.Module,
			},
			Owner: cr.Owner, Total: cr.Total, Allocated: cr.Allocated, Unit: cr.Unit,
			SafetyMargin: cr.SafetyMargin,
			Threshold: model.Threshold{
				Low: cr.Threshold.Low, High: cr.Threshold.High,
				TargetHeadroomDays: cr.Threshold.TargetHeadroomDays,
			},
			Tags: append([]string(nil), cr.Tags...),
		}
		if cr.Source == "" {
			r.SourceID = "config"
			r.SourceKind = "inventory"
			r.Level = model.LevelUnknown
			r.DataQuality = "unknown"
			r.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
			base = append(base, r)
			continue
		}
		src, ok := sourceByID[cr.Source]
		if !ok {
			return nil, fmt.Errorf("resource %s: unknown source %q", cr.ID, cr.Source)
		}
		window, err := config.ParseWindow(cr.Window)
		if err != nil {
			return nil, fmt.Errorf("resource %s: window: %w", cr.ID, err)
		}
		step, err := config.ParseWindow(cr.Step)
		if err != nil {
			return nil, fmt.Errorf("resource %s: step: %w", cr.ID, err)
		}
		r.SourceID = src.ID
		r.SourceKind = src.Kind
		r.Level = model.LevelUnknown
		r.DataQuality = "unknown"
		base = append(base, r)
		src.Bindings = append(src.Bindings, Binding{
			ResourceID: cr.ID, Query: cr.Query, Window: window, Step: step,
		})
		sourceByID[cr.Source] = src
	}

	sources := make([]Source, 0, len(cfg.Sources))
	for _, cs := range cfg.Sources {
		sources = append(sources, sourceByID[cs.ID])
	}
	return NewWithSources(base, nil, sources, refresh, false), nil
}

func envValue(name string) (string, error) {
	if name == "" {
		return "", nil
	}
	v, ok := os.LookupEnv(name)
	if !ok || v == "" {
		return "", fmt.Errorf("environment variable %s is not set", name)
	}
	return v, nil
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

// Refresh bypasses the short-lived read cache. The daily snapshot task uses it
// so a scheduled run always re-evaluates the sources instead of reusing a page
// render from seconds earlier.
func (p *Provider) Refresh(ctx context.Context) model.Dataset {
	p.mu.Lock()
	defer p.mu.Unlock()
	ds := p.collect(ctx)
	p.cached = &ds
	p.cachedAt = time.Now()
	return ds
}

func (p *Provider) collect(ctx context.Context) model.Dataset {
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()

	resources := cloneResources(p.base)
	byID := make(map[string]int, len(resources))
	for i, r := range resources {
		byID[r.ID] = i
	}

	now := time.Now().UTC()
	liveCount := 0
	totalBindings := 0
	for _, src := range p.sources {
		totalBindings += len(src.Bindings)
	}
	sources := make([]model.DataSource, 0, len(p.sources)+2)
	for _, src := range p.sources {
		ds := model.DataSource{
			ID: src.ID, Name: src.Name, Kind: src.Kind, URL: src.URL, Role: "metrics",
			Status: "ok", Resources: 0, LastSync: now.Format(time.RFC3339),
		}
		var okCount, failCount int
		var firstErr error
		if src.InventoryOnly {
			// An inventory adapter answers "what exists", never "how busy".
			// Reporting it as a failing metrics source would be a lie in the
			// other direction, so it gets its own role and its own health probe.
			ds.Role = "inventory"
			ds.Resources = countOrigin(resources, src.ID)
			probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			healthErr := src.Connector.Health(probeCtx)
			cancel()
			if healthErr != nil {
				ds.Status = "error"
				ds.Note = "连接不可达：" + healthErr.Error()
			} else {
				ds.Note = "清单连接：提供资源发现与配额上限，不提供指标序列"
			}
			sources = append(sources, ds)
			continue
		}
		if src.BuildErr != nil {
			firstErr = src.BuildErr
			failCount = len(src.Bindings)
			for _, b := range src.Bindings {
				if i, ok := byID[b.ResourceID]; ok && !p.demoInventory {
					resources[i] = applyError(resources[i], src.ID, src.Kind, b, now)
				}
			}
			ds.Status = "error"
			ds.Note = "connector unavailable: " + src.BuildErr.Error()
			sources = append(sources, ds)
			continue
		}
		for _, b := range src.Bindings {
			i, ok := byID[b.ResourceID]
			if !ok {
				continue
			}
			window := b.Window
			if window <= 0 {
				window = defaultWindow
			}
			step := b.Step
			if step <= 0 {
				step = defaultStep
			}
			res, err := src.Conn.QueryRange(ctx, connector.RangeQuery{
				Query: b.Query, Start: now.Add(-window), End: now, Step: step,
			})
			if err != nil {
				failCount++
				if firstErr == nil {
					firstErr = err
				}
				// A config-backed resource has no synthetic fallback: showing a
				// made-up water level after a failed query would be worse than
				// showing "unknown".
				if !p.demoInventory {
					resources[i] = applyError(resources[i], src.ID, src.Kind, b, now)
				}
				continue
			}
			if len(res.Points) == 0 {
				failCount++
				if firstErr == nil {
					firstErr = fmt.Errorf("%s returned no samples", b.ResourceID)
				}
				if !p.demoInventory {
					resources[i] = applyError(resources[i], src.ID, src.Kind, b, now)
				}
				continue
			}
			okCount++
			liveCount++
			resources[i] = apply(resources[i], res, src.ID, src.Kind, b)
		}
		ds.Resources = okCount
		switch {
		case okCount == 0 && failCount > 0:
			ds.Status = "error"
			ds.Note = "全部查询失败：" + firstErr.Error()
		case failCount > 0:
			ds.Status = "degraded"
			ds.Note = fmt.Sprintf("%d/%d 条查询失败：%v", failCount, okCount+failCount, firstErr)
		case len(src.Bindings) == 0:
			ds.Note = "已配置，但没有资源绑定到此数据源"
		default:
			ds.Note = "只读范围查询；按天聚合 P95/Max，并记录证据覆盖"
		}
		sources = append(sources, ds)
	}

	if p.demoInventory {
		sources = append(sources, model.DataSource{
			ID: "demo", Name: "示例资源目录", Kind: "synthetic", Role: "inventory",
			Status: "ok", Resources: len(resources) - liveCount,
			LastSync: now.Format(time.RFC3339),
			Note:     "未绑定指标的资源保留合成值，用于展示跨域模型；页面会标注数据来源。",
		})
	} else if n := inventoryCount(resources); n > 0 {
		id := p.inventoryID
		if id == "" {
			id = "config"
		}
		name := p.inventoryName
		if name == "" {
			name = "资源目录"
		}
		note := p.inventoryNote
		if note == "" {
			note = "清单与归属来自配置；未绑定指标的资源水位为 unknown。"
		}
		sources = append(sources, model.DataSource{
			ID: id, Name: name, Kind: "config", Role: "inventory",
			Status: "ok", Resources: n, LastSync: now.Format(time.RFC3339), Note: note,
		})
	}

	mode := "config"
	if p.demoInventory {
		mode = "prometheus+demo"
		if liveCount == 0 {
			mode = "prometheus-degraded"
		}
	} else if totalBindings > 0 {
		mode = "config+metrics"
		if liveCount == 0 {
			mode = "config-degraded"
		}
	}

	ds := model.Dataset{
		Resources: resources,
		Reviews:   append([]model.Review(nil), p.reviews...),
		Report:    demo.ReportFor(resources, p.reviews),
		Sources:   sources,
		Mode:      mode,
	}
	p.captureSnapshots(ctx, ds.Resources)
	ds.Resources = p.mergeSnapshotHistory(ctx, ds.Resources)
	return ds
}

// captureSnapshots writes every daily point the current query returned. It is
// an upsert, so repeated cache refreshes do not duplicate rows; retention is
// applied in the same store transaction.
func (p *Provider) captureSnapshots(ctx context.Context, resources []model.Resource) {
	if p.snapshots == nil {
		return
	}
	now := time.Now().UTC().Format(time.RFC3339)
	points := make([]model.ResourceSnapshot, 0)
	for _, r := range resources {
		if len(r.Series) == 0 || r.DataQuality == "unknown" {
			continue
		}
		for _, point := range r.Series {
			used := 0.0
			if r.Total > 0 {
				used = math.Round(r.Total*point.P95/100*10) / 10
			}
			quality := r.DataQuality
			if point.Partial && quality == "good" {
				// A day that is still filling up is not a complete sample;
				// storing it as "good" would launder it into history.
				quality = "partial"
			}
			points = append(points, model.ResourceSnapshot{
				ResourceID: r.ID, Date: point.Date, P95: point.P95, Max: point.Max,
				Used: used, Total: r.Total, Allocated: r.Allocated,
				WaterLevel: point.P95, Level: capacity.Classify(point.P95, r.Threshold),
				HeadroomDays: 0, DataQuality: quality, RecordedAt: now,
			})
		}
	}
	if len(points) == 0 {
		return
	}
	saveCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := p.snapshots.SaveResourceSnapshots(saveCtx, points, p.retentionDays); err != nil {
		log.Printf("save resource snapshots: %v", err)
	}
}

// mergeSnapshotHistory extends the live 30-day query with older persisted
// points, then recomputes slope/forecast/headroom so the card and the decision
// use the same series.
func (p *Provider) mergeSnapshotHistory(ctx context.Context, resources []model.Resource) []model.Resource {
	if p.snapshots == nil {
		return resources
	}
	days := p.retentionDays
	if days <= 0 {
		days = 90
	}
	if days > 365 {
		days = 365
	}
	history, err := p.snapshots.ListSnapshotSeries(ctx, days)
	if err != nil {
		log.Printf("list resource snapshots: %v", err)
		return resources
	}
	for i := range resources {
		rows := history[resources[i].ID]
		if len(rows) == 0 {
			continue
		}
		if len(resources[i].Series) == 0 {
			// The source is down or the resource was just unbound: keep the
			// historical evidence visible without pretending the old value is
			// the current water level.
			resources[i].Series = mergeSeries(nil, rows)
			continue
		}
		resources[i].Series = mergeSeries(resources[i].Series, rows)
		resources[i] = recomputeFromSeries(resources[i])
	}
	return resources
}

func mergeSeries(points []model.Point, rows []model.ResourceSnapshot) []model.Point {
	byDate := make(map[string]model.Point, len(points)+len(rows))
	for _, point := range points {
		byDate[point.Date] = point
	}
	for _, row := range rows {
		if _, ok := byDate[row.Date]; !ok {
			byDate[row.Date] = model.Point{Date: row.Date, P95: row.P95, Max: row.Max}
		}
	}
	dates := make([]string, 0, len(byDate))
	for date := range byDate {
		dates = append(dates, date)
	}
	sort.Strings(dates)
	out := make([]model.Point, 0, len(dates))
	for _, date := range dates {
		out = append(out, byDate[date])
	}
	return out
}

func recomputeFromSeries(r model.Resource) model.Resource {
	if len(r.Series) == 0 {
		return r
	}
	last := r.Series[len(r.Series)-1]
	r.WaterLevel = last.P95
	if r.Total > 0 {
		r.Used = math.Round(r.Total*last.P95/100*10) / 10
	}
	// Today's persisted row is still accumulating; mark it partial so the trend
	// fit ignores it and the UI can say so.
	if len(r.Series) > 1 {
		today := time.Now().UTC().Format("2006-01-02")
		if last.Date == today {
			r.Series[len(r.Series)-1].Partial = true
		}
	}
	slope := slopePerDay(r.Series, 7)
	r.GrowthPerDay = math.Round(r.Total*slope/100*10) / 10
	r.GrowthTrend = capacity.Trend(slope)
	r.Forecast = forecast(r.Series, slope)
	r.Level = capacity.Classify(r.WaterLevel, r.Threshold)
	r.HeadroomDays = capacity.HeadroomDaysWithMargin(r.Total, r.Used, r.GrowthPerDay, r.SafetyMargin)
	if r.DataQuality == "stale" {
		r.Level = model.LevelUnknown
		r.HeadroomDays = 0
	}
	return r
}

// countOrigin counts the resources a discovery source has contributed, so an
// inventory connection reports its real footprint instead of zero.
func countOrigin(resources []model.Resource, sourceID string) int {
	tag := "origin:" + sourceID
	n := 0
	for _, r := range resources {
		for _, t := range r.Tags {
			if t == tag {
				n++
				break
			}
		}
	}
	return n
}

func inventoryCount(resources []model.Resource) int {
	n := 0
	for _, r := range resources {
		if r.SourceKind == "inventory" || r.SourceKind == "disabled" || r.SourceID == "" || r.SourceID == "config" {
			n++
		}
	}
	return n
}

func cloneResources(in []model.Resource) []model.Resource {
	out := make([]model.Resource, len(in))
	copy(out, in)
	for i := range out {
		out[i].Tags = append([]string{}, in[i].Tags...)
		out[i].Series = append([]model.Point{}, in[i].Series...)
		out[i].Forecast = append([]model.Point{}, in[i].Forecast...)
	}
	return out
}

func apply(r model.Resource, res connector.RangeResult, sourceID, kind string, b Binding) model.Resource {
	r.SourceID = sourceID
	r.SourceKind = kind
	r.Evidence = model.Evidence{
		Query:      b.Query,
		Window:     durationLabel(b.Window, "30d"),
		Step:       durationLabel(b.Step, "1h"),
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
	r.GrowthTrend = capacity.Trend(slope)
	r.Forecast = forecast(res.Points, slope)
	r.Level = capacity.Classify(r.WaterLevel, r.Threshold)
	r.HeadroomDays = capacity.HeadroomDaysWithMargin(r.Total, r.Used, r.GrowthPerDay, r.SafetyMargin)
	if r.DataQuality == "stale" {
		r.Level = model.LevelUnknown
		r.HeadroomDays = 0
	}
	return r
}

func applyError(r model.Resource, sourceID, kind string, b Binding, at time.Time) model.Resource {
	r.SourceID = sourceID
	r.SourceKind = kind
	r.Level = model.LevelUnknown
	r.DataQuality = "stale"
	r.WaterLevel = 0
	r.Used = 0
	r.HeadroomDays = 0
	r.GrowthPerDay = 0
	r.GrowthTrend = ""
	r.Series = nil
	r.Forecast = nil
	r.UpdatedAt = at.Format(time.RFC3339)
	r.Evidence = model.Evidence{
		Query: b.Query, Window: durationLabel(b.Window, "30d"), Step: durationLabel(b.Step, "1h"),
		ComputedAt: at.Format(time.RFC3339),
	}
	// The source status carries the error; evidence keeps the query auditable.
	return r
}

func durationLabel(d time.Duration, fallback string) string {
	if d <= 0 {
		return fallback
	}
	if d%(24*time.Hour) == 0 {
		return fmt.Sprintf("%dd", int(d/(24*time.Hour)))
	}
	if d%time.Hour == 0 {
		return fmt.Sprintf("%dh", int(d/time.Hour))
	}
	if d%time.Minute == 0 {
		return fmt.Sprintf("%dm", int(d/time.Minute))
	}
	return d.String()
}

// slopePerDay fits a least-squares line to the last n P95 points and returns
// percentage points per day. It is deliberately simple; the evidence carries
// the window so a reviewer can disagree with the projection.
//
// Trailing partial buckets are dropped before fitting. Today's bucket is a
// half day of samples and almost always reads lower than a full day, which used
// to invert a rising trend and hide the resource that needs a review this week.
func slopePerDay(points []model.Point, n int) float64 {
	// Drop every trailing bucket that is still accumulating: a half day of
	// samples always reads low and would drag the slope down. Two complete
	// points are the minimum needed to fit a line.
	complete := points
	for len(complete) > 0 && complete[len(complete)-1].Partial {
		complete = complete[:len(complete)-1]
	}
	if len(complete) < 2 {
		return 0
	}
	if n > len(complete) {
		n = len(complete)
	}
	pts := complete[len(complete)-n:]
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

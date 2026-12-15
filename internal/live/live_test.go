package live

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/fadewalk/tidemargin/internal/config"
	"github.com/fadewalk/tidemargin/internal/connector"
	"github.com/fadewalk/tidemargin/internal/model"
)

type fakeConnector struct {
	id     string
	result connector.RangeResult
	err    error
}

func (f fakeConnector) ID() string                   { return f.id }
func (f fakeConnector) Kind() string                 { return "prometheus" }
func (f fakeConnector) Health(context.Context) error { return f.err }
func (f fakeConnector) QueryRange(context.Context, connector.RangeQuery) (connector.RangeResult, error) {
	return f.result, f.err
}

func testResult(p95 float64) connector.RangeResult {
	now := time.Now().UTC()
	return connector.RangeResult{
		Points: []model.Point{
			{Date: now.AddDate(0, 0, -1).Format("2006-01-02"), P95: p95 - 1, Max: p95},
			{Date: now.Format("2006-01-02"), P95: p95, Max: p95 + 1},
		},
		Samples: 2, Expected: 2, ComputedAt: now,
	}
}

func testResource(id string) model.Resource {
	return model.Resource{
		ID: id, Name: id, Domain: model.DomainK8s, Type: "namespace",
		Total: 100, Unit: "vCPU",
		Threshold: model.Threshold{Low: 40, High: 80, TargetHeadroomDays: 30},
	}
}

func TestProviderUsesConfiguredSourcesAndBindings(t *testing.T) {
	p := NewWithSources(
		[]model.Resource{testResource("a"), testResource("b")},
		nil,
		[]Source{
			{ID: "prom-a", Name: "Prometheus A", Kind: "prometheus", Conn: fakeConnector{id: "prom-a", result: testResult(82)}, Bindings: []Binding{{ResourceID: "a", Query: "q-a", Window: 7 * 24 * time.Hour, Step: time.Hour}}},
			{ID: "vm-b", Name: "VictoriaMetrics B", Kind: "victoriametrics", Conn: fakeConnector{id: "vm-b", result: testResult(51)}, Bindings: []Binding{{ResourceID: "b", Query: "q-b"}}},
		},
		time.Minute, false,
	)

	ds := p.Snapshot(context.Background())
	if ds.Mode != "config+metrics" {
		t.Fatalf("mode = %q", ds.Mode)
	}
	if len(ds.Sources) != 2 {
		t.Fatalf("sources = %d, want 2", len(ds.Sources))
	}
	if got := ds.Sources[0]; got.ID != "prom-a" || got.Status != "ok" || got.Resources != 1 {
		t.Fatalf("source a = %+v", got)
	}
	if got := ds.Sources[1]; got.ID != "vm-b" || got.Kind != "victoriametrics" || got.Status != "ok" {
		t.Fatalf("source b = %+v", got)
	}

	a := ds.Resources[0]
	if a.SourceID != "prom-a" || a.Level != model.LevelHigh {
		t.Fatalf("resource a = %+v", a)
	}
	if a.Evidence.Query != "q-a" || a.Evidence.Window != "7d" || a.Evidence.Step != "1h" {
		t.Fatalf("evidence a = %+v", a.Evidence)
	}
	b := ds.Resources[1]
	if b.SourceID != "vm-b" || b.SourceKind != "victoriametrics" || b.Level != model.LevelNormal {
		t.Fatalf("resource b = %+v", b)
	}
}

func TestProviderErrorDoesNotInventCapacity(t *testing.T) {
	p := NewWithSources(
		[]model.Resource{testResource("a")}, nil,
		[]Source{{ID: "prom", Kind: "prometheus", Conn: fakeConnector{id: "prom", err: errors.New("connection refused")}, Bindings: []Binding{{ResourceID: "a", Query: "q-a"}}}},
		time.Minute, false,
	)
	ds := p.Snapshot(context.Background())
	if ds.Mode != "config-degraded" {
		t.Fatalf("mode = %q", ds.Mode)
	}
	if got := ds.Sources[0].Status; got != "error" {
		t.Fatalf("source status = %q", got)
	}
	r := ds.Resources[0]
	if r.Level != model.LevelUnknown || r.Used != 0 || r.HeadroomDays != 0 || r.DataQuality != "stale" {
		t.Fatalf("failed query produced a capacity claim: %+v", r)
	}
	if r.Evidence.Query != "q-a" {
		t.Fatalf("evidence lost the query: %+v", r.Evidence)
	}
}

func TestConfigInventoryOnlyResourceIsUnknown(t *testing.T) {
	cfg := &config.Config{
		Version: 1,
		Resources: []config.Resource{{
			ID: "legacy-vm-01", Name: "legacy-vm-01", Domain: "vm", Type: "virtual-machine",
			Owner: "platform", Total: 64, Unit: "vCPU", SafetyMargin: 0.9,
			Threshold: config.Threshold{Low: 40, High: 80, TargetHeadroomDays: 30},
		}},
	}
	p, err := NewFromConfig(cfg, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	ds := p.Snapshot(context.Background())
	if ds.Mode != "config" {
		t.Fatalf("mode = %q", ds.Mode)
	}
	if len(ds.Sources) != 1 || ds.Sources[0].ID != "config" || ds.Sources[0].Resources != 1 {
		t.Fatalf("sources = %+v", ds.Sources)
	}
	if got := ds.Resources[0]; got.Level != model.LevelUnknown || got.SourceID != "config" || got.DataQuality != "unknown" {
		t.Fatalf("inventory-only resource = %+v", got)
	}
}

func TestConfigRequiresCredentialEnvironmentVariables(t *testing.T) {
	cfg := &config.Config{
		Version: 1,
		Sources: []config.Source{{
			ID: "prom", Kind: "prometheus", URL: "http://127.0.0.1:9090",
			UsernameEnv: "TIDEMARGIN_TEST_MISSING_ENV",
		}},
		Resources: []config.Resource{{
			ID: "a", Name: "a", Domain: "k8s", Type: "namespace", Total: 1, Unit: "vCPU",
			Source: "prom", Query: "up", Window: "30d", Step: "1h",
			Threshold: config.Threshold{Low: 40, High: 80, TargetHeadroomDays: 30},
		}},
	}
	_, err := NewFromConfig(cfg, time.Minute)
	if err == nil || !strings.Contains(err.Error(), "TIDEMARGIN_TEST_MISSING_ENV") {
		t.Fatalf("expected missing env error, got %v", err)
	}
}

func TestConfigToPrometheusEndToEnd(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start, _ := strconv.ParseInt(r.URL.Query().Get("start"), 10, 64)
		step, _ := strconv.ParseInt(strings.TrimSuffix(r.URL.Query().Get("step"), "s"), 10, 64)
		values := make([][2]any, 0, 25)
		for i := 0; i < 25; i++ {
			values = append(values, [2]any{start + int64(i)*step, fmt.Sprintf("%d", 60+i)})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status": "success",
			"data": map[string]any{
				"resultType": "matrix",
				"result":     []any{map[string]any{"values": values}},
			},
		})
	}))
	defer srv.Close()

	cfg := &config.Config{
		Version: 1,
		Sources: []config.Source{{ID: "prom", Kind: "prometheus", URL: srv.URL, Timeout: "2s"}},
		Resources: []config.Resource{{
			ID: "payments-api", Name: "payments-api", Domain: "k8s", Type: "namespace",
			Owner: "payments-platform", Total: 100, Unit: "vCPU", SafetyMargin: 0.9,
			Threshold: config.Threshold{Low: 40, High: 80, TargetHeadroomDays: 30},
			Source:    "prom", Query: "up", Window: "1d", Step: "1h",
		}},
	}
	p, err := NewFromConfig(cfg, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	ds := p.Snapshot(context.Background())
	if ds.Mode != "config+metrics" {
		t.Fatalf("mode = %q", ds.Mode)
	}
	if ds.Sources[0].Status != "ok" || ds.Sources[0].Resources != 1 {
		t.Fatalf("source = %+v", ds.Sources[0])
	}
	r := ds.Resources[0]
	if r.SourceID != "prom" || r.Level != model.LevelHigh || r.Evidence.Samples != 25 || r.Evidence.Expected != 25 {
		t.Fatalf("resource = %+v, evidence = %+v", r, r.Evidence)
	}
}

type fakeSnapshotSink struct {
	saved   []model.ResourceSnapshot
	history map[string][]model.ResourceSnapshot
}

func (f *fakeSnapshotSink) SaveResourceSnapshots(_ context.Context, points []model.ResourceSnapshot, _ int) error {
	f.saved = append(f.saved, points...)
	return nil
}

func (f *fakeSnapshotSink) ListSnapshotSeries(_ context.Context, _ int) (map[string][]model.ResourceSnapshot, error) {
	return f.history, nil
}

func TestProviderPersistsAndMergesSnapshotHistory(t *testing.T) {
	sink := &fakeSnapshotSink{history: map[string][]model.ResourceSnapshot{
		"a": {{
			ResourceID: "a", Date: time.Now().UTC().AddDate(0, 0, -60).Format("2006-01-02"),
			P95: 40, Max: 44, Total: 100, Used: 40, WaterLevel: 40,
			Level: model.LevelNormal, DataQuality: "good",
		}},
	}}
	p := NewWithSources(
		[]model.Resource{testResource("a")}, nil,
		[]Source{{ID: "prom", Kind: "prometheus", Conn: fakeConnector{id: "prom", result: testResult(82)}, Bindings: []Binding{{ResourceID: "a", Query: "q-a"}}}},
		time.Minute, false,
	)
	p.SetSnapshotSink(sink, 90)
	ds := p.Snapshot(context.Background())
	if len(sink.saved) < 2 {
		t.Fatalf("saved snapshots = %d, want at least the two query points", len(sink.saved))
	}
	r := ds.Resources[0]
	if len(r.Series) != 3 {
		t.Fatalf("merged series = %d, want 3: %+v", len(r.Series), r.Series)
	}
	if r.Series[0].P95 != 40 {
		t.Fatalf("old snapshot was not prepended: %+v", r.Series)
	}
	if r.WaterLevel != 82 || r.Level != model.LevelHigh {
		t.Fatalf("recompute changed the current result: %+v", r)
	}
}

// A half-finished "today" bucket has naturally low samples. Fitting it was
// turning real growth into negative slope, so the tail must be dropped.
func TestSlopePerDayIgnoresPartialTail(t *testing.T) {
	base := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	var points []model.Point
	for i := 0; i < 7; i++ {
		points = append(points, model.Point{
			Date: base.AddDate(0, 0, i).Format("2006-01-02"),
			P95:  50 + float64(i)*2,
		})
	}
	rising := slopePerDay(points, 7)
	if rising < 1.9 || rising > 2.1 {
		t.Fatalf("full days slope = %v, want ~2", rising)
	}
	partial := append(append([]model.Point{}, points...), model.Point{
		Date: base.AddDate(0, 0, 7).Format("2006-01-02"), P95: 40, Partial: true,
	})
	if got := slopePerDay(partial, 7); got < 1.9 || got > 2.1 {
		t.Fatalf("partial tail slope = %v, want ~2 (tail must be ignored)", got)
	}
}

// With only a partial tail left, there is nothing trustworthy to fit.
func TestSlopePerDayAllPartialMeansFlat(t *testing.T) {
	points := []model.Point{
		{Date: "2026-12-14", P95: 60},
		{Date: "2026-12-15", P95: 30, Partial: true},
	}
	if got := slopePerDay(points, 7); got != 0 {
		t.Fatalf("slope = %v, want 0 when only a partial bucket remains", got)
	}
}

package live

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/fadewalk/tidemargin/internal/config"
	"github.com/fadewalk/tidemargin/internal/connector"
	"github.com/fadewalk/tidemargin/internal/model"
	"github.com/fadewalk/tidemargin/internal/store"
)

func TestManagedProviderReloadsSQLiteCatalog(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/-/healthy" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("ok"))
			return
		}
		start, _ := strconv.ParseInt(r.URL.Query().Get("start"), 10, 64)
		step, _ := strconv.ParseInt(strings.TrimSuffix(r.URL.Query().Get("step"), "s"), 10, 64)
		values := make([][2]any, 0, 25)
		for i := 0; i < 25; i++ {
			values = append(values, [2]any{start + int64(i)*step, fmt.Sprintf("%d", 90+i)})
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

	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "tidemargin.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	cfg := &config.Config{
		Version: 1,
		Sources: []config.Source{{ID: "prom", Name: "Prometheus", Kind: "prometheus", URL: srv.URL, Timeout: "2s"}},
		Resources: []config.Resource{{
			ID: "api", Name: "api", Domain: "k8s", Type: "namespace",
			Org:   config.Org{Group: "平台组", Project: "交易", Env: "prod", Module: "api"},
			Owner: "平台组",
			Total: 100, Allocated: 50, Unit: "vCPU",
			Threshold:    config.Threshold{Low: 40, High: 80, TargetHeadroomDays: 30},
			SafetyMargin: 0.9,
			Source:       "prom", Query: "up", Window: "1d", Step: "1h",
		}},
	}
	if err := st.SeedFromConfig(ctx, cfg); err != nil {
		t.Fatal(err)
	}

	p, err := NewFromStore(st, nil, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	ds := p.Snapshot(ctx)
	if ds.Mode != "config+metrics" {
		t.Fatalf("mode = %q", ds.Mode)
	}
	if len(ds.Resources) != 1 {
		t.Fatalf("resources = %d", len(ds.Resources))
	}
	r := ds.Resources[0]
	if r.Level != model.LevelHigh || r.SourceID != "prom" || len(r.Series) == 0 {
		t.Fatalf("managed resource = %+v", r)
	}
	if ds.Sources[0].ID != "prom" || ds.Sources[0].Status != "ok" {
		t.Fatalf("managed source = %+v", ds.Sources[0])
	}

	// Change capacity through the store; Reload must replace the cached view.
	spec, err := st.GetResourceSpec(ctx, "api")
	if err != nil {
		t.Fatal(err)
	}
	spec.Total = 220
	if _, err := st.UpsertResourceSpec(ctx, spec); err != nil {
		t.Fatal(err)
	}
	inv, err := st.UpsertResourceSpec(ctx, model.ResourceSpec{
		ID: "legacy", Name: "legacy", Domain: "vm", Type: "virtual-machine",
		Org:   model.Org{Group: "平台组", Project: "历史系统", Env: "prod", Module: "legacy"},
		Owner: "平台组", Total: 32, Allocated: 24, Unit: "vCPU", Tags: []string{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if inv.SourceID != "" {
		t.Fatalf("inventory resource has source %q", inv.SourceID)
	}
	if err := p.Reload(); err != nil {
		t.Fatal(err)
	}
	ds = p.Snapshot(ctx)
	if len(ds.Resources) != 2 {
		t.Fatalf("resources after reload = %d", len(ds.Resources))
	}
	for _, r := range ds.Resources {
		if r.ID == "api" {
			if r.Total != 220 || r.Level != model.LevelHigh {
				t.Fatalf("reloaded api = %+v", r)
			}
		}
		if r.ID == "legacy" {
			if r.Level != model.LevelUnknown || r.SourceKind != "inventory" || r.Series == nil || len(r.Series) != 0 {
				t.Fatalf("inventory resource = %+v", r)
			}
		}
	}

	// Deleting the source detaches the resource but does not hide it.
	if err := st.DeleteSource(ctx, "prom"); err != nil {
		t.Fatal(err)
	}
	if err := p.Reload(); err != nil {
		t.Fatal(err)
	}
	ds = p.Snapshot(ctx)
	for _, r := range ds.Resources {
		if r.ID == "api" {
			if r.SourceKind != "inventory" || r.Level != model.LevelUnknown || len(r.Series) == 0 {
				t.Fatalf("detached resource should keep historical evidence but stay unknown = %+v", r)
			}
			if r.SourceID != "" {
				t.Fatalf("detached source id = %q", r.SourceID)
			}
		}
	}
}

// A discovery-only connector feeds the catalog but no series. It must still
// appear as a healthy source, otherwise the console shows a red card for a
// cluster that is perfectly reachable.
func TestInventoryOnlySourceReportsHealthyWithoutSeries(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/version":
			_, _ = w.Write([]byte(`{"gitVersion":"v1.29.4"}`))
		case r.URL.Path == "/api/v1/namespaces":
			_, _ = w.Write([]byte(`{"items":[{"metadata":{"name":"checkout","labels":{"owner":"交易平台组"}}}]}`))
		case r.URL.Path == "/api/v1/namespaces/checkout/resourcequotas":
			_, _ = w.Write([]byte(`{"items":[{"metadata":{"name":"tidemargin-capacity"},
				"status":{"hard":{"requests.cpu":"16"},"used":{"requests.cpu":"12"}}}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()

	st, err := store.Open(filepath.Join(t.TempDir(), "tidemargin.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.UpsertSource(context.Background(), model.SourceConfig{
		ID: "k8s-local", Name: "本地集群", Kind: "kubernetes", URL: upstream.URL,
		Timeout: "3s", Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertResourceSpec(context.Background(), model.ResourceSpec{
		ID: "k8s-local-checkout", Name: "checkout", Domain: "k8s", Type: "namespace",
		Total: 16, Unit: "vCPU", SourceID: "", Tags: []string{"origin:k8s-local"},
	}); err != nil {
		t.Fatal(err)
	}

	p, err := NewFromStore(st, connector.DefaultRegistry(), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	ds := p.Snapshot(context.Background())
	var k8s *model.DataSource
	for i := range ds.Sources {
		if ds.Sources[i].ID == "k8s-local" {
			k8s = &ds.Sources[i]
		}
	}
	if k8s == nil {
		t.Fatalf("inventory source missing from dataset: %+v", ds.Sources)
	}
	if k8s.Role != "inventory" {
		t.Fatalf("role = %q, want inventory", k8s.Role)
	}
	if k8s.Status != "ok" {
		t.Fatalf("status = %q (%s), want ok", k8s.Status, k8s.Note)
	}
	if k8s.Resources != 1 {
		t.Fatalf("resources = %d, want 1 imported namespace", k8s.Resources)
	}
}

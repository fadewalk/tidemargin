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

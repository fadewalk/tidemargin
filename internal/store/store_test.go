package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/fadewalk/tidemargin/internal/config"
	"github.com/fadewalk/tidemargin/internal/model"
)

func TestSeedCRUDAndSourceDetach(t *testing.T) {
	ctx := context.Background()
	st, err := Open(filepath.Join(t.TempDir(), "tidemargin.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	empty, err := st.Empty(ctx)
	if err != nil || !empty {
		t.Fatalf("new store: empty=%v err=%v", empty, err)
	}

	cfg := &config.Config{
		Version: 1,
		Sources: []config.Source{{
			ID: "prom", Name: "Prometheus", Kind: "prometheus",
			URL: "http://127.0.0.1:9090", Timeout: "5s",
		}},
		Resources: []config.Resource{{
			ID: "api", Name: "API", Domain: "k8s", Type: "namespace",
			Org:   config.Org{Group: "平台组", Project: "交易", Env: "prod", Module: "api"},
			Owner: "平台组",
			Total: 10, Allocated: 4, Unit: "vCPU",
			Tags:         []string{"prod"},
			Threshold:    config.Threshold{Low: 40, High: 80, TargetHeadroomDays: 30},
			SafetyMargin: 0.9,
			Source:       "prom", Query: "up", Window: "30d", Step: "1h",
		}},
	}
	if err := st.SeedFromConfig(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	if err := st.SeedFromConfig(ctx, cfg); !errors.Is(err, ErrNotEmpty) {
		t.Fatalf("second seed err = %v, want ErrNotEmpty", err)
	}

	sources, err := st.ListSources(ctx)
	if err != nil || len(sources) != 1 || sources[0].ID != "prom" {
		t.Fatalf("sources=%+v err=%v", sources, err)
	}
	specs, err := st.ListResourceSpecs(ctx)
	if err != nil || len(specs) != 1 {
		t.Fatalf("specs=%+v err=%v", specs, err)
	}
	if specs[0].SourceID != "prom" || specs[0].Query != "up" {
		t.Fatalf("binding not seeded: %+v", specs[0])
	}
	settings, err := st.GetSettings(ctx)
	if err != nil || settings.OrgName != "平台组" {
		t.Fatalf("settings=%+v err=%v", settings, err)
	}

	// Editing a source keeps its created_at and can disable it.
	disabled := sources[0]
	disabled.Enabled = false
	disabled.Name = "Prometheus (paused)"
	disabled.Options = map[string]string{"cluster": "prod-sh-01"}
	if _, err := st.UpsertSource(ctx, disabled); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetSource(ctx, "prom")
	if err != nil || got.Enabled || got.Name != "Prometheus (paused)" || got.Options["cluster"] != "prod-sh-01" {
		t.Fatalf("updated source=%+v err=%v", got, err)
	}

	// Deleting a source must not leave a dangling query on its resources.
	if err := st.DeleteSource(ctx, "prom"); err != nil {
		t.Fatal(err)
	}
	spec, err := st.GetResourceSpec(ctx, "api")
	if err != nil {
		t.Fatal(err)
	}
	if spec.SourceID != "" || spec.Query != "" {
		t.Fatalf("detached spec=%+v", spec)
	}
	if _, err := st.GetSource(ctx, "prom"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted source err = %v", err)
	}

	// Inventory-only resources are valid and round-trip tags as an array.
	inventory, err := st.UpsertResourceSpec(ctx, model.ResourceSpec{
		ID: "legacy", Name: "legacy", Domain: "vm", Type: "virtual-machine",
		Total: 32, Allocated: 20, Unit: "vCPU", Tags: []string{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if inventory.Tags == nil {
		t.Fatal("tags should be an empty array, not null")
	}
	if err := st.DeleteResourceSpec(ctx, "legacy"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetResourceSpec(ctx, "legacy"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted resource err = %v", err)
	}
}

func TestValidationRejectsBrokenDefinitions(t *testing.T) {
	if err := ValidateSource(model.SourceConfig{ID: "x", Name: "x", Kind: "prometheus", URL: "not-a-url"}); err == nil {
		t.Fatal("expected invalid URL to fail")
	}
	if err := ValidateSource(model.SourceConfig{ID: "x", Name: "x", Kind: "nope", URL: "http://127.0.0.1:9090"}); err == nil {
		t.Fatal("expected unknown kind to fail")
	}
	if err := ValidateResourceSpec(model.ResourceSpec{
		ID: "r", Name: "r", Domain: "k8s", Type: "namespace", Unit: "vCPU",
		Total: 10, Allocated: 11,
	}); err == nil {
		t.Fatal("expected allocated > total to fail")
	}
	if err := ValidateResourceSpec(model.ResourceSpec{
		ID: "r", Name: "r", Domain: "k8s", Type: "namespace", Unit: "vCPU",
		Total: 10, Allocated: 2, SourceID: "prom",
	}); err == nil {
		t.Fatal("expected source without query to fail")
	}
	if err := ValidateSettings(model.Settings{OrgName: "", RefreshSeconds: 30, DefaultTheme: "dark", RetentionDays: 90, DefaultHeadroom: 30}); err == nil {
		t.Fatal("expected empty org name to fail")
	}
}

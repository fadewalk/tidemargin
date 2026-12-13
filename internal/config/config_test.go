package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeConfig(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "capacity.yaml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadAppliesDefaults(t *testing.T) {
	path := writeConfig(t, `
sources:
  - id: prom
    url: http://127.0.0.1:9090
resources:
  - id: payments-api
    name: payments-api
    domain: k8s
    type: namespace
    owner: payments-platform
    total: 320
    unit: vCPU
    source: prom
    query: sum(tidemargin_k8s_namespace_cpu_ratio{namespace="payments-api"})
`)
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Version != Version {
		t.Fatalf("version = %d, want %d", cfg.Version, Version)
	}
	if got := cfg.Sources[0]; got.Kind != "prometheus" || got.Name != "prom" || got.Timeout != "12s" {
		t.Fatalf("source defaults not applied: %+v", got)
	}
	r := cfg.Resources[0]
	if r.Window != "30d" || r.Step != "1h" {
		t.Fatalf("window defaults not applied: %+v", r)
	}
	if r.Threshold.Low != 40 || r.Threshold.High != 80 || r.Threshold.TargetHeadroomDays != 30 {
		t.Fatalf("threshold defaults not applied: %+v", r.Threshold)
	}
	if r.SafetyMargin != 0.9 {
		t.Fatalf("safety margin = %v, want 0.9", r.SafetyMargin)
	}
}

func TestLoadRejectsUnknownField(t *testing.T) {
	path := writeConfig(t, `
sources:
  - id: prom
    url: http://127.0.0.1:9090
resources:
  - id: payments-api
    name: payments-api
    domain: k8s
    type: namespace
    owner: payments-platform
    total: 320
    unit: vCPU
    source: prom
    query: up
    thresold:
      high: 80
`)
	_, err := Load(path)
	if err == nil || !strings.Contains(err.Error(), "field thresold not found") {
		t.Fatalf("expected unknown-field error, got %v", err)
	}
}

func TestLoadRejectsUnknownSource(t *testing.T) {
	path := writeConfig(t, `
resources:
  - id: payments-api
    name: payments-api
    domain: k8s
    type: namespace
    owner: payments-platform
    total: 320
    unit: vCPU
    source: missing
    query: up
`)
	_, err := Load(path)
	if err == nil || !strings.Contains(err.Error(), `unknown source "missing"`) {
		t.Fatalf("expected unknown-source error, got %v", err)
	}
}

func TestLoadAllowsInventoryOnlyResource(t *testing.T) {
	path := writeConfig(t, `
resources:
  - id: legacy-vm-01
    name: legacy-vm-01
    domain: vm
    type: virtual-machine
    owner: platform
    total: 64
    unit: vCPU
`)
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Resources[0].Source != "" || cfg.Resources[0].Query != "" {
		t.Fatalf("inventory-only resource should have no source: %+v", cfg.Resources[0])
	}
}

func TestParseWindow(t *testing.T) {
	cases := map[string]time.Duration{
		"30d":  30 * 24 * time.Hour,
		"1.5d": 36 * time.Hour,
		"12h":  12 * time.Hour,
		"30m":  30 * time.Minute,
	}
	for raw, want := range cases {
		got, err := ParseWindow(raw)
		if err != nil {
			t.Fatalf("ParseWindow(%q): %v", raw, err)
		}
		if got != want {
			t.Fatalf("ParseWindow(%q) = %s, want %s", raw, got, want)
		}
	}
	if _, err := ParseWindow("30days"); err == nil {
		t.Fatal("expected invalid duration to fail")
	}
}

func TestExampleConfigLoads(t *testing.T) {
	cfg, err := Load("../../capacity.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Resources) != 8 {
		t.Fatalf("example resources = %d, want 8", len(cfg.Resources))
	}
	if len(cfg.Sources) != 1 || cfg.Sources[0].ID != "prometheus-local" {
		t.Fatalf("example sources = %+v", cfg.Sources)
	}
}

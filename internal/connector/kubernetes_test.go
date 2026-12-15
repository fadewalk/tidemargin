package connector

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func k8sMock(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/version", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"gitVersion":"v1.31.2"}`))
	})
	mux.HandleFunc("/api/v1/namespaces", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"items":[
			{"metadata":{"name":"checkout","labels":{"tidemargin.io/owner":"交易平台组","tidemargin.io/group":"支付","tidemargin.io/env":"prod"},"annotations":{}}},
			{"metadata":{"name":"analytics","labels":{},"annotations":{}}},
			{"metadata":{"name":"legacy","labels":{},"annotations":{}}},
			{"metadata":{"name":"kube-system","labels":{},"annotations":{}}}
		]}`))
	})
	mux.HandleFunc("/api/v1/namespaces/checkout/resourcequotas", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"items":[{"metadata":{"name":"tidemargin-capacity"},
			"status":{"hard":{"requests.cpu":"8","requests.memory":"16Gi"},"used":{"requests.cpu":"6","requests.memory":"12Gi"}}}]}`))
	})
	mux.HandleFunc("/api/v1/namespaces/analytics/resourcequotas", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"items":[
			{"metadata":{"name":"other"},"status":{"hard":{"pods":"20"}}},
			{"metadata":{"name":"memory-only"},"status":{"hard":{"requests.memory":"32Gi"},"used":{"requests.memory":"8Gi"}}}
		]}`))
	})
	mux.HandleFunc("/api/v1/namespaces/legacy/resourcequotas", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"items":[]}`))
	})
	mux.HandleFunc("/api/v1/namespaces/kube-system/resourcequotas", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"items":[]}`))
	})
	return httptest.NewServer(mux)
}

func TestKubernetesDiscoverMapsQuotaToCapacity(t *testing.T) {
	srv := k8sMock(t)
	defer srv.Close()

	k := NewKubernetes(KubernetesConfig{ID: "k8s", URL: srv.URL, Cluster: "prod-sh-01", Timeout: 2 * time.Second})
	specs, err := k.Discover(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(specs) != 4 {
		t.Fatalf("specs = %d, want 4", len(specs))
	}
	byID := map[string]struct {
		total, allocated float64
		unit, owner      string
		tags             []string
	}{}
	for _, spec := range specs {
		byID[spec.ID] = struct {
			total, allocated float64
			unit, owner      string
			tags             []string
		}{spec.Total, spec.Allocated, spec.Unit, spec.Owner, spec.Tags}
	}

	checkout, ok := byID["prod-sh-01-checkout"]
	if !ok {
		t.Fatalf("checkout missing from %v", byID)
	}
	if checkout.total != 8 || checkout.allocated != 6 || checkout.unit != "vCPU" {
		t.Fatalf("checkout capacity = %+v, want 8/6 vCPU", checkout)
	}
	if checkout.owner != "交易平台组" {
		t.Fatalf("owner = %q, want the label value", checkout.owner)
	}
	if !hasTag(checkout.tags, "quota:tidemargin-capacity") {
		t.Fatalf("checkout tags = %v", checkout.tags)
	}

	analytics := byID["prod-sh-01-analytics"]
	if analytics.unit != "GB" || analytics.total != 32 || analytics.allocated != 8 {
		t.Fatalf("analytics should fall back to memory quota: %+v", analytics)
	}

	legacy := byID["prod-sh-01-legacy"]
	if !hasTag(legacy.tags, "no-quota") || legacy.total != 0 {
		t.Fatalf("legacy tags = %v total = %v, want no-quota and 0", legacy.tags, legacy.total)
	}
	if !hasTag(byID["prod-sh-01-kube-system"].tags, "system") {
		t.Fatalf("kube-system should be tagged system: %v", byID["prod-sh-01-kube-system"].tags)
	}
}

func TestKubernetesHealthRejectsEmptyVersion(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"gitVersion":""}`))
	}))
	defer srv.Close()
	k := NewKubernetes(KubernetesConfig{URL: srv.URL, Timeout: time.Second})
	if err := k.Health(context.Background()); err == nil {
		t.Fatal("health should fail when /version has no gitVersion")
	}
}

// A token without list permission must fail loudly instead of returning a
// catalog where every namespace looks like it has no quota.
func TestKubernetesDiscoverFailsWhenQuotasForbidden(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/namespaces", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"items":[{"metadata":{"name":"a"}},{"metadata":{"name":"b"}}]}`))
	})
	mux.HandleFunc("/api/v1/namespaces/", func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"message":"forbidden"}`, http.StatusForbidden)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	k := NewKubernetes(KubernetesConfig{URL: srv.URL, Timeout: time.Second})
	_, err := k.Discover(context.Background())
	if err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("err = %v, want a 403 error", err)
	}
}

func TestParseQuantity(t *testing.T) {
	cases := []struct {
		raw  string
		want float64
	}{
		{"8", 8},
		{"500m", 0.5},
		{"1500m", 1.5},
		{"2.5", 2.5},
		{"16Gi", 16 * (1 << 30)},
		{"512Mi", 512 * (1 << 20)},
		{"1Ti", float64(1 << 40)},
		{"1e3", 1000},
		{"", 0},
	}
	for _, c := range cases {
		got, err := parseQuantity(c.raw)
		if err != nil {
			t.Fatalf("parseQuantity(%q): %v", c.raw, err)
		}
		if got != c.want {
			t.Fatalf("parseQuantity(%q) = %v, want %v", c.raw, got, c.want)
		}
	}
}

func hasTag(tags []string, want string) bool {
	for _, tag := range tags {
		if tag == want {
			return true
		}
	}
	return false
}
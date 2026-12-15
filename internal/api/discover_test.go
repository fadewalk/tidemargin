package api_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/fadewalk/tidemargin/internal/api"
	"github.com/fadewalk/tidemargin/internal/connector"
	"github.com/fadewalk/tidemargin/internal/model"
	"github.com/fadewalk/tidemargin/internal/store"
)

func fakeKubernetes(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/namespaces", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"items":[
			{"metadata":{"name":"checkout","labels":{"tidemargin.io/owner":"交易平台组"}}},
			{"metadata":{"name":"analytics","labels":{}}}
		]}`))
	})
	mux.HandleFunc("/api/v1/namespaces/checkout/resourcequotas", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"items":[{"metadata":{"name":"tidemargin-capacity"},
			"status":{"hard":{"requests.cpu":"8"},"used":{"requests.cpu":"6"}}}]}`))
	})
	mux.HandleFunc("/api/v1/namespaces/analytics/resourcequotas", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"items":[]}`))
	})
	return httptest.NewServer(mux)
}

func TestDiscoverAndImportResources(t *testing.T) {
	upstream := fakeKubernetes(t)
	defer upstream.Close()

	st, err := store.Open(filepath.Join(t.TempDir(), "tidemargin.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.UpsertSource(context.Background(), model.SourceConfig{
		ID: "k8s-local", Name: "本地集群", Kind: "kubernetes", URL: upstream.URL,
		Timeout: "2s", Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	api.NewManaged(nil, st, connector.DefaultRegistry()).Register(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	var preview struct {
		SourceID string               `json:"sourceId"`
		Specs    []model.ResourceSpec `json:"specs"`
		Existing []string             `json:"existingIds"`
	}
	doJSON(t, srv.URL+"/api/connections/k8s-local/discover", http.MethodGet, nil, http.StatusOK, &preview)
	if preview.SourceID != "k8s-local" || len(preview.Specs) != 2 {
		t.Fatalf("preview = %+v", preview)
	}
	var checkout model.ResourceSpec
	for _, spec := range preview.Specs {
		if spec.Name == "checkout" {
			checkout = spec
		}
	}
	if checkout.Total != 8 || checkout.Allocated != 6 || checkout.Owner != "交易平台组" {
		t.Fatalf("checkout spec = %+v", checkout)
	}

	var imported struct {
		Created []model.ResourceSpec `json:"created"`
		Skipped []struct {
			ID     string `json:"id"`
			Reason string `json:"reason"`
		} `json:"skipped"`
	}
	doJSON(t, srv.URL+"/api/connections/k8s-local/import", http.MethodPost,
		map[string]any{"ids": []string{checkout.ID, "does-not-exist"}}, http.StatusOK, &imported)
	if len(imported.Created) != 1 || len(imported.Skipped) != 1 {
		t.Fatalf("import = %+v", imported)
	}
	if imported.Skipped[0].Reason == "" {
		t.Fatal("skipped entries need a reason")
	}

	// Importing twice must not duplicate or overwrite.
	var again struct {
		Created []model.ResourceSpec `json:"created"`
		Skipped []struct {
			ID string `json:"id"`
		} `json:"skipped"`
	}
	doJSON(t, srv.URL+"/api/connections/k8s-local/import", http.MethodPost,
		map[string]any{"ids": []string{checkout.ID}}, http.StatusOK, &again)
	if len(again.Created) != 0 || len(again.Skipped) != 1 {
		t.Fatalf("second import = %+v", again)
	}

	var specs []model.ResourceSpec
	doJSON(t, srv.URL+"/api/resource-specs", http.MethodGet, nil, http.StatusOK, &specs)
	if len(specs) != 1 || specs[0].ID != checkout.ID {
		t.Fatalf("catalog = %+v", specs)
	}
}

// A metrics-only source must say so instead of returning an empty discovery.
func TestDiscoverRejectsMetricsOnlySource(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "tidemargin.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.UpsertSource(context.Background(), model.SourceConfig{
		ID: "prom", Name: "Prometheus", Kind: "prometheus", URL: "http://127.0.0.1:9090",
		Timeout: "2s", Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	api.NewManaged(nil, st, connector.DefaultRegistry()).Register(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	var body map[string]string
	doJSON(t, srv.URL+"/api/connections/prom/discover", http.MethodGet, nil, http.StatusBadRequest, &body)
	if body["error"] == "" {
		t.Fatalf("expected an explanatory error, got %+v", body)
	}
}

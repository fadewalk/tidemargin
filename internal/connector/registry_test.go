package connector

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/fadewalk/tidemargin/internal/model"
)

func TestDefaultRegistryMetadataAndBuild(t *testing.T) {
	reg := DefaultRegistry()
	list := reg.List()
	if len(list) < 5 {
		t.Fatalf("registry has %d descriptors", len(list))
	}
	if list[0].Status != "stable" {
		t.Fatalf("first descriptor is %q, want a stable connector", list[0].Status)
	}
	for _, d := range list {
		if d.Kind == "" || d.Name == "" || len(d.Capabilities) == 0 {
			t.Fatalf("incomplete descriptor: %+v", d)
		}
	}
	prom, ok := reg.Get("prometheus")
	if !ok {
		t.Fatal("prometheus not registered")
	}
	if len(prom.ConfigFields) == 0 || len(prom.Scopes) == 0 {
		t.Fatalf("prometheus descriptor lacks form metadata: %+v", prom)
	}
	if _, err := reg.Build(model.SourceConfig{Kind: "kubernetes", URL: "https://example"}); err == nil {
		t.Fatal("planned connector should not build")
	}
	if err := reg.Validate(model.SourceConfig{Kind: "prometheus", URL: "http://127.0.0.1:9090"}); err != nil {
		t.Fatalf("valid source rejected: %v", err)
	}
	if err := reg.Validate(model.SourceConfig{Kind: "prometheus", URL: "not-a-url"}); err != nil {
		t.Fatalf("registry validation should leave URL semantics to the factory: %v", err)
	}
	if err := reg.Validate(model.SourceConfig{Kind: "cmdb", URL: "http://cmdb"}); err == nil {
		t.Fatal("planned connector passed validation")
	}
}

func TestRegistryHealthReport(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/v1/query") {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"status":"success","data":{"resultType":"vector","result":[]}}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	reg := DefaultRegistry()
	report := reg.Test(context.Background(), model.SourceConfig{
		ID: "prom", Name: "Prometheus", Kind: "prometheus", URL: srv.URL, Timeout: "2s",
	})
	if !report.OK || len(report.Checks) != 2 || report.Checks[1].Status != "ok" {
		t.Fatalf("health report = %+v", report)
	}

	bad := reg.Test(context.Background(), model.SourceConfig{
		ID: "missing", Name: "Missing", Kind: "prometheus", URL: "http://127.0.0.1:1", Timeout: "200ms",
	})
	if bad.OK || len(bad.Checks) < 2 {
		t.Fatalf("failed health report = %+v", bad)
	}
}

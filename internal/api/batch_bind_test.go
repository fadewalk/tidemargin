package api_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/fadewalk/tidemargin/internal/model"
)

func TestBatchBindResourceSpecs(t *testing.T) {
	st, srv := newCSVTestServer(t)
	ctx := context.Background()

	var metric model.SourceConfig
	doJSON(t, srv.URL+"/api/connections", http.MethodPost,
		model.SourceConfig{Name: "本地 Prometheus", Kind: "prometheus", URL: "http://127.0.0.1:9090", Timeout: "2s", Enabled: true},
		http.StatusCreated, &metric)
	var inventory model.SourceConfig
	doJSON(t, srv.URL+"/api/connections", http.MethodPost,
		model.SourceConfig{Name: "资产清单", Kind: "http-inventory", URL: "http://127.0.0.1:9096/hosts", Timeout: "2s", Enabled: true, Options: map[string]string{"listPath": "hosts", "idPath": "id"}},
		http.StatusCreated, &inventory)

	specs := []model.ResourceSpec{
		{
			ID: "csv-hosts-1001", Name: "vm-order-01", Domain: "vm", Type: "host",
			Org: model.Org{Group: "支付组", Project: "结算", Env: "prod"}, Owner: "张三",
			Total: 64, Unit: "vCPU", Threshold: model.Threshold{Low: 40, High: 80, TargetHeadroomDays: 30},
			SafetyMargin: 0.9, ExternalID: "csv-hosts:csv:1001", Tags: []string{"origin:csv-hosts"},
			Window: "30d", Step: "1h",
		},
		{
			ID: "csv-hosts-1002", Name: "vm-order-02", Domain: "vm", Type: "host",
			Org: model.Org{Group: "数据组", Project: "仓库", Env: "staging"}, Owner: "李四",
			Total: 32, Unit: "vCPU", Threshold: model.Threshold{Low: 40, High: 80, TargetHeadroomDays: 30},
			SafetyMargin: 0.9, ExternalID: "csv-hosts:csv:1002", Tags: []string{"origin:csv-hosts"},
			Window: "30d", Step: "1h",
		},
	}
	for _, spec := range specs {
		if _, err := st.UpsertResourceSpec(ctx, spec); err != nil {
			t.Fatal(err)
		}
	}

	var out struct {
		SourceID string   `json:"sourceId"`
		Updated  int      `json:"updated"`
		IDs      []string `json:"ids"`
		Skipped  []struct {
			ID     string `json:"id"`
			Reason string `json:"reason"`
		} `json:"skipped"`
	}
	body := map[string]any{
		"ids":      []string{"csv-hosts-1001", "csv-hosts-1002", "missing-id", "csv-hosts-1001"},
		"sourceId": metric.ID,
		"query":    `cpu_ratio{instance="{{name}}",host="{{nativeId}}",group="{{ group }}",owner="{{owner}}"}`,
		"window":   "7d",
		"step":     "1h",
	}
	doJSON(t, srv.URL+"/api/resource-specs/batch-bind", http.MethodPost, body, http.StatusOK, &out)
	if out.Updated != 2 || len(out.IDs) != 2 || len(out.Skipped) != 1 || out.Skipped[0].ID != "missing-id" {
		t.Fatalf("batch bind = %+v", out)
	}
	got, err := st.GetResourceSpec(ctx, "csv-hosts-1001")
	if err != nil {
		t.Fatal(err)
	}
	wantQuery := `cpu_ratio{instance="vm-order-01",host="1001",group="支付组",owner="张三"}`
	if got.SourceID != metric.ID || got.Query != wantQuery || got.Window != "7d" || got.Step != "1h" {
		t.Fatalf("bound spec = %+v", got)
	}
	if got.ExternalID != "csv-hosts:csv:1001" || got.Org.Group != "支付组" || got.Total != 64 {
		t.Fatalf("binding must preserve identity and catalog fields: %+v", got)
	}

	// Non-metric sources, template errors and validation failures are rejected.
	var apiErr struct {
		Error string `json:"error"`
	}
	doJSON(t, srv.URL+"/api/resource-specs/batch-bind", http.MethodPost,
		map[string]any{"ids": []string{"csv-hosts-1001"}, "sourceId": inventory.ID, "query": "up{{id}}"},
		http.StatusBadRequest, &apiErr)
	if !strings.Contains(apiErr.Error, "指标") {
		t.Fatalf("inventory source error = %q", apiErr.Error)
	}
	doJSON(t, srv.URL+"/api/resource-specs/batch-bind", http.MethodPost,
		map[string]any{"ids": []string{"csv-hosts-1001"}, "sourceId": metric.ID, "query": "up"},
		http.StatusBadRequest, &apiErr)
	if !strings.Contains(apiErr.Error, "占位符") {
		t.Fatalf("static query error = %q", apiErr.Error)
	}
	doJSON(t, srv.URL+"/api/resource-specs/batch-bind", http.MethodPost,
		map[string]any{"ids": []string{"csv-hosts-1001"}, "sourceId": metric.ID, "query": "up{{nope}}"},
		http.StatusBadRequest, &apiErr)
	if !strings.Contains(apiErr.Error, "nope") {
		t.Fatalf("unknown placeholder error = %q", apiErr.Error)
	}
	var skipped struct {
		Updated int `json:"updated"`
		Skipped []struct {
			ID     string `json:"id"`
			Reason string `json:"reason"`
		} `json:"skipped"`
	}
	doJSON(t, srv.URL+"/api/resource-specs/batch-bind", http.MethodPost,
		map[string]any{"ids": []string{"csv-hosts-1001"}, "sourceId": metric.ID, "query": "up{{id}}", "window": "bad", "step": "1h"},
		http.StatusOK, &skipped)
	if skipped.Updated != 0 || len(skipped.Skipped) != 1 || !strings.Contains(skipped.Skipped[0].Reason, "window") {
		t.Fatalf("invalid window = %+v", skipped)
	}
}

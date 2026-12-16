package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fadewalk/tidemargin/internal/api"
	"github.com/fadewalk/tidemargin/internal/config"
	"github.com/fadewalk/tidemargin/internal/connector"
	"github.com/fadewalk/tidemargin/internal/live"
	"github.com/fadewalk/tidemargin/internal/model"
	"github.com/fadewalk/tidemargin/internal/store"
)

func TestManagedAPI(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/v1/query_range" {
			start := r.URL.Query().Get("start")
			step := r.URL.Query().Get("step")
			_ = start
			_ = step
			_, _ = w.Write([]byte(`{"status":"success","data":{"resultType":"matrix","result":[{"values":[[1700000000,"60"],[1700003600,"62"],[1700007200,"64"]]}]}}`))
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/v1/query") {
			_, _ = w.Write([]byte(`{"status":"success","data":{"resultType":"vector","result":[]}}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer upstream.Close()

	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "tidemargin.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	cfg := &config.Config{
		Version: 1,
		Sources: []config.Source{{ID: "prom", Name: "Prometheus", Kind: "prometheus", URL: upstream.URL, Timeout: "2s"}},
		Resources: []config.Resource{
			{
				ID: "api", Name: "api", Domain: "k8s", Type: "namespace",
				Org:   config.Org{Group: "示例集团", Project: "交易", Env: "prod", Module: "api"},
				Owner: "平台组", Total: 100, Allocated: 60, Unit: "vCPU",
				Threshold: config.Threshold{Low: 40, High: 80, TargetHeadroomDays: 30},
				Source:    "prom", Query: "up", Window: "30d", Step: "1h",
			},
			{
				ID: "legacy", Name: "legacy", Domain: "vm", Type: "virtual-machine",
				Org:   config.Org{Group: "示例集团", Project: "历史系统", Env: "prod", Module: "legacy"},
				Owner: "平台组", Total: 32, Allocated: 24, Unit: "vCPU",
				Threshold: config.Threshold{Low: 40, High: 80, TargetHeadroomDays: 30},
			},
		},
	}
	if err := st.SeedFromConfig(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	registry := connector.DefaultRegistry()
	provider, err := live.NewFromStore(st, registry, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	api.NewManaged(provider, st, registry).Register(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	var health struct {
		Status  string `json:"status"`
		Storage string `json:"storage"`
		Managed bool   `json:"managed"`
		Version string `json:"version"`
	}
	doJSON(t, srv.URL+"/api/health", http.MethodGet, nil, http.StatusOK, &health)
	if health.Storage != "sqlite" || !health.Managed || health.Version != "0.15.0" {
		t.Fatalf("health = %+v", health)
	}

	var tasks []model.TaskRun
	doJSON(t, srv.URL+"/api/tasks", http.MethodGet, nil, http.StatusOK, &tasks)
	if len(tasks) != 0 {
		t.Fatalf("initial task runs = %+v", tasks)
	}
	var run model.TaskRun
	doJSON(t, srv.URL+"/api/tasks/run", http.MethodPost, map[string]string{"kind": "snapshot_daily"}, http.StatusOK, &run)
	if run.Status != "success" || run.Resources == 0 || run.ID == "" {
		t.Fatalf("task run = %+v", run)
	}
	doJSON(t, srv.URL+"/api/tasks", http.MethodGet, nil, http.StatusOK, &tasks)
	if len(tasks) != 1 || tasks[0].ID != run.ID {
		t.Fatalf("task history = %+v", tasks)
	}

	// Weekly reports are generated through the same task endpoint, archived
	// before delivery, and can be downloaded without re-running the query.
	webhook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":0,"msg":"ok"}`))
	}))
	defer webhook.Close()
	t.Setenv("TEST_REPORT_WEBHOOK", webhook.URL)
	reportSettings, err := st.GetSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	reportSettings.WeeklyReportEnabled = true
	reportSettings.ReportHour = 0
	reportSettings.ReportWebhookEnv = "TEST_REPORT_WEBHOOK"
	reportSettings.ReportWebhookKind = "feishu"
	if _, err := st.SaveSettings(ctx, reportSettings); err != nil {
		t.Fatal(err)
	}
	var reportRun model.TaskRun
	doJSON(t, srv.URL+"/api/tasks/run", http.MethodPost, map[string]string{"kind": "report_weekly"}, http.StatusOK, &reportRun)
	if reportRun.Status != "success" || reportRun.Kind != "report_weekly" {
		t.Fatalf("weekly report task = %+v", reportRun)
	}
	var archives []model.ReportArchiveMeta
	doJSON(t, srv.URL+"/api/reports", http.MethodGet, nil, http.StatusOK, &archives)
	if len(archives) != 1 || archives[0].DeliveryStatus != "sent" || archives[0].ID == "" {
		t.Fatalf("report archives = %+v", archives)
	}
	archiveMD, err := http.Get(srv.URL + "/api/reports/" + archives[0].ID + "/markdown")
	if err != nil {
		t.Fatal(err)
	}
	archiveBody, _ := io.ReadAll(archiveMD.Body)
	archiveMD.Body.Close()
	if archiveMD.StatusCode != http.StatusOK || !strings.Contains(string(archiveBody), "# 容量周报") {
		t.Fatalf("archive markdown: status=%d body=%s", archiveMD.StatusCode, archiveBody)
	}
	archiveHTML, err := http.Get(srv.URL + "/api/reports/" + archives[0].ID + "/html")
	if err != nil {
		t.Fatal(err)
	}
	archiveHTMLBody, _ := io.ReadAll(archiveHTML.Body)
	archiveHTML.Body.Close()
	if archiveHTML.StatusCode != http.StatusOK || !strings.Contains(string(archiveHTMLBody), "<!doctype html>") {
		t.Fatalf("archive html: status=%d body=%s", archiveHTML.StatusCode, archiveHTMLBody)
	}

	var connectors []connector.Descriptor
	doJSON(t, srv.URL+"/api/connectors", http.MethodGet, nil, http.StatusOK, &connectors)
	byKind := map[string]connector.Descriptor{}
	for _, c := range connectors {
		byKind[c.Kind] = c
	}
	if len(connectors) < 5 || byKind["prometheus"].Status != "stable" ||
		byKind["victoriametrics"].Status != "stable" || byKind["kubernetes"].Status != "stable" ||
		byKind["http-inventory"].Status != "beta" {
		t.Fatalf("connectors = %+v", connectors)
	}

	var connections []map[string]any
	doJSON(t, srv.URL+"/api/connections", http.MethodGet, nil, http.StatusOK, &connections)
	if len(connections) != 2 {
		t.Fatalf("connections = %+v", connections)
	}
	if connections[1]["managed"] != false {
		t.Fatalf("inventory source should be unmanaged: %+v", connections[1])
	}

	today := time.Now().UTC().Format("2006-01-02")
	if err := st.SaveResourceSnapshots(ctx, []model.ResourceSnapshot{{
		ResourceID: "api", Date: today, P95: 72, Max: 78, Used: 72, Total: 100,
		Allocated: 60, WaterLevel: 72, Level: model.LevelNormal, DataQuality: "good",
		RecordedAt: time.Now().UTC().Format(time.RFC3339),
	}}, 90); err != nil {
		t.Fatal(err)
	}
	var history model.SnapshotHistory
	doJSON(t, srv.URL+"/api/resources/api/snapshots?days=90", http.MethodGet, nil, http.StatusOK, &history)
	if history.ResourceID != "api" || history.Count != 1 || history.Points[0].P95 != 72 {
		t.Fatalf("snapshot history = %+v", history)
	}

	mdResp, err := http.Get(srv.URL + "/api/report.md")
	if err != nil {
		t.Fatal(err)
	}
	mdBody, _ := io.ReadAll(mdResp.Body)
	mdResp.Body.Close()
	if mdResp.StatusCode != http.StatusOK || !strings.Contains(mdResp.Header.Get("Content-Type"), "text/markdown") ||
		!strings.Contains(string(mdBody), "# 容量周报") {
		t.Fatalf("markdown export: status=%d type=%q body=%s", mdResp.StatusCode, mdResp.Header.Get("Content-Type"), mdBody)
	}
	htmlResp, err := http.Get(srv.URL + "/api/report.html")
	if err != nil {
		t.Fatal(err)
	}
	htmlBody, _ := io.ReadAll(htmlResp.Body)
	htmlResp.Body.Close()
	if htmlResp.StatusCode != http.StatusOK || !strings.Contains(htmlResp.Header.Get("Content-Type"), "text/html") ||
		!strings.Contains(string(htmlBody), "<!doctype html>") || !strings.Contains(string(htmlBody), "TideMargin") {
		t.Fatalf("html export: status=%d type=%q body=%s", htmlResp.StatusCode, htmlResp.Header.Get("Content-Type"), htmlBody)
	}

	var settings model.Settings
	doJSON(t, srv.URL+"/api/settings", http.MethodGet, nil, http.StatusOK, &settings)
	settings.OrgName = "新组织"
	settings.RefreshSeconds = 45
	settings.RetentionDays = 30
	doJSON(t, srv.URL+"/api/settings", http.MethodPut, settings, http.StatusOK, &settings)
	if settings.OrgName != "新组织" || settings.RefreshSeconds != 45 || settings.RetentionDays != 30 || settings.TaskHistoryLimit != 500 {
		t.Fatalf("saved settings = %+v", settings)
	}
	badSettings := settings
	badSettings.TaskHistoryLimit = 10
	var settingsErr struct {
		Error string `json:"error"`
	}
	doJSON(t, srv.URL+"/api/settings", http.MethodPut, badSettings, http.StatusBadRequest, &settingsErr)
	if !strings.Contains(settingsErr.Error, "任务历史") {
		t.Fatalf("invalid task history limit error = %q", settingsErr.Error)
	}
	var retained model.SnapshotHistory
	doJSON(t, srv.URL+"/api/resources/api/snapshots", http.MethodGet, nil, http.StatusOK, &retained)
	if retained.RetentionDays != 30 {
		t.Fatalf("retention did not follow settings: %+v", retained)
	}

	// A new source is validated, persisted and immediately visible.
	created := model.SourceConfig{Name: "VM test", Kind: "victoriametrics", URL: upstream.URL, Timeout: "2s", Enabled: true}
	var source map[string]any
	doJSON(t, srv.URL+"/api/connections", http.MethodPost, created, http.StatusCreated, &source)
	if source["id"] != "vm-test" || source["status"] != "ok" {
		t.Fatalf("created source = %+v", source)
	}
	doJSON(t, srv.URL+"/api/connections/vm-test/test", http.MethodPost, nil, http.StatusOK, &map[string]any{})
	doJSON(t, srv.URL+"/api/connections/vm-test", http.MethodDelete, nil, http.StatusNoContent, nil)

	var spec model.ResourceSpec
	doJSON(t, srv.URL+"/api/resource-specs", http.MethodPost, model.ResourceSpec{
		Name: "cache", Domain: "redis", Type: "instance", Total: 64, Allocated: 16, Unit: "GB",
		Tags: []string{"cache"}, Threshold: model.Threshold{Low: 40, High: 80, TargetHeadroomDays: 30},
	}, http.StatusCreated, &spec)
	if spec.ID == "" || spec.SourceID != "" {
		t.Fatalf("created spec = %+v", spec)
	}
	spec.Allocated = 20
	doJSON(t, srv.URL+"/api/resource-specs/"+spec.ID, http.MethodPut, spec, http.StatusOK, &spec)
	if spec.Allocated != 20 {
		t.Fatalf("updated spec = %+v", spec)
	}
	doJSON(t, srv.URL+"/api/resource-specs/"+spec.ID, http.MethodDelete, nil, http.StatusNoContent, nil)

	// Validation failures should be actionable 4xx, not 500s.
	var apiErr map[string]string
	doJSON(t, srv.URL+"/api/connections", http.MethodPost, model.SourceConfig{Name: "bad", Kind: "prometheus", URL: "not-a-url"}, http.StatusBadRequest, &apiErr)
	if !strings.Contains(apiErr["error"], "http") {
		t.Fatalf("validation error = %+v", apiErr)
	}
	doJSON(t, srv.URL+"/api/admin/reload", http.MethodPost, nil, http.StatusOK, &map[string]any{})
}

func doJSON(t *testing.T, url, method string, body any, wantStatus int, out any) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != wantStatus {
		t.Fatalf("%s %s: status %d, want %d: %s", method, url, resp.StatusCode, wantStatus, data)
	}
	if out != nil && len(data) > 0 {
		if err := json.Unmarshal(data, out); err != nil {
			t.Fatalf("%s %s: decode %s: %v", method, url, data, err)
		}
	}
}

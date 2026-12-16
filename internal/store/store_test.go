package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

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

func TestResourceSnapshotsRetentionAndUpsert(t *testing.T) {
	ctx := context.Background()
	st, err := Open(filepath.Join(t.TempDir(), "tidemargin.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	now := time.Now().UTC()
	oldDate := now.AddDate(0, 0, -90).Format("2006-01-02")
	recentDate := now.AddDate(0, 0, -1).Format("2006-01-02")
	today := now.Format("2006-01-02")
	points := []model.ResourceSnapshot{
		{ResourceID: "r1", Date: oldDate, P95: 31, Max: 40, Total: 100, Used: 31, WaterLevel: 31, Level: model.LevelLow, DataQuality: "good"},
		{ResourceID: "r1", Date: recentDate, P95: 61, Max: 70, Total: 100, Used: 61, WaterLevel: 61, Level: model.LevelNormal, DataQuality: "good"},
		{ResourceID: "r1", Date: today, P95: 64, Max: 72, Total: 100, Used: 64, WaterLevel: 64, Level: model.LevelNormal, DataQuality: "good"},
	}
	if err := st.SaveResourceSnapshots(ctx, points, 30); err != nil {
		t.Fatal(err)
	}
	got, err := st.ListResourceSnapshots(ctx, "r1", 365)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Date != recentDate || got[1].Date != today {
		t.Fatalf("retention result = %+v", got)
	}
	series, err := st.ListSnapshotSeries(ctx, 365)
	if err != nil {
		t.Fatal(err)
	}
	if len(series["r1"]) != 2 {
		t.Fatalf("batch snapshot series = %+v", series)
	}

	points[1].P95 = 99
	points[1].WaterLevel = 99
	points[1].Level = model.LevelHigh
	points[1].Total = 200
	if err := st.SaveResourceSnapshots(ctx, points[1:2], 30); err != nil {
		t.Fatal(err)
	}
	got, err = st.ListResourceSnapshots(ctx, "r1", 365)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].P95 != 99 || got[0].Level != model.LevelHigh || got[0].Total != 100 {
		t.Fatalf("upsert result should keep capacity basis = %+v", got)
	}
}

func TestTaskRunsCreateFinishAndLatest(t *testing.T) {
	ctx := context.Background()
	st, err := Open(filepath.Join(t.TempDir(), "tidemargin.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	first := model.TaskRun{
		ID: "TR-1", Kind: "snapshot_daily", Trigger: "scheduler", Status: "running",
		StartedAt: "2026-12-13T02:00:00Z",
	}
	second := model.TaskRun{
		ID: "TR-2", Kind: "snapshot_daily", Trigger: "manual", Status: "running",
		StartedAt: "2026-12-13T03:00:00Z",
	}
	if err := st.CreateTaskRun(ctx, first); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateTaskRun(ctx, second); err != nil {
		t.Fatal(err)
	}
	first.Status = "success"
	first.FinishedAt = "2026-12-13T02:00:03Z"
	first.DurationMs = 3000
	first.Resources = 8
	first.Message = "ok"
	if err := st.FinishTaskRun(ctx, first); err != nil {
		t.Fatal(err)
	}
	runs, err := st.ListTaskRuns(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 2 || runs[0].ID != "TR-2" {
		t.Fatalf("runs = %+v", runs)
	}
	latest, err := st.LatestTaskRun(ctx, "snapshot_daily")
	if err != nil {
		t.Fatal(err)
	}
	if latest.ID != "TR-2" || latest.Status != "running" {
		t.Fatalf("latest = %+v", latest)
	}
	if _, err := st.LatestTaskRun(ctx, "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing latest error = %v", err)
	}
}

func TestSettingsAutomationAndReportArchive(t *testing.T) {
	ctx := context.Background()
	st, err := Open(filepath.Join(t.TempDir(), "tidemargin.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	settings, err := st.GetSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if settings.SnapshotHour != 2 || settings.ReportHour != 8 || !settings.WeeklyReportEnabled ||
		settings.ReportWebhookEnv != "TIDEMARGIN_REPORT_WEBHOOK" || settings.ReportWebhookKind != "feishu" {
		t.Fatalf("automation defaults = %+v", settings)
	}
	settings.SnapshotHour, settings.ReportHour = 5, 6
	settings.WeeklyReportEnabled = false
	settings.ReportWebhookKind = ""
	saved, err := st.SaveSettings(ctx, settings)
	if err != nil {
		t.Fatal(err)
	}
	if saved.ReportWebhookKind != "feishu" {
		t.Fatalf("normalized webhook kind = %q", saved.ReportWebhookKind)
	}
	got, err := st.GetSettings(ctx)
	if err != nil || got.SnapshotHour != 5 || got.ReportHour != 6 || got.WeeklyReportEnabled {
		t.Fatalf("saved settings = %+v err=%v", got, err)
	}
	got.SnapshotHour = 24
	if _, err := st.SaveSettings(ctx, got); err == nil {
		t.Fatal("expected snapshotHour 24 to fail")
	}

	archive := model.ReportArchive{
		ID: "WR-2026-W50", Title: "容量周报", Period: "2026-12-07 — 2026-12-13",
		GeneratedAt: "2026-12-13T13:00:00Z", Summary: "first",
		Markdown: "# report", HTML: "<html></html>",
		DeliveryStatus: "not_configured",
	}
	if err := st.SaveReportArchive(ctx, archive); err != nil {
		t.Fatal(err)
	}
	archive.Summary = "second"
	if err := st.SaveReportArchive(ctx, archive); err != nil {
		t.Fatal(err)
	}
	rows, err := st.ListReportArchives(ctx, 10)
	if err != nil || len(rows) != 1 || rows[0].Summary != "second" {
		t.Fatalf("archive upsert = %+v err=%v", rows, err)
	}
	if err := st.UpdateReportDelivery(ctx, archive.ID, "sent", "ok"); err != nil {
		t.Fatal(err)
	}
	found, err := st.GetReportArchive(ctx, archive.ID)
	if err != nil || found.DeliveryStatus != "sent" || found.Markdown != "# report" {
		t.Fatalf("archive get = %+v err=%v", found, err)
	}
}

// The task table is an audit aid, not an archive. Finishing a run must keep it
// bounded so a long-lived instance does not grow the file forever.
func TestFinishTaskRunTrimsHistory(t *testing.T) {
	ctx := context.Background()
	st, err := Open(filepath.Join(t.TempDir(), "tidemargin.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	base := time.Date(2026, 1, 1, 2, 0, 0, 0, time.UTC)
	total := defaultTaskHistoryLimit + 5
	for i := 0; i < total; i++ {
		run := model.TaskRun{
			ID: fmt.Sprintf("TR-%04d", i), Kind: "snapshot_daily", Trigger: "scheduler",
			Status: "running", StartedAt: base.Add(time.Duration(i) * time.Hour).Format(time.RFC3339),
		}
		if err := st.CreateTaskRun(ctx, run); err != nil {
			t.Fatal(err)
		}
		run.Status = "success"
		if err := st.FinishTaskRun(ctx, run); err != nil {
			t.Fatal(err)
		}
	}

	runs, err := st.ListTaskRuns(ctx, 500)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != defaultTaskHistoryLimit {
		t.Fatalf("kept %d runs, want %d", len(runs), defaultTaskHistoryLimit)
	}
	if runs[0].ID != fmt.Sprintf("TR-%04d", total-1) {
		t.Fatalf("newest run lost: %+v", runs[0])
	}
}

// A v0.11 database has no external_id column. Opening it must migrate in
// place, not fail because an index references a column that does not exist yet,
// and the new identity must be immediately usable.
func TestMigrateAddsExternalID(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v011.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`CREATE TABLE resources (
		id TEXT PRIMARY KEY,
		name TEXT NOT NULL,
		domain TEXT NOT NULL,
		type TEXT NOT NULL,
		org_group TEXT NOT NULL DEFAULT '',
		org_project TEXT NOT NULL DEFAULT '',
		org_env TEXT NOT NULL DEFAULT '',
		org_module TEXT NOT NULL DEFAULT '',
		owner TEXT NOT NULL DEFAULT '',
		total REAL NOT NULL DEFAULT 0,
		allocated REAL NOT NULL DEFAULT 0,
		unit TEXT NOT NULL DEFAULT '',
		tags TEXT NOT NULL DEFAULT '[]',
		threshold_low REAL NOT NULL DEFAULT 40,
		threshold_high REAL NOT NULL DEFAULT 80,
		target_headroom_days INTEGER NOT NULL DEFAULT 30,
		safety_margin REAL NOT NULL DEFAULT 0.9,
		source_id TEXT NOT NULL DEFAULT '',
		query TEXT NOT NULL DEFAULT '',
		window TEXT NOT NULL DEFAULT '30d',
		step TEXT NOT NULL DEFAULT '1h',
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL
	)`); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`INSERT INTO resources (id, name, domain, type, created_at, updated_at)
		VALUES ('legacy', '旧资源', 'vm', 'host', 'now', 'now')`); err != nil {
		t.Fatal(err)
	}
	_ = raw.Close()

	st, err := Open(path)
	if err != nil {
		t.Fatalf("open v0.11 database: %v", err)
	}
	defer st.Close()

	ctx := context.Background()
	legacy, err := st.GetResourceSpec(ctx, "legacy")
	if err != nil {
		t.Fatal(err)
	}
	if legacy.ExternalID != "" {
		t.Fatalf("legacy row external id = %q", legacy.ExternalID)
	}
	spec := legacy
	spec.Total = 8
	spec.Unit = "vCPU"
	spec.ExternalID = "cmdb:host:1001"
	if _, err := st.UpsertResourceSpec(ctx, spec); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetResourceSpecByExternalID(ctx, "cmdb:host:1001")
	if err != nil || got.ID != "legacy" {
		t.Fatalf("lookup by external id: %+v %v", got, err)
	}
}

func TestTaskHistoryLimitSetting(t *testing.T) {
	ctx := context.Background()
	st, err := Open(filepath.Join(t.TempDir(), "tidemargin.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	settings, err := st.GetSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if settings.TaskHistoryLimit != defaultTaskHistoryLimit {
		t.Fatalf("default taskHistoryLimit = %d", settings.TaskHistoryLimit)
	}
	settings.TaskHistoryLimit = 10
	if _, err := st.SaveSettings(ctx, settings); err == nil {
		t.Fatal("expected validation error for limit below minimum")
	}
	settings.TaskHistoryLimit = 50
	if _, err := st.SaveSettings(ctx, settings); err != nil {
		t.Fatal(err)
	}

	base := time.Date(2026, 2, 1, 2, 0, 0, 0, time.UTC)
	for i := 0; i < 55; i++ {
		run := model.TaskRun{
			ID: fmt.Sprintf("TR-limit-%04d", i), Kind: "snapshot_daily", Trigger: "scheduler",
			Status: "running", StartedAt: base.Add(time.Duration(i) * time.Hour).Format(time.RFC3339),
		}
		if err := st.CreateTaskRun(ctx, run); err != nil {
			t.Fatal(err)
		}
		run.Status = "success"
		if err := st.FinishTaskRun(ctx, run); err != nil {
			t.Fatal(err)
		}
	}
	runs, err := st.ListTaskRuns(ctx, 500)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 50 {
		t.Fatalf("kept %d runs with limit 50, want 50", len(runs))
	}

	// Lowering the bound prunes on save through PruneTaskRuns.
	settings.TaskHistoryLimit = 50
	if _, err := st.SaveSettings(ctx, settings); err != nil {
		t.Fatal(err)
	}
	if _, err := st.PruneTaskRuns(ctx, 50); err != nil {
		t.Fatal(err)
	}
	runs, _ = st.ListTaskRuns(ctx, 500)
	if len(runs) != 50 {
		t.Fatalf("after prune kept %d runs, want 50", len(runs))
	}
}

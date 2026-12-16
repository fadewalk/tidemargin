package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fadewalk/tidemargin/internal/connector"
	"github.com/fadewalk/tidemargin/internal/model"
	"github.com/fadewalk/tidemargin/internal/store"
	"github.com/fadewalk/tidemargin/internal/tasks"
)

// TestInventorySchedulerRunsOnConfiguredInterval verifies the settings value
// actually drives the schedule and that each run lands in the task history.
func TestInventorySchedulerRunsOnConfiguredInterval(t *testing.T) {
	var hits int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{"items": []map[string]any{
				{"id": 1, "name": "vm-sched-01", "cpu_total": 4, "cpu_allocated": 1},
			}},
		})
	}))
	defer upstream.Close()

	st, err := store.Open(filepath.Join(t.TempDir(), "tidemargin.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.UpsertSource(context.Background(), model.SourceConfig{
		ID: "cmdb", Name: "资产清单", Kind: "http-inventory", URL: upstream.URL,
		Timeout: "2s", Enabled: true,
		Options: map[string]string{"itemsPath": "data.items", "idPath": "id", "namePath": "name", "totalPath": "cpu_total", "allocatedPath": "cpu_allocated"},
	}); err != nil {
		t.Fatal(err)
	}
	server := NewManaged(nil, st, connector.DefaultRegistry())
	sch := server.inventoryScheduler

	// Disabled: no upstream request, no task run.
	ctx := context.Background()
	sch.tick(ctx)
	if atomic.LoadInt32(&hits) != 0 {
		t.Fatal("sync ran while the interval is 0")
	}

	settings, err := st.GetSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	settings.InventorySyncMinutes = 5
	if _, err := st.SaveSettings(ctx, settings); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	sch.now = func() time.Time { return now }
	sch.tick(ctx)
	if atomic.LoadInt32(&hits) != 1 {
		t.Fatalf("first tick hits = %d, want 1", hits)
	}
	runs, err := st.ListTaskRuns(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 1 || runs[0].Kind != tasks.InventorySyncKind || runs[0].Status != "success" {
		t.Fatalf("task runs = %+v", runs)
	}
	specs, _ := st.ListResourceSpecs(ctx)
	if len(specs) != 1 || specs[0].ID != "cmdb-1" || specs[0].Owner != "未标注" {
		t.Fatalf("synced specs = %+v", specs)
	}

	// Two minutes later the interval has not elapsed, even across a minute tick.
	now = now.Add(2 * time.Minute)
	sch.tick(ctx)
	if atomic.LoadInt32(&hits) != 1 {
		t.Fatalf("tick inside the interval must be skipped, hits = %d", hits)
	}
	now = now.Add(4 * time.Minute)
	sch.tick(ctx)
	if atomic.LoadInt32(&hits) != 2 {
		t.Fatalf("tick after the interval should run, hits = %d", hits)
	}
}

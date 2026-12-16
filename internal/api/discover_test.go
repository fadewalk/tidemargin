package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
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

// fakeCMDB serves a deliberately non-BlueKing shape: objects arrive under
// data.items, capacity sits on the object itself and paging is offset/limit.
// The test never mentions a vendor: only field paths are configured.
type fakeCMDB struct {
	mu    sync.Mutex
	hosts []map[string]any
}

func (f *fakeCMDB) set(hosts []map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.hosts = hosts
}

func (f *fakeCMDB) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	hosts := append([]map[string]any(nil), f.hosts...)
	f.mu.Unlock()

	offset := 0
	limit := 200
	fmt.Sscanf(r.URL.Query().Get("offset"), "%d", &offset)
	fmt.Sscanf(r.URL.Query().Get("limit"), "%d", &limit)
	if limit <= 0 {
		limit = 200
	}
	if offset > len(hosts) {
		offset = len(hosts)
	}
	end := offset + limit
	if end > len(hosts) {
		end = len(hosts)
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"data": map[string]any{"items": hosts[offset:end], "total": len(hosts)},
	})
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
		SourceID     string               `json:"sourceId"`
		Specs        []model.ResourceSpec `json:"specs"`
		Existing     []string             `json:"existingIds"`
		ExistingExts []string             `json:"existingExternalIds"`
	}
	doJSON(t, srv.URL+"/api/connections/k8s-local/discover", http.MethodGet, nil, http.StatusOK, &preview)
	if preview.SourceID != "k8s-local" || len(preview.Specs) != 2 {
		t.Fatalf("preview = %+v", preview)
	}
	if len(preview.Existing) != 0 || len(preview.ExistingExts) != 0 {
		t.Fatalf("empty catalog must report no existing identities: %+v", preview)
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
	if checkout.ExternalID != "k8s-local:namespace:checkout" {
		t.Fatalf("checkout external id = %q", checkout.ExternalID)
	}

	var imported struct {
		Created []model.ResourceSpec `json:"created"`
		Updated []model.ResourceSpec `json:"updated"`
		Skipped []struct {
			ID     string `json:"id"`
			Reason string `json:"reason"`
		} `json:"skipped"`
	}
	doJSON(t, srv.URL+"/api/connections/k8s-local/import", http.MethodPost,
		map[string]any{"ids": []string{checkout.ID, "does-not-exist"}}, http.StatusOK, &imported)
	if len(imported.Created) != 1 || len(imported.Updated) != 0 || len(imported.Skipped) != 1 {
		t.Fatalf("import = %+v", imported)
	}
	if imported.Skipped[0].Reason == "" {
		t.Fatal("skipped entries need a reason")
	}

	// Importing an unchanged object again must be a no-op, not a duplicate.
	var again struct {
		Created []model.ResourceSpec `json:"created"`
		Updated []model.ResourceSpec `json:"updated"`
		Skipped []struct {
			ID     string `json:"id"`
			Reason string `json:"reason"`
		} `json:"skipped"`
	}
	doJSON(t, srv.URL+"/api/connections/k8s-local/import", http.MethodPost,
		map[string]any{"ids": []string{checkout.ID}}, http.StatusOK, &again)
	if len(again.Created) != 0 || len(again.Updated) != 0 || len(again.Skipped) != 1 {
		t.Fatalf("second import = %+v", again)
	}
	if again.Skipped[0].Reason != "已是最新，无需更新" {
		t.Fatalf("second import reason = %q", again.Skipped[0].Reason)
	}

	var specs []model.ResourceSpec
	doJSON(t, srv.URL+"/api/resource-specs", http.MethodGet, nil, http.StatusOK, &specs)
	if len(specs) != 1 || specs[0].ID != checkout.ID {
		t.Fatalf("catalog = %+v", specs)
	}
}

// TestGenericInventoryReconciliation covers the "any CMDB" path end to end:
// declaration-only mapping, paged reads, rename-in-place and ID conflicts.
func TestGenericInventoryReconciliation(t *testing.T) {
	upstream := &fakeCMDB{}
	upstream.set([]map[string]any{
		{"id": 101, "name": "vm-checkout-01", "cpu_total": 16, "cpu_allocated": 9,
			"biz": map[string]any{"name": "交易平台组"}, "owner": "张三", "tags": []string{"prod"}},
		{"id": 102, "name": "vm-checkout-02", "cpu_total": 8, "cpu_allocated": 3,
			"biz": map[string]any{"name": "交易平台组"}, "owner": "李四"},
	})
	server := httptest.NewServer(upstream)
	defer server.Close()

	st, err := store.Open(filepath.Join(t.TempDir(), "tidemargin.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.UpsertSource(context.Background(), model.SourceConfig{
		ID: "cmdb", Name: "资产清单", Kind: "http-inventory", URL: server.URL + "/hosts",
		Timeout: "2s", Enabled: true,
		Options: map[string]string{
			"itemsPath": "data.items", "idPath": "id", "namePath": "name",
			"totalPath": "cpu_total", "allocatedPath": "cpu_allocated",
			"groupPath": "biz.name", "ownerPath": "owner", "tagsPath": "tags",
			"pagination": "offset", "pageSize": "1",
		},
	}); err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	api.NewManaged(nil, st, connector.DefaultRegistry()).Register(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	var preview struct {
		Specs []model.ResourceSpec `json:"specs"`
	}
	doJSON(t, srv.URL+"/api/connections/cmdb/discover", http.MethodGet, nil, http.StatusOK, &preview)
	if len(preview.Specs) != 2 {
		t.Fatalf("paged discovery lost objects: %+v", preview.Specs)
	}
	first := preview.Specs[0]
	if first.ExternalID != "cmdb:host:101" || first.ID != "cmdb-101" {
		t.Fatalf("identity mapping = %+v", first)
	}
	if first.Total != 16 || first.Allocated != 9 || first.Org.Group != "交易平台组" || first.Owner != "张三" {
		t.Fatalf("field mapping = %+v", first)
	}
	if first.Unit != "vCPU" || first.Domain != "vm" || first.Type != "host" {
		t.Fatalf("defaults = %+v", first)
	}

	doJSON(t, srv.URL+"/api/connections/cmdb/import", http.MethodPost,
		map[string]any{"ids": []string{"cmdb-101", "cmdb-102"}}, http.StatusOK, &struct {
			Created []model.ResourceSpec `json:"created"`
		}{})

	// Upstream renames 101 and adds 103. Renaming must update, not duplicate.
	upstream.set([]map[string]any{
		{"id": 101, "name": "vm-checkout-01-renamed", "cpu_total": 32, "cpu_allocated": 9,
			"biz": map[string]any{"name": "交易平台组"}, "owner": "张三"},
		{"id": 102, "name": "vm-checkout-02", "cpu_total": 8, "cpu_allocated": 3,
			"biz": map[string]any{"name": "交易平台组"}, "owner": "李四"},
		{"id": 103, "name": "vm-search-01", "cpu_total": 4, "cpu_allocated": 1,
			"biz": map[string]any{"name": "搜索组"}, "owner": "王五"},
	})

	var after struct {
		ExistingExts []string             `json:"existingExternalIds"`
		Specs        []model.ResourceSpec `json:"specs"`
	}
	doJSON(t, srv.URL+"/api/connections/cmdb/discover", http.MethodGet, nil, http.StatusOK, &after)
	if len(after.ExistingExts) != 2 {
		t.Fatalf("existing external ids = %+v", after.ExistingExts)
	}

	var renamed struct {
		Created []model.ResourceSpec `json:"created"`
		Updated []model.ResourceSpec `json:"updated"`
		Skipped []struct {
			ID     string `json:"id"`
			Reason string `json:"reason"`
		} `json:"skipped"`
	}
	doJSON(t, srv.URL+"/api/connections/cmdb/import", http.MethodPost,
		map[string]any{"ids": []string{"cmdb-101"}}, http.StatusOK, &renamed)
	if len(renamed.Created) != 0 || len(renamed.Updated) != 1 {
		t.Fatalf("rename must update in place: %+v", renamed)
	}
	if renamed.Updated[0].ID != "cmdb-101" || renamed.Updated[0].Name != "vm-checkout-01-renamed" {
		t.Fatalf("updated spec = %+v", renamed.Updated[0])
	}

	var specs []model.ResourceSpec
	doJSON(t, srv.URL+"/api/resource-specs", http.MethodGet, nil, http.StatusOK, &specs)
	if len(specs) != 2 {
		t.Fatalf("rename created a duplicate row: %+v", specs)
	}

	// A console edit must not erase the upstream identity: the edit form does
	// not know about externalId, so the API has to preserve it.
	edit := renamed.Updated[0]
	edit.ExternalID = ""
	edit.Name = "改名后手工调整"
	edit.Total = 40
	var edited model.ResourceSpec
	doJSON(t, srv.URL+"/api/resource-specs/"+edit.ID, http.MethodPut, edit, http.StatusOK, &edited)
	if edited.ExternalID != "cmdb:host:101" {
		t.Fatalf("external id lost on edit: %+v", edited)
	}
	if _, err := st.GetResourceSpecByExternalID(context.Background(), "cmdb:host:101"); err != nil {
		t.Fatalf("lookup after edit: %v", err)
	}

	// Two rows must never claim the same upstream object.
	other, err := st.GetResourceSpec(context.Background(), "cmdb-102")
	if err != nil {
		t.Fatal(err)
	}
	other.ExternalID = "cmdb:host:101"
	doJSON(t, srv.URL+"/api/resource-specs/cmdb-102", http.MethodPut, other, http.StatusConflict, &map[string]string{})

	// A local row that already owns the slug but has a different upstream
	// identity is a conflict, not something to overwrite.
	if _, err := st.UpsertResourceSpec(context.Background(), model.ResourceSpec{
		ID: "cmdb-103", ExternalID: "manual:host:103", Name: "人工录入的 103",
		Domain: "vm", Type: "host", Unit: "vCPU", Total: 2,
	}); err != nil {
		t.Fatal(err)
	}
	var conflict struct {
		Updated []model.ResourceSpec `json:"updated"`
		Skipped []struct {
			ID     string `json:"id"`
			Reason string `json:"reason"`
		} `json:"skipped"`
	}
	doJSON(t, srv.URL+"/api/connections/cmdb/import", http.MethodPost,
		map[string]any{"ids": []string{"cmdb-103"}}, http.StatusOK, &conflict)
	if len(conflict.Updated) != 0 || len(conflict.Skipped) != 1 {
		t.Fatalf("conflict import = %+v", conflict)
	}
	if conflict.Skipped[0].Reason == "" {
		t.Fatal("conflict must explain itself")
	}
	kept, err := st.GetResourceSpec(context.Background(), "cmdb-103")
	if err != nil {
		t.Fatal(err)
	}
	if kept.Name != "人工录入的 103" || kept.ExternalID != "manual:host:103" {
		t.Fatalf("conflict overwrote the local row: %+v", kept)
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

// TestInventorySyncStaleAndRevive covers the Sync path: every upstream object
// is reconciled, vanished objects are tagged stale (never deleted), and the
// tag clears again when the object returns.
func TestInventorySyncStaleAndRevive(t *testing.T) {
	upstream := &fakeCMDB{}
	upstream.set([]map[string]any{
		{"id": 201, "name": "vm-order-01", "cpu_total": 16, "cpu_allocated": 9, "owner": "张三"},
		{"id": 202, "name": "vm-order-02", "cpu_total": 8, "cpu_allocated": 3, "owner": "李四"},
	})
	server := httptest.NewServer(upstream)
	defer server.Close()

	st, err := store.Open(filepath.Join(t.TempDir(), "tidemargin.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.UpsertSource(context.Background(), model.SourceConfig{
		ID: "cmdb", Name: "资产清单", Kind: "http-inventory", URL: server.URL + "/hosts",
		Timeout: "2s", Enabled: true,
		Options: map[string]string{
			"itemsPath": "data.items", "idPath": "id", "namePath": "name",
			"totalPath": "cpu_total", "allocatedPath": "cpu_allocated", "ownerPath": "owner",
		},
	}); err != nil {
		t.Fatal(err)
	}
	// A local-only resource must never be touched by a sync.
	if _, err := st.UpsertResourceSpec(context.Background(), model.ResourceSpec{
		ID: "local-only", Name: "人工资源", Domain: "vm", Type: "host", Unit: "vCPU", Total: 4,
	}); err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	api.NewManaged(nil, st, connector.DefaultRegistry()).Register(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	type syncOut struct {
		Created []model.ResourceSpec `json:"created"`
		Updated []model.ResourceSpec `json:"updated"`
		Skipped []struct {
			ID     string `json:"id"`
			Reason string `json:"reason"`
		} `json:"skipped"`
		MarkedStale []model.ResourceSpec `json:"markedStale"`
	}

	var first syncOut
	doJSON(t, srv.URL+"/api/connections/cmdb/sync", http.MethodPost, nil, http.StatusOK, &first)
	if len(first.Created) != 2 || len(first.Updated) != 0 || len(first.MarkedStale) != 0 {
		t.Fatalf("first sync = %+v", first)
	}
	var second syncOut
	doJSON(t, srv.URL+"/api/connections/cmdb/sync", http.MethodPost, nil, http.StatusOK, &second)
	if len(second.Created) != 0 || len(second.Updated) != 0 || len(second.Skipped) != 2 {
		t.Fatalf("second sync must be a no-op: %+v", second)
	}

	// An upstream object without a capacity ceiling still syncs its ownership;
	// it must not fail the whole run.
	upstream.set([]map[string]any{
		{"id": 201, "name": "vm-order-01", "cpu_total": 16, "cpu_allocated": 9, "owner": "张三"},
		{"id": 202, "name": "vm-order-02", "cpu_total": 0, "cpu_allocated": 5, "owner": "李四"},
	})
	var noQuota syncOut
	doJSON(t, srv.URL+"/api/connections/cmdb/sync", http.MethodPost, nil, http.StatusOK, &noQuota)
	if len(noQuota.Updated) != 1 || noQuota.Updated[0].Total != 0 || noQuota.Updated[0].Owner != "李四" {
		t.Fatalf("quota-less object must still sync ownership: %+v", noQuota)
	}

	// vm-order-02 vanishes upstream.
	upstream.set([]map[string]any{
		{"id": 201, "name": "vm-order-01", "cpu_total": 16, "cpu_allocated": 9, "owner": "张三"},
	})
	var third syncOut
	doJSON(t, srv.URL+"/api/connections/cmdb/sync", http.MethodPost, nil, http.StatusOK, &third)
	if len(third.MarkedStale) != 1 || third.MarkedStale[0].ID != "cmdb-202" {
		t.Fatalf("vanished object must be marked stale: %+v", third)
	}
	if !hasTagForTest(third.MarkedStale[0].Tags, "stale") {
		t.Fatalf("stale tag missing: %+v", third.MarkedStale[0].Tags)
	}
	// Syncing again must not re-mark or count the same resource twice.
	var fourth syncOut
	doJSON(t, srv.URL+"/api/connections/cmdb/sync", http.MethodPost, nil, http.StatusOK, &fourth)
	if len(fourth.MarkedStale) != 0 || len(fourth.Updated) != 0 {
		t.Fatalf("stale must be idempotent: %+v", fourth)
	}

	// It comes back with a new name: the row is updated in place and revived.
	upstream.set([]map[string]any{
		{"id": 201, "name": "vm-order-01", "cpu_total": 16, "cpu_allocated": 9, "owner": "张三"},
		{"id": 202, "name": "vm-order-02-reborn", "cpu_total": 12, "cpu_allocated": 3, "owner": "李四"},
	})
	var fifth syncOut
	doJSON(t, srv.URL+"/api/connections/cmdb/sync", http.MethodPost, nil, http.StatusOK, &fifth)
	if len(fifth.Updated) != 1 || fifth.Updated[0].ID != "cmdb-202" {
		t.Fatalf("revived object must update in place: %+v", fifth)
	}
	if hasTagForTest(fifth.Updated[0].Tags, "stale") || fifth.Updated[0].Name != "vm-order-02-reborn" {
		t.Fatalf("revived object still stale: %+v", fifth.Updated[0])
	}
	local, err := st.GetResourceSpec(context.Background(), "local-only")
	if err != nil {
		t.Fatal(err)
	}
	if hasTagForTest(local.Tags, "stale") {
		t.Fatal("local-only resource must not be marked stale")
	}
}

func hasTagForTest(tags []string, want string) bool {
	for _, tag := range tags {
		if tag == want {
			return true
		}
	}
	return false
}

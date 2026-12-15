package connector

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Page-style APIs are the second most common shape after offset/limit. The
// adapter must page until a short page or the declared total, not stop at one.
func TestHTTPInventoryPagePaginationAndAuth(t *testing.T) {
	var pages int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("X-API-Key"); got != "secret" {
			t.Errorf("auth header = %q", got)
		}
		if got := r.URL.Query().Get("limit"); got != "2" {
			t.Errorf("limit = %q", got)
		}
		pages++
		page := r.URL.Query().Get("page")
		items := []map[string]any{
			{"id": 1001, "name": "vm-a", "cpu": 8, "meta": map[string]any{"group": "交易"}},
			{"id": 1002, "name": "vm-b", "cpu": 4, "meta": map[string]any{"group": "交易"}},
		}
		if page == "2" {
			items = items[:1]
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{"items": items, "total": 3},
		})
	}))
	defer srv.Close()

	conn, err := NewHTTPInventory(HTTPInventoryConfig{
		ID: "src", Kind: "http-inventory", URL: srv.URL, Token: "secret", Timeout: 2 * time.Second,
		Options: map[string]string{
			"itemsPath": "data.items", "idPath": "id", "namePath": "name",
			"totalPath": "cpu", "groupPath": "meta.group",
			"pagination": "page", "pageSize": "2", "maxPages": "5",
			"authHeader": "X-API-Key", "authScheme": "",
			"unit": "GB", "type": "vm", "domain": "storage",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	specs, err := conn.Discover(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(specs) != 3 {
		t.Fatalf("specs = %d, want 3 (pages=%d)", len(specs), pages)
	}
	if specs[0].ID != "src-1001" || specs[0].ExternalID != "src:vm:1001" {
		t.Fatalf("identity = %+v", specs[0])
	}
	if specs[0].Org.Group != "交易" || specs[0].Total != 8 {
		t.Fatalf("mapping = %+v", specs[0])
	}
	if specs[0].Unit != "GB" || specs[0].Domain != "storage" || specs[0].Type != "vm" {
		t.Fatalf("defaults = %+v", specs[0])
	}
}

// Search-style APIs put paging in the body. The template placeholders must be
// substituted per page, so the second request asks for start=2.
func TestHTTPInventoryPostBodyTemplate(t *testing.T) {
	var starts []float64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s", r.Method)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("body: %v", err)
		}
		start := body["start"].(float64)
		starts = append(starts, start)
		if body["limit"] != float64(2) {
			t.Errorf("body = %+v", body)
		}
		if start == 0 {
			_, _ = w.Write([]byte(`{"result":[{"uuid":"机器-1","label":"主机一"},{"uuid":"机器-2","label":"主机二"}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"result":[{"uuid":"机器-3","label":"主机三"}]}`))
	}))
	defer srv.Close()

	conn, err := NewHTTPInventory(HTTPInventoryConfig{
		ID: "cmdb", URL: srv.URL, Timeout: 2 * time.Second,
		Options: map[string]string{
			"method": "POST", "body": `{"start": {{offset}}, "limit": {{limit}}}`,
			"itemsPath": "result", "idPath": "uuid", "namePath": "label",
			"pagination": "offset", "pageSize": "2",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	specs, err := conn.Discover(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(specs) != 3 || len(starts) != 2 || starts[0] != 0 || starts[1] != 2 {
		t.Fatalf("specs=%d starts=%v", len(specs), starts)
	}
	// A non-ASCII native ID must produce a stable, non-empty suffix instead of
	// collapsing to the source slug.
	for _, spec := range specs {
		if !strings.HasPrefix(spec.ID, "cmdb-") || spec.ID == "cmdb-" || spec.ID == "cmdb" {
			t.Fatalf("local id collapsed: %q", spec.ID)
		}
	}
	if specs[0].ExternalID != "cmdb:host:机器-1" {
		t.Fatalf("external id = %q", specs[0].ExternalID)
	}
	if specs[0].Owner != "未标注" {
		t.Fatalf("owner fallback = %q", specs[0].Owner)
	}
}

func TestHTTPInventoryRequiresIdentityPaths(t *testing.T) {
	base := map[string]string{"itemsPath": "data", "idPath": "id"}
	for _, missing := range []string{"itemsPath", "idPath"} {
		options := map[string]string{}
		for k, v := range base {
			if k != missing {
				options[k] = v
			}
		}
		if _, err := NewHTTPInventory(HTTPInventoryConfig{
			ID: "x", URL: "http://127.0.0.1:1", Options: options,
		}); err == nil {
			t.Fatalf("missing %s must be rejected", missing)
		}
	}
}

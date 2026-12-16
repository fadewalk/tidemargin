package api_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fadewalk/tidemargin/internal/api"
	"github.com/fadewalk/tidemargin/internal/connector"
	"github.com/fadewalk/tidemargin/internal/model"
	"github.com/fadewalk/tidemargin/internal/store"
)

func newCSVTestServer(t *testing.T) (*store.Store, *httptest.Server) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "tidemargin.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	mux := http.NewServeMux()
	api.NewManaged(nil, st, connector.DefaultRegistry()).Register(mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return st, srv
}

func TestCSVPreviewSuggestsMappingAndReconciles(t *testing.T) {
	st, srv := newCSVTestServer(t)
	header := "资产编号,主机名,业务组,项目,环境,负责人,总核数,已分配核数,标签"
	full := "\ufeff" + header + "\n" +
		`1001,vm-csv-01,平台组,结算,prod,张三,"16","9","prod,core"` + "\n" +
		"1002,vm-csv-02,平台组,结算,prod,李四,8,3,\n" +
		",vm-no-id,平台组,结算,prod,王五,4,0,\n" +
		"1003,vm-bad-total,平台组,结算,prod,王五,abc,0,\n" +
		`1004,vm-csv-04,数据组,仓库,staging,赵六,"1,024",200,` + "\n"

	// Step 1: empty mapping returns columns and a suggested mapping only.
	var initial struct {
		SourceID         string               `json:"sourceId"`
		SourceName       string               `json:"sourceName"`
		Columns          []string             `json:"columns"`
		RowCount         int                  `json:"rowCount"`
		SuggestedMapping csvMapping           `json:"suggestedMapping"`
		Specs            []model.ResourceSpec `json:"specs"`
	}
	doJSON(t, srv.URL+"/api/inventory/csv/preview", http.MethodPost,
		map[string]any{"csv": full, "filename": "hosts.csv"}, http.StatusOK, &initial)
	if initial.SourceID != "csv-hosts" || initial.SourceName != "hosts" {
		t.Fatalf("source identity = %q / %q", initial.SourceID, initial.SourceName)
	}
	if len(initial.Columns) != 9 || initial.RowCount != 5 || len(initial.Specs) != 0 {
		t.Fatalf("initial preview = %+v", initial)
	}
	want := csvMapping{ID: "资产编号", Name: "主机名", Group: "业务组", Project: "项目",
		Env: "环境", Owner: "负责人", Total: "总核数", Allocated: "已分配核数", Tags: "标签"}
	if initial.SuggestedMapping != want {
		t.Fatalf("suggested mapping = %+v, want %+v", initial.SuggestedMapping, want)
	}

	body := map[string]any{
		"csv": full, "filename": "hosts.csv", "source": "",
		"mapping": map[string]string{
			"id": "资产编号", "name": "主机名", "group": "业务组", "project": "项目",
			"env": "环境", "owner": "负责人", "total": "总核数", "allocated": "已分配核数", "tags": "标签",
		},
	}
	var preview struct {
		Specs       []model.ResourceSpec `json:"specs"`
		SkippedRows []struct {
			Row    int    `json:"row"`
			Reason string `json:"reason"`
		} `json:"skippedRows"`
		ExistingIds []string `json:"existingIds"`
	}
	doJSON(t, srv.URL+"/api/inventory/csv/preview", http.MethodPost, body, http.StatusOK, &preview)
	if len(preview.Specs) != 3 || len(preview.SkippedRows) != 2 || len(preview.ExistingIds) != 0 {
		t.Fatalf("mapped preview = %+v", preview)
	}
	if preview.SkippedRows[0].Row != 4 || preview.SkippedRows[1].Row != 5 {
		t.Fatalf("skipped rows should point at spreadsheet rows 4 and 5: %+v", preview.SkippedRows)
	}
	first := preview.Specs[0]
	if first.ID != "csv-hosts-1001" || first.ExternalID != "csv-hosts:csv:1001" {
		t.Fatalf("identity = %+v", first)
	}
	if first.Name != "vm-csv-01" || first.Total != 16 || first.Allocated != 9 || first.Owner != "张三" {
		t.Fatalf("mapped fields = %+v", first)
	}
	if first.Org.Group != "平台组" || first.Org.Project != "结算" || first.Org.Env != "prod" {
		t.Fatalf("mapped org = %+v", first.Org)
	}
	if first.Domain != "vm" || first.Type != "host" || first.Unit != "vCPU" {
		t.Fatalf("defaults = %+v", first)
	}
	if !hasTagForTest(first.Tags, "prod") || !hasTagForTest(first.Tags, "core") || !hasTagForTest(first.Tags, "discovered") {
		t.Fatalf("tags = %+v", first.Tags)
	}
	if preview.Specs[2].Total != 1024 || preview.Specs[2].Allocated != 200 {
		t.Fatalf("thousands separator not parsed: %+v", preview.Specs[2])
	}

	type importOut struct {
		Created []model.ResourceSpec `json:"created"`
		Updated []model.ResourceSpec `json:"updated"`
		Skipped []struct {
			ID     string `json:"id"`
			Reason string `json:"reason"`
		} `json:"skipped"`
		MarkedStale []model.ResourceSpec `json:"markedStale"`
		SkippedRows []struct {
			Row int `json:"row"`
		} `json:"skippedRows"`
	}
	var imported importOut
	doJSON(t, srv.URL+"/api/inventory/csv/import", http.MethodPost, body, http.StatusOK, &imported)
	if len(imported.Created) != 3 || len(imported.Updated) != 0 || len(imported.MarkedStale) != 0 || len(imported.SkippedRows) != 2 {
		t.Fatalf("first import = %+v", imported)
	}
	stored, err := st.GetResourceSpec(context.Background(), "csv-hosts-1001")
	if err != nil {
		t.Fatal(err)
	}
	if stored.ExternalID != "csv-hosts:csv:1001" || !hasTagForTest(stored.Tags, "origin:csv-hosts") {
		t.Fatalf("stored origin = %+v", stored)
	}

	// Re-importing the same file is a no-op.
	var again importOut
	doJSON(t, srv.URL+"/api/inventory/csv/import", http.MethodPost, body, http.StatusOK, &again)
	if len(again.Created) != 0 || len(again.Updated) != 0 || len(again.Skipped) != 3 {
		t.Fatalf("second import = %+v", again)
	}

	// Next month's export: 1001 renamed and resized, 1002 gone, 1005 new.
	next := "\ufeff" + header + "\n" +
		`1001,vm-csv-01-renamed,平台组,结算,prod,张三,"32",9,"prod,core"` + "\n" +
		`1004,vm-csv-04,数据组,仓库,staging,赵六,"1,024",200,` + "\n" +
		"1005,vm-csv-05,搜索组,检索,prod,孙七,8,2,\n"
	nextBody := map[string]any{
		"csv": next, "filename": "hosts.csv",
		"mapping": body["mapping"],
	}
	var month importOut
	doJSON(t, srv.URL+"/api/inventory/csv/import", http.MethodPost, nextBody, http.StatusOK, &month)
	if len(month.Created) != 1 || len(month.Updated) != 1 || len(month.Skipped) != 1 || len(month.MarkedStale) != 1 {
		t.Fatalf("monthly import = %+v", month)
	}
	if month.Created[0].ID != "csv-hosts-1005" || month.Updated[0].ID != "csv-hosts-1001" {
		t.Fatalf("monthly identities = %+v / %+v", month.Created, month.Updated)
	}
	if month.MarkedStale[0].ID != "csv-hosts-1002" || !hasTagForTest(month.MarkedStale[0].Tags, "stale") {
		t.Fatalf("missing row must be stale: %+v", month.MarkedStale)
	}
	missing, err := st.GetResourceSpec(context.Background(), "csv-hosts-1002")
	if err != nil {
		t.Fatalf("stale row must not be deleted: %v", err)
	}
	if missing.Name != "vm-csv-02" {
		t.Fatalf("stale row changed unexpectedly: %+v", missing)
	}
	renamed, _ := st.GetResourceSpec(context.Background(), "csv-hosts-1001")
	if renamed.Name != "vm-csv-01-renamed" || renamed.Total != 32 || renamed.ExternalID != "csv-hosts:csv:1001" {
		t.Fatalf("renamed row = %+v", renamed)
	}

	// It comes back next month: revived in place, stale cleared.
	back := "\ufeff" + header + "\n" +
		`1001,vm-csv-01-renamed,平台组,结算,prod,张三,"32",9,"prod,core"` + "\n" +
		`1002,vm-csv-02,平台组,结算,prod,李四,8,3,` + "\n" +
		`1004,vm-csv-04,数据组,仓库,staging,赵六,"1,024",200,` + "\n" +
		"1005,vm-csv-05,搜索组,检索,prod,孙七,8,2,\n"
	var revived importOut
	doJSON(t, srv.URL+"/api/inventory/csv/import", http.MethodPost,
		map[string]any{"csv": back, "filename": "hosts.csv", "mapping": body["mapping"]}, http.StatusOK, &revived)
	if len(revived.Updated) != 1 || revived.Updated[0].ID != "csv-hosts-1002" || hasTagForTest(revived.Updated[0].Tags, "stale") {
		t.Fatalf("revived row = %+v", revived)
	}
}

func TestCSVImportConflictAndNonASCIIIDs(t *testing.T) {
	st, srv := newCSVTestServer(t)
	if _, err := st.UpsertResourceSpec(context.Background(), model.ResourceSpec{
		ID: "csv-hosts-2001", ExternalID: "manual:host:2001", Name: "人工录入的资源",
		Domain: "vm", Type: "host", Unit: "vCPU", Total: 4,
	}); err != nil {
		t.Fatal(err)
	}
	csvText := "id,name,total\n2001,来自 CSV 的同 ID 对象,8\n设备-甲,中文编号主机,4\n设备-甲,重复行,4\n"
	body := map[string]any{
		"csv": csvText, "filename": "hosts.csv",
		"mapping": map[string]string{"id": "id", "name": "name", "total": "total"},
	}
	var preview struct {
		Specs       []model.ResourceSpec `json:"specs"`
		SkippedRows []struct {
			Row    int    `json:"row"`
			Reason string `json:"reason"`
		} `json:"skippedRows"`
	}
	doJSON(t, srv.URL+"/api/inventory/csv/preview", http.MethodPost, body, http.StatusOK, &preview)
	if len(preview.Specs) != 2 || len(preview.SkippedRows) != 1 {
		t.Fatalf("preview = %+v", preview)
	}
	chinese := preview.Specs[1]
	if !strings.HasPrefix(chinese.ID, "csv-hosts-") || len(chinese.ID) <= len("csv-hosts-") {
		t.Fatalf("non-ascii id should still get a deterministic slug: %+v", chinese)
	}
	if chinese.ExternalID != "csv-hosts:csv:设备-甲" {
		t.Fatalf("external id must keep the raw upstream id: %q", chinese.ExternalID)
	}

	var imported struct {
		Created []model.ResourceSpec `json:"created"`
		Skipped []struct {
			ID     string `json:"id"`
			Reason string `json:"reason"`
		} `json:"skipped"`
	}
	doJSON(t, srv.URL+"/api/inventory/csv/import", http.MethodPost, body, http.StatusOK, &imported)
	if len(imported.Created) != 1 || imported.Created[0].ExternalID != "csv-hosts:csv:设备-甲" {
		t.Fatalf("import = %+v", imported)
	}
	if len(imported.Skipped) != 1 || !strings.Contains(imported.Skipped[0].Reason, "占用") {
		t.Fatalf("conflict must be skipped with a reason: %+v", imported.Skipped)
	}
	manual, err := st.GetResourceSpec(context.Background(), "csv-hosts-2001")
	if err != nil {
		t.Fatal(err)
	}
	if manual.Name != "人工录入的资源" || manual.ExternalID != "manual:host:2001" {
		t.Fatalf("manual row was overwritten: %+v", manual)
	}
}

func TestCSVImportValidationErrors(t *testing.T) {
	_, srv := newCSVTestServer(t)
	cases := []struct {
		name string
		body map[string]any
		want string
	}{
		{"empty", map[string]any{"csv": "  "}, "CSV 内容为空"},
		{"missing mapping", map[string]any{"csv": "id,name\n1,a\n"}, "请先选择稳定 ID 列"},
		{"unknown column", map[string]any{
			"csv": "id,name\n1,a\n", "mapping": map[string]string{"id": "nope"},
		}, "CSV 中没有列"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var resp map[string]string
			doJSON(t, srv.URL+"/api/inventory/csv/import", http.MethodPost, tc.body, http.StatusBadRequest, &resp)
			if !strings.Contains(resp["error"], tc.want) {
				t.Fatalf("error = %q, want contains %q", resp["error"], tc.want)
			}
		})
	}
}

// csvMapping mirrors the API payload shape for decoding suggestedMapping.
type csvMapping struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Domain    string `json:"domain"`
	Type      string `json:"type"`
	Total     string `json:"total"`
	Allocated string `json:"allocated"`
	Unit      string `json:"unit"`
	Group     string `json:"group"`
	Project   string `json:"project"`
	Env       string `json:"env"`
	Module    string `json:"module"`
	Owner     string `json:"owner"`
	Tags      string `json:"tags"`
}

package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"testing"

	"github.com/fadewalk/tidemargin/internal/api"
	"github.com/fadewalk/tidemargin/internal/auth"
	"github.com/fadewalk/tidemargin/internal/demo"
	"github.com/fadewalk/tidemargin/internal/store"
)

type authHarness struct {
	server *httptest.Server
	store  *store.Store
	auth   *auth.Service
}

func newAuthHarness(t *testing.T) *authHarness {
	t.Helper()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := auth.New(st, auth.Config{})
	mux := http.NewServeMux()
	api.NewManaged(demo.Provider{}, st, nil).WithAuth(svc).Register(mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return &authHarness{server: srv, store: st, auth: svc}
}

func newClient(t *testing.T) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatalf("cookie jar: %v", err)
	}
	return &http.Client{Jar: jar}
}

func doAuthJSON(t *testing.T, client *http.Client, method, url string, body any) (int, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := client.Do(req)
	if err != nil {
		t.Fatalf("do: %v", err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	return res.StatusCode, raw
}

func TestAuthLifecycleAndRBAC(t *testing.T) {
	h := newAuthHarness(t)
	admin := newClient(t)

	status, raw := doAuthJSON(t, admin, http.MethodGet, h.server.URL+"/api/auth/status", nil)
	if status != http.StatusOK || !bytes.Contains(raw, []byte(`"setupRequired":true`)) {
		t.Fatalf("initial status = %d %s", status, raw)
	}
	if status, _ := doAuthJSON(t, admin, http.MethodGet, h.server.URL+"/api/resources", nil); status != http.StatusUnauthorized {
		t.Fatalf("resources before login = %d, want 401", status)
	}
	status, raw = doAuthJSON(t, admin, http.MethodPost, h.server.URL+"/api/auth/setup", map[string]string{
		"username": "admin", "displayName": "管理员", "password": "Test-Only-Passphrase-42",
	})
	if status != http.StatusCreated {
		t.Fatalf("setup = %d %s", status, raw)
	}
	if status, _ := doAuthJSON(t, admin, http.MethodGet, h.server.URL+"/api/resources", nil); status != http.StatusOK {
		t.Fatalf("resources after setup = %d, want 200", status)
	}
	if status, _ := doAuthJSON(t, admin, http.MethodPost, h.server.URL+"/api/auth/setup", map[string]string{
		"username": "other", "password": "Test-Only-Passphrase-42",
	}); status != http.StatusConflict {
		t.Fatalf("second setup = %d, want 409", status)
	}

	status, raw = doAuthJSON(t, admin, http.MethodPost, h.server.URL+"/api/users", map[string]string{
		"username": "viewer", "displayName": "只读同事", "password": "Viewer-Password-2026", "role": "viewer",
	})
	if status != http.StatusCreated {
		t.Fatalf("create viewer = %d %s", status, raw)
	}

	viewer := newClient(t)
	if status, _ := doAuthJSON(t, viewer, http.MethodPost, h.server.URL+"/api/auth/login", map[string]string{
		"username": "viewer", "password": "wrong",
	}); status != http.StatusUnauthorized {
		t.Fatalf("wrong login = %d, want 401", status)
	}
	if status, _ := doAuthJSON(t, viewer, http.MethodPost, h.server.URL+"/api/auth/login", map[string]string{
		"username": "viewer", "password": "Viewer-Password-2026",
	}); status != http.StatusOK {
		t.Fatalf("viewer login = %d", status)
	}
	if status, _ := doAuthJSON(t, viewer, http.MethodGet, h.server.URL+"/api/resources", nil); status != http.StatusOK {
		t.Fatalf("viewer read = %d, want 200", status)
	}
	if status, _ := doAuthJSON(t, viewer, http.MethodPut, h.server.URL+"/api/settings", map[string]any{
		"orgName": "nope", "refreshSeconds": 30, "defaultTheme": "dark", "retentionDays": 90, "defaultHeadroomDays": 30,
	}); status != http.StatusForbidden {
		t.Fatalf("viewer settings write = %d, want 403", status)
	}
	if status, _ := doAuthJSON(t, viewer, http.MethodPost, h.server.URL+"/api/connections", map[string]any{
		"id": "p", "name": "p", "kind": "prometheus", "url": "http://127.0.0.1:9090", "enabled": true,
	}); status != http.StatusForbidden {
		t.Fatalf("viewer source write = %d, want 403", status)
	}

	if status, _ := doAuthJSON(t, admin, http.MethodDelete, h.server.URL+"/api/users/"+userID(t, h, "admin"), nil); status != http.StatusConflict {
		t.Fatalf("delete last admin = %d, want 409", status)
	}

	if status, _ := doAuthJSON(t, admin, http.MethodPost, h.server.URL+"/api/auth/logout", nil); status != http.StatusNoContent {
		t.Fatalf("logout = %d", status)
	}
	if status, _ := doAuthJSON(t, admin, http.MethodGet, h.server.URL+"/api/resources", nil); status != http.StatusUnauthorized {
		t.Fatalf("resources after logout = %d, want 401", status)
	}
}

func TestAuthOriginCheckAndAudit(t *testing.T) {
	h := newAuthHarness(t)
	admin := newClient(t)
	if status, raw := doAuthJSON(t, admin, http.MethodPost, h.server.URL+"/api/auth/setup", map[string]string{
		"username": "admin", "password": "Test-Only-Passphrase-42",
	}); status != http.StatusCreated {
		t.Fatalf("setup = %d %s", status, raw)
	}

	req, _ := http.NewRequest(http.MethodPut, h.server.URL+"/api/settings", bytes.NewReader([]byte(`{"orgName":"x","refreshSeconds":30,"defaultTheme":"dark","retentionDays":90,"defaultHeadroomDays":30}`)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "http://evil.example")
	res, err := admin.Do(req)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-origin write = %d, want 403", res.StatusCode)
	}

	status, raw := doAuthJSON(t, admin, http.MethodGet, h.server.URL+"/api/audit?limit=20", nil)
	if status != http.StatusOK || !bytes.Contains(raw, []byte("auth.setup")) {
		t.Fatalf("audit = %d %s", status, raw)
	}
}

func userID(t *testing.T, h *authHarness, username string) string {
	t.Helper()
	users, err := h.store.ListUsers(context.Background())
	if err != nil {
		t.Fatalf("list users: %v", err)
	}
	for _, user := range users {
		if user.Username == username {
			return user.ID
		}
	}
	t.Fatalf("user %s not found", username)
	return ""
}

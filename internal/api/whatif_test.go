package api_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/fadewalk/tidemargin/internal/api"
	"github.com/fadewalk/tidemargin/internal/connector"
)

// A typo in a what-if field used to be dropped silently, so the answer looked
// authoritative while the input was ignored. Unknown fields must be a 400.
func TestWhatIfRejectsUnknownFields(t *testing.T) {
	mux := http.NewServeMux()
	api.NewManaged(nil, nil, connector.DefaultRegistry()).Register(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	body := `{"resourceId":"payments-api","addCapacity":10,"loadGrowthPct":20,"usedMultiplier":2}`
	resp, err := http.Post(srv.URL+"/api/what-if", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 for an unknown field", resp.StatusCode)
	}

	ok := `{"resourceId":"payments-api","addCapacity":10,"loadGrowthPct":20}`
	resp2, err := http.Post(srv.URL+"/api/what-if", "application/json", strings.NewReader(ok))
	if err != nil {
		t.Fatal(err)
	}
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200 for a valid body", resp2.StatusCode)
	}
}

// The scheduler follows the server clock, so the health payload has to say
// which clock that is; otherwise a container silently runs in UTC.
func TestHealthReportsTimezone(t *testing.T) {
	mux := http.NewServeMux()
	api.NewManaged(nil, nil, connector.DefaultRegistry()).Register(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	var health struct {
		Timezone string `json:"timezone"`
	}
	doJSON(t, srv.URL+"/api/health", http.MethodGet, nil, http.StatusOK, &health)
	if health.Timezone == "" {
		t.Fatal("health must expose the server timezone")
	}
}

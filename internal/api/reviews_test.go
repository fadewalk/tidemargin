package api_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/fadewalk/tidemargin/internal/model"
)

func TestReviewWorkflow(t *testing.T) {
	h := newAuthHarness(t)
	admin := newClient(t)
	if status, raw := doAuthJSON(t, admin, http.MethodPost, h.server.URL+"/api/auth/setup", map[string]string{
		"username": "admin", "displayName": "管理员", "password": "Test-Only-Passphrase-42",
	}); status != http.StatusCreated {
		t.Fatalf("setup = %d %s", status, raw)
	}

	status, raw := doAuthJSON(t, admin, http.MethodGet, h.server.URL+"/api/resources", nil)
	if status != http.StatusOK {
		t.Fatalf("resources = %d", status)
	}
	var resources []model.Resource
	if err := json.Unmarshal(raw, &resources); err != nil || len(resources) == 0 {
		t.Fatalf("decode resources: %v", err)
	}
	resourceID := resources[0].ID

	payload := map[string]any{
		"title": "支付 API 扩容评审", "summary": "P95 水位持续上升，建议在下个发布窗口扩容 20%。",
		"action": "scale_up", "dueDate": "2027-01-15", "resourceIds": []string{resourceID},
		"impact": map[string]string{"costDelta": "+¥8k/月", "riskDelta": "降低", "leadTime": "3 天", "confidence": "高"},
	}
	status, raw = doAuthJSON(t, admin, http.MethodPost, h.server.URL+"/api/reviews", payload)
	if status != http.StatusCreated {
		t.Fatalf("create review = %d %s", status, raw)
	}
	var review model.Review
	if err := json.Unmarshal(raw, &review); err != nil {
		t.Fatalf("decode review: %v", err)
	}
	if review.Status != "draft" || len(review.Evidence) == 0 || len(review.Resources) != 1 {
		t.Fatalf("unexpected review: %+v", review)
	}

	status, raw = doAuthJSON(t, admin, http.MethodPost, h.server.URL+"/api/reviews/"+review.ID+"/transition", map[string]string{"status": "approved"})
	if status != http.StatusConflict {
		t.Fatalf("draft -> approved = %d, want 409 (%s)", status, raw)
	}
	status, raw = doAuthJSON(t, admin, http.MethodPost, h.server.URL+"/api/reviews/"+review.ID+"/transition", map[string]string{"status": "pending"})
	if status != http.StatusOK {
		t.Fatalf("submit = %d %s", status, raw)
	}
	status, raw = doAuthJSON(t, admin, http.MethodPost, h.server.URL+"/api/reviews/"+review.ID+"/transition", map[string]string{"status": "approved", "note": "同意，按窗口执行"})
	if status != http.StatusOK {
		t.Fatalf("approve = %d %s", status, raw)
	}
	if err := json.Unmarshal(raw, &review); err != nil {
		t.Fatalf("decode approved: %v", err)
	}
	if review.Status != "approved" || review.Reviewer == "待指定" || len(review.Timeline) < 3 {
		t.Fatalf("approved review shape: %+v", review)
	}
	status, raw = doAuthJSON(t, admin, http.MethodPost, h.server.URL+"/api/reviews/"+review.ID+"/transition", map[string]string{"status": "executed"})
	if status != http.StatusOK {
		t.Fatalf("execute = %d %s", status, raw)
	}

	status, raw = doAuthJSON(t, admin, http.MethodGet, h.server.URL+"/api/reviews?status=executed", nil)
	if status != http.StatusOK {
		t.Fatalf("list executed = %d", status)
	}
	var rows []model.Review
	if err := json.Unmarshal(raw, &rows); err != nil || len(rows) != 1 {
		t.Fatalf("list executed = %d %s", len(rows), raw)
	}

	status, raw = doAuthJSON(t, admin, http.MethodGet, h.server.URL+"/api/overview", nil)
	if status != http.StatusOK || !json.Valid(raw) {
		t.Fatalf("overview = %d %s", status, raw)
	}
}

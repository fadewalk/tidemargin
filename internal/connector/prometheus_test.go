package connector

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"
)

func TestPrometheusQueryRangeAggregatesByDay(t *testing.T) {
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	var body string
	for h := 0; h < 48; h++ {
		ts := start.Add(time.Duration(h) * time.Hour).Unix()
		body += fmt.Sprintf(`[%d,"%.1f"],`, ts, float64(h))
	}
	body = body[:len(body)-1]
	payload := fmt.Sprintf(`{"status":"success","data":{"resultType":"matrix","result":[{"values":[%s]}]}}`, body)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/query_range" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		if r.URL.Query().Get("query") == "" {
			t.Error("missing query")
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, payload)
	}))
	defer srv.Close()

	c := NewPrometheus(PrometheusConfig{ID: "test", URL: srv.URL})
	res, err := c.QueryRange(context.Background(), RangeQuery{
		Query: "test_metric", Start: start, End: start.Add(47 * time.Hour), Step: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Points) != 2 {
		t.Fatalf("points = %d, want 2", len(res.Points))
	}
	if res.Points[0].Date != "2026-12-01" || res.Points[1].Date != "2026-12-02" {
		t.Fatalf("unexpected dates: %+v", res.Points)
	}
	if res.Points[0].Max != 23 {
		t.Fatalf("day 0 max = %v, want 23", res.Points[0].Max)
	}
	if res.Samples != 48 || res.Expected != 48 {
		t.Fatalf("samples=%d expected=%d", res.Samples, res.Expected)
	}
}

func TestPrometheusQueryRangeAlignsWindowToStep(t *testing.T) {
	start := time.Date(2026, 12, 1, 0, 17, 0, 0, time.UTC)
	var body string
	for h := 0; h < 3; h++ {
		ts := time.Date(2026, 12, 1, h, 0, 0, 0, time.UTC).Unix()
		body += fmt.Sprintf(`[%d,"%.1f"],`, ts, float64(50+h))
	}
	body = body[:len(body)-1]
	payload := fmt.Sprintf(`{"status":"success","data":{"resultType":"matrix","result":[{"values":[%s]}]}}`, body)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotStart, _ := strconv.ParseInt(r.URL.Query().Get("start"), 10, 64)
		gotEnd, _ := strconv.ParseInt(r.URL.Query().Get("end"), 10, 64)
		if gotStart%3600 != 0 || gotEnd%3600 != 0 {
			t.Errorf("window not aligned: start=%d end=%d", gotStart, gotEnd)
		}
		if gotStart != start.Truncate(time.Hour).Unix() {
			t.Errorf("start = %d, want %d", gotStart, start.Truncate(time.Hour).Unix())
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, payload)
	}))
	defer srv.Close()

	c := NewPrometheus(PrometheusConfig{URL: srv.URL})
	res, err := c.QueryRange(context.Background(), RangeQuery{
		Query: "test_metric", Start: start, End: start.Add(2 * time.Hour), Step: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Samples != 3 {
		t.Fatalf("samples = %d, want 3", res.Samples)
	}
	if res.Expected != 3 {
		t.Fatalf("expected = %d, want 3", res.Expected)
	}
}

func TestPrometheusQueryRangeRejectsMultipleSeries(t *testing.T) {
	payload := `{"status":"success","data":{"resultType":"matrix","result":[{"values":[[1796000000,"10"]]},{"values":[[1796000000,"20"]]}]}}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, payload)
	}))
	defer srv.Close()

	c := NewPrometheus(PrometheusConfig{URL: srv.URL})
	_, err := c.QueryRange(context.Background(), RangeQuery{
		Query: "test_metric", Start: time.Unix(1796000000, 0), End: time.Unix(1796003600, 0), Step: time.Hour,
	})
	if err == nil {
		t.Fatal("expected an error for multiple series")
	}
}

func TestPrometheusHealth(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	c := NewPrometheus(PrometheusConfig{URL: srv.URL})
	if err := c.Health(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// The last day of a range is usually still in progress. It must be flagged so
// the slope fit can skip it instead of reading a half day as a collapse.
func TestPrometheusMarksInProgressDay(t *testing.T) {
	day0 := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	day1 := day0.AddDate(0, 0, 1)
	var body string
	for h := 0; h < 24; h++ {
		body += fmt.Sprintf(`[%d,"%.1f"],`, day0.Add(time.Duration(h)*time.Hour).Unix(), float64(h))
	}
	for h := 0; h < 6; h++ {
		body += fmt.Sprintf(`[%d,"%.1f"],`, day1.Add(time.Duration(h)*time.Hour).Unix(), float64(h))
	}
	body = body[:len(body)-1]
	payload := fmt.Sprintf(`{"status":"success","data":{"resultType":"matrix","result":[{"values":[%s]}]}}`, body)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, payload)
	}))
	defer srv.Close()

	c := NewPrometheus(PrometheusConfig{ID: "test", URL: srv.URL})
	res, err := c.QueryRange(context.Background(), RangeQuery{
		Query: "m", Start: day0, End: day1.Add(5 * time.Hour), Step: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Points) != 2 {
		t.Fatalf("points = %d, want 2", len(res.Points))
	}
	if res.Points[0].Partial {
		t.Error("full day should not be marked partial")
	}
	if !res.Points[1].Partial {
		t.Error("in-progress day must be marked partial")
	}
}

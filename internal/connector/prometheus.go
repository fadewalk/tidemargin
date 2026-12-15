package connector

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/fadewalk/tidemargin/internal/config"
	"github.com/fadewalk/tidemargin/internal/model"
)

// Prometheus is a read-only Prometheus/VictoriaMetrics connector. Both expose
// the same /api/v1/query_range contract, so one adapter covers both.
type Prometheus struct {
	id       string
	kind     string
	baseURL  string
	username string
	password string
	client   *http.Client
}

// PrometheusConfig configures the connector. Credentials stay in env/flags and
// are never written to the repository.
type PrometheusConfig struct {
	ID       string
	Kind     string
	URL      string
	Username string
	Password string
	Timeout  time.Duration
}

func NewPrometheus(cfg PrometheusConfig) *Prometheus {
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 12 * time.Second
	}
	id := cfg.ID
	if id == "" {
		id = "prometheus-local"
	}
	kind := cfg.Kind
	if kind == "" {
		kind = "prometheus"
	}
	return &Prometheus{
		id: id, kind: kind, baseURL: strings.TrimRight(cfg.URL, "/"),
		username: cfg.Username, password: cfg.Password,
		client: &http.Client{Timeout: timeout},
	}
}

func (p *Prometheus) ID() string   { return p.id }
func (p *Prometheus) Kind() string { return p.kind }

func (p *Prometheus) Health(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.baseURL+"/api/v1/query?query=1", nil)
	if err != nil {
		return err
	}
	p.auth(req)
	resp, err := p.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("prometheus health: HTTP %d", resp.StatusCode)
	}
	return nil
}

func (p *Prometheus) QueryRange(ctx context.Context, q RangeQuery) (RangeResult, error) {
	if strings.TrimSpace(q.Query) == "" {
		return RangeResult{}, fmt.Errorf("empty query")
	}
	// Align the evaluation window to the step. Prometheus evaluates at
	// start+n*step and applies a 5m lookback; if start sits between samples
	// (e.g. 16:32 with 1h samples at 16:00), every evaluation lands ~30m away
	// from the sample and the whole query comes back empty.
	stepSec := int64(q.Step.Seconds())
	if stepSec <= 0 {
		return RangeResult{}, fmt.Errorf("step must be positive")
	}
	start := q.Start.Unix()
	start -= start % stepSec
	end := q.End.Unix()
	end -= end % stepSec
	if end < start {
		end = start
	}

	endpoint := p.baseURL + "/api/v1/query_range"
	params := url.Values{}
	params.Set("query", q.Query)
	params.Set("start", strconv.FormatInt(start, 10))
	params.Set("end", strconv.FormatInt(end, 10))
	params.Set("step", strconv.Itoa(int(stepSec))+"s")

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"?"+params.Encode(), nil)
	if err != nil {
		return RangeResult{}, err
	}
	p.auth(req)
	resp, err := p.client.Do(req)
	if err != nil {
		return RangeResult{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return RangeResult{}, fmt.Errorf("prometheus query: HTTP %d", resp.StatusCode)
	}

	var payload struct {
		Status string `json:"status"`
		Error  string `json:"error"`
		Data   struct {
			ResultType string `json:"resultType"`
			Result     []struct {
				Values [][2]json.RawMessage `json:"values"`
			} `json:"result"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return RangeResult{}, fmt.Errorf("decode prometheus response: %w", err)
	}
	if payload.Status != "success" {
		return RangeResult{}, fmt.Errorf("prometheus: %s", payload.Error)
	}

	// A capacity binding must resolve to one scalar series. Aggregation belongs
	// in PromQL (sum/avg/max by ...), not here: summing ratios across pods or
	// clusters silently produces a number that looks plausible but is wrong.
	if len(payload.Data.Result) > 1 {
		return RangeResult{}, fmt.Errorf("prometheus query returned %d series; aggregate in PromQL so the binding resolves to one series", len(payload.Data.Result))
	}
	values := map[int64]float64{}
	samples := 0
	if len(payload.Data.Result) == 1 {
		for _, pair := range payload.Data.Result[0].Values {
			var ts float64
			var raw string
			if err := json.Unmarshal(pair[0], &ts); err != nil {
				continue
			}
			if err := json.Unmarshal(pair[1], &raw); err != nil {
				continue
			}
			v, err := strconv.ParseFloat(raw, 64)
			if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
				continue
			}
			values[int64(ts)] = v
			samples++
		}
	}
	if len(values) == 0 {
		return RangeResult{Samples: 0, Expected: expectedSamples(start, end, stepSec), ComputedAt: time.Now().UTC()}, nil
	}

	buckets := map[string][]float64{}
	spans := map[string][2]int64{}
	for ts, v := range values {
		day := time.Unix(ts, 0).UTC().Format("2006-01-02")
		buckets[day] = append(buckets[day], v)
		span, ok := spans[day]
		if !ok {
			spans[day] = [2]int64{ts, ts}
			continue
		}
		if ts < span[0] {
			span[0] = ts
		}
		if ts > span[1] {
			span[1] = ts
		}
		spans[day] = span
	}
	days := make([]string, 0, len(buckets))
	for day := range buckets {
		days = append(days, day)
	}
	sort.Strings(days)

	// A bucket that spans less than 20 hours is still filling up: usually
	// today. Keep it for the current water level but flag it so the trend fit
	// can ignore it.
	const fullDaySpan = int64(20 * time.Hour / time.Second)
	points := make([]model.Point, 0, len(days))
	for _, day := range days {
		dayValues := buckets[day]
		sort.Float64s(dayValues)
		p95 := dayValues[percentileIndex(len(dayValues), 0.95)]
		max := dayValues[len(dayValues)-1]
		span := spans[day]
		points = append(points, model.Point{
			Date:    day,
			P95:     math.Round(p95*10) / 10,
			Max:     math.Round(max*10) / 10,
			Partial: len(dayValues) < 2 || span[1]-span[0] < fullDaySpan,
		})
	}

	return RangeResult{
		Points:     points,
		Samples:    samples,
		Expected:   expectedSamples(start, end, stepSec),
		ComputedAt: time.Now().UTC(),
	}, nil
}

func (p *Prometheus) auth(req *http.Request) {
	if p.username != "" {
		req.SetBasicAuth(p.username, p.password)
	}
}

func percentileIndex(n int, p float64) int {
	if n <= 1 {
		return 0
	}
	i := int(math.Ceil(float64(n)*p)) - 1
	if i < 0 {
		return 0
	}
	if i >= n {
		return n - 1
	}
	return i
}

func expectedSamples(start, end, stepSec int64) int {
	if stepSec <= 0 || end < start {
		return 0
	}
	return int((end-start)/stepSec) + 1
}

// NewPrometheusFromSource builds a connector from the persisted source shape.
// Credentials are resolved from environment variables at query time; the
// database stores only the variable names.
func NewPrometheusFromSource(src model.SourceConfig) (Connector, error) {
	timeout, err := config.ParseWindow(src.Timeout)
	if err != nil {
		return nil, fmt.Errorf("timeout: %w", err)
	}
	username := os.Getenv(src.UsernameEnv)
	password := os.Getenv(src.PasswordEnv)
	return NewPrometheus(PrometheusConfig{
		ID: src.ID, Kind: src.Kind, URL: src.URL,
		Username: username, Password: password, Timeout: timeout,
	}), nil
}

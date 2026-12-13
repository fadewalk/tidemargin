// Package api exposes the read-only HTTP surface of Waterline.
//
// The API serves a consistent Dataset from a Provider (demo or live), so the
// UI never renders half a page from one source and half from another.
package api

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"

	"waterline/internal/capacity"
	"waterline/internal/demo"
	"waterline/internal/model"
)

const Version = "0.3.0"

// Server holds the data provider. Connectors are deliberately behind it so
// adding a source does not change the HTTP contract.
type Server struct {
	provider model.Provider
}

// New returns a Server. A nil provider falls back to the synthetic dataset.
func New(provider model.Provider) *Server {
	if provider == nil {
		provider = demo.Provider{}
	}
	return &Server{provider: provider}
}

// Register wires all routes onto mux.
func (s *Server) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/health", s.health)
	mux.HandleFunc("GET /api/overview", s.overview)
	mux.HandleFunc("GET /api/resources", s.resources)
	mux.HandleFunc("GET /api/resources/{id}", s.resource)
	mux.HandleFunc("GET /api/reviews", s.reviews)
	mux.HandleFunc("GET /api/reviews/{id}", s.review)
	mux.HandleFunc("GET /api/report", s.report)
	mux.HandleFunc("GET /api/sources", s.sources)
	mux.HandleFunc("POST /api/what-if", s.whatIf)
	mux.HandleFunc("GET /metrics", s.metrics)
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	ds := s.provider.Snapshot(r.Context())
	status := "ok"
	for _, src := range ds.Sources {
		if src.Status != "ok" {
			status = "degraded"
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status": status, "version": Version, "mode": ds.Mode, "sources": len(ds.Sources),
	})
}

func (s *Server) overview(w http.ResponseWriter, r *http.Request) {
	ds := s.provider.Snapshot(r.Context())
	writeJSON(w, http.StatusOK, demo.OverviewFor(ds.Resources, ds.Reviews))
}

func (s *Server) resources(w http.ResponseWriter, r *http.Request) {
	ds := s.provider.Snapshot(r.Context())
	domain := r.URL.Query().Get("domain")
	level := r.URL.Query().Get("level")
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))

	out := make([]model.Resource, 0, len(ds.Resources))
	for _, res := range ds.Resources {
		if domain != "" && string(res.Domain) != domain {
			continue
		}
		if level != "" && string(res.Level) != level {
			continue
		}
		if q != "" {
			haystack := strings.ToLower(res.Name + " " + res.Org.Project + " " + res.Org.Module + " " + res.Owner)
			if !strings.Contains(haystack, q) {
				continue
			}
		}
		out = append(out, res)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) resource(w http.ResponseWriter, r *http.Request) {
	ds := s.provider.Snapshot(r.Context())
	id := r.PathValue("id")
	for _, res := range ds.Resources {
		if res.ID == id {
			writeJSON(w, http.StatusOK, res)
			return
		}
	}
	writeError(w, http.StatusNotFound, "resource not found")
}

func (s *Server) reviews(w http.ResponseWriter, r *http.Request) {
	ds := s.provider.Snapshot(r.Context())
	status := r.URL.Query().Get("status")
	out := make([]model.Review, 0, len(ds.Reviews))
	for _, rv := range ds.Reviews {
		if status != "" && rv.Status != status {
			continue
		}
		out = append(out, rv)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) review(w http.ResponseWriter, r *http.Request) {
	ds := s.provider.Snapshot(r.Context())
	id := r.PathValue("id")
	for _, rv := range ds.Reviews {
		if rv.ID == id {
			writeJSON(w, http.StatusOK, rv)
			return
		}
	}
	writeError(w, http.StatusNotFound, "review not found")
}

func (s *Server) report(w http.ResponseWriter, r *http.Request) {
	ds := s.provider.Snapshot(r.Context())
	writeJSON(w, http.StatusOK, ds.Report)
}

func (s *Server) sources(w http.ResponseWriter, r *http.Request) {
	ds := s.provider.Snapshot(r.Context())
	writeJSON(w, http.StatusOK, ds.Sources)
}

type whatIfRequest struct {
	ResourceID    string  `json:"resourceId"`
	AddCapacity   float64 `json:"addCapacity"`
	LoadGrowthPct float64 `json:"loadGrowthPct"`
}

type whatIfResponse struct {
	ResourceID            string  `json:"resourceId"`
	CurrentHeadroomDays   int     `json:"currentHeadroomDays"`
	ProjectedHeadroomDays int     `json:"projectedHeadroomDays"`
	CurrentWaterLevel     float64 `json:"currentWaterLevel"`
	ProjectedWaterLevel   float64 `json:"projectedWaterLevel"`
	Verdict               string  `json:"verdict"`
}

func (s *Server) whatIf(w http.ResponseWriter, r *http.Request) {
	var req whatIfRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	ds := s.provider.Snapshot(r.Context())
	var res model.Resource
	found := false
	for _, candidate := range ds.Resources {
		if candidate.ID == req.ResourceID {
			res, found = candidate, true
			break
		}
	}
	if !found {
		writeError(w, http.StatusNotFound, "resource not found")
		return
	}
	if req.AddCapacity < 0 {
		req.AddCapacity = 0
	}
	if req.LoadGrowthPct < 0 {
		req.LoadGrowthPct = 0
	}

	newTotal := res.Total + req.AddCapacity
	newUsed := res.Used * (1 + req.LoadGrowthPct/100)
	projectedLevel := 0.0
	if newTotal > 0 {
		projectedLevel = newUsed / newTotal * 100
	}
	projectedHeadroom := capacity.HeadroomDaysWithMargin(newTotal, newUsed, res.GrowthPerDay, res.SafetyMargin)

	verdict := "仍然紧张，建议继续扩容或迁移"
	switch {
	case projectedLevel > float64(res.Threshold.High):
		verdict = "仍高于高水位，方案不足"
	case projectedHeadroom >= res.Threshold.TargetHeadroomDays*2:
		verdict = "方案充足，可支撑两个评审周期"
	case projectedHeadroom >= res.Threshold.TargetHeadroomDays:
		verdict = "方案可用，达到目标余量"
	}

	writeJSON(w, http.StatusOK, whatIfResponse{
		ResourceID:            res.ID,
		CurrentHeadroomDays:   res.HeadroomDays,
		ProjectedHeadroomDays: projectedHeadroom,
		CurrentWaterLevel:     res.WaterLevel,
		ProjectedWaterLevel:   projectedLevel,
		Verdict:               verdict,
	})
}

// metrics exposes Waterline's own view as Prometheus metrics. It is not the
// ingestion path; it lets a local Prometheus scrape the evaluator and makes
// the system observable with the same convention it consumes.
func (s *Server) metrics(w http.ResponseWriter, r *http.Request) {
	ds := s.provider.Snapshot(r.Context())
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")

	fmt.Fprintln(w, "# HELP waterline_resource_water_level Water level percentage of a capacity resource.")
	fmt.Fprintln(w, "# TYPE waterline_resource_water_level gauge")
	for _, res := range ds.Resources {
		fmt.Fprintf(w, "waterline_resource_water_level{resource=\"%s\",domain=\"%s\",level=\"%s\",source=\"%s\"} %s\n",
			escapeLabel(res.ID), escapeLabel(string(res.Domain)), escapeLabel(string(res.Level)), escapeLabel(res.SourceID),
			strconv.FormatFloat(res.WaterLevel, 'f', 1, 64))
	}
	fmt.Fprintln(w, "# HELP waterline_resource_headroom_days Days until the usable ceiling at current growth.")
	fmt.Fprintln(w, "# TYPE waterline_resource_headroom_days gauge")
	for _, res := range ds.Resources {
		fmt.Fprintf(w, "waterline_resource_headroom_days{resource=\"%s\",domain=\"%s\"} %d\n",
			escapeLabel(res.ID), escapeLabel(string(res.Domain)), res.HeadroomDays)
	}
	fmt.Fprintln(w, "# HELP waterline_resource_used Current P95 usage in the resource unit.")
	fmt.Fprintln(w, "# TYPE waterline_resource_used gauge")
	for _, res := range ds.Resources {
		fmt.Fprintf(w, "waterline_resource_used{resource=\"%s\",unit=\"%s\"} %s\n",
			escapeLabel(res.ID), escapeLabel(res.Unit), strconv.FormatFloat(res.Used, 'f', 1, 64))
	}
	fmt.Fprintln(w, "# HELP waterline_resource_total Nameplate capacity in the resource unit.")
	fmt.Fprintln(w, "# TYPE waterline_resource_total gauge")
	for _, res := range ds.Resources {
		fmt.Fprintf(w, "waterline_resource_total{resource=\"%s\",unit=\"%s\"} %s\n",
			escapeLabel(res.ID), escapeLabel(res.Unit), strconv.FormatFloat(res.Total, 'f', 1, 64))
	}
}

func escapeLabel(v string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`).Replace(v)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("write json: %v", err)
	}
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

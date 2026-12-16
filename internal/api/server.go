// Package api exposes the read-only HTTP surface of TideMargin.
//
// The API serves a consistent Dataset from a Provider (demo or live), so the
// UI never renders half a page from one source and half from another.
package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/fadewalk/tidemargin/internal/auth"
	"github.com/fadewalk/tidemargin/internal/capacity"
	"github.com/fadewalk/tidemargin/internal/connector"
	"github.com/fadewalk/tidemargin/internal/demo"
	"github.com/fadewalk/tidemargin/internal/model"
	"github.com/fadewalk/tidemargin/internal/store"
	"github.com/fadewalk/tidemargin/internal/tasks"
)

const Version = "0.16.0"

// Server holds the data provider. Connectors are deliberately behind it so
// adding a source does not change the HTTP contract.
type Server struct {
	provider           model.Provider
	store              *store.Store
	registry           *connector.Registry
	auth               *auth.Service
	taskRunner         *tasks.Runner
	reportScheduler    *reportScheduler
	inventoryScheduler *inventoryScheduler
	loginLimiter       *loginLimiter
}

// New returns a read-only Server. A nil provider falls back to the synthetic
// dataset.
func New(provider model.Provider) *Server {
	if provider == nil {
		provider = demo.Provider{}
	}
	return &Server{provider: provider, registry: connector.DefaultRegistry(), loginLimiter: newLoginLimiter(defaultLoginMaxFailures, defaultLoginWindow)}
}

// NewManaged wires the SQLite store and connector registry, enabling the
// configuration console. The provider may implement Reload so writes take
// effect immediately.
func NewManaged(provider model.Provider, st *store.Store, reg *connector.Registry) *Server {
	if provider == nil {
		provider = demo.Provider{}
	}
	if reg == nil {
		reg = connector.DefaultRegistry()
	}
	server := &Server{provider: provider, store: st, registry: reg, loginLimiter: newLoginLimiter(defaultLoginMaxFailures, defaultLoginWindow)}
	if st != nil {
		if refresher, ok := provider.(tasks.Provider); ok {
			server.taskRunner = tasks.NewRunner(refresher, st)
		}
		server.reportScheduler = newReportScheduler(server)
		server.inventoryScheduler = newInventoryScheduler(server)
	}
	return server
}

// TaskRunner exposes the same runner the HTTP API uses so main can start the
// scheduler without creating a second, racing runner.
func (s *Server) TaskRunner() *tasks.Runner {
	return s.taskRunner
}

// WithAuth enables cookie-session authentication and role checks. Without it
// the server stays in the demo/test mode used by the original read-only build.
func (s *Server) WithAuth(service *auth.Service) *Server {
	s.auth = service
	return s
}

// Register wires all routes onto mux. Auth routes are public by design; every
// data and management route is wrapped with an explicit permission, so adding
// a handler without a role is a compile-time-visible omission rather than an
// accidental open endpoint.
func (s *Server) Register(mux *http.ServeMux) {
	// Public: health checks, bootstrap/login, and metrics scraping.
	mux.HandleFunc("GET /api/health", s.health)
	mux.HandleFunc("GET /api/auth/status", s.authStatus)
	mux.HandleFunc("POST /api/auth/setup", s.authSetup)
	mux.HandleFunc("POST /api/auth/login", s.authLogin)
	mux.HandleFunc("POST /api/auth/logout", s.authLogout)
	mux.HandleFunc("GET /metrics", s.metrics)

	// Authenticated read surface.
	mux.Handle("GET /api/auth/me", s.require(auth.PermView, s.authMe))
	mux.Handle("GET /api/overview", s.require(auth.PermView, s.overview))
	mux.Handle("GET /api/resources", s.require(auth.PermView, s.resources))
	mux.Handle("GET /api/resources/{id}", s.require(auth.PermView, s.resource))
	mux.Handle("GET /api/resources/{id}/snapshots", s.require(auth.PermView, s.resourceSnapshots))
	mux.Handle("GET /api/reviews", s.require(auth.PermView, s.reviews))
	mux.Handle("GET /api/reviews/{id}", s.require(auth.PermView, s.review))
	mux.Handle("POST /api/reviews", s.require(auth.PermWriteReviews, s.createReview))
	mux.Handle("PUT /api/reviews/{id}", s.require(auth.PermWriteReviews, s.updateReview))
	mux.Handle("DELETE /api/reviews/{id}", s.require(auth.PermWriteReviews, s.deleteReview))
	mux.Handle("POST /api/reviews/{id}/transition", s.require(auth.PermWriteReviews, s.transitionReview))
	mux.Handle("GET /api/report", s.require(auth.PermView, s.report))
	mux.Handle("GET /api/report.md", s.require(auth.PermView, s.reportMarkdown))
	mux.Handle("GET /api/report.html", s.require(auth.PermView, s.reportHTML))
	mux.Handle("GET /api/reports", s.require(auth.PermView, s.reportArchives))
	mux.Handle("GET /api/reports/{id}", s.require(auth.PermView, s.reportArchive))
	mux.Handle("GET /api/reports/{id}/markdown", s.require(auth.PermView, s.reportArchiveMarkdown))
	mux.Handle("GET /api/reports/{id}/html", s.require(auth.PermView, s.reportArchiveHTML))
	mux.Handle("GET /api/tasks", s.require(auth.PermView, s.taskRuns))
	mux.Handle("GET /api/sources", s.require(auth.PermView, s.sources))
	mux.Handle("POST /api/what-if", s.require(auth.PermView, s.whatIf))
	mux.Handle("GET /api/connectors", s.require(auth.PermView, s.connectors))
	mux.Handle("GET /api/connections", s.require(auth.PermView, s.connections))
	mux.Handle("GET /api/connections/{id}", s.require(auth.PermView, s.getConnection))
	mux.Handle("GET /api/resource-specs", s.require(auth.PermView, s.resourceSpecs))
	mux.Handle("GET /api/resource-specs/{id}", s.require(auth.PermView, s.resourceSpec))
	mux.Handle("GET /api/settings", s.require(auth.PermView, s.getSettings))

	// Configuration writes.
	mux.Handle("POST /api/connections", s.require(auth.PermManageSources, s.createConnection))
	mux.Handle("PUT /api/connections/{id}", s.require(auth.PermManageSources, s.updateConnection))
	mux.Handle("DELETE /api/connections/{id}", s.require(auth.PermManageSources, s.deleteConnection))
	mux.Handle("POST /api/connections/test", s.require(auth.PermManageSources, s.testConnection))
	mux.Handle("POST /api/connections/{id}/test", s.require(auth.PermManageSources, s.testStoredConnection))
	mux.Handle("GET /api/connections/{id}/discover", s.require(auth.PermView, s.discoverConnection))
	mux.Handle("POST /api/connections/{id}/import", s.require(auth.PermManageResources, s.importDiscovered))
	mux.Handle("POST /api/connections/{id}/sync", s.require(auth.PermManageResources, s.syncConnection))
	mux.Handle("POST /api/inventory/csv/preview", s.require(auth.PermManageResources, s.previewCSV))
	mux.Handle("POST /api/inventory/csv/import", s.require(auth.PermManageResources, s.importCSV))
	mux.Handle("POST /api/resource-specs", s.require(auth.PermManageResources, s.createResourceSpec))
	mux.Handle("POST /api/resource-specs/batch-bind", s.require(auth.PermManageResources, s.batchBindResourceSpecs))
	mux.Handle("PUT /api/resource-specs/{id}", s.require(auth.PermManageResources, s.updateResourceSpec))
	mux.Handle("DELETE /api/resource-specs/{id}", s.require(auth.PermManageResources, s.deleteResourceSpec))
	mux.Handle("PUT /api/settings", s.require(auth.PermManageSettings, s.saveSettings))
	mux.Handle("POST /api/tasks/run", s.require(auth.PermManageResources, s.runTask))
	mux.Handle("POST /api/admin/reload", s.require(auth.PermManageSources, s.adminReload))

	// Identity administration.
	mux.Handle("GET /api/users", s.require(auth.PermManageUsers, s.listUsers))
	mux.Handle("POST /api/users", s.require(auth.PermManageUsers, s.createUser))
	mux.Handle("PUT /api/users/{id}", s.require(auth.PermManageUsers, s.updateUser))
	mux.Handle("POST /api/users/{id}/password", s.require(auth.PermManageUsers, s.resetUserPassword))
	mux.Handle("DELETE /api/users/{id}", s.require(auth.PermManageUsers, s.deleteUser))
	mux.Handle("GET /api/audit", s.require(auth.PermReadAudit, s.auditLog))
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	ds := s.provider.Snapshot(r.Context())
	status := "ok"
	for _, src := range ds.Sources {
		if src.Status != "ok" {
			status = "degraded"
		}
	}
	storage := "demo"
	if s.store != nil {
		storage = "sqlite"
	}
	// The scheduler runs on the server clock. Publishing the zone name keeps
	// "02:00" from silently meaning another timezone after a container deploy.
	tzName, tzOffset := time.Now().Zone()
	writeJSON(w, http.StatusOK, map[string]any{
		"status": status, "version": Version, "mode": ds.Mode, "sources": len(ds.Sources),
		"storage": storage, "managed": s.store != nil,
		// "CST" alone is ambiguous, so publish the offset and the configured
		// zone id as well.
		"timezone": tzName, "timezoneOffsetMinutes": tzOffset / 60, "timezoneId": os.Getenv("TZ"),
	})
}

func (s *Server) overview(w http.ResponseWriter, r *http.Request) {
	ds := s.provider.Snapshot(r.Context())
	writeJSON(w, http.StatusOK, demo.OverviewFor(ds.Resources, s.reviewsFor(r.Context(), ds)))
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

func (s *Server) resourceSnapshots(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeError(w, http.StatusServiceUnavailable, "snapshots require the SQLite store")
		return
	}
	id := r.PathValue("id")
	days := 0
	if raw := strings.TrimSpace(r.URL.Query().Get("days")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 {
			writeError(w, http.StatusBadRequest, "days must be a positive integer")
			return
		}
		days = parsed
	}
	retention := 90
	if settings, err := s.store.GetSettings(r.Context()); err == nil && settings.RetentionDays > 0 {
		retention = settings.RetentionDays
	}
	if days == 0 {
		days = retention
	}
	if days > 3650 {
		days = 3650
	}
	points, err := s.store.ListResourceSnapshots(r.Context(), id, days)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	history := model.SnapshotHistory{
		ResourceID: id, RetentionDays: retention, Count: len(points), Points: points,
	}
	if len(points) > 0 {
		history.FirstDate = points[0].Date
		history.LastDate = points[len(points)-1].Date
		// The last row is written by today's collection and is still filling up.
		if history.LastDate == time.Now().Format("2006-01-02") {
			history.PartialDate = history.LastDate
		}
	}
	writeJSON(w, http.StatusOK, history)
}

func (s *Server) reviews(w http.ResponseWriter, r *http.Request) {
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	ds := s.provider.Snapshot(r.Context())
	out := make([]model.Review, 0)
	if s.store != nil {
		rows, err := s.store.ListReviews(r.Context(), status)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		for _, row := range rows {
			out = append(out, s.hydrateReview(ds.Resources, row))
		}
	} else {
		for _, rv := range ds.Reviews {
			if status == "" || rv.Status == status {
				out = append(out, rv)
			}
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) review(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ds := s.provider.Snapshot(r.Context())
	if s.store != nil {
		rv, err := s.store.GetReview(r.Context(), id)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, s.hydrateReview(ds.Resources, rv))
		return
	}
	for _, rv := range ds.Reviews {
		if rv.ID == id {
			writeJSON(w, http.StatusOK, rv)
			return
		}
	}
	writeError(w, http.StatusNotFound, "review not found")
}

// reviewsFor returns the authoritative review set for aggregate views. In
// managed mode SQLite is the source of truth; the provider's demo reviews are
// only a fallback for the read-only demo server.
func (s *Server) reviewsFor(ctx context.Context, ds model.Dataset) []model.Review {
	if s.store == nil {
		return ds.Reviews
	}
	rows, err := s.store.ListReviews(ctx, "")
	if err != nil {
		return []model.Review{}
	}
	out := make([]model.Review, 0, len(rows))
	for _, row := range rows {
		out = append(out, s.hydrateReview(ds.Resources, row))
	}
	return out
}

func (s *Server) hydrateReview(resources []model.Resource, rv model.Review) model.Review {
	byID := make(map[string]model.Resource, len(resources))
	for _, resource := range resources {
		byID[resource.ID] = resource
	}
	rv.Resources = make([]model.Resource, 0, len(rv.ResourceIDs))
	for _, id := range rv.ResourceIDs {
		if resource, ok := byID[id]; ok {
			rv.Resources = append(rv.Resources, resource)
		}
	}
	if rv.ResourceIDs == nil {
		rv.ResourceIDs = []string{}
	}
	if rv.Evidence == nil {
		rv.Evidence = []model.Evidence{}
	}
	if rv.Timeline == nil {
		rv.Timeline = []model.TimelineEvent{}
	}
	return rv
}

func (s *Server) report(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.currentReport(r.Context()))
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
	if !decodeJSON(w, r, &req) {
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

// metrics exposes TideMargin's own view as Prometheus metrics. It is not the
// ingestion path; it lets a local Prometheus scrape the evaluator and makes
// the system observable with the same convention it consumes.
func (s *Server) metrics(w http.ResponseWriter, r *http.Request) {
	ds := s.provider.Snapshot(r.Context())
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")

	fmt.Fprintln(w, "# HELP tidemargin_resource_water_level Water level percentage of a capacity resource.")
	fmt.Fprintln(w, "# TYPE tidemargin_resource_water_level gauge")
	for _, res := range ds.Resources {
		fmt.Fprintf(w, "tidemargin_resource_water_level{resource=\"%s\",domain=\"%s\",level=\"%s\",source=\"%s\"} %s\n",
			escapeLabel(res.ID), escapeLabel(string(res.Domain)), escapeLabel(string(res.Level)), escapeLabel(res.SourceID),
			strconv.FormatFloat(res.WaterLevel, 'f', 1, 64))
	}
	fmt.Fprintln(w, "# HELP tidemargin_resource_headroom_days Days until the usable ceiling at current growth.")
	fmt.Fprintln(w, "# TYPE tidemargin_resource_headroom_days gauge")
	for _, res := range ds.Resources {
		fmt.Fprintf(w, "tidemargin_resource_headroom_days{resource=\"%s\",domain=\"%s\"} %d\n",
			escapeLabel(res.ID), escapeLabel(string(res.Domain)), res.HeadroomDays)
	}
	fmt.Fprintln(w, "# HELP tidemargin_resource_used Current P95 usage in the resource unit.")
	fmt.Fprintln(w, "# TYPE tidemargin_resource_used gauge")
	for _, res := range ds.Resources {
		fmt.Fprintf(w, "tidemargin_resource_used{resource=\"%s\",unit=\"%s\"} %s\n",
			escapeLabel(res.ID), escapeLabel(res.Unit), strconv.FormatFloat(res.Used, 'f', 1, 64))
	}
	fmt.Fprintln(w, "# HELP tidemargin_resource_total Nameplate capacity in the resource unit.")
	fmt.Fprintln(w, "# TYPE tidemargin_resource_total gauge")
	for _, res := range ds.Resources {
		fmt.Fprintf(w, "tidemargin_resource_total{resource=\"%s\",unit=\"%s\"} %s\n",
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
	writeErrorCode(w, status, msg, "")
}

func writeErrorCode(w http.ResponseWriter, status int, msg, code string) {
	body := map[string]string{"error": msg}
	if code != "" {
		body["code"] = code
	}
	writeJSON(w, status, body)
}

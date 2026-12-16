package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/fadewalk/tidemargin/internal/model"
	"github.com/fadewalk/tidemargin/internal/store"
)

type sourceView struct {
	model.DataSource
	Enabled      bool               `json:"enabled"`
	Capabilities []string           `json:"capabilities"`
	Config       model.SourceConfig `json:"config"`
	Managed      bool               `json:"managed"`
}

type refreshSetter interface {
	SetRefresh(time.Duration)
}

type snapshotRetentionSetter interface {
	SetSnapshotRetention(int)
}

type reloader interface {
	Reload() error
}

func (s *Server) managedRequired(w http.ResponseWriter) bool {
	if s.store == nil {
		writeError(w, http.StatusServiceUnavailable, "management API requires the SQLite store")
		return false
	}
	return true
}

func (s *Server) connectors(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.registry.List())
}

func (s *Server) connections(w http.ResponseWriter, r *http.Request) {
	ds := s.provider.Snapshot(r.Context())
	runtime := make(map[string]model.DataSource, len(ds.Sources))
	for _, src := range ds.Sources {
		runtime[src.ID] = src
	}
	if s.store == nil {
		out := make([]sourceView, 0, len(ds.Sources))
		for _, src := range ds.Sources {
			out = append(out, s.sourceView(src.ID, model.SourceConfig{ID: src.ID, Name: src.Name, Kind: src.Kind, URL: src.URL, Enabled: true}, runtime[src.ID], false))
		}
		writeJSON(w, http.StatusOK, out)
		return
	}
	sources, err := s.store.ListSources(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	seen := map[string]bool{}
	out := make([]sourceView, 0, len(sources)+1)
	for _, src := range sources {
		seen[src.ID] = true
		out = append(out, s.sourceView(src.ID, src, runtime[src.ID], true))
	}
	// Inventory is not an editable connection, but it is still a fact source.
	for _, src := range ds.Sources {
		if seen[src.ID] || src.Role != "inventory" {
			continue
		}
		out = append(out, s.sourceView(src.ID, model.SourceConfig{ID: src.ID, Name: src.Name, Kind: src.Kind, URL: src.URL, Enabled: true}, src, false))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) runtimeSource(r *http.Request, id string) model.DataSource {
	ds := s.provider.Snapshot(r.Context())
	for _, candidate := range ds.Sources {
		if candidate.ID == id {
			return candidate
		}
	}
	return model.DataSource{}
}

func (s *Server) sourceView(id string, cfg model.SourceConfig, runtime model.DataSource, managed bool) sourceView {
	if runtime.ID == "" {
		// No runtime entry yet (disabled source, or a cold cache). Describe the
		// connection by what its adapter can actually do instead of assuming
		// every connector speaks PromQL.
		runtime = model.DataSource{ID: id, Name: cfg.Name, Kind: cfg.Kind, URL: cfg.URL, Role: s.roleForKind(cfg.Kind)}
	}
	if !cfg.Enabled && managed {
		runtime.Status = "disabled"
		runtime.Resources = 0
		runtime.Note = "已停用；资源仍保留在目录中，但不会发起查询。"
	}
	if runtime.Name == "" {
		runtime.Name = cfg.Name
	}
	if runtime.Kind == "" {
		runtime.Kind = cfg.Kind
	}
	if runtime.URL == "" {
		runtime.URL = cfg.URL
	}
	capabilities := []string{}
	if d, ok := s.registry.Get(cfg.Kind); ok {
		for _, c := range d.Capabilities {
			capabilities = append(capabilities, string(c))
		}
	}
	return sourceView{
		DataSource: runtime, Enabled: cfg.Enabled, Capabilities: capabilities,
		Config: cfg, Managed: managed,
	}
}

// roleForKind maps registry capabilities onto the single role a connection can
// play in the dataset: range queries, inventory discovery, or both.
func (s *Server) roleForKind(kind string) string {
	d, ok := s.registry.Get(kind)
	if !ok {
		return "metrics"
	}
	var metrics, inventory bool
	for _, c := range d.Capabilities {
		switch string(c) {
		case "metrics":
			metrics = true
		case "inventory":
			inventory = true
		}
	}
	switch {
	case inventory && !metrics:
		return "inventory"
	case inventory:
		return "metrics+inventory"
	default:
		return "metrics"
	}
}

func (s *Server) getConnection(w http.ResponseWriter, r *http.Request) {
	if !s.managedRequired(w) {
		return
	}
	id := r.PathValue("id")
	src, err := s.store.GetSource(r.Context(), id)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.sourceView(id, src, s.runtimeSource(r, id), true))
}

func (s *Server) createConnection(w http.ResponseWriter, r *http.Request) {
	if !s.managedRequired(w) {
		return
	}
	src, ok := decodeSource(w, r)
	if !ok {
		return
	}
	if src.ID == "" {
		src.ID = slugID(src.Name, "source")
	}
	if _, err := s.store.GetSource(r.Context(), src.ID); err == nil {
		writeError(w, http.StatusConflict, "source id already exists")
		return
	} else if !errors.Is(err, store.ErrNotFound) {
		writeStoreError(w, err)
		return
	}
	if !src.Enabled {
		// A newly created source is enabled unless it is an explicit import.
		src.Enabled = true
	}
	if err := s.registry.Validate(src); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	saved, err := s.store.UpsertSource(r.Context(), src)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if err := s.reload(); err != nil {
		writeError(w, http.StatusInternalServerError, "source saved but provider reload failed: "+err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, s.sourceView(saved.ID, saved, s.runtimeSource(r, saved.ID), true))
}

func (s *Server) updateConnection(w http.ResponseWriter, r *http.Request) {
	if !s.managedRequired(w) {
		return
	}
	id := r.PathValue("id")
	if _, err := s.store.GetSource(r.Context(), id); err != nil {
		writeStoreError(w, err)
		return
	}
	src, ok := decodeSource(w, r)
	if !ok {
		return
	}
	if src.ID == "" {
		src.ID = id
	}
	if src.ID != id {
		writeError(w, http.StatusBadRequest, "source id in body must match the path")
		return
	}
	if err := s.registry.Validate(src); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	saved, err := s.store.UpsertSource(r.Context(), src)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if err := s.reload(); err != nil {
		writeError(w, http.StatusInternalServerError, "source saved but provider reload failed: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.sourceView(saved.ID, saved, s.runtimeSource(r, saved.ID), true))
}

func (s *Server) deleteConnection(w http.ResponseWriter, r *http.Request) {
	if !s.managedRequired(w) {
		return
	}
	if err := s.store.DeleteSource(r.Context(), r.PathValue("id")); err != nil {
		writeStoreError(w, err)
		return
	}
	if err := s.reload(); err != nil {
		writeError(w, http.StatusInternalServerError, "source deleted but provider reload failed: "+err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) testConnection(w http.ResponseWriter, r *http.Request) {
	src, ok := decodeSource(w, r)
	if !ok {
		return
	}
	if src.ID == "" {
		src.ID = "connection-test"
	}
	writeJSON(w, http.StatusOK, s.registry.Test(r.Context(), src))
}

func (s *Server) testStoredConnection(w http.ResponseWriter, r *http.Request) {
	if !s.managedRequired(w) {
		return
	}
	src, err := s.store.GetSource(r.Context(), r.PathValue("id"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.registry.Test(r.Context(), src))
}

func (s *Server) resourceSpecs(w http.ResponseWriter, r *http.Request) {
	if !s.managedRequired(w) {
		return
	}
	specs, err := s.store.ListResourceSpecs(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, specs)
}

func (s *Server) resourceSpec(w http.ResponseWriter, r *http.Request) {
	if !s.managedRequired(w) {
		return
	}
	spec, err := s.store.GetResourceSpec(r.Context(), r.PathValue("id"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, spec)
}

func (s *Server) createResourceSpec(w http.ResponseWriter, r *http.Request) {
	if !s.managedRequired(w) {
		return
	}
	spec, ok := decodeResourceSpec(w, r)
	if !ok {
		return
	}
	if spec.ID == "" {
		spec.ID = slugID(spec.Name, "resource")
	}
	if _, err := s.store.GetResourceSpec(r.Context(), spec.ID); err == nil {
		writeError(w, http.StatusConflict, "resource id already exists")
		return
	} else if !errors.Is(err, store.ErrNotFound) {
		writeStoreError(w, err)
		return
	}
	if s.externalIDTaken(r, spec.ExternalID, spec.ID) {
		writeError(w, http.StatusConflict, "该外部身份已被其他资源占用")
		return
	}
	if msg := s.validateSourceBinding(r, spec.SourceID); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	saved, err := s.store.UpsertResourceSpec(r.Context(), spec)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if err := s.reload(); err != nil {
		writeError(w, http.StatusInternalServerError, "resource saved but provider reload failed: "+err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, saved)
}

func (s *Server) updateResourceSpec(w http.ResponseWriter, r *http.Request) {
	if !s.managedRequired(w) {
		return
	}
	id := r.PathValue("id")
	existing, err := s.store.GetResourceSpec(r.Context(), id)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	spec, ok := decodeResourceSpec(w, r)
	if !ok {
		return
	}
	if spec.ID == "" {
		spec.ID = id
	}
	// The edit form does not carry upstream identity. Dropping it on save would
	// make the next discovery treat an imported resource as a manual one, so
	// preserve it unless the request explicitly sets a new value.
	if spec.ExternalID == "" {
		spec.ExternalID = existing.ExternalID
	} else if spec.ExternalID != existing.ExternalID && s.externalIDTaken(r, spec.ExternalID, spec.ID) {
		writeError(w, http.StatusConflict, "该外部身份已被其他资源占用")
		return
	}
	if spec.ID != id {
		writeError(w, http.StatusBadRequest, "resource id in body must match the path")
		return
	}
	if msg := s.validateSourceBinding(r, spec.SourceID); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	saved, err := s.store.UpsertResourceSpec(r.Context(), spec)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if err := s.reload(); err != nil {
		writeError(w, http.StatusInternalServerError, "resource saved but provider reload failed: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

// externalIDTaken enforces one upstream object per row. Without this check a
// client could point two resources at the same identity, making reconciliation
// nondeterministic.
func (s *Server) externalIDTaken(r *http.Request, externalID, selfID string) bool {
	if strings.TrimSpace(externalID) == "" {
		return false
	}
	other, err := s.store.GetResourceSpecByExternalID(r.Context(), externalID)
	return err == nil && other.ID != selfID
}

func (s *Server) deleteResourceSpec(w http.ResponseWriter, r *http.Request) {
	if !s.managedRequired(w) {
		return
	}
	if err := s.store.DeleteResourceSpec(r.Context(), r.PathValue("id")); err != nil {
		writeStoreError(w, err)
		return
	}
	if err := s.reload(); err != nil {
		writeError(w, http.StatusInternalServerError, "resource deleted but provider reload failed: "+err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) validateSourceBinding(r *http.Request, sourceID string) string {
	if sourceID == "" {
		return ""
	}
	if _, err := s.store.GetSource(r.Context(), sourceID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return "source does not exist"
		}
		return err.Error()
	}
	return ""
}

func (s *Server) getSettings(w http.ResponseWriter, r *http.Request) {
	if !s.managedRequired(w) {
		return
	}
	settings, err := s.store.GetSettings(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, settings)
}

func (s *Server) saveSettings(w http.ResponseWriter, r *http.Request) {
	if !s.managedRequired(w) {
		return
	}
	var settings model.Settings
	if !decodeJSON(w, r, &settings) {
		return
	}
	saved, err := s.store.SaveSettings(r.Context(), settings)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if setter, ok := s.provider.(refreshSetter); ok {
		setter.SetRefresh(time.Duration(saved.RefreshSeconds) * time.Second)
	}
	if setter, ok := s.provider.(snapshotRetentionSetter); ok {
		setter.SetSnapshotRetention(saved.RetentionDays)
	}
	if s.taskRunner != nil {
		s.taskRunner.SetHour(saved.SnapshotHour)
	}
	_, _ = s.store.PruneTaskRuns(r.Context(), saved.TaskHistoryLimit)
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) adminReload(w http.ResponseWriter, r *http.Request) {
	if err := s.reload(); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) reload() error {
	if r, ok := s.provider.(reloader); ok {
		return r.Reload()
	}
	return nil
}

func decodeSource(w http.ResponseWriter, r *http.Request) (model.SourceConfig, bool) {
	var src model.SourceConfig
	if !decodeJSON(w, r, &src) {
		return src, false
	}
	src.ID = strings.TrimSpace(src.ID)
	src.Name = strings.TrimSpace(src.Name)
	src.Kind = strings.TrimSpace(src.Kind)
	src.URL = strings.TrimSpace(src.URL)
	return src, true
}

func decodeResourceSpec(w http.ResponseWriter, r *http.Request) (model.ResourceSpec, bool) {
	var spec model.ResourceSpec
	if !decodeJSON(w, r, &spec) {
		return spec, false
	}
	return spec, true
}

func decodeJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "请求体格式不正确："+err.Error())
		return false
	}
	return true
}

func writeStoreError(w http.ResponseWriter, err error) {
	var validation store.ValidationError
	if errors.As(err, &validation) {
		writeError(w, http.StatusBadRequest, validation.Message)
		return
	}
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, store.ErrNotEmpty), errors.Is(err, store.ErrConflict):
		writeError(w, http.StatusConflict, err.Error())
	default:
		// Store validation errors are client errors; SQLite errors are not
		// distinguishable here without leaking internals, so keep the message
		// but use 400 for the common validation class.
		msg := err.Error()
		if strings.Contains(msg, "required") || strings.Contains(msg, "must") ||
			strings.Contains(msg, "invalid") || strings.Contains(msg, "unknown") ||
			strings.Contains(msg, "cannot") {
			writeError(w, http.StatusBadRequest, msg)
			return
		}
		writeError(w, http.StatusInternalServerError, msg)
	}
}

func slugID(name, prefix string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			lastDash = false
		case r == '-' || r == '_' || r == ' ' || r == '.' || r == '/':
			if b.Len() > 0 && !lastDash {
				b.WriteByte('-')
				lastDash = true
			}
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		out = fmt.Sprintf("%s-%d", prefix, time.Now().UnixNano()%1_000_000)
	}
	if len(out) > 64 {
		out = out[:64]
	}
	return out
}

package api

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/fadewalk/tidemargin/internal/connector"
	"github.com/fadewalk/tidemargin/internal/model"
	"github.com/fadewalk/tidemargin/internal/store"
)

// discoverMaxImport bounds one import request. Discovery itself is capped at
// 500 namespaces, so a larger selection is a client bug, not a bigger cluster.
const discoverMaxImport = 200

type discoverResponse struct {
	SourceID     string               `json:"sourceId"`
	DiscoveredAt string               `json:"discoveredAt"`
	Specs        []model.ResourceSpec `json:"specs"`
	// Existing lists candidates already present in the catalog so the UI can
	// disable them before the operator wastes a click.
	Existing []string `json:"existingIds"`
}

type importSkip struct {
	ID     string `json:"id"`
	Reason string `json:"reason"`
}

type importResponse struct {
	Created []model.ResourceSpec `json:"created"`
	Skipped []importSkip         `json:"skipped"`
}

// discoverConnection asks an inventory connector what exists upstream. It is a
// preview: nothing is written until the operator imports a selection.
func (s *Server) discoverConnection(w http.ResponseWriter, r *http.Request) {
	if !s.managedRequired(w) {
		return
	}
	conn, src, ok := s.inventoryConnector(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	specs, err := conn.Discover(ctx)
	if err != nil {
		writeError(w, http.StatusBadGateway, "读取上游资源失败："+err.Error())
		return
	}
	existing, err := s.store.ListResourceSpecs(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	existingIDs := make([]string, 0, len(existing))
	for _, spec := range existing {
		existingIDs = append(existingIDs, spec.ID)
	}
	sort.Strings(existingIDs)
	writeJSON(w, http.StatusOK, discoverResponse{
		SourceID:     src.ID,
		DiscoveredAt: time.Now().UTC().Format(time.RFC3339),
		Specs:        specs,
		Existing:     existingIDs,
	})
}

// importDiscovered re-runs discovery and writes only the selected candidates.
// Re-reading upstream (instead of trusting the posted specs) keeps the catalog
// honest: a client cannot invent capacity numbers through this endpoint.
func (s *Server) importDiscovered(w http.ResponseWriter, r *http.Request) {
	if !s.managedRequired(w) {
		return
	}
	var req struct {
		IDs []string `json:"ids"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	selected := make([]string, 0, len(req.IDs))
	seen := map[string]bool{}
	for _, id := range req.IDs {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		selected = append(selected, id)
	}
	if len(selected) == 0 {
		writeError(w, http.StatusBadRequest, "请选择要导入的资源")
		return
	}
	if len(selected) > discoverMaxImport {
		writeError(w, http.StatusBadRequest, "一次最多导入 200 个资源")
		return
	}

	conn, src, ok := s.inventoryConnector(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	specs, err := conn.Discover(ctx)
	if err != nil {
		writeError(w, http.StatusBadGateway, "读取上游资源失败："+err.Error())
		return
	}
	byID := make(map[string]model.ResourceSpec, len(specs))
	for _, spec := range specs {
		byID[spec.ID] = spec
	}

	out := importResponse{Created: []model.ResourceSpec{}, Skipped: []importSkip{}}
	for _, id := range selected {
		spec, ok := byID[id]
		if !ok {
			out.Skipped = append(out.Skipped, importSkip{ID: id, Reason: "上游已不存在该资源"})
			continue
		}
		if _, err := s.store.GetResourceSpec(r.Context(), id); err == nil {
			out.Skipped = append(out.Skipped, importSkip{ID: id, Reason: "资源 ID 已存在"})
			continue
		} else if !errors.Is(err, store.ErrNotFound) {
			writeStoreError(w, err)
			return
		}
		// Origin is informational: the capacity numbers still have to come from
		// a metrics binding, so sourceId stays empty on purpose.
		spec.SourceID = ""
		spec.Tags = append(spec.Tags, "origin:"+src.ID)
		saved, err := s.store.UpsertResourceSpec(r.Context(), spec)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		out.Created = append(out.Created, saved)
	}

	if len(out.Created) > 0 {
		if err := s.reload(); err != nil {
			writeError(w, http.StatusInternalServerError, "资源已导入，但刷新缓存失败："+err.Error())
			return
		}
	}
	if len(out.Created) > 0 {
		s.appendAudit(r, "resources.import", src.ID,
			"从 "+src.Name+" 导入 "+strconv.Itoa(len(out.Created))+" 个资源，跳过 "+strconv.Itoa(len(out.Skipped))+" 个")
	}
	writeJSON(w, http.StatusOK, out)
}

// inventoryConnector resolves a stored connection and asserts the discovery
// capability, so a metrics-only source gets a clear message instead of an
// empty table.
func (s *Server) inventoryConnector(w http.ResponseWriter, r *http.Request) (connector.InventoryConnector, model.SourceConfig, bool) {
	id := r.PathValue("id")
	src, err := s.store.GetSource(r.Context(), id)
	if err != nil {
		writeStoreError(w, err)
		return nil, src, false
	}
	conn, err := s.registry.Build(src)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return nil, src, false
	}
	inventory, ok := conn.(connector.InventoryConnector)
	if !ok {
		writeError(w, http.StatusBadRequest, "该连接只提供指标，不支持资源发现")
		return nil, src, false
	}
	return inventory, src, true
}

func (s *Server) appendAudit(r *http.Request, action, target, detail string) {
	if s.store == nil {
		return
	}
	user, err := s.currentUser(r)
	if err != nil {
		return
	}
	_ = s.store.AppendAudit(r.Context(), model.AuditEvent{
		ActorID: user.ID, ActorName: user.DisplayName,
		Action: action, Target: target, Detail: detail,
	})
}

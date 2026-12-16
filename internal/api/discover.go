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
// 500 objects per source, so a larger selection is a client bug.
const discoverMaxImport = 500

type discoverResponse struct {
	SourceID     string               `json:"sourceId"`
	DiscoveredAt string               `json:"discoveredAt"`
	Specs        []model.ResourceSpec `json:"specs"`
	// Existing lists local IDs already present; ExistingExternal lists the
	// upstream identities that are already reconciled. The UI needs both: an
	// external match means "import will update", an ID-only match means
	// "another resource already owns this ID".
	Existing         []string `json:"existingIds"`
	ExistingExternal []string `json:"existingExternalIds"`
}

type importSkip struct {
	ID     string `json:"id"`
	Reason string `json:"reason"`
}

type importResponse struct {
	Created []model.ResourceSpec `json:"created"`
	Updated []model.ResourceSpec `json:"updated"`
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
	ids := make([]string, 0, len(existing))
	externals := make([]string, 0, len(existing))
	for _, spec := range existing {
		ids = append(ids, spec.ID)
		if spec.ExternalID != "" {
			externals = append(externals, spec.ExternalID)
		}
	}
	sort.Strings(ids)
	sort.Strings(externals)
	writeJSON(w, http.StatusOK, discoverResponse{
		SourceID:         src.ID,
		DiscoveredAt:     time.Now().UTC().Format(time.RFC3339),
		Specs:            specs,
		Existing:         ids,
		ExistingExternal: externals,
	})
}

// importDiscovered re-runs discovery and reconciles only the selected
// candidates. Re-reading upstream (instead of trusting the posted specs) keeps
// the catalog honest: a client cannot invent capacity numbers here.
//
// Identity is the upstream ExternalID, not the local ID. A renamed object
// therefore updates its existing row; a different object that happens to slug
// to an occupied local ID is rejected instead of overwriting it.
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
		writeError(w, http.StatusBadRequest, "一次最多导入 500 个资源")
		return
	}

	conn, src, ok := s.inventoryConnector(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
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

	out := importResponse{Created: []model.ResourceSpec{}, Updated: []model.ResourceSpec{}, Skipped: []importSkip{}}
	for _, id := range selected {
		spec, ok := byID[id]
		if !ok {
			out.Skipped = append(out.Skipped, importSkip{ID: id, Reason: "上游已不存在该资源"})
			continue
		}
		saved, action, reason, err := s.reconcileDiscovered(r.Context(), src, spec)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		switch action {
		case "created":
			out.Created = append(out.Created, saved)
		case "updated":
			out.Updated = append(out.Updated, saved)
		default:
			out.Skipped = append(out.Skipped, importSkip{ID: id, Reason: reason})
		}
	}

	if len(out.Created)+len(out.Updated) > 0 {
		if err := s.reload(); err != nil {
			writeError(w, http.StatusInternalServerError, "资源已写入，但刷新缓存失败："+err.Error())
			return
		}
		s.appendAudit(r, "resources.import", src.ID,
			"从 "+src.Name+" 导入 "+strconv.Itoa(len(out.Created))+" 个、更新 "+strconv.Itoa(len(out.Updated))+" 个、跳过 "+strconv.Itoa(len(out.Skipped))+" 个")
	}
	writeJSON(w, http.StatusOK, out)
}

// reconcileDiscovered upserts one upstream object. It returns the stored spec,
// an action (created/updated/skipped) and, for skips, a reason.
func (s *Server) reconcileDiscovered(ctx context.Context, src model.SourceConfig, spec model.ResourceSpec) (model.ResourceSpec, string, string, error) {
	externalID := strings.TrimSpace(spec.ExternalID)

	var existing model.ResourceSpec
	found := false
	if externalID != "" {
		got, err := s.store.GetResourceSpecByExternalID(ctx, externalID)
		switch {
		case err == nil:
			existing, found = got, true
		case !errors.Is(err, store.ErrNotFound):
			return model.ResourceSpec{}, "", "", err
		}
	}
	if !found {
		got, err := s.store.GetResourceSpec(ctx, spec.ID)
		switch {
		case err == nil:
			// The local ID is taken. It is the same object only when the row has
			// no upstream identity yet (a pre-v0.12 import or a manual entry the
			// operator wants to adopt) or already carries this exact identity.
			if got.ExternalID != "" && got.ExternalID != externalID {
				return model.ResourceSpec{}, "skipped",
					"资源 ID " + spec.ID + " 已被另一条资源占用（外部身份 " + got.ExternalID + "）", nil
			}
			existing, found = got, true
		case !errors.Is(err, store.ErrNotFound):
			return model.ResourceSpec{}, "", "", err
		}
	}

	// Capacity numbers still have to come from a metrics binding, so discovery
	// never writes sourceId/query. The origin tag keeps provenance visible.
	incoming := spec
	incoming.SourceID = ""
	incoming.Tags = appendUnique(incoming.Tags, "origin:"+src.ID)

	if !found {
		if incoming.ID == "" {
			incoming.ID = slugID(incoming.Name, "res")
		}
		saved, err := s.store.UpsertResourceSpec(ctx, incoming)
		if err != nil {
			return model.ResourceSpec{}, "", "", err
		}
		return saved, "created", "", nil
	}

	merged := mergeDiscovered(existing, incoming)
	if sameResourceSpec(existing, merged) {
		return existing, "skipped", "已是最新，无需更新", nil
	}
	saved, err := s.store.UpsertResourceSpec(ctx, merged)
	if err != nil {
		return model.ResourceSpec{}, "", "", err
	}
	return saved, "updated", "", nil
}

// mergeDiscovered keeps what the operator owns (local ID, metrics binding,
// thresholds) and refreshes what the upstream system is authoritative about
// (name, ownership, totals).
func mergeDiscovered(existing, incoming model.ResourceSpec) model.ResourceSpec {
	merged := existing
	merged.Name = incoming.Name
	merged.Domain = incoming.Domain
	merged.Type = incoming.Type
	merged.Org = incoming.Org
	merged.Owner = incoming.Owner
	merged.Total = incoming.Total
	merged.Allocated = incoming.Allocated
	merged.Unit = incoming.Unit
	// Reappearing upstream clears the stale flag stamped by sync; the rest of
	// the operator's tags stay untouched.
	merged.Tags = appendUnique(removeTag(existing.Tags, "stale"), incoming.Tags...)
	if merged.ExternalID == "" {
		merged.ExternalID = incoming.ExternalID
	}
	return merged
}

// sameResourceSpec compares only the fields discovery may change, so a repeated
// import reports "already up to date" instead of a fake update count.
func sameResourceSpec(a, b model.ResourceSpec) bool {
	if a.Name != b.Name || a.Domain != b.Domain || a.Type != b.Type || a.Owner != b.Owner {
		return false
	}
	if a.Org != b.Org || a.Total != b.Total || a.Allocated != b.Allocated || a.Unit != b.Unit {
		return false
	}
	if a.ExternalID != b.ExternalID {
		return false
	}
	if len(a.Tags) != len(b.Tags) {
		return false
	}
	for i := range a.Tags {
		if a.Tags[i] != b.Tags[i] {
			return false
		}
	}
	return true
}

func hasTag(tags []string, target string) bool {
	for _, tag := range tags {
		if tag == target {
			return true
		}
	}
	return false
}

func removeTag(tags []string, drop string) []string {
	out := make([]string, 0, len(tags))
	for _, tag := range tags {
		if tag == drop || strings.TrimSpace(tag) == "" {
			continue
		}
		out = append(out, tag)
	}
	return out
}

func appendUnique(base []string, extra ...string) []string {
	seen := make(map[string]bool, len(base)+len(extra))
	out := make([]string, 0, len(base)+len(extra))
	for _, item := range append(append([]string{}, base...), extra...) {
		item = strings.TrimSpace(item)
		if item == "" || seen[item] {
			continue
		}
		seen[item] = true
		out = append(out, item)
	}
	return out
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

package api

import (
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/fadewalk/tidemargin/internal/connector"
	"github.com/fadewalk/tidemargin/internal/model"
	"github.com/fadewalk/tidemargin/internal/store"
)

const batchBindMaxIDs = 500

type batchBindRequest struct {
	IDs      []string `json:"ids"`
	SourceID string   `json:"sourceId"`
	Query    string   `json:"query"`
	Window   string   `json:"window"`
	Step     string   `json:"step"`
}

type batchBindSkip struct {
	ID     string `json:"id"`
	Name   string `json:"name,omitempty"`
	Reason string `json:"reason"`
}

type batchBindResponse struct {
	SourceID string          `json:"sourceId"`
	Updated  int             `json:"updated"`
	IDs      []string        `json:"ids"`
	Skipped  []batchBindSkip `json:"skipped"`
}

var bindPlaceholderRE = regexp.MustCompile(`\{\{\s*([A-Za-z][A-Za-z0-9]*)\s*\}\}`)

// bindTemplate validates that a query template has at least one placeholder
// and only known placeholder names. A static query bound to hundreds of
// resources is almost always a mistake, so it is rejected.
func bindTemplate(template string) error {
	matches := bindPlaceholderRE.FindAllStringSubmatch(template, -1)
	if len(matches) == 0 {
		return fmt.Errorf("查询模板至少包含一个占位符，例如 {{name}}")
	}
	for _, match := range matches {
		if _, ok := bindPlaceholderValue(match[1], model.ResourceSpec{}); !ok {
			return fmt.Errorf("未知占位符 {{%s}}；支持 id、name、externalId、nativeId、owner、group、project、env、module", match[1])
		}
	}
	return nil
}

func bindPlaceholderValue(name string, spec model.ResourceSpec) (string, bool) {
	switch strings.ToLower(name) {
	case "id":
		return spec.ID, true
	case "name":
		return spec.Name, true
	case "externalid":
		return spec.ExternalID, true
	case "nativeid":
		return nativeResourceID(spec), true
	case "owner":
		return spec.Owner, true
	case "group":
		return spec.Org.Group, true
	case "project":
		return spec.Org.Project, true
	case "env":
		return spec.Org.Env, true
	case "module":
		return spec.Org.Module, true
	default:
		return "", false
	}
}

// nativeResourceID recovers the upstream key from an externalId such as
// "csv-hosts:csv:1001" or "prod-k8s:namespace:payments".
func nativeResourceID(spec model.ResourceSpec) string {
	if spec.ExternalID == "" {
		return spec.ID
	}
	if idx := strings.LastIndex(spec.ExternalID, ":"); idx >= 0 && idx+1 < len(spec.ExternalID) {
		return spec.ExternalID[idx+1:]
	}
	return spec.ExternalID
}

func renderBindTemplate(template string, spec model.ResourceSpec) string {
	return bindPlaceholderRE.ReplaceAllStringFunc(template, func(token string) string {
		match := bindPlaceholderRE.FindStringSubmatch(token)
		if len(match) < 2 {
			return token
		}
		if value, ok := bindPlaceholderValue(match[1], spec); ok {
			return value
		}
		return token
	})
}

func (s *Server) batchBindResourceSpecs(w http.ResponseWriter, r *http.Request) {
	if !s.managedRequired(w) {
		return
	}
	var req batchBindRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	req.SourceID = strings.TrimSpace(req.SourceID)
	req.Query = strings.TrimSpace(req.Query)
	req.Window = strings.TrimSpace(req.Window)
	req.Step = strings.TrimSpace(req.Step)
	if req.SourceID == "" {
		writeError(w, http.StatusBadRequest, "请选择指标数据源")
		return
	}
	if req.Query == "" {
		writeError(w, http.StatusBadRequest, "请填写查询模板")
		return
	}
	if req.Window == "" {
		req.Window = "30d"
	}
	if req.Step == "" {
		req.Step = "1h"
	}
	if err := bindTemplate(req.Query); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	src, err := s.store.GetSource(r.Context(), req.SourceID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusBadRequest, "数据源不存在")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !connectorHasCapability(s.registry.Capabilities(src.Kind), connector.CapabilityMetrics) {
		writeError(w, http.StatusBadRequest, "该数据源不提供指标能力，无法用于绑定")
		return
	}
	seen := make(map[string]bool, len(req.IDs))
	ids := make([]string, 0, len(req.IDs))
	for _, id := range req.IDs {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		writeError(w, http.StatusBadRequest, "请至少选择一个资源")
		return
	}
	if len(ids) > batchBindMaxIDs {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("单次最多绑定 %d 个资源", batchBindMaxIDs))
		return
	}
	all, err := s.store.ListResourceSpecs(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	byID := make(map[string]model.ResourceSpec, len(all))
	for _, spec := range all {
		byID[spec.ID] = spec
	}
	out := batchBindResponse{SourceID: req.SourceID, IDs: []string{}, Skipped: []batchBindSkip{}}
	for _, id := range ids {
		spec, ok := byID[id]
		if !ok {
			out.Skipped = append(out.Skipped, batchBindSkip{ID: id, Reason: "资源不存在"})
			continue
		}
		spec.SourceID = req.SourceID
		spec.Query = renderBindTemplate(req.Query, spec)
		spec.Window = req.Window
		spec.Step = req.Step
		if err := store.ValidateResourceSpec(spec); err != nil {
			out.Skipped = append(out.Skipped, batchBindSkip{ID: id, Name: spec.Name, Reason: err.Error()})
			continue
		}
		if _, err := s.store.UpsertResourceSpec(r.Context(), spec); err != nil {
			out.Skipped = append(out.Skipped, batchBindSkip{ID: id, Name: spec.Name, Reason: err.Error()})
			continue
		}
		out.Updated++
		out.IDs = append(out.IDs, id)
	}
	if out.Updated > 0 {
		if err := s.reload(); err != nil {
			writeError(w, http.StatusInternalServerError, "绑定已写入但 Provider 重载失败："+err.Error())
			return
		}
		s.appendAudit(r, "resource.batch_bind", req.SourceID,
			fmt.Sprintf("批量绑定 %d 个资源到数据源 %s，跳过 %d 个", out.Updated, req.SourceID, len(out.Skipped)))
	}
	writeJSON(w, http.StatusOK, out)
}

func connectorHasCapability(list []connector.Capability, want connector.Capability) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}

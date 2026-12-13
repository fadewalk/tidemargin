package api

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/fadewalk/tidemargin/internal/auth"
	"github.com/fadewalk/tidemargin/internal/model"
	"github.com/fadewalk/tidemargin/internal/store"
)

type reviewImpactInput struct {
	CostDelta  string `json:"costDelta"`
	RiskDelta  string `json:"riskDelta"`
	LeadTime   string `json:"leadTime"`
	Confidence string `json:"confidence"`
}

type reviewInput struct {
	Title       string            `json:"title"`
	Summary     string            `json:"summary"`
	Action      string            `json:"action"`
	DueDate     string            `json:"dueDate"`
	ResourceIDs []string          `json:"resourceIds"`
	Impact      reviewImpactInput `json:"impact"`
}

var reviewActions = map[string]bool{"scale_up": true, "reclaim": true, "migrate": true, "observe": true}

func (s *Server) createReview(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeError(w, http.StatusServiceUnavailable, "review writes require the SQLite store")
		return
	}
	actor, _ := currentUser(r)
	var req reviewInput
	if !decodeJSON(w, r, &req) {
		return
	}
	rv, err := s.buildReview(r, actor, req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	for attempt := 0; attempt < 4; attempt++ {
		rv.ID = newReviewID()
		if _, err := s.store.GetReview(r.Context(), rv.ID); errors.Is(err, store.ErrNotFound) {
			break
		}
	}
	saved, err := s.store.CreateReview(r.Context(), rv)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if s.auth != nil {
		s.auth.Audit(r.Context(), actor, "review.create", saved.ID, saved.Title)
	}
	ds := s.provider.Snapshot(r.Context())
	writeJSON(w, http.StatusCreated, s.hydrateReview(ds.Resources, saved))
}

func (s *Server) updateReview(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeError(w, http.StatusServiceUnavailable, "review writes require the SQLite store")
		return
	}
	actor, _ := currentUser(r)
	existing, err := s.store.GetReview(r.Context(), r.PathValue("id"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if existing.Status != "draft" {
		writeError(w, http.StatusConflict, "只有草稿可以编辑")
		return
	}
	var req reviewInput
	if !decodeJSON(w, r, &req) {
		return
	}
	updated, err := s.buildReview(r, actor, req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	updated.ID = existing.ID
	updated.Status = existing.Status
	updated.Owner = existing.Owner
	updated.CreatedAt = existing.CreatedAt
	updated.Reviewer = existing.Reviewer
	updated.Timeline = append(existing.Timeline, reviewEvent(actor, "更新评审草稿"))
	saved, err := s.store.UpdateReview(r.Context(), updated)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if s.auth != nil {
		s.auth.Audit(r.Context(), actor, "review.update", saved.ID, saved.Title)
	}
	ds := s.provider.Snapshot(r.Context())
	writeJSON(w, http.StatusOK, s.hydrateReview(ds.Resources, saved))
}

func (s *Server) deleteReview(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeError(w, http.StatusServiceUnavailable, "review writes require the SQLite store")
		return
	}
	actor, _ := currentUser(r)
	rv, err := s.store.GetReview(r.Context(), r.PathValue("id"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if rv.Status != "draft" {
		writeError(w, http.StatusConflict, "只有草稿可以删除；已提交的评审需要保留记录")
		return
	}
	if err := s.store.DeleteReview(r.Context(), rv.ID); err != nil {
		writeStoreError(w, err)
		return
	}
	if s.auth != nil {
		s.auth.Audit(r.Context(), actor, "review.delete", rv.ID, rv.Title)
	}
	w.WriteHeader(http.StatusNoContent)
}

type transitionRequest struct {
	Status string `json:"status"`
	Note   string `json:"note"`
}

func (s *Server) transitionReview(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeError(w, http.StatusServiceUnavailable, "review writes require the SQLite store")
		return
	}
	actor, _ := currentUser(r)
	rv, err := s.store.GetReview(r.Context(), r.PathValue("id"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	var req transitionRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	target := strings.TrimSpace(req.Status)
	if err := allowedTransition(rv.Status, target); err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	if (target == "approved" || target == "rejected") && (s.auth == nil || !auth.HasPermission(actor.Role, auth.PermApproveReviews)) {
		writeError(w, http.StatusForbidden, "只有管理员可以批准或拒绝评审")
		return
	}
	event := transitionLabel(rv.Status, target)
	if note := strings.TrimSpace(req.Note); note != "" {
		event += "：" + note
	}
	rv.Status = target
	if target == "pending" {
		if rv.Reviewer == "" {
			rv.Reviewer = "待审批"
		}
	}
	if target == "approved" || target == "rejected" {
		rv.Reviewer = actor.DisplayName
		if rv.Reviewer == "" {
			rv.Reviewer = actor.Username
		}
	}
	rv.Timeline = append(rv.Timeline, reviewEvent(actor, event))
	saved, err := s.store.UpdateReview(r.Context(), rv)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if s.auth != nil {
		s.auth.Audit(r.Context(), actor, "review."+target, saved.ID, event)
	}
	ds := s.provider.Snapshot(r.Context())
	writeJSON(w, http.StatusOK, s.hydrateReview(ds.Resources, saved))
}

func (s *Server) buildReview(r *http.Request, actor model.User, req reviewInput) (model.Review, error) {
	title := strings.TrimSpace(req.Title)
	if len([]rune(title)) < 4 {
		return model.Review{}, errors.New("评审标题至少 4 个字")
	}
	summary := strings.TrimSpace(req.Summary)
	if len([]rune(summary)) < 8 {
		return model.Review{}, errors.New("请写清楚结论摘要（至少 8 个字）")
	}
	if !reviewActions[req.Action] {
		return model.Review{}, errors.New("无效的容量动作")
	}
	ids := uniqueStrings(req.ResourceIDs)
	if len(ids) == 0 {
		return model.Review{}, errors.New("至少选择一个关联资源")
	}
	if len(ids) > 50 {
		return model.Review{}, errors.New("一次评审最多关联 50 个资源")
	}
	ds := s.provider.Snapshot(r.Context())
	byID := make(map[string]model.Resource, len(ds.Resources))
	for _, resource := range ds.Resources {
		byID[resource.ID] = resource
	}
	resources := make([]model.Resource, 0, len(ids))
	evidence := make([]model.Evidence, 0, len(ids))
	seenEvidence := map[string]bool{}
	for _, id := range ids {
		resource, ok := byID[id]
		if !ok {
			return model.Review{}, fmt.Errorf("资源不存在：%s", id)
		}
		resources = append(resources, resource)
		if !seenEvidence[resource.Evidence.Query] && resource.Evidence.Query != "" {
			evidence = append(evidence, resource.Evidence)
			seenEvidence[resource.Evidence.Query] = true
		}
	}
	due := strings.TrimSpace(req.DueDate)
	if due == "" {
		due = time.Now().UTC().AddDate(0, 0, 14).Format("2006-01-02")
	} else if _, err := time.Parse("2006-01-02", due); err != nil {
		return model.Review{}, errors.New("截止日期需使用 YYYY-MM-DD")
	}
	impact := model.Impact{
		CostDelta:  defaultString(req.Impact.CostDelta, "待评估"),
		RiskDelta:  defaultString(req.Impact.RiskDelta, "待评估"),
		LeadTime:   defaultString(req.Impact.LeadTime, "待评估"),
		Confidence: defaultString(req.Impact.Confidence, "中"),
	}
	owner := actor.DisplayName
	if owner == "" {
		owner = actor.Username
	}
	rv := model.Review{
		Title: title, Status: "draft", Owner: owner, Reviewer: "待指定",
		DueDate: due, Summary: summary, Action: req.Action,
		ResourceIDs: ids, Resources: resources, Impact: impact, Evidence: evidence,
		Timeline: []model.TimelineEvent{reviewEvent(actor, "创建评审草稿")},
	}
	return rv, nil
}

func allowedTransition(current, target string) error {
	valid := map[string]map[string]bool{
		"draft":    {"pending": true},
		"pending":  {"approved": true, "rejected": true, "draft": true},
		"approved": {"executed": true},
		"rejected": {"draft": true},
	}
	if next, ok := valid[current]; ok && next[target] {
		return nil
	}
	return fmt.Errorf("不能从 %s 变更为 %s", current, target)
}

func transitionLabel(from, to string) string {
	switch {
	case from == "draft" && to == "pending":
		return "提交审批"
	case from == "pending" && to == "approved":
		return "批准评审"
	case from == "pending" && to == "rejected":
		return "拒绝评审"
	case from == "pending" && to == "draft":
		return "撤回为草稿"
	case from == "approved" && to == "executed":
		return "标记已执行"
	case from == "rejected" && to == "draft":
		return "重新打开草稿"
	default:
		return "变更状态"
	}
}

func reviewEvent(actor model.User, event string) model.TimelineEvent {
	name := actor.DisplayName
	if name == "" {
		name = actor.Username
	}
	return model.TimelineEvent{At: time.Now().Format("2006-01-02 15:04"), Actor: name, Event: event}
}

func newReviewID() string {
	buf := make([]byte, 2)
	_, _ = rand.Read(buf)
	return "CR-" + time.Now().UTC().Format("20060102-150405") + "-" + strings.ToUpper(hex.EncodeToString(buf))
}

func uniqueStrings(values []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}

func defaultString(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return strings.TrimSpace(value)
}

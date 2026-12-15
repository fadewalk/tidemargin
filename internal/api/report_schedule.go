package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/fadewalk/tidemargin/internal/model"
	"github.com/fadewalk/tidemargin/internal/tasks"
)

// reportScheduler owns the weekly cadence. It is deliberately separate from
// the snapshot runner: a slow report webhook must not block the nightly
// capacity collection, and each job gets its own task history row.
type reportScheduler struct {
	server *Server
	now    func() time.Time
	client *http.Client

	mu              sync.Mutex
	lastAttemptWeek string
}

func newReportScheduler(server *Server) *reportScheduler {
	return &reportScheduler{
		server: server,
		now:    time.Now,
		client: &http.Client{Timeout: 12 * time.Second},
	}
}

// StartReportScheduler checks once at startup and then once a minute. The
// settings table is read on every tick, so changing the hour or disabling the
// job takes effect without restarting the process.
func (s *Server) StartReportScheduler(ctx context.Context) {
	if s == nil || s.reportScheduler == nil {
		return
	}
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		s.reportScheduler.tick(ctx)
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.reportScheduler.tick(ctx)
			}
		}
	}()
}

func (r *reportScheduler) tick(ctx context.Context) {
	settings, err := r.server.store.GetSettings(ctx)
	if err != nil {
		log.Printf("weekly report: read settings: %v", err)
		return
	}
	if !settings.WeeklyReportEnabled {
		return
	}
	now := r.now()
	if now.Hour() < settings.ReportHour {
		return
	}
	week := isoWeekKey(now)

	r.mu.Lock()
	if r.lastAttemptWeek == week {
		r.mu.Unlock()
		return
	}
	r.lastAttemptWeek = week
	r.mu.Unlock()

	// A restart on Wednesday should still produce this week's review if the
	// Monday run never happened. A successful run, however, is never repeated.
	if latest, err := r.server.store.LatestTaskRun(ctx, tasks.ReportKind); err == nil &&
		latest.Status == "success" && sameISOWeek(latest.StartedAt, now) {
		return
	}

	for attempt := 1; attempt <= 3; attempt++ {
		run, err := r.run(ctx, "scheduler")
		if err == nil && run.Status == "success" {
			log.Printf("weekly report task %s succeeded on attempt %d", run.ID, attempt)
			return
		}
		if err != nil {
			log.Printf("weekly report attempt %d failed: %v", attempt, err)
		} else {
			log.Printf("weekly report attempt %d ended with %s: %s", attempt, run.Status, run.Message)
		}
		if attempt < 3 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Duration(attempt) * 2 * time.Second):
			}
		}
	}
}

// RunReport is the manual entry point used by POST /api/tasks/run.
func (s *Server) RunReport(ctx context.Context, trigger string) (model.TaskRun, error) {
	if s == nil || s.reportScheduler == nil {
		return model.TaskRun{}, errors.New("weekly report scheduler is not configured")
	}
	return s.reportScheduler.run(ctx, trigger)
}

func (r *reportScheduler) run(ctx context.Context, trigger string) (model.TaskRun, error) {
	if r == nil || r.server == nil || r.server.store == nil {
		return model.TaskRun{}, errors.New("weekly report scheduler is not configured")
	}
	if trigger == "" {
		trigger = "manual"
	}
	if !r.mu.TryLock() {
		return model.TaskRun{}, tasks.ErrBusy
	}
	defer r.mu.Unlock()

	start := r.now()
	run := model.TaskRun{
		ID:        tasks.NewID(start),
		Kind:      tasks.ReportKind,
		Trigger:   trigger,
		Status:    "running",
		StartedAt: start.UTC().Format(time.RFC3339),
	}
	if err := r.server.store.CreateTaskRun(ctx, run); err != nil {
		return run, err
	}

	settings, err := r.server.store.GetSettings(ctx)
	if err != nil {
		return r.finish(ctx, run, start, "failed", 0, "读取实例设置失败："+err.Error())
	}
	report := r.server.currentReport(ctx)
	markdown := markdownReport(report)
	html := htmlReport(report)
	archive := model.ReportArchive{
		ID: report.ID, Title: report.Title, Period: report.Period,
		GeneratedAt: report.GeneratedAt, Summary: report.Summary,
		Markdown: markdown, HTML: html,
		DeliveryStatus: "pending", DeliveryMessage: "正在推送",
	}
	if err := r.server.store.SaveReportArchive(ctx, archive); err != nil {
		return r.finish(ctx, run, start, "failed", len(report.Risks), "周报归档失败："+err.Error())
	}

	deliveryStatus, deliveryMessage, deliveryErr := r.deliver(ctx, settings, report, markdown)
	if err := r.server.store.UpdateReportDelivery(ctx, report.ID, deliveryStatus, deliveryMessage); err != nil {
		return r.finish(ctx, run, start, "failed", len(report.Risks), "记录推送结果失败："+err.Error())
	}
	if deliveryErr != nil {
		return r.finish(ctx, run, start, "failed", len(report.Risks),
			fmt.Sprintf("已生成并归档 %s，但推送失败：%s", report.ID, deliveryMessage))
	}
	return r.finish(ctx, run, start, "success", len(report.Risks),
		fmt.Sprintf("已生成并归档 %s；%s。", report.ID, deliveryMessage))
}

// webhookMaxChars keeps a weekly report inside the text limits of Feishu and
// Slack. A large inventory would otherwise produce a payload the chat product
// silently rejects. The archive keeps the full document.
const webhookMaxChars = 3500

func webhookMessage(report model.Report, markdown string) string {
	if len([]rune(markdown)) <= webhookMaxChars {
		return markdown
	}
	runes := []rune(markdown)
	head := string(runes[:webhookMaxChars])
	return fmt.Sprintf("%s\n\n…（内容超过 %d 字已截断，完整周报见 TideMargin 归档 %s）", head, webhookMaxChars, report.ID)
}

func (r *reportScheduler) finish(ctx context.Context, run model.TaskRun, start time.Time,
	status string, risks int, message string) (model.TaskRun, error) {
	finish := r.now()
	run.Status = status
	run.FinishedAt = finish.UTC().Format(time.RFC3339)
	run.DurationMs = finish.Sub(start).Milliseconds()
	run.Resources = risks
	run.Message = message
	if err := r.server.store.FinishTaskRun(context.WithoutCancel(ctx), run); err != nil {
		return run, err
	}
	return run, nil
}

func (r *reportScheduler) deliver(ctx context.Context, settings model.Settings, report model.Report, markdown string) (string, string, error) {
	envName := strings.TrimSpace(settings.ReportWebhookEnv)
	if envName == "" {
		return "not_configured", "未配置 Webhook 环境变量", nil
	}
	raw := strings.TrimSpace(os.Getenv(envName))
	if raw == "" {
		return "not_configured", fmt.Sprintf("环境变量 %s 未设置，周报仅归档", envName), nil
	}
	target, err := url.Parse(raw)
	if err != nil || (target.Scheme != "http" && target.Scheme != "https") || target.Host == "" {
		return "failed", "Webhook URL 必须是 http(s) 地址", errors.New("invalid webhook URL")
	}

	kind := settings.ReportWebhookKind
	message := webhookMessage(report, markdown)
	var payload any
	contentType := "application/json"
	switch kind {
	case "feishu":
		payload = map[string]any{
			"msg_type": "text",
			"content":  map[string]string{"text": message},
		}
	case "slack":
		payload = map[string]any{"text": message}
	case "json":
		payload = map[string]any{
			"id": report.ID, "title": report.Title, "period": report.Period,
			"generatedAt": report.GeneratedAt, "summary": report.Summary,
			"markdown": markdown,
		}
	default:
		return "failed", "不支持的 Webhook 类型：" + kind, errors.New("unsupported webhook kind")
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "failed", "序列化 Webhook 载荷失败", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target.String(), bytes.NewReader(body))
	if err != nil {
		return "failed", "构造 Webhook 请求失败", err
	}
	req.Header.Set("Content-Type", contentType)
	resp, err := r.client.Do(req)
	if err != nil {
		return "failed", "Webhook 请求失败：" + err.Error(), err
	}
	defer resp.Body.Close()
	responseBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "failed", fmt.Sprintf("Webhook 返回 HTTP %d：%s", resp.StatusCode, strings.TrimSpace(string(responseBody))),
			fmt.Errorf("webhook returned HTTP %d", resp.StatusCode)
	}
	// Feishu returns HTTP 200 for application-level errors such as an invalid
	// signing secret, so checking the code is necessary here.
	if kind == "feishu" {
		var result struct {
			Code int    `json:"code"`
			Msg  string `json:"msg"`
		}
		if err := json.Unmarshal(responseBody, &result); err == nil && result.Code != 0 {
			return "failed", fmt.Sprintf("飞书返回错误 %d：%s", result.Code, result.Msg),
				fmt.Errorf("feishu webhook error %d", result.Code)
		}
	}
	return "sent", fmt.Sprintf("已通过 %s Webhook 推送", kind), nil
}

func isoWeekKey(t time.Time) string {
	year, week := t.In(time.Local).ISOWeek()
	return fmt.Sprintf("%d-W%02d", year, week)
}

func sameISOWeek(rfc3339 string, now time.Time) bool {
	started, err := time.Parse(time.RFC3339, rfc3339)
	if err != nil {
		return false
	}
	return isoWeekKey(started) == isoWeekKey(now)
}

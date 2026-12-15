package api

import (
	"context"
	"fmt"
	"html"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/fadewalk/tidemargin/internal/demo"
	"github.com/fadewalk/tidemargin/internal/model"
)

func (s *Server) currentReport(ctx context.Context) model.Report {
	ds := s.provider.Snapshot(ctx)
	if s.store != nil {
		return demo.ReportFor(ds.Resources, s.reviewsFor(ctx, ds))
	}
	return ds.Report
}

func (s *Server) reportMarkdown(w http.ResponseWriter, r *http.Request) {
	report := s.currentReport(r.Context())
	filename := fmt.Sprintf("tidemargin-%s.md", report.ID)
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, markdownReport(report))
}

func (s *Server) reportArchives(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeError(w, http.StatusServiceUnavailable, "report archive requires the SQLite store")
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	rows, err := s.store.ListReportArchives(r.Context(), limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]model.ReportArchiveMeta, 0, len(rows))
	for _, row := range rows {
		out = append(out, model.ReportArchiveMeta{
			ID: row.ID, Title: row.Title, Period: row.Period,
			GeneratedAt: row.GeneratedAt, Summary: row.Summary,
			DeliveryStatus: row.DeliveryStatus, DeliveryMessage: row.DeliveryMessage,
		})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) reportArchive(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeError(w, http.StatusServiceUnavailable, "report archive requires the SQLite store")
		return
	}
	report, err := s.store.GetReportArchive(r.Context(), r.PathValue("id"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (s *Server) reportArchiveMarkdown(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeError(w, http.StatusServiceUnavailable, "report archive requires the SQLite store")
		return
	}
	report, err := s.store.GetReportArchive(r.Context(), r.PathValue("id"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", "tidemargin-"+report.ID+".md"))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, report.Markdown)
}

func (s *Server) reportArchiveHTML(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeError(w, http.StatusServiceUnavailable, "report archive requires the SQLite store")
		return
	}
	report, err := s.store.GetReportArchive(r.Context(), r.PathValue("id"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("inline; filename=%q", "tidemargin-"+report.ID+".html"))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, report.HTML)
}

func (s *Server) reportHTML(w http.ResponseWriter, r *http.Request) {
	report := s.currentReport(r.Context())
	filename := fmt.Sprintf("tidemargin-%s.html", report.ID)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("inline; filename=%q", filename))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, htmlReport(report))
}

func markdownReport(report model.Report) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", report.Title)
	fmt.Fprintf(&b, "> %s\n\n", report.Summary)
	fmt.Fprintf(&b, "- 报告编号：`%s`\n- 周期：%s\n- 生成时间：%s\n\n", report.ID, report.Period, report.GeneratedAt)

	for _, section := range report.Sections {
		fmt.Fprintf(&b, "## %s\n\n", section.Title)
		for _, item := range section.Items {
			fmt.Fprintf(&b, "- %s\n", item)
		}
		b.WriteString("\n")
	}

	b.WriteString("## 高风险资源\n\n")
	if len(report.Risks) == 0 {
		b.WriteString("本周没有资源进入高水位。\n\n")
	} else {
		b.WriteString("| 资源 | 模块 | 水位 | 余量 | 负责人 |\n|---|---|---:|---:|---|\n")
		for _, res := range report.Risks {
			fmt.Fprintf(&b, "| %s | %s | %.1f%% | %s | %s |\n",
				mdCell(res.Name), mdCell(res.Org.Module), res.WaterLevel, mdCell(headroomLabel(res)), mdCell(res.Owner))
		}
		b.WriteString("\n")
	}

	b.WriteString("## 本周决策\n\n")
	if len(report.Decisions) == 0 {
		b.WriteString("本周没有待决策事项。\n")
	} else {
		for _, review := range report.Decisions {
			fmt.Fprintf(&b, "- `%s` **%s**（%s）：%s，影响 %s。\n",
				review.ID, review.Title, review.Status, review.Summary, review.Impact.CostDelta)
		}
	}
	b.WriteString("\n---\n\n由 TideMargin 生成；数字来自当前资源快照与数据源查询，可在资源详情页复核。\n")
	return b.String()
}

func htmlReport(report model.Report) string {
	var b strings.Builder
	b.WriteString(`<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>`)
	b.WriteString(html.EscapeString(report.Title))
	b.WriteString(`</title>
<style>
:root{--bg:#f5f3ed;--panel:#fffdf8;--text:#1c1f26;--muted:#666c77;--line:#dedbd2;--accent:#3157d5;--amber:#a9681a;--red:#b83a3a;--green:#227a5a}
*{box-sizing:border-box} body{margin:0;background:var(--bg);color:var(--text);font:14px/1.65 ui-sans-serif,system-ui,-apple-system,"Segoe UI","PingFang SC","Microsoft YaHei",sans-serif}
main{max-width:900px;margin:40px auto;padding:34px 38px;background:var(--panel);border:1px solid var(--line);border-radius:18px}
.kicker{color:var(--accent);font-size:11px;font-weight:800;letter-spacing:.16em;text-transform:uppercase}
h1{margin:8px 0 6px;font-size:30px;letter-spacing:-.035em;line-height:1.2}
.meta{color:var(--muted);font-size:12px}.summary{margin:18px 0 26px;padding:16px 18px;border-left:3px solid var(--accent);background:#f2f5ff;border-radius:0 10px 10px 0;font-size:15px}
h2{margin:28px 0 10px;font-size:16px;letter-spacing:-.01em} ul{margin:0;padding-left:20px} li{margin:6px 0}
table{width:100%;border-collapse:collapse;margin:8px 0 16px;font-size:12px} th,td{padding:9px 10px;border-bottom:1px solid var(--line);text-align:left;vertical-align:top} th{color:var(--muted);font-size:10px;letter-spacing:.06em;text-transform:uppercase} td.num{font-variant-numeric:tabular-nums;white-space:nowrap}
.muted{color:var(--muted)} .empty{color:var(--muted);padding:10px 0}.risk{color:var(--red);font-weight:700}.badge{display:inline-block;padding:2px 7px;border-radius:999px;background:#eef0f6;color:var(--muted);font-size:10px}
footer{margin-top:28px;padding-top:14px;border-top:1px solid var(--line);color:var(--muted);font-size:11px}
@media print{body{background:#fff}main{margin:0;max-width:none;border:0;border-radius:0;padding:0}@page{margin:16mm}}
</style>
</head>
<body><main>
<div class="kicker">Weekly Capacity Review · `)
	b.WriteString(html.EscapeString(report.ID))
	b.WriteString(`</div>
<h1>`)
	b.WriteString(html.EscapeString(report.Title))
	b.WriteString(`</h1>
<div class="meta">` + html.EscapeString(report.Period) + ` · 生成于 ` + html.EscapeString(report.GeneratedAt) + `</div>
<div class="summary">` + html.EscapeString(report.Summary) + `</div>`)

	for _, section := range report.Sections {
		b.WriteString(`<h2>` + html.EscapeString(section.Title) + `</h2><ul>`)
		for _, item := range section.Items {
			b.WriteString(`<li>` + html.EscapeString(item) + `</li>`)
		}
		b.WriteString(`</ul>`)
	}

	b.WriteString(`<h2>高风险资源</h2>`)
	if len(report.Risks) == 0 {
		b.WriteString(`<div class="empty">本周没有资源进入高水位。</div>`)
	} else {
		b.WriteString(`<table><thead><tr><th>资源</th><th>模块</th><th>水位</th><th>余量</th><th>负责人</th></tr></thead><tbody>`)
		for _, res := range report.Risks {
			fmt.Fprintf(&b, `<tr><td><strong>%s</strong></td><td class="muted">%s</td><td class="num risk">%.1f%%</td><td class="num">%s</td><td class="muted">%s</td></tr>`,
				html.EscapeString(res.Name), html.EscapeString(res.Org.Module), res.WaterLevel, html.EscapeString(headroomLabel(res)), html.EscapeString(res.Owner))
		}
		b.WriteString(`</tbody></table>`)
	}

	b.WriteString(`<h2>本周决策</h2>`)
	if len(report.Decisions) == 0 {
		b.WriteString(`<div class="empty">本周没有待决策事项。</div>`)
	} else {
		b.WriteString(`<ul>`)
		for _, review := range report.Decisions {
			fmt.Fprintf(&b, `<li><span class="badge">%s</span> <strong>%s</strong> <span class="muted">%s</span><br>%s</li>`,
				html.EscapeString(review.Status), html.EscapeString(review.Title), html.EscapeString(review.ID), html.EscapeString(review.Summary))
		}
		b.WriteString(`</ul>`)
	}

	b.WriteString(`<footer>由 TideMargin 生成；数字来自当前资源快照与数据源查询，可在资源详情页复核。生成于 `)
	b.WriteString(html.EscapeString(report.GeneratedAt))
	b.WriteString(`</footer></main></body></html>`)
	return b.String()
}

// headroomLabel keeps the report honest: a capped cap is not a forecast.
func headroomLabel(res model.Resource) string {
	switch res.GrowthTrend {
	case model.TrendFlat:
		return "持平"
	case model.TrendFalling:
		return "回落"
	default:
		if res.HeadroomDays >= 365 {
			return "> 365 天"
		}
		return fmt.Sprintf("%d 天", res.HeadroomDays)
	}
}

func mdCell(value string) string {
	return strings.ReplaceAll(strings.ReplaceAll(value, "|", "\\|"), "\n", " ")
}

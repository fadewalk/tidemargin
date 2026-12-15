import { useCallback, useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { AlertTriangle, Archive, Download, ExternalLink, FileText, Play, Printer, RefreshCw, Send } from "lucide-react";
import { api } from "../api";
import { useAuth } from "../auth";
import type { Report, ReportArchiveMeta } from "../types";
import { CapacityBand } from "../components/CapacityBand";
import { StatusPill } from "../components/StatusPill";
import { Badge, useToast } from "../components/ui";
import { formatHeadroom } from "../format";

function deliveryTone(status: string): "green" | "red" | "amber" | "neutral" {
  if (status === "sent") return "green";
  if (status === "failed") return "red";
  if (status === "pending") return "amber";
  return "neutral";
}

function deliveryLabel(status: string) {
  if (status === "sent") return "已推送";
  if (status === "failed") return "推送失败";
  if (status === "pending") return "推送中";
  return "仅归档";
}

export function Reports() {
  const toast = useToast();
  const { can } = useAuth();
  const [report, setReport] = useState<Report | null>(null);
  const [archives, setArchives] = useState<ReportArchiveMeta[]>([]);
  const [generating, setGenerating] = useState(false);

  const loadArchives = useCallback(async () => {
    try {
      setArchives(await api.reports());
    } catch {
      setArchives([]);
    }
  }, []);

  useEffect(() => {
    api.report().then(setReport).catch(() => setReport(null));
    void loadArchives();
  }, [loadArchives]);

  const generate = async () => {
    setGenerating(true);
    try {
      const run = await api.runTask("report_weekly");
      toast(run.status === "success" ? "周报已生成并归档" : "周报任务结束，请查看任务中心", run.status === "success" ? "success" : "info");
      await loadArchives();
    } catch (err) {
      toast(err instanceof Error ? err.message : String(err), "error");
    } finally {
      setGenerating(false);
    }
  };

  if (!report) return <div className="loading">生成报告…</div>;

  return (
    <div className="report">
      <div className="page-head" style={{ marginBottom: 14 }}>
        <div>
          <div className="eyebrow">Weekly Capacity Review</div>
          <h1 className="page-title">容量报告</h1>
          <p className="page-sub">这不是截图，是一份可以直接发出去的评审文档。</p>
        </div>
        <div className="row">
          {can("resources:manage") && (
            <button className="btn btn-primary" onClick={generate} disabled={generating}>
              {generating ? <RefreshCw size={14} className="spin" /> : <Play size={14} />}
              {generating ? "生成中…" : "生成并归档"}
            </button>
          )}
          <a className="btn btn-ghost" href="/api/report.md" download>
            <Download size={14} /> Markdown
          </a>
          <a className="btn btn-ghost" href="/api/report.html" target="_blank" rel="noreferrer">
            <ExternalLink size={14} /> HTML
          </a>
          <button className="btn" onClick={() => window.print()}>
            <Printer size={14} /> 打印
          </button>
        </div>
      </div>

      <div className="report-cover">
        <div className="report-kicker">{report.id}</div>
        <h2 className="report-title">{report.title}</h2>
        <div className="report-period">
          {report.period} · 生成于 {new Date(report.generatedAt).toLocaleString("zh-CN")}
        </div>
        <div className="report-summary">{report.summary}</div>
      </div>

      {report.incomplete && (
        <div className="notice">
          <AlertTriangle size={15} />
          <div>
            <b>数据覆盖不足</b>
            <span>
              本期仅 {Math.round((report.coverage ?? 0) * 100)}% 的资源有有效水位，结论不可直接用于决策。请先在「数据源接入」修复失联连接，再重新生成报告。
            </span>
          </div>
        </div>
      )}

      {report.sections.map((s) => (
        <section className="report-section" key={s.title}>
          <h3>{s.title}</h3>
          <ul>
            {s.items.map((item, i) => (
              <li key={i}>{item}</li>
            ))}
          </ul>
        </section>
      ))}

      <section className="report-section">
        <h3>高风险资源明细</h3>
        <table className="table">
          <thead>
            <tr>
              <th>资源</th>
              <th>水位</th>
              <th>余量</th>
              <th>负责人</th>
            </tr>
          </thead>
          <tbody>
            {report.risks.map((r) => (
              <tr key={r.id}>
                <td>
                  <Link to={`/resources/${r.id}`}>
                    <div className="cell-main">{r.name}</div>
                    <div className="cell-sub">{r.org.module}</div>
                  </Link>
                </td>
                <td style={{ minWidth: 170 }}>
                  <CapacityBand value={r.waterLevel} level={r.level} threshold={r.threshold} />
                </td>
                <td className="mono" style={{ color: r.headroomDays <= 7 ? "var(--red)" : "var(--amber)" }}>
                  {formatHeadroom(r)}
                </td>
                <td className="muted">{r.owner}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </section>

      <section className="report-section">
        <h3>本周决策</h3>
        <div className="review-list">
          {report.decisions.map((r) => (
            <Link className="review-row" key={r.id} to={`/reviews/${r.id}`}>
              <span className="review-id">{r.id}</span>
              <div>
                <div className="review-title">{r.title}</div>
                <div className="review-sub">{r.impact.costDelta} · {r.impact.leadTime}</div>
              </div>
              <div className="review-impact">{r.reviewer}</div>
              <div className="review-status">
                <StatusPill status={r.status} />
              </div>
            </Link>
          ))}
        </div>
      </section>

      <section className="report-section section-gap">
        <div className="card-head" style={{ padding: 0, marginBottom: 12 }}>
          <div>
            <h3 style={{ margin: 0 }}>历史归档</h3>
            <div className="card-sub">每次定时或手动生成都会保留当周快照；推送失败也仍可下载</div>
          </div>
          <button className="icon-btn" onClick={() => void loadArchives()} title="刷新归档" aria-label="刷新归档">
            <RefreshCw size={14} />
          </button>
        </div>
        {archives.length === 0 ? (
          <div className="archive-empty">
            <Archive size={20} />
            <span>还没有归档。每周一自动生成，或点击右上角“生成并归档”。</span>
          </div>
        ) : (
          <div className="archive-list">
            {archives.map((item) => (
              <div className="archive-row" key={item.id}>
                <div className="archive-icon"><FileText size={17} /></div>
                <div className="archive-main">
                  <div className="archive-title">{item.title}</div>
                  <div className="archive-meta">
                    <span className="mono">{item.id}</span>
                    <span>{item.period}</span>
                    <span>{new Date(item.generatedAt).toLocaleString("zh-CN")}</span>
                  </div>
                </div>
                <Badge tone={deliveryTone(item.deliveryStatus)} subtle={item.deliveryStatus === "not_configured"}>{deliveryLabel(item.deliveryStatus)}</Badge>
                <div className="archive-actions">
                  <a className="btn btn-ghost btn-sm" href={`/api/reports/${encodeURIComponent(item.id)}/markdown`} download>
                    <Download size={13} /> MD
                  </a>
                  <a className="btn btn-ghost btn-sm" href={`/api/reports/${encodeURIComponent(item.id)}/html`} target="_blank" rel="noreferrer">
                    <ExternalLink size={13} /> HTML
                  </a>
                </div>
              </div>
            ))}
          </div>
        )}
        <div className="small muted-2" style={{ marginTop: 12 }}>
          <Send size={12} style={{ verticalAlign: -2, marginRight: 4 }} />
          推送使用实例设置中的 Webhook 环境变量；未配置时只归档，不影响报告生成。
        </div>
      </section>

      <div className="small muted-2 section-gap">
        报告由 CapacityBand 生成。所有数字可追溯到资源详情页的查询与样本；Markdown 适合入库，HTML 适合邮件或打印。
      </div>
    </div>
  );
}

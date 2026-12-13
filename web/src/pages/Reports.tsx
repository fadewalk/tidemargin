import { useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { Download, ExternalLink, Printer } from "lucide-react";
import { api } from "../api";
import type { Report } from "../types";
import { CapacityBand } from "../components/CapacityBand";
import { StatusPill } from "../components/StatusPill";
import { formatDays } from "../format";

export function Reports() {
  const [report, setReport] = useState<Report | null>(null);

  useEffect(() => {
    api.report().then(setReport).catch(() => setReport(null));
  }, []);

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
                  {formatDays(r.headroomDays)}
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

      <div className="small muted-2 section-gap">
        报告由 CapacityBand 生成。所有数字可追溯到资源详情页的查询与样本；Markdown 适合入库，HTML 适合邮件或打印。
      </div>
    </div>
  );
}

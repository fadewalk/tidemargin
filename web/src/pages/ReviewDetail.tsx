import { useEffect, useState } from "react";
import { Link, useParams } from "react-router-dom";
import { ArrowLeft, Check, X } from "lucide-react";
import { api } from "../api";
import type { Review } from "../types";
import { Waterline } from "../components/Waterline";
import { StatusPill } from "../components/StatusPill";
import { actionLabel, formatNumber, qualityLabel } from "../format";

export function ReviewDetail() {
  const { id = "" } = useParams();
  const [rv, setRv] = useState<Review | null>(null);

  useEffect(() => {
    setRv(null);
    api.review(id).then(setRv).catch(() => setRv(null));
  }, [id]);

  if (!rv) return <div className="loading">加载评审…</div>;

  return (
    <>
      <Link className="card-link" to="/reviews" style={{ marginBottom: 10, display: "inline-flex" }}>
        <ArrowLeft size={12} /> 返回评审列表
      </Link>

      <div className="detail-head">
        <div>
          <div className="detail-title">
            <span className="mono muted">{rv.id}</span>
            <h1 style={{ fontSize: 22 }}>{rv.title}</h1>
            <StatusPill status={rv.status} />
            <span className="tag">{actionLabel[rv.action]}</span>
          </div>
          <div className="detail-meta">
            <span>发起人 <b>{rv.owner}</b></span>
            <span>审批人 <b>{rv.reviewer}</b></span>
            <span>创建 <b>{new Date(rv.createdAt).toLocaleString("zh-CN")}</b></span>
            <span>截止 <b>{rv.dueDate}</b></span>
          </div>
        </div>
        <div className="row">
          <button className="btn btn-ghost" disabled title="demo 只读">
            <X size={14} /> 拒绝
          </button>
          <button className="btn btn-primary" disabled title="demo 只读">
            <Check size={14} /> 批准
          </button>
        </div>
      </div>

      <section className="card" style={{ marginBottom: 14 }}>
        <div className="card-head">
          <div>
            <div className="card-title">结论摘要</div>
            <div className="card-sub">审批人先看这一段，再看证据</div>
          </div>
        </div>
        <div className="card-body">
          <p className="summary-text">{rv.summary}</p>
        </div>
      </section>

      <div className="grid grid-4 section-gap" style={{ gridTemplateColumns: "repeat(4, minmax(0,1fr))" }}>
        <div className="stat">
          <div className="stat-label">成本影响</div>
          <div className="stat-value" style={{ fontSize: 16 }}>{rv.impact.costDelta}</div>
        </div>
        <div className="stat">
          <div className="stat-label">风险变化</div>
          <div className="stat-value" style={{ fontSize: 16 }}>{rv.impact.riskDelta}</div>
        </div>
        <div className="stat">
          <div className="stat-label">交付周期</div>
          <div className="stat-value" style={{ fontSize: 16 }}>{rv.impact.leadTime}</div>
        </div>
        <div className="stat">
          <div className="stat-label">证据置信度</div>
          <div className="stat-value" style={{ fontSize: 16 }}>{rv.impact.confidence}</div>
        </div>
      </div>

      <div className="grid grid-main section-gap">
        <section className="card">
          <div className="card-head">
            <div>
              <div className="card-title">关联资源</div>
              <div className="card-sub">评审影响的容量对象</div>
            </div>
          </div>
          <div className="card-body">
            <table className="table">
              <thead>
                <tr>
                  <th>资源</th>
                  <th style={{ minWidth: 170 }}>水位</th>
                  <th>余量</th>
                  <th>负责人</th>
                </tr>
              </thead>
              <tbody>
                {rv.resources.map((r) => (
                  <tr key={r.id} className="clickable">
                    <td>
                      <Link to={`/resources/${r.id}`}>
                        <div className="cell-main">{r.name}</div>
                        <div className="cell-sub">{r.org.module}</div>
                      </Link>
                    </td>
                    <td>
                      <Waterline value={r.waterLevel} level={r.level} threshold={r.threshold} />
                    </td>
                    <td className="mono">{r.level === "unknown" ? "—" : `${r.headroomDays} 天`}</td>
                    <td className="muted">{r.owner}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </section>

        <section className="card">
          <div className="card-head">
            <div>
              <div className="card-title">审批时间线</div>
              <div className="card-sub">谁在什么时候改了什么判断</div>
            </div>
          </div>
          <div className="card-body">
            <div className="timeline">
              {rv.timeline.map((t, i) => (
                <div className="timeline-item" key={i}>
                  <div className="timeline-at">{t.at}</div>
                  <div className="timeline-text">
                    <span className="timeline-actor">{t.actor}</span> · {t.event}
                  </div>
                </div>
              ))}
            </div>
          </div>
        </section>
      </div>

      <section className="card section-gap">
        <div className="card-head">
          <div>
            <div className="card-title">证据附件</div>
            <div className="card-sub">每条证据都能独立复算</div>
          </div>
        </div>
        <div className="card-body">
          <div style={{ display: "grid", gap: 16 }}>
            {rv.evidence.map((e, i) => (
              <div key={i}>
                <div className="row" style={{ marginBottom: 6 }}>
                  <span className="tag">E{String(i + 1).padStart(2, "0")}</span>
                  <span className="small muted">
                    窗口 {e.window} · 步长 {e.step} · 样本 {e.samples}/{e.expected}（
                    {qualityLabel(e.samples / Math.max(1, e.expected) >= 0.95 ? "good" : "partial")}）
                  </span>
                </div>
                <pre className="code" style={{ margin: 0 }}>{e.query || "—"}</pre>
              </div>
            ))}
          </div>
        </div>
      </section>

      <div className="small muted-2 section-gap">
        审批动作在 demo 中只读。真实版本会写入审计日志，并把决定同步到工单/变更系统。
      </div>
    </>
  );
}

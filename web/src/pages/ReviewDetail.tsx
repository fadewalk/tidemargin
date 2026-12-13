import { useCallback, useEffect, useState } from "react";
import { Link, useParams } from "react-router-dom";
import {
  ArrowLeft,
  Check,
  Pencil,
  Play,
  RotateCcw,
  Send,
  Trash2,
  X,
} from "lucide-react";
import { api } from "../api";
import { useAuth } from "../auth";
import type { Resource, Review } from "../types";
import { CapacityBand } from "../components/CapacityBand";
import { StatusPill } from "../components/StatusPill";
import { ReviewForm } from "../components/ReviewForm";
import { ConfirmDialog, Drawer, Spinner, useToast } from "../components/ui";
import { actionLabel, formatNumber, qualityLabel, statusLabel } from "../format";

export function ReviewDetail() {
  const { id = "" } = useParams();
  const toast = useToast();
  const { can } = useAuth();
  const canWrite = can("reviews:write");
  const canApprove = can("reviews:approve");
  const [rv, setRv] = useState<Review | null>(null);
  const [resources, setResources] = useState<Resource[]>([]);
  const [editing, setEditing] = useState(false);
  const [deleting, setDeleting] = useState(false);
  const [deleteBusy, setDeleteBusy] = useState(false);
  const [decision, setDecision] = useState<"approved" | "rejected" | null>(null);
  const [note, setNote] = useState("");
  const [busy, setBusy] = useState(false);

  const load = useCallback(async () => {
    try {
      setRv(await api.review(id));
    } catch {
      setRv(null);
    }
  }, [id]);

  useEffect(() => {
    setRv(null);
    void load();
    api.resources().then(setResources).catch(() => setResources([]));
  }, [load]);

  const transition = async (status: string, message = "") => {
    if (!rv) return;
    setBusy(true);
    try {
      const next = await api.transitionReview(rv.id, status, message);
      setRv(next);
      setDecision(null);
      setNote("");
      toast(`评审已${statusLabel[next.status]}`, "success");
    } catch (err) {
      toast(err instanceof Error ? err.message : String(err), "error");
    } finally {
      setBusy(false);
    }
  };

  const remove = async () => {
    if (!rv) return;
    setDeleteBusy(true);
    try {
      await api.deleteReview(rv.id);
      toast("评审草稿已删除", "success");
      window.location.href = "/reviews";
    } catch (err) {
      toast(err instanceof Error ? err.message : String(err), "error");
    } finally {
      setDeleteBusy(false);
    }
  };

  if (!rv) return <div className="loading">加载评审…</div>;

  const actions = (() => {
    if (rv.status === "draft") {
      return (
        <>
          {canWrite && <button className="btn btn-ghost" onClick={() => setEditing(true)}><Pencil size={14} /> 编辑草稿</button>}
          {canWrite && <button className="btn btn-primary" onClick={() => void transition("pending")} disabled={busy}>{busy ? <Spinner label="提交中" /> : <><Send size={14} /> 提交审批</>}</button>}
        </>
      );
    }
    if (rv.status === "pending") {
      return (
        <>
          {canWrite && <button className="btn btn-ghost" onClick={() => void transition("draft")} disabled={busy}><RotateCcw size={14} /> 撤回草稿</button>}
          {canApprove && <button className="btn btn-ghost decision-reject" onClick={() => setDecision("rejected")} disabled={busy}><X size={14} /> 拒绝</button>}
          {canApprove && <button className="btn btn-primary" onClick={() => setDecision("approved")} disabled={busy}><Check size={14} /> 批准</button>}
        </>
      );
    }
    if (rv.status === "approved") {
      return canWrite ? <button className="btn btn-primary" onClick={() => void transition("executed")} disabled={busy}>{busy ? <Spinner label="更新中" /> : <><Play size={14} /> 标记已执行</>}</button> : null;
    }
    if (rv.status === "rejected") {
      return canWrite ? <button className="btn btn-ghost" onClick={() => void transition("draft")} disabled={busy}><RotateCcw size={14} /> 重新打开</button> : null;
    }
    return null;
  })();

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
        <div className="row review-actions">
          {actions}
          {rv.status === "draft" && canWrite && (
            <button className="icon-btn danger" title="删除草稿" onClick={() => setDeleting(true)}>
              <Trash2 size={14} />
            </button>
          )}
        </div>
      </div>

      {rv.status === "draft" && (
        <div className="review-banner draft">
          <b>草稿阶段</b>
          <span>补充证据和影响评估后提交审批。审批通过前，资源不会被实际变更。</span>
        </div>
      )}
      {rv.status === "pending" && (
        <div className="review-banner pending">
          <b>等待审批</b>
          <span>评审已锁定；管理员批准或拒绝后会写入时间线。需要修改请先撤回草稿。</span>
        </div>
      )}

      <section className="card" style={{ marginBottom: 14 }}>
        <div className="card-head">
          <div>
            <div className="card-title">结论摘要</div>
            <div className="card-sub">审批人先看这一段，再看证据</div>
          </div>
          {rv.updatedAt && <span className="small muted-2">更新于 {new Date(rv.updatedAt).toLocaleString("zh-CN")}</span>}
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
              <div className="card-sub">评审影响的容量对象 · 当前水位</div>
            </div>
            <span className="small muted-2">{rv.resources.length} 个资源</span>
          </div>
          <div className="card-body">
            {rv.resources.length === 0 ? (
              <div className="empty"><div className="empty-title">关联资源已被移除</div><div>评审记录仍然保留，但当前目录中找不到这些资源。</div></div>
            ) : (
              <table className="table">
                <thead>
                  <tr><th>资源</th><th style={{ minWidth: 170 }}>水位</th><th>余量</th><th>负责人</th></tr>
                </thead>
                <tbody>
                  {rv.resources.map((resource) => (
                    <tr key={resource.id} className="clickable">
                      <td>
                        <Link to={`/resources/${resource.id}`}>
                          <div className="cell-main">{resource.name}</div>
                          <div className="cell-sub">{resource.org.module}</div>
                        </Link>
                      </td>
                      <td><CapacityBand value={resource.waterLevel} level={resource.level} threshold={resource.threshold} /></td>
                      <td className="mono">{resource.level === "unknown" ? "—" : `${resource.headroomDays} 天`}</td>
                      <td className="muted">{resource.owner || "—"}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            )}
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
              {rv.timeline.map((item, index) => (
                <div className="timeline-item" key={`${item.at}-${index}`}>
                  <div className="timeline-at">{item.at}</div>
                  <div className="timeline-text">
                    <span className="timeline-actor">{item.actor}</span> · {item.event}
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
            <div className="card-sub">每条证据都能独立复算 · 查询窗口 {rv.evidence[0]?.window ?? "—"}</div>
          </div>
        </div>
        <div className="card-body">
          {rv.evidence.length === 0 ? (
            <div className="empty compact"><div className="empty-title">没有可复算的指标证据</div><div>关联资源来自内置目录，尚未绑定指标查询。</div></div>
          ) : (
            <div style={{ display: "grid", gap: 16 }}>
              {rv.evidence.map((evidence, index) => (
                <div key={`${evidence.query}-${index}`}>
                  <div className="row" style={{ marginBottom: 6 }}>
                    <span className="tag">E{String(index + 1).padStart(2, "0")}</span>
                    <span className="small muted">
                      窗口 {evidence.window} · 步长 {evidence.step} · 样本 {evidence.samples}/{evidence.expected}（
                      {qualityLabel(evidence.samples / Math.max(1, evidence.expected) >= 0.95 ? "good" : "partial")}）
                    </span>
                  </div>
                  <pre className="code" style={{ margin: 0 }}>{evidence.query || "—"}</pre>
                </div>
              ))}
            </div>
          )}
        </div>
      </section>

      <div className="small muted-2 section-gap">
        审批动作会写入审计日志；当前版本不会自动调用扩容 API，执行结果由运维在变更系统中确认。
      </div>

      <ReviewForm
        open={editing}
        review={rv}
        resources={resources}
        onClose={() => setEditing(false)}
        onSaved={load}
      />

      <Drawer
        open={decision !== null}
        onClose={() => setDecision(null)}
        title={decision === "approved" ? "批准评审" : "拒绝评审"}
        subtitle={decision === "approved" ? "批准后进入待执行状态，编辑者可标记执行。" : "拒绝后评审进入已拒绝，可重新打开为草稿。"}
        footer={
          <>
            <button className="btn btn-ghost" onClick={() => setDecision(null)} disabled={busy}>取消</button>
            <button className={`btn ${decision === "approved" ? "btn-primary" : "btn-danger"}`} onClick={() => decision && void transition(decision, note)} disabled={busy}>
              {busy ? <Spinner label="提交中" /> : decision === "approved" ? "确认批准" : "确认拒绝"}
            </button>
          </>
        }
      >
        <div className="form-stack">
          <div className="form-note">
            <Check size={14} />
            <span>审批人：<b>{rv.reviewer}</b>。请确认证据窗口、影响评估和截止日期是否可接受。</span>
          </div>
          <label className="field">
            <span className="field-label">审批意见 {decision === "rejected" ? "（建议填写）" : "（可选）"}</span>
            <textarea className="form-input form-textarea" rows={4} value={note} onChange={(event) => setNote(event.target.value)} placeholder={decision === "approved" ? "同意，按计划执行。" : "请补充增长假设或回滚方案。"} />
          </label>
        </div>
      </Drawer>

      <ConfirmDialog
        open={deleting}
        title="删除评审草稿"
        message="删除后无法恢复。已提交或已批准的评审不能删除，需要保留审批记录。"
        confirmLabel="删除草稿"
        busy={deleteBusy}
        onConfirm={remove}
        onClose={() => setDeleting(false)}
      />
    </>
  );
}

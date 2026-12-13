import { useEffect, useMemo, useState } from "react";
import { Link } from "react-router-dom";
import { Plus } from "lucide-react";
import { api } from "../api";
import { useAuth } from "../auth";
import type { Resource, ReviewStatus, Review } from "../types";
import { StatusPill } from "../components/StatusPill";
import { actionLabel, statusLabel } from "../format";
import { ReviewForm } from "../components/ReviewForm";

type Tab = "all" | ReviewStatus;

const tabs: Array<{ key: Tab; label: string }> = [
  { key: "all", label: "全部" },
  { key: "pending", label: "待审批" },
  { key: "approved", label: "已批准" },
  { key: "rejected", label: "已拒绝" },
  { key: "executed", label: "已执行" },
];

export function Reviews() {
  const { can } = useAuth();
  const [rows, setRows] = useState<Review[]>([]);
  const [resources, setResources] = useState<Resource[]>([]);
  const [tab, setTab] = useState<Tab>("all");
  const [formOpen, setFormOpen] = useState(false);

  const load = () => {
    api.reviews().then(setRows).catch(() => setRows([]));
  };

  useEffect(() => {
    load();
    api.resources().then(setResources).catch(() => setResources([]));
  }, []);

  const counts = useMemo(() => {
    const map: Record<string, number> = { all: rows.length };
    for (const r of rows) map[r.status] = (map[r.status] ?? 0) + 1;
    return map;
  }, [rows]);

  const filtered = tab === "all" ? rows : rows.filter((r) => r.status === tab);

  return (
    <>
      <div className="page-head">
        <div>
          <div className="eyebrow">Capacity Reviews</div>
          <h1 className="page-title">容量评审</h1>
          <p className="page-sub">
            容量变更不是改一个 YAML，而是一次有证据、有影响、有审批的记录。
            每一份评审都可以被追问：为什么现在做、为什么是这个量、做完怎么验证。
          </p>
        </div>
        {can("reviews:write") ? (
          <button className="btn btn-primary" onClick={() => setFormOpen(true)}>
            <Plus size={14} /> 新建评审
          </button>
        ) : (
          <span className="readonly-chip">只读视图</span>
        )}
      </div>

      <div className="chip-row" style={{ marginBottom: 14 }}>
        {tabs.map((t) => (
          <button
            key={t.key}
            className={`chip ${tab === t.key ? "active" : ""}`}
            onClick={() => setTab(t.key)}
          >
            {t.label}
            <span className="mono" style={{ marginLeft: 6, opacity: 0.65 }}>
              {counts[t.key] ?? 0}
            </span>
          </button>
        ))}
      </div>

      <section className="card">
        <div className="card-head">
          <div>
            <div className="card-title">{tab === "all" ? "全部评审" : statusLabel[tab as ReviewStatus]}</div>
            <div className="card-sub">共 {filtered.length} 条 · 按创建时间倒序</div>
          </div>
        </div>
        <div className="card-body">
          <div className="review-list">
            {filtered.map((r) => (
              <Link className="review-row" key={r.id} to={`/reviews/${r.id}`}>
                <span className="review-id">{r.id}</span>
                <div>
                  <div className="review-title">{r.title}</div>
                  <div className="review-sub">
                    {actionLabel[r.action]} · {r.owner} → {r.reviewer} · 截止 {r.dueDate}
                  </div>
                </div>
                <div className="review-impact">
                  <div>{r.impact.costDelta}</div>
                  <div className="muted-2">{r.impact.leadTime} · 置信 {r.impact.confidence}</div>
                </div>
                <div className="review-status">
                  <StatusPill status={r.status} />
                </div>
              </Link>
            ))}
          </div>
          {filtered.length === 0 && (
            <div className="empty">
              <div className="empty-title">这个状态下还没有评审</div>
              <div>切换其他标签看看。</div>
            </div>
          )}
        </div>
      </section>

      <div className="small muted-2 section-gap">
        评审状态：草稿 → 待审批 → 已批准 / 已拒绝 → 已执行。管理员负责审批，编辑者负责发起和执行。
      </div>

      <ReviewForm
        open={formOpen}
        review={null}
        resources={resources}
        onClose={() => setFormOpen(false)}
        onSaved={load}
      />
    </>
  );
}

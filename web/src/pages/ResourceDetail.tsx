import { useEffect, useMemo, useState } from "react";
import { Link, useParams } from "react-router-dom";
import { ArrowLeft, Beaker, ClipboardCopy, GitPullRequest, Pencil } from "lucide-react";
import { api } from "../api";
import { useAuth } from "../auth";
import { useInstance } from "../instance";
import type { Resource, ResourceSpec, Review, SnapshotHistory, WhatIfResponse } from "../types";
import { CapacityBand } from "../components/CapacityBand";
import { LevelPill, QualityText, StatusPill } from "../components/StatusPill";
import { TrendChart } from "../components/TrendChart";
import { ResourceForm } from "../components/ResourceForm";
import {
  actionLabel,
  domainLabel,
  formatHeadroom,
  headroomValue,
  needsDaysUnit,
  trendLabel,
  formatNumber,
  formatWater,
  qualityLabel,
} from "../format";

export function ResourceDetail() {
  const { id = "" } = useParams();
  const { can } = useAuth();
  const canManage = can("resources:manage");
  const { connections } = useInstance();
  const [resource, setResource] = useState<Resource | null>(null);
  const [spec, setSpec] = useState<ResourceSpec | null>(null);
  const [formOpen, setFormOpen] = useState(false);
  const [reviews, setReviews] = useState<Review[]>([]);
  const [history, setHistory] = useState<SnapshotHistory | null>(null);
  const [addCapacity, setAddCapacity] = useState(0);
  const [loadGrowth, setLoadGrowth] = useState(0);
  const [sim, setSim] = useState<WhatIfResponse | null>(null);
  const [simBusy, setSimBusy] = useState(false);

  useEffect(() => {
    setResource(null);
    setSim(null);
    setAddCapacity(0);
    setLoadGrowth(0);
    setHistory(null);
    api.resource(id).then(setResource).catch(() => setResource(null));
    api.resourceSpec(id).then(setSpec).catch(() => setSpec(null));
    api.resourceSnapshots(id).then(setHistory).catch(() => setHistory(null));
    api.reviews().then(setReviews).catch(() => setReviews([]));
  }, [id]);

  const related = useMemo(
    () => reviews.filter((r) => r.resourceIds.includes(id)),
    [reviews, id],
  );

  if (!resource) return <div className="loading">加载资源…</div>;

  const r = resource;
  const maxAdd = Math.max(1, Math.round(r.total * 0.5));

  const runWhatIf = async () => {
    setSimBusy(true);
    try {
      setSim(await api.whatIf(r.id, addCapacity, loadGrowth));
    } finally {
      setSimBusy(false);
    }
  };

  return (
    <>
      <div className="detail-head">
        <div>
          <Link className="card-link" to="/resources" style={{ marginBottom: 10, display: "inline-flex" }}>
            <ArrowLeft size={12} /> 返回资源列表
          </Link>
          <div className="detail-title">
            <h1>{r.name}</h1>
            <LevelPill level={r.level} />
            <span className="tag">{domainLabel(r.domain)}</span>
            {r.tags.map((t) => (
              <span className="tag" key={t}>
                {t}
              </span>
            ))}
          </div>
          <div className="detail-meta">
            <span>
              归属 <b>{r.org.group} / {r.org.project} / {r.org.env}</b>
            </span>
            <span>
              模块 <b>{r.org.module}</b>
            </span>
            <span>
              负责人 <b>{r.owner}</b>
            </span>
            <span>
              数据质量 <b><QualityText quality={r.dataQuality} /></b>
            </span>
          </div>
        </div>
        <div className="page-actions">
          {spec && canManage && (
            <button className="btn btn-ghost" onClick={() => setFormOpen(true)}>
              <Pencil size={14} /> 编辑资源
            </button>
          )}
          <Link className="btn" to="/reviews">
            <GitPullRequest size={14} />
            发起评审
          </Link>
        </div>
      </div>

      <div className="stat-strip">
        <div className="stat">
          <div className="stat-label">总容量</div>
          <div className="stat-value">
            {formatNumber(r.total)}<small>{r.unit}</small>
          </div>
        </div>
        <div className="stat">
          <div className="stat-label">已分配</div>
          <div className="stat-value">
            {formatNumber(r.allocated)}<small>{r.unit}</small>
          </div>
        </div>
        <div className="stat">
          <div className="stat-label">P95 使用</div>
          <div className="stat-value">
            {formatNumber(r.used)}<small>{r.unit}</small>
          </div>
        </div>
        <div className="stat">
          <div className="stat-label">剩余天数</div>
          <div className="stat-value" style={{ color: r.level === "high" ? "var(--red)" : undefined }}>
            {r.level === "unknown" ? "—" : headroomValue(r)}
            {r.level !== "unknown" && needsDaysUnit(r) && <small>天</small>}
          </div>
          {r.growthTrend === "flat" && <div className="stat-hint">近 7 天无明显增长</div>}
          {r.growthTrend === "falling" && <div className="stat-hint">水位回落，暂不预测耗尽</div>}
        </div>
        <div className="stat">
          <div className="stat-label">日均增长</div>
          <div className="stat-value">
            {formatNumber(r.growthPerDay, 2)}<small>{r.unit}/天</small>
          </div>
          <div className="stat-hint">{trendLabel(r.growthTrend)}</div>
        </div>
      </div>

      <section className="card" style={{ marginBottom: 14 }}>
        <div className="card-head">
          <div>
            <div className="card-title">当前水位</div>
            <div className="card-sub">
              阈值 {r.threshold.low}% / {r.threshold.high}% · 安全余量 {Math.round((r.safetyMargin || 0.9) * 100)}% · 目标余量 {r.threshold.targetHeadroomDays} 天
            </div>
          </div>
          <span className="mono small muted">{formatWater(r.waterLevel)}</span>
        </div>
        <div className="card-body">
          <CapacityBand value={r.waterLevel} level={r.level} threshold={r.threshold} size="lg" showValue={false} />
        </div>
      </section>

      <div className="grid grid-main">
        <section className="card">
          <div className="card-head">
            <div>
              <div className="card-title">水位趋势 · 历史 + 14 天预测</div>
              <div className="card-sub">P95 实线；历史点来自每日快照，虚线是按当前增速的外推，不是承诺</div>
            </div>
          </div>
          <div className="card-body">
            {r.series && r.series.length > 0 ? (
              <TrendChart series={r.series} forecast={r.forecast ?? []} threshold={r.threshold} />
            ) : (
              <div className="empty">
                <div className="empty-title">没有有效样本</div>
                <div>该资源最近 4 天未上报，已标记为 stale，不参与水位计算。</div>
              </div>
            )}
          </div>
        </section>

        <div style={{ display: "grid", gap: 14, alignContent: "start" }}>
          <section className="card">
            <div className="card-head">
              <div>
                <div className="card-title">证据链</div>
                <div className="card-sub">每个结论都能回到查询和时间窗</div>
              </div>
              <button
                className="btn btn-ghost"
                title="复制查询"
                onClick={() => navigator.clipboard?.writeText(r.evidence.query)}
              >
                <ClipboardCopy size={13} />
              </button>
            </div>
            <div className="card-body">
              <div className="evidence">
                <div className="evidence-row">
                  <span className="evidence-label">查询</span>
                  <pre className="code" style={{ margin: 0 }}>{r.evidence.query || "—"}</pre>
                </div>
                <div className="evidence-row">
                  <span className="evidence-label">窗口 / 步长</span>
                  <span className="mono">{r.evidence.window} / {r.evidence.step}</span>
                </div>
                <div className="evidence-row">
                  <span className="evidence-label">样本覆盖</span>
                  <span className="mono">
                    {r.evidence.samples} / {r.evidence.expected}（{qualityLabel(r.dataQuality)}）
                  </span>
                </div>
                <div className="evidence-row">
                  <span className="evidence-label">计算时间</span>
                  <span className="mono">{new Date(r.evidence.computedAt).toLocaleString("zh-CN")}</span>
                </div>
              </div>
            </div>
          </section>

          <section className="card">
            <div className="card-head">
              <div>
                <div className="card-title">
                  <Beaker size={13} style={{ verticalAlign: -2, marginRight: 6, color: "var(--violet)" }} />
                  What-if 沙盘
                </div>
                <div className="card-sub">先算清楚，再决定要不要提评审</div>
              </div>
            </div>
            <div className="card-body">
              <div className="whatif">
                <div className="field">
                  <label>
                    <span>新增容量</span>
                    <span className="mono">+{formatNumber(addCapacity)} {r.unit}</span>
                  </label>
                  <input
                    type="range"
                    min={0}
                    max={maxAdd}
                    step={Math.max(1, Math.round(maxAdd / 20))}
                    value={addCapacity}
                    onChange={(e) => setAddCapacity(Number(e.target.value))}
                  />
                </div>
                <div className="field">
                  <label>
                    <span>负载增长</span>
                    <span className="mono">+{loadGrowth}%</span>
                  </label>
                  <input
                    type="range"
                    min={0}
                    max={50}
                    step={1}
                    value={loadGrowth}
                    onChange={(e) => setLoadGrowth(Number(e.target.value))}
                  />
                </div>
                <button className="btn btn-primary" onClick={runWhatIf} disabled={simBusy}>
                  {simBusy ? "计算中…" : "模拟"}
                </button>
                {sim && (
                  <div className="whatif-result">
                    <b>{sim.projectedHeadroomDays} 天</b>
                    {sim.verdict}
                    <div style={{ marginTop: 6, opacity: 0.8 }}>
                      水位 {formatWater(sim.currentWaterLevel)} → {formatWater(sim.projectedWaterLevel)}
                    </div>
                  </div>
                )}
              </div>
            </div>
          </section>
        </div>
      </div>

      <section className="card section-gap">
        <div className="card-head">
          <div>
            <div className="card-title">历史快照</div>
            <div className="card-sub">
              每日一个聚合点 · 保留 {history?.retentionDays ?? 90} 天 · 证据不因数据源抖动而消失
            </div>
          </div>
          <span className="mono small muted">{history?.count ?? 0} 条</span>
        </div>
        <div className="card-body">
          {history && history.points.length > 0 ? (
            <>
              <div style={{ overflowX: "auto" }}>
                <table className="table">
                  <thead>
                    <tr>
                      <th>日期</th>
                      <th>P95 水位</th>
                      <th>峰值</th>
                      <th>判定</th>
                      <th>数据质量</th>
                    </tr>
                  </thead>
                  <tbody>
                    {history.points.slice(-8).reverse().map((p) => (
                      <tr key={p.date}>
                        <td className="mono">
                          {p.date}
                          {history.partialDate === p.date && (
                            <span className="tag tag-partial" style={{ marginLeft: 6 }}>当日未完整</span>
                          )}
                        </td>
                        <td className="mono">{formatWater(p.p95)}</td>
                        <td className="mono muted">{formatWater(p.max)}</td>
                        <td><LevelPill level={p.level} /></td>
                        <td><QualityText quality={p.dataQuality} /></td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
              <div className="small muted-2" style={{ marginTop: 10 }}>
                显示最近 8 条 · {history.firstDate} 至 {history.lastDate}
                {history.partialDate && ` · ${history.partialDate} 仍在累积，不参与增速拟合`}
              </div>
            </>
          ) : (
            <div className="empty">
              <div className="empty-title">还没有历史快照</div>
              <div>资源绑定指标后，采集器会按天写入聚合快照；当前页面仍会显示数据源返回的 30 天序列。</div>
            </div>
          )}
        </div>
      </section>

      <section className="card section-gap">
        <div className="card-head">
          <div>
            <div className="card-title">关联评审</div>
            <div className="card-sub">这个资源的容量变更记录</div>
          </div>
        </div>
        <div className="card-body">
          {related.length === 0 ? (
            <div className="empty" style={{ padding: "18px 0" }}>
              还没有针对该资源的评审。
            </div>
          ) : (
            <div className="review-list">
              {related.map((rv) => (
                <Link className="review-row" key={rv.id} to={`/reviews/${rv.id}`}>
                  <span className="review-id">{rv.id}</span>
                  <div>
                    <div className="review-title">{rv.title}</div>
                    <div className="review-sub">
                      {actionLabel[rv.action]} · 负责人 {rv.owner} · 截止 {rv.dueDate}
                    </div>
                  </div>
                  <div className="review-impact">{rv.impact.costDelta}</div>
                  <div className="review-status">
                    <StatusPill status={rv.status} />
                  </div>
                </Link>
              ))}
            </div>
          )}
        </div>
      </section>

      <div className="small muted-2 section-gap">
        余量按 90% 可用上限计算；低于 7 天会在列表中标红。最后更新：
        {new Date(r.updatedAt).toLocaleString("zh-CN")}。
      </div>

      <ResourceForm
        open={formOpen}
        onClose={() => setFormOpen(false)}
        spec={spec}
        sources={connections}
        onSaved={async () => {
          const [nextResource, nextSpec] = await Promise.all([
            api.resource(id).catch(() => null),
            api.resourceSpec(id).catch(() => null),
          ]);
          if (nextResource) setResource(nextResource);
          if (nextSpec) setSpec(nextSpec);
        }}
      />
    </>
  );
}

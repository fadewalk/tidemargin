import { useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { AlertTriangle, ArrowRight, Cable, FileText, Recycle } from "lucide-react";
import { api } from "../api";
import { useInstance } from "../instance";
import { EmptyState } from "../components/ui";
import type { Overview as OverviewData } from "../types";
import { KpiCard } from "../components/KpiCard";
import { Heatmap } from "../components/Heatmap";
import { CapacityBand } from "../components/CapacityBand";
import { StatusPill } from "../components/StatusPill";
import { domainShort, formatHeadroom, formatNumber } from "../format";

function Meter({ label, used, total, unit }: { label: string; used: number; total: number; unit: string }) {
  const pct = total > 0 ? (used / total) * 100 : 0;
  return (
    <div style={{ marginBottom: 14 }}>
      <div className="row" style={{ justifyContent: "space-between", marginBottom: 6 }}>
        <span className="small muted">{label}</span>
        <span className="mono small">
          {formatNumber(used)} / {formatNumber(total)} {unit}
        </span>
      </div>
      <div className="capacity-band-track" style={{ height: 8 }}>
        <div className="meter-fill" style={{ width: `${Math.min(100, pct)}%` }} />
      </div>
      <div className="small muted-2" style={{ marginTop: 4 }}>
        已用 {pct.toFixed(1)}%
      </div>
    </div>
  );
}

export function Overview() {
  const { health } = useInstance();
  const [data, setData] = useState<OverviewData | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    api.overview().then(setData).catch((e) => setError(String(e)));
  }, []);

  if (error) return <div className="state-message error">加载失败：{error}</div>;
  if (!data) return <div className="loading">正在计算水位…</div>;

  const k = data.kpis;

  return (
    <>
      <div className="page-head">
        <div>
          <div className="eyebrow">Capacity Overview</div>
          <h1 className="page-title">容量总览</h1>
          <p className="page-sub">
            把物理机、虚拟机、K8s、Redis、MySQL、Ceph 放在同一套水位模型里看。
            结论不是“CPU 多少”，而是“还能撑几天、谁负责、下一步做什么”。
          </p>
        </div>
        <Link className="btn btn-primary" to="/reports">
          <FileText size={14} />
          生成本周报告
        </Link>
      </div>

      {health?.status === "degraded" && (
        <div className="notice">
          <AlertTriangle size={15} />
          <div>
            <b>有数据源处于降级状态</b>
            <span>水位只使用成功返回的样本；失败资源保持 unknown，不会用 0 填充。</span>
          </div>
          <Link className="card-link" to="/sources">查看连接 <ArrowRight size={12} /></Link>
        </div>
      )}

      {k.resources === 0 ? (
        <section className="card">
          <EmptyState
            icon={<Cable size={28} />}
            title="容量目录还没有数据"
            description="先接入一个 Prometheus / VictoriaMetrics 数据源，或直接创建资源记录。"
            action={
              <div className="row" style={{ justifyContent: "center" }}>
                <Link className="btn btn-primary" to="/sources">接入数据源</Link>
                <Link className="btn btn-ghost" to="/resources">新增资源</Link>
              </div>
            }
          />
        </section>
      ) : (
      <>
      <div className="grid grid-6">
        <KpiCard label="资源总数" value={String(k.resources)} sub={`${k.domains} 个域 · 统一水位模型`} />
        <KpiCard
          label="高水位"
          value={String(k.atRisk)}
          tone="red"
          sub="按 80% 策略判定"
        />
        <KpiCard
          label="可回收"
          value={String(k.reclaimableCount)}
          tone="green"
          sub="低水位且分配 > 使用"
        />
        <KpiCard
          label="余量 P25"
          value={k.headroomP25 >= 365 ? ">365" : String(k.headroomP25)}
          unit="天"
          tone="amber"
          sub="仅上升趋势，不含持平资源"
        />
        <KpiCard label="待决策" value={String(k.pendingReviews)} tone="violet" sub="评审窗口内" />
        <KpiCard
          label="数据质量"
          value={formatNumber(k.dataQuality)}
          unit="%"
          sub="完整样本占比"
        />
      </div>

      <div className="grid grid-main section-gap">
        <section className="card">
          <div className="card-head">
            <div>
              <div className="card-title">容量水位地图</div>
              <div className="card-sub">一个方块一个资源；颜色是水位，不是健康分</div>
            </div>
            <div className="legend">
              <span className="legend-item"><i className="legend-swatch low" />低</span>
              <span className="legend-item"><i className="legend-swatch normal" />正常</span>
              <span className="legend-item"><i className="legend-swatch high" />高</span>
            </div>
          </div>
          <div className="card-body">
            <Heatmap cells={data.heatmap} />
          </div>
        </section>

        <section className="card">
          <div className="card-head">
            <div>
              <div className="card-title">容量结构</div>
              <div className="card-sub">计算与存储分开算，不合成假指标</div>
            </div>
          </div>
          <div className="card-body">
            <Meter label="计算（K8s + VM）" used={k.cpuUsed} total={k.cpuTotal} unit="vCPU" />
            <Meter
              label="存储（MySQL + Redis + Ceph）"
              used={k.storageUsedTb}
              total={k.storageTotalTb}
              unit="TB"
            />
            <div className="divider" />
            <div className="small muted" style={{ lineHeight: 1.9 }}>
              数据完整度 <b className="mono">{formatNumber(k.dataQuality)}%</b>。
              失联资源不参与水位判定，也不被当成 0。
            </div>
          </div>
        </section>
      </div>

      <div className="grid grid-2 section-gap">
        <section className="card">
          <div className="card-head">
            <div>
              <div className="card-title">
                <AlertTriangle size={13} style={{ verticalAlign: -2, marginRight: 6, color: "var(--red)" }} />
                高风险资源
              </div>
              <div className="card-sub">按剩余天数升序，先处理最薄的余量</div>
            </div>
            <Link className="card-link" to="/resources">
              全部资源 <ArrowRight size={12} />
            </Link>
          </div>
          <div className="card-body" style={{ paddingTop: 8 }}>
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
                {data.topRisks.map((r) => (
                  <tr key={r.id} className="clickable">
                    <td>
                      <Link to={`/resources/${r.id}`}>
                        <div className="cell-main">{r.name}</div>
                        <div className="cell-sub">
                          {domainShort(r.domain)} · {r.org.module}
                        </div>
                      </Link>
                    </td>
                    <td style={{ minWidth: 150 }}>
                      <CapacityBand value={r.waterLevel} level={r.level} threshold={r.threshold} />
                    </td>
                    <td>
                      <span className="mono" style={{ color: r.headroomDays <= 7 ? "var(--red)" : "var(--amber)" }}>
                        {formatHeadroom(r)}
                      </span>
                    </td>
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
              <div className="card-title">
                <Recycle size={13} style={{ verticalAlign: -2, marginRight: 6, color: "var(--green)" }} />
                可回收容量
              </div>
              <div className="card-sub">低水位 + 分配远高于 P95 的资源</div>
            </div>
          </div>
          <div className="card-body" style={{ paddingTop: 8 }}>
            <table className="table">
              <thead>
                <tr>
                  <th>资源</th>
                  <th>分配 / 使用</th>
                  <th>可回收</th>
                </tr>
              </thead>
              <tbody>
                {data.reclaim.map((r) => {
                  const reclaim = Math.max(0, r.allocated - r.used * 1.3);
                  return (
                    <tr key={r.id} className="clickable">
                      <td>
                        <Link to={`/resources/${r.id}`}>
                          <div className="cell-main">{r.name}</div>
                          <div className="cell-sub">{r.org.project}</div>
                        </Link>
                      </td>
                      <td className="mono small">
                        {formatNumber(r.allocated)} / {formatNumber(r.used)} {r.unit}
                      </td>
                      <td>
                        <span className="mono" style={{ color: "var(--green)" }}>
                          {formatNumber(reclaim)} {r.unit}
                        </span>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        </section>
      </div>

      <section className="card section-gap">
        <div className="card-head">
          <div>
            <div className="card-title">待决策评审</div>
            <div className="card-sub">每个评审都带证据、影响和审批人</div>
          </div>
          <Link className="card-link" to="/reviews">
            全部评审 <ArrowRight size={12} />
          </Link>
        </div>
        <div className="card-body">
          <div className="review-list">
            {data.pendingReviews.map((r) => (
              <Link className="review-row" key={r.id} to={`/reviews/${r.id}`}>
                <span className="review-id">{r.id}</span>
                <div>
                  <div className="review-title">{r.title}</div>
                  <div className="review-sub">{r.summary}</div>
                </div>
                <div className="review-impact">
                  <div>{r.impact.costDelta}</div>
                  <div className="muted-2">{r.impact.leadTime}</div>
                </div>
                <div className="review-status">
                  <StatusPill status={r.status} />
                </div>
              </Link>
            ))}
          </div>
        </div>
      </section>

      <div className="small muted-2 section-gap">
        最近一次计算：{data.topRisks[0] ? new Date(data.topRisks[0].updatedAt).toLocaleString("zh-CN") : "—"} ·
        阈值策略 40 / 80 · 安全余量 10%
      </div>
      </>
      )}
    </>
  );
}

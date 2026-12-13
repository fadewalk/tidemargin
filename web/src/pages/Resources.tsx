import { useEffect, useMemo, useState } from "react";
import { useNavigate } from "react-router-dom";
import { Search } from "lucide-react";
import { api } from "../api";
import type { Domain, Level, Resource } from "../types";
import { Waterline } from "../components/Waterline";
import { Sparkline } from "../components/Sparkline";
import { QualityText } from "../components/StatusPill";
import { domainLabel, domainShort, formatDays, formatNumber, levelLabel } from "../format";

const domains: Array<{ key: Domain | "all"; label: string }> = [
  { key: "all", label: "全部" },
  { key: "k8s", label: "K8s" },
  { key: "vm", label: "虚拟机" },
  { key: "redis", label: "Redis" },
  { key: "mysql", label: "MySQL" },
  { key: "ceph", label: "Ceph" },
];

const levels: Array<{ key: Level | "all"; label: string }> = [
  { key: "all", label: "全部水位" },
  { key: "high", label: "高" },
  { key: "normal", label: "正常" },
  { key: "low", label: "低" },
  { key: "unknown", label: "无数据" },
];

export function Resources() {
  const [rows, setRows] = useState<Resource[]>([]);
  const [domain, setDomain] = useState<Domain | "all">("all");
  const [level, setLevel] = useState<Level | "all">("all");
  const [q, setQ] = useState("");
  const navigate = useNavigate();

  useEffect(() => {
    api.resources().then(setRows).catch(() => setRows([]));
  }, []);

  const filtered = useMemo(() => {
    const needle = q.trim().toLowerCase();
    return rows.filter((r) => {
      if (domain !== "all" && r.domain !== domain) return false;
      if (level !== "all" && r.level !== level) return false;
      if (needle) {
        const hay = `${r.name} ${r.org.project} ${r.org.module} ${r.owner} ${r.tags.join(" ")}`.toLowerCase();
        if (!hay.includes(needle)) return false;
      }
      return true;
    });
  }, [rows, domain, level, q]);

  return (
    <>
      <div className="page-head">
        <div>
          <div className="eyebrow">Resources</div>
          <h1 className="page-title">资源水位</h1>
          <p className="page-sub">
            同一张表里比较不同域的资源。水位、余量、负责人和数据质量是四个必看列。
          </p>
        </div>
      </div>

      <div className="toolbar">
        <div className="chip-row">
          {domains.map((d) => (
            <button
              key={d.key}
              className={`chip ${domain === d.key ? "active" : ""}`}
              onClick={() => setDomain(d.key)}
            >
              {d.label}
            </button>
          ))}
        </div>
        <div className="row">
          <div className="chip-row">
            {levels.map((l) => (
              <button
                key={l.key}
                className={`chip ${level === l.key ? "active" : ""}`}
                onClick={() => setLevel(l.key)}
              >
                {l.label}
              </button>
            ))}
          </div>
          <div className="search">
            <Search size={13} />
            <input
              className="input"
              placeholder="搜索资源 / 项目 / 负责人"
              value={q}
              onChange={(e) => setQ(e.target.value)}
            />
          </div>
        </div>
      </div>

      <section className="card">
        <div className="card-body" style={{ paddingTop: 6 }}>
          <table className="table">
            <thead>
              <tr>
                <th>资源</th>
                <th>域</th>
                <th style={{ minWidth: 170 }}>水位</th>
                <th>余量</th>
                <th>30 天趋势</th>
                <th>负责人</th>
                <th>数据质量</th>
              </tr>
            </thead>
            <tbody>
              {filtered.map((r) => (
                <tr key={r.id} className="clickable" onClick={() => navigate(`/resources/${r.id}`)}>
                  <td>
                    <div className="cell-main">{r.name}</div>
                    <div className="cell-sub">
                      {r.org.project} / {r.org.module}
                    </div>
                  </td>
                  <td>
                    <span className="tag">{domainShort[r.domain]}</span>
                  </td>
                  <td>
                    <Waterline value={r.waterLevel} level={r.level} threshold={r.threshold} />
                  </td>
                  <td>
                    <span
                      className="mono"
                      style={{
                        color:
                          r.level === "unknown"
                            ? "var(--muted-2)"
                            : r.headroomDays <= 7
                              ? "var(--red)"
                              : r.headroomDays <= 30
                                ? "var(--amber)"
                                : "var(--muted)",
                      }}
                    >
                      {r.level === "unknown" ? "—" : formatDays(r.headroomDays)}
                    </span>
                  </td>
                  <td>
                    <Sparkline
                      values={r.series.map((p) => p.p95)}
                      color={
                        r.level === "high"
                          ? "var(--red)"
                          : r.level === "low"
                            ? "var(--green)"
                            : "var(--accent)"
                      }
                    />
                  </td>
                  <td className="muted">{r.owner}</td>
                  <td>
                    <QualityText quality={r.dataQuality} />
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          {filtered.length === 0 && (
            <div className="empty">
              <div className="empty-title">没有匹配的资源</div>
              <div>试试清空搜索，或切换到其他域。</div>
            </div>
          )}
        </div>
      </section>

      <div className="small muted-2 section-gap">
        共 {filtered.length} / {rows.length} 个资源。{level !== "all" && `当前筛选：${levelLabel[level]}。`}
        {domain !== "all" && `域：${domainLabel[domain]}。`}
      </div>
    </>
  );
}

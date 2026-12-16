import { useCallback, useEffect, useMemo, useState } from "react";
import { useNavigate } from "react-router-dom";
import { AlertTriangle, Boxes, Link2, Pencil, Plus, Search, Trash2 } from "lucide-react";
import { api } from "../api";
import { useAuth } from "../auth";
import { useInstance } from "../instance";
import type { Domain, Level, Resource, ResourceSpec } from "../types";
import { CapacityBand } from "../components/CapacityBand";
import { Sparkline } from "../components/Sparkline";
import { QualityText } from "../components/StatusPill";
import { ResourceForm } from "../components/ResourceForm";
import { BatchBindDrawer } from "../components/BatchBindDrawer";
import { Badge, ConfirmDialog, EmptyState, IconButton, Skeleton, useToast } from "../components/ui";
import { completeSeries, domainLabel, domainShort, formatHeadroom, formatNumber, levelLabel } from "../format";

const baseDomains: Array<{ key: Domain | "all"; label: string }> = [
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
  const navigate = useNavigate();
  const toast = useToast();
  const { can } = useAuth();
  const canManage = can("resources:manage");
  const { connections, refresh: refreshInstance } = useInstance();
  const [rows, setRows] = useState<Resource[]>([]);
  const [specs, setSpecs] = useState<ResourceSpec[]>([]);
  const [loading, setLoading] = useState(true);
  const [domain, setDomain] = useState<Domain | "all">("all");
  const [level, setLevel] = useState<Level | "all">("all");
  const [q, setQ] = useState("");
  const [formOpen, setFormOpen] = useState(false);
  const [bindOpen, setBindOpen] = useState(false);
  const [editingSpec, setEditingSpec] = useState<ResourceSpec | null>(null);
  const [deleting, setDeleting] = useState<ResourceSpec | null>(null);
  const [deletingBusy, setDeletingBusy] = useState(false);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const [resources, definitions] = await Promise.all([api.resources(), api.resourceSpecs()]);
      setRows(resources);
      setSpecs(definitions);
    } catch (err) {
      toast(err instanceof Error ? err.message : String(err), "error");
    } finally {
      setLoading(false);
    }
  }, [toast]);

  useEffect(() => {
    void load();
  }, [load]);

  const domains = useMemo(() => {
    const known = new Set(baseDomains.map((item) => item.key));
    const extra = Array.from(new Set(rows.map((row) => row.domain)))
      .filter((item) => !known.has(item))
      .map((item) => ({ key: item, label: domainLabel(item) }));
    return [...baseDomains, ...extra];
  }, [rows]);

  const specByID = useMemo(() => new Map(specs.map((spec) => [spec.id, spec])), [specs]);
  const sourceName = useMemo(() => {
    const map = new Map<string, string>();
    for (const source of connections) map.set(source.config.id, source.name);
    return map;
  }, [connections]);

  // Discovered resources keep an origin tag instead of a metrics binding, so
  // the table can say which system they were imported from.
  const originOf = useCallback((resource: Resource) => {
    const tag = resource.tags.find((item) => item.startsWith("origin:"));
    if (!tag) return "";
    const id = tag.slice("origin:".length);
    return sourceName.get(id) ?? id;
  }, [sourceName]);

  const filtered = useMemo(() => {
    const needle = q.trim().toLowerCase();
    return rows.filter((resource) => {
      if (domain !== "all" && resource.domain !== domain) return false;
      if (level !== "all" && resource.level !== level) return false;
      if (needle) {
        const hay = `${resource.name} ${resource.org.project} ${resource.org.module} ${resource.owner} ${resource.tags.join(" ")}`.toLowerCase();
        if (!hay.includes(needle)) return false;
      }
      return true;
    });
  }, [rows, domain, level, q]);

  const openCreate = () => {
    setEditingSpec(null);
    setFormOpen(true);
  };

  const openEdit = (resource: Resource) => {
    const spec = specByID.get(resource.id);
    if (!spec) {
      toast("该资源来自演示数据，没有可编辑的配置", "info");
      return;
    }
    setEditingSpec(spec);
    setFormOpen(true);
  };

  const remove = async () => {
    if (!deleting) return;
    setDeletingBusy(true);
    try {
      await api.deleteResourceSpec(deleting.id);
      await Promise.all([load(), refreshInstance()]);
      toast(`已删除资源「${deleting.name}」`, "success");
      setDeleting(null);
    } catch (err) {
      toast(err instanceof Error ? err.message : String(err), "error");
    } finally {
      setDeletingBusy(false);
    }
  };

  const high = rows.filter((row) => row.level === "high").length;
  const unknown = rows.filter((row) => row.level === "unknown").length;

  return (
    <>
      <div className="page-head">
        <div>
          <div className="eyebrow">Resource Catalog</div>
          <h1 className="page-title">资源水位</h1>
          <p className="page-sub">
            同一张表里比较不同域的资源。水位、余量、负责人和数据质量是四个必看列；
            没有数据的资源不会被当成 0。
          </p>
        </div>
        {canManage ? (
          <div className="page-actions">
            <button className="btn btn-ghost" onClick={() => setBindOpen(true)}>
              <Link2 size={14} /> 批量绑定指标
            </button>
            <button className="btn btn-primary" onClick={openCreate}>
              <Plus size={14} /> 新增资源
            </button>
          </div>
        ) : (
          <span className="readonly-chip">只读视图</span>
        )}
      </div>

      <div className="stat-row stat-row-3">
        <div className="plain-stat"><span>资源总数</span><b>{rows.length}</b><small>{new Set(rows.map((row) => row.domain)).size} 个域</small></div>
        <div className="plain-stat"><span><AlertTriangle size={13} /> 高水位</span><b className="text-red">{high}</b><small>按 80% 策略判定</small></div>
        <div className="plain-stat"><span><Boxes size={13} /> 未接入指标</span><b>{unknown}</b><small>不参与水位计算</small></div>
      </div>

      <div className="toolbar toolbar-stack">
        <div className="chip-row">
          {domains.map((item) => (
            <button key={item.key} className={`chip ${domain === item.key ? "active" : ""}`} onClick={() => setDomain(item.key)}>
              {item.label}
            </button>
          ))}
        </div>
        <div className="toolbar-right">
          <div className="chip-row">
            {levels.map((item) => (
              <button key={item.key} className={`chip ${level === item.key ? "active" : ""}`} onClick={() => setLevel(item.key)}>
                {item.label}
              </button>
            ))}
          </div>
          <div className="search">
            <Search size={14} />
            <input className="input" placeholder="搜索资源 / 项目 / 负责人" value={q} onChange={(event) => setQ(event.target.value)} />
          </div>
        </div>
      </div>

      <section className="card">
        <div className="card-body table-wrap">
          {loading ? (
            <Skeleton lines={7} />
          ) : (
            <table className="table">
              <thead>
                <tr>
                  <th>资源</th>
                  <th>域</th>
                  <th style={{ minWidth: 170 }}>水位</th>
                  <th>余量</th>
                  <th>30 天趋势</th>
                  <th>数据源</th>
                  <th>负责人</th>
                  <th>数据质量</th>
                  <th className="th-actions">操作</th>
                </tr>
              </thead>
              <tbody>
                {filtered.map((resource) => (
                  <tr key={resource.id} className="clickable" onClick={() => navigate(`/resources/${resource.id}`)}>
                    <td>
                      <div className="cell-main">
                        {resource.name}
                        {resource.tags.includes("stale") && <Badge tone="amber" subtle>已下线</Badge>}
                      </div>
                      <div className="cell-sub">{[resource.org.project, resource.org.module].filter(Boolean).join(" / ") || resource.org.group || "未标注"}</div>
                    </td>
                    <td><span className="tag">{domainShort(resource.domain)}</span></td>
                    <td><CapacityBand value={resource.waterLevel} level={resource.level} threshold={resource.threshold} /></td>
                    <td>
                      <span
                        className="mono"
                        style={{
                          color:
                            resource.level === "unknown"
                              ? "var(--muted-2)"
                              : resource.headroomDays <= 7
                                ? "var(--red)"
                                : resource.headroomDays <= 30
                                  ? "var(--amber)"
                                  : "var(--muted)",
                        }}
                      >
                        {resource.level === "unknown" ? "—" : formatHeadroom(resource)}
                      </span>
                    </td>
                    <td>
                      <Sparkline
                        values={completeSeries(resource.series ?? []).map((point) => point.p95)}
                        color={resource.level === "high" ? "var(--red)" : resource.level === "low" ? "var(--green)" : "var(--accent)"}
                      />
                    </td>
                    <td>
                      <Badge tone={resource.sourceKind === "inventory" || resource.sourceKind === "disabled" ? "neutral" : "accent"} subtle>
                        {sourceName.get(resource.sourceId) ?? (resource.sourceKind === "inventory" ? "资源目录" : resource.sourceId || "未绑定")}
                      </Badge>
                      {originOf(resource) && <div className="cell-sub">发现自 {originOf(resource)}</div>}
                    </td>
                    <td className="muted">{resource.owner || "—"}</td>
                    <td><QualityText quality={resource.dataQuality} /></td>
                    <td>
                      {canManage ? (
                        <div className="row-actions" onClick={(event) => event.stopPropagation()}>
                          <IconButton label="编辑资源" onClick={() => openEdit(resource)}>
                            <Pencil size={14} />
                          </IconButton>
                          {specByID.has(resource.id) && (
                            <IconButton label="删除资源" danger onClick={() => setDeleting(specByID.get(resource.id) ?? null)}>
                              <Trash2 size={14} />
                            </IconButton>
                          )}
                        </div>
                      ) : <span className="small muted-2">—</span>}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
          {!loading && filtered.length === 0 && (
            <EmptyState
              icon={<Boxes size={26} />}
              title={rows.length === 0 ? "资源目录还是空的" : "没有匹配的资源"}
              description={rows.length === 0 ? "先接入数据源，或直接创建一条资源记录。" : "试试清空搜索，或切换到其他域。"}
              action={rows.length === 0 && canManage ? <button className="btn btn-primary" onClick={openCreate}><Plus size={14} /> 新增资源</button> : undefined}
              compact
            />
          )}
        </div>
      </section>

      <div className="small muted-2 section-gap">
        共 {filtered.length} / {rows.length} 个资源。
        {level !== "all" && ` 当前筛选：${levelLabel[level]}。`}
        {domain !== "all" && ` 域：${domainLabel(domain)}。`}
      </div>

      <ResourceForm
        open={formOpen}
        onClose={() => setFormOpen(false)}
        spec={editingSpec}
        sources={connections}
        onSaved={async () => {
          await Promise.all([load(), refreshInstance()]);
        }}
      />

      <ConfirmDialog
        open={Boolean(deleting)}
        title="删除资源"
        message={`确认删除「${deleting?.name ?? ""}」？该资源的历史水位和评审引用会保留在报告中，但不再参与新的计算。`}
        confirmLabel="删除"
        busy={deletingBusy}
        onConfirm={remove}
        onClose={() => setDeleting(null)}
      />
      <BatchBindDrawer
        open={bindOpen}
        onClose={() => setBindOpen(false)}
        specs={specs}
        sources={connections}
        onBound={async () => {
          await Promise.all([load(), refreshInstance()]);
        }}
      />
    </>
  );
}

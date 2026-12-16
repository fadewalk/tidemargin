import { useEffect, useMemo, useState } from "react";
import { Link } from "react-router-dom";
import {
  Activity,
  ArrowUpRight,
  CheckCircle2,
  CircleDashed,
  Database,
  FileSpreadsheet,
  FlaskConical,
  Radar,
  LockKeyhole,
  Pencil,
  Plus,
  RefreshCw,
  ShieldCheck,
  Trash2,
  Waypoints,
  XCircle,
} from "lucide-react";
import { api } from "../api";
import { useAuth } from "../auth";
import { useInstance } from "../instance";
import type { ConnectorDescriptor, SourceView } from "../types";
import { ConnectorIcon, capabilityLabel, connectorStatusLabel, kindLabel, statusLabel } from "../components/connector-meta";
import { ConnectionForm } from "../components/ConnectionForm";
import { CSVImportDrawer } from "../components/CSVImportDrawer";
import { DiscoverDrawer } from "../components/DiscoverDrawer";
import {
  Badge,
  ConfirmDialog,
  EmptyState,
  IconButton,
  Segmented,
  StatTile,
  useToast,
} from "../components/ui";

type Tab = "connections" | "catalog";

export function Sources() {
  const toast = useToast();
  const { can } = useAuth();
  const canManage = can("sources:manage");
  const { connections, refresh } = useInstance();
  const [connectors, setConnectors] = useState<ConnectorDescriptor[]>([]);
  const [tab, setTab] = useState<Tab>("connections");
  const [formOpen, setFormOpen] = useState(false);
  const [editing, setEditing] = useState<SourceView | null>(null);
  const [initialKind, setInitialKind] = useState<string | undefined>();
  const [discovering, setDiscovering] = useState<SourceView | null>(null);
  const [csvOpen, setCsvOpen] = useState(false);
  const [deleting, setDeleting] = useState<SourceView | null>(null);
  const [deletingBusy, setDeletingBusy] = useState(false);
  const [testingId, setTestingId] = useState("");
  const [syncingId, setSyncingId] = useState("");
  const [refreshing, setRefreshing] = useState(false);
  const canSync = can("resources:manage");

  useEffect(() => {
    api.connectors().then(setConnectors).catch(() => setConnectors([]));
  }, []);

  const managed = connections.filter((source) => source.managed);
  const healthy = managed.filter((source) => source.status === "ok").length;
  const metrics = managed.filter((source) => source.capabilities.includes("metrics")).length;
  const bound = managed.reduce((sum, source) => sum + source.resources, 0);

  const openCreate = (kind?: string) => {
    setEditing(null);
    setInitialKind(kind);
    setFormOpen(true);
  };

  const openEdit = (source: SourceView) => {
    setEditing(source);
    setInitialKind(source.config.kind);
    setFormOpen(true);
  };

  const testSource = async (source: SourceView) => {
    setTestingId(source.config.id);
    try {
      const report = await api.testStoredConnection(source.config.id);
      toast(report.ok ? `${source.name}：连接正常` : `${source.name}：${report.message}`, report.ok ? "success" : "error");
    } catch (err) {
      toast(err instanceof Error ? err.message : String(err), "error");
    } finally {
      setTestingId("");
    }
  };

  const syncSource = async (source: SourceView) => {
    setSyncingId(source.config.id);
    try {
      const result = await api.syncConnection(source.config.id);
      await refresh();
      toast(
        `${source.name} 同步完成：新建 ${result.created.length} · 更新 ${result.updated.length} · 下线 ${result.markedStale.length} · 跳过 ${result.skipped.length}`,
        "success",
      );
    } catch (err) {
      toast(err instanceof Error ? err.message : String(err), "error");
    } finally {
      setSyncingId("");
    }
  };

  const remove = async () => {
    if (!deleting) return;
    setDeletingBusy(true);
    try {
      await api.deleteConnection(deleting.config.id);
      await refresh();
      toast(`已删除数据源「${deleting.name}」`, "success");
      setDeleting(null);
    } catch (err) {
      toast(err instanceof Error ? err.message : String(err), "error");
    } finally {
      setDeletingBusy(false);
    }
  };

  const refreshAll = async () => {
    setRefreshing(true);
    try {
      await api.reload();
      await refresh();
      toast("连接状态与水位缓存已刷新", "success");
    } catch (err) {
      toast(err instanceof Error ? err.message : String(err), "error");
    } finally {
      setRefreshing(false);
    }
  };

  return (
    <>
      <div className="page-head">
        <div>
          <div className="eyebrow">Connector Registry</div>
          <h1 className="page-title">数据源接入</h1>
          <p className="page-sub">
            指标、资产目录和归属关系可以来自不同系统。连接器只负责把外部事实归一化，
            容量模型、阈值和评审流程保持稳定。
          </p>
        </div>
        <div className="page-actions">
          {canSync && (
            <button className="btn btn-ghost" onClick={() => setCsvOpen(true)}>
              <FileSpreadsheet size={14} /> CSV 导入
            </button>
          )}
          {canManage ? (
            <>
              <button className="btn btn-ghost" onClick={refreshAll} disabled={refreshing}>
                <RefreshCw size={14} className={refreshing ? "spin" : ""} /> 刷新状态
              </button>
              <button className="btn btn-primary" onClick={() => openCreate()}>
                <Plus size={14} /> 接入数据源
              </button>
            </>
          ) : (
            <span className="readonly-chip"><ShieldCheck size={13} /> 只读视图</span>
          )}
        </div>
      </div>

      <div className="stat-row">
        <StatTile label="已接入数据源" value={String(managed.length)} hint="可编辑的连接" icon={<Waypoints size={15} />} />
        <StatTile label="健康连接" value={`${healthy}/${managed.length || 0}`} tone={healthy === managed.length ? "green" : "amber"} hint="最近一次采集状态" icon={<ShieldCheck size={15} />} />
        <StatTile label="指标连接" value={String(metrics)} tone="violet" hint="提供 P95 / Max 序列" icon={<Activity size={15} />} />
        <StatTile label="已绑定资源" value={String(bound)} tone="accent" hint="跨连接器的资源覆盖" icon={<Database size={15} />} />
      </div>

      <div className="toolbar toolbar-split">
        <Segmented
          value={tab}
          onChange={setTab}
          options={[
            { value: "connections", label: "已接入" },
            { value: "catalog", label: "连接器目录" },
          ]}
        />
        <span className="small muted-2">
          {tab === "connections" ? "密钥不落库：数据库只保存环境变量名" : "静态注册表：新增适配器需要编译进二进制"}
        </span>
      </div>

      {tab === "connections" && (
        <>
          {managed.length === 0 ? (
            <div className="card">
              <EmptyState
                icon={<Waypoints size={28} />}
                title="还没有接入数据源"
                description="从一个 Prometheus / VictoriaMetrics 端点开始。资源清单可以稍后从 CMDB 或手工补齐。"
                action={canManage ? <button className="btn btn-primary" onClick={() => openCreate()}><Plus size={14} /> 接入第一个数据源</button> : undefined}
              />
            </div>
          ) : (
            <div className="source-grid">
              {managed.map((source) => (
                <section className={`source-card status-${source.status}`} key={source.config.id}>
                  <div className="source-head">
                    <div className={`source-icon ${source.status}`}>
                      <ConnectorIcon kind={source.config.kind} size={17} />
                    </div>
                    <div className="source-title">
                      <div className="source-name">{source.name}</div>
                      <div className="source-kind">{kindLabel[source.config.kind] ?? source.config.kind} · {source.config.id}</div>
                    </div>
                    <Badge tone={source.status === "ok" ? "green" : source.status === "disabled" ? "neutral" : source.status === "degraded" ? "amber" : "red"}>
                      <span className={`status-dot ${source.status}`} />
                      {statusLabel[source.status] ?? source.status}
                    </Badge>
                  </div>

                  <div className="source-tags">
                    {source.capabilities.map((capability) => (
                      <Badge key={capability} tone="accent" subtle>{capabilityLabel[capability]}</Badge>
                    ))}
                    {source.enabled ? null : <Badge tone="neutral">已停用</Badge>}
                  </div>

                  <div className="source-url"><code>{source.url || "—"}</code></div>

                  <div className="source-meta">
                    <div><span>覆盖资源</span><b className="mono">{source.resources}</b></div>
                    <div><span>最近同步</span><b className="mono">{source.lastSync ? new Date(source.lastSync).toLocaleTimeString("zh-CN") : "—"}</b></div>
                  </div>

                  {source.note && <div className="source-note">{source.note}</div>}

                  <div className="source-actions">
                    {canManage ? (
                      <>
                        <button className="btn btn-ghost btn-sm" onClick={() => testSource(source)} disabled={testingId === source.config.id}>
                          {testingId === source.config.id ? <RefreshCw size={13} className="spin" /> : <FlaskConical size={13} />}
                          测试
                        </button>
                        {source.capabilities.includes("inventory") && (
                          <button className="btn btn-ghost btn-sm" onClick={() => setDiscovering(source)}>
                            <Radar size={13} /> 发现资源
                          </button>
                        )}
                        {source.capabilities.includes("inventory") && canSync && (
                          <button className="btn btn-ghost btn-sm" onClick={() => syncSource(source)} disabled={syncingId === source.config.id}>
                            <RefreshCw size={13} className={syncingId === source.config.id ? "spin" : ""} /> 同步
                          </button>
                        )}
                        <button className="btn btn-ghost btn-sm" onClick={() => openEdit(source)}>
                          <Pencil size={13} /> 编辑
                        </button>
                        <IconButton label="删除数据源" danger onClick={() => setDeleting(source)}>
                          <Trash2 size={14} />
                        </IconButton>
                      </>
                    ) : (
                      <span className="small muted-2">只读</span>
                    )}
                  </div>
                </section>
              ))}
            </div>
          )}

          {connections.filter((source) => !source.managed).length > 0 && (
            <section className="inventory-strip">
              <div className="inventory-icon"><LockKeyhole size={15} /></div>
              <div>
                <b>内置资源目录</b>
                <span>SQLite 中维护的清单、归属与阈值；不发起外部查询，随应用一起备份。</span>
              </div>
              <Link className="card-link" to="/resources">查看资源 <ArrowUpRight size={12} /></Link>
            </section>
          )}
        </>
      )}

      {tab === "catalog" && (
        <div className="catalog-grid">
          {connectors.map((connector) => (
            <section className={`catalog-card ${connector.status}`} key={connector.kind}>
              <div className="catalog-head">
                <div className={`source-icon ${connector.status !== "planned" ? "ok" : connector.status}`}>
                  <ConnectorIcon kind={connector.kind} size={17} />
                </div>
                <div>
                  <div className="source-name">{connector.name}</div>
                  <div className="source-kind">{connector.vendor}</div>
                </div>
                <Badge tone={connector.status === "stable" ? "green" : connector.status === "beta" ? "amber" : "neutral"}>
                  {connectorStatusLabel[connector.status] ?? connector.status}
                </Badge>
              </div>
              <p className="catalog-desc">{connector.description}</p>
              <div className="source-tags">
                {connector.capabilities.map((capability) => (
                  <Badge key={capability} tone="accent" subtle>{capabilityLabel[capability]}</Badge>
                ))}
              </div>
              {connector.scopes.length > 0 && (
                <div className="catalog-scopes">
                  <div className="small muted-2">读取范围</div>
                  {connector.scopes.map((scope) => (
                    <div className="catalog-scope" key={scope.name}>
                      <code>{scope.name}</code>
                      <span>{scope.label}</span>
                      {scope.required && <i className="required">*</i>}
                    </div>
                  ))}
                </div>
              )}
              <div className="catalog-foot">
                <span className="small muted-2">{connector.configFields.length} 个配置字段</span>
                {connector.status !== "planned" && canManage ? (
                  <button className="btn btn-ghost btn-sm" onClick={() => openCreate(connector.kind)}>
                    接入 <ArrowUpRight size={13} />
                  </button>
                ) : connector.status !== "planned" ? (
                  <span className="small muted-2">只读</span>
                ) : (
                  <span className="small muted-2"><CircleDashed size={12} /> 尚未实现</span>
                )}
              </div>
            </section>
          ))}
        </div>
      )}

      <CSVImportDrawer
        open={csvOpen}
        onClose={() => setCsvOpen(false)}
        onImported={async () => {
          await refresh();
        }}
      />

      <DiscoverDrawer
        open={Boolean(discovering)}
        source={discovering}
        onClose={() => setDiscovering(null)}
        onImported={async () => {
          await refresh();
        }}
      />

      <ConnectionForm
        open={formOpen}
        onClose={() => setFormOpen(false)}
        connectors={connectors}
        source={editing}
        initialKind={initialKind}
        onSaved={refresh}
      />

      <ConfirmDialog
        open={Boolean(deleting)}
        title="删除数据源"
        message={`确认删除「${deleting?.name ?? ""}」？绑定到它的资源会保留为库存，但不再查询指标。`}
        confirmLabel="删除"
        busy={deletingBusy}
        onConfirm={remove}
        onClose={() => setDeleting(null)}
      />
    </>
  );
}

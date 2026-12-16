import { useEffect, useMemo, useState } from "react";
import { Link } from "react-router-dom";
import {
  Activity,
  ArrowUpRight,
  CalendarClock,
  CheckCircle2,
  Database,
  HardDrive,
  RefreshCw,
  Save,
  Send,
  Server,
  Settings2,
  ShieldCheck,
  Sparkles,
  Webhook,
} from "lucide-react";
import { api } from "../api";
import { useInstance } from "../instance";
import type { ConnectorDescriptor, Settings as SettingsShape } from "../types";
import { ConnectorIcon, capabilityLabel, connectorStatusLabel } from "../components/connector-meta";
import { Badge, Field, Segmented, Spinner, Switch, useToast } from "../components/ui";

type Tab = "general" | "automation" | "connectors" | "storage";

const defaults: SettingsShape = {
  orgName: "示例集团",
  refreshSeconds: 30,
  defaultTheme: "light",
  retentionDays: 90,
  defaultHeadroomDays: 30,
  snapshotHour: 2,
  reportHour: 8,
  weeklyReportEnabled: true,
  reportWebhookEnv: "TIDEMARGIN_REPORT_WEBHOOK",
  reportWebhookKind: "feishu",
  inventorySyncMinutes: 0,
  taskHistoryLimit: 500,
};

export function Settings() {
  const toast = useToast();
  const { settings, health, connections, loading, refresh } = useInstance();
  const [tab, setTab] = useState<Tab>("general");
  const [form, setForm] = useState<SettingsShape>(settings ?? defaults);
  const [saving, setSaving] = useState(false);
  const [refreshing, setRefreshing] = useState(false);
  const [connectors, setConnectors] = useState<ConnectorDescriptor[]>([]);

  useEffect(() => {
    if (settings) setForm(settings);
  }, [settings]);

  useEffect(() => {
    api.connectors().then(setConnectors).catch(() => setConnectors([]));
  }, []);

  const managed = useMemo(() => connections.filter((source) => source.managed), [connections]);
  const update = <K extends keyof SettingsShape>(key: K, value: SettingsShape[K]) => {
    setForm((current) => ({ ...current, [key]: value }));
  };

  const save = async () => {
    setSaving(true);
    try {
      const saved = await api.saveSettings({
        ...form,
        refreshSeconds: Number(form.refreshSeconds) || 30,
        retentionDays: Number(form.retentionDays) || 90,
        defaultHeadroomDays: Number(form.defaultHeadroomDays) || 30,
        taskHistoryLimit: Number(form.taskHistoryLimit) || 500,
      });
      setForm(saved);
      await refresh();
      toast("实例设置已保存", "success");
    } catch (err) {
      toast(err instanceof Error ? err.message : String(err), "error");
    } finally {
      setSaving(false);
    }
  };

  const reload = async () => {
    setRefreshing(true);
    try {
      await api.reload();
      await refresh();
      toast("已刷新连接与容量缓存", "success");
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
          <div className="eyebrow">Instance Settings</div>
          <h1 className="page-title">实例设置</h1>
          <p className="page-sub">
            把组织名称、刷新节奏和默认策略放在配置里，而不是散落在前端常量中。
            数据源与资源目录各自有独立的管理入口。
          </p>
        </div>
        <div className="page-actions">
          <button className="btn btn-ghost" onClick={reload} disabled={refreshing}>
            <RefreshCw size={14} className={refreshing ? "spin" : ""} /> 刷新缓存
          </button>
          <Link className="btn btn-ghost" to="/sources">数据源接入 <ArrowUpRight size={13} /></Link>
        </div>
      </div>

      <div className="settings-layout">
        <nav className="settings-nav">
          {[
            { key: "general" as Tab, label: "常规", icon: Settings2 },
            { key: "automation" as Tab, label: "任务与报告", icon: CalendarClock },
            { key: "connectors" as Tab, label: "连接器", icon: Sparkles },
            { key: "storage" as Tab, label: "存储", icon: Database },
          ].map((item) => {
            const Icon = item.icon;
            return (
              <button key={item.key} className={tab === item.key ? "active" : ""} onClick={() => setTab(item.key)}>
                <Icon size={15} />
                <span>{item.label}</span>
              </button>
            );
          })}
          <div className="settings-nav-foot">
            <span className={`status-dot ${health?.status === "ok" ? "ok" : "warn"}`} />
            {health?.managed ? "内置 SQLite" : "演示模式"}
          </div>
        </nav>

        <div className="settings-main">
          {tab === "general" && (
            <>
              <section className="card">
                <div className="card-head">
                  <div>
                    <div className="card-title">组织与刷新</div>
                    <div className="card-sub">影响顶部导航、缓存 TTL 和默认图表主题</div>
                  </div>
                  <Badge tone="accent" subtle>实时生效</Badge>
                </div>
                <div className="card-body">
                  <div className="form-grid">
                    <Field label="组织名称" required hint="显示在左上角面包屑">
                      <input className="form-input" value={form.orgName} onChange={(event) => update("orgName", event.target.value)} />
                    </Field>
                    <Field label="刷新间隔" required hint="秒；数据源指标缓存 TTL">
                      <input className="form-input mono" type="number" min={5} max={3600} value={form.refreshSeconds} onChange={(event) => update("refreshSeconds", Number(event.target.value))} />
                    </Field>
                    <Field label="默认主题" hint="首次访问且本地没有偏好时使用">
                      <Segmented
                        value={form.defaultTheme}
                        onChange={(value) => update("defaultTheme", value)}
                        options={[{ value: "light", label: "浅色" }, { value: "dark", label: "深色" }]}
                      />
                    </Field>
                    <Field label="默认目标余量" required hint="天；新资源的初始值">
                      <input className="form-input mono" type="number" min={1} max={365} value={form.defaultHeadroomDays} onChange={(event) => update("defaultHeadroomDays", Number(event.target.value))} />
                    </Field>
                    <Field label="数据保留" required hint="天；为后续历史快照预留">
                      <input className="form-input mono" type="number" min={1} max={3650} value={form.retentionDays} onChange={(event) => update("retentionDays", Number(event.target.value))} />
                    </Field>
                  </div>
                  <div className="form-actions">
                    <button className="btn btn-primary" onClick={save} disabled={saving || loading}>
                      {saving ? <Spinner label="保存中" /> : <><Save size={14} /> 保存设置</>}
                    </button>
                  </div>
                </div>
              </section>

              <section className="settings-note">
                <ShieldCheck size={17} />
                <div>
                  <b>密钥不进入数据库</b>
                  <span>连接器的用户名/密码只保存环境变量名。生产部署时由进程环境注入，前端永远拿不到明文。</span>
                </div>
              </section>
            </>
          )}

          {tab === "automation" && (
            <>
              <section className="card">
                <div className="card-head">
                  <div>
                    <div className="card-title">调度与周报</div>
                    <div className="card-sub">按服务器本地时间运行；保存后下一次调度即生效</div>
                  </div>
                  <Badge tone="accent" subtle>无需重启</Badge>
                </div>
                <div className="card-body">
                  <div className="form-grid">
                    <Field label="每日快照时间" required hint="0–23 点；刷新所有数据源并写入快照">
                      <div className="input-with-suffix">
                        <input className="form-input mono" type="number" min={0} max={23} value={form.snapshotHour} onChange={(event) => update("snapshotHour", Number(event.target.value))} />
                        <span>点</span>
                      </div>
                    </Field>
                    <Field label="周报生成时间" required hint="0–23 点；每周一生成并归档">
                      <div className="input-with-suffix">
                        <input className="form-input mono" type="number" min={0} max={23} value={form.reportHour} onChange={(event) => update("reportHour", Number(event.target.value))} />
                        <span>点</span>
                      </div>
                    </Field>
                    <Field label="Webhook 环境变量" required hint="只保存变量名，URL 由进程环境注入">
                      <input className="form-input mono" value={form.reportWebhookEnv} onChange={(event) => update("reportWebhookEnv", event.target.value.toUpperCase())} placeholder="TIDEMARGIN_REPORT_WEBHOOK" />
                    </Field>
                    <Field label="清单自动同步" required hint="分钟；0 = 关闭，5–1440。按间隔对清单类连接执行全量对账">
                      <div className="input-with-suffix">
                        <input className="form-input mono" type="number" min={0} max={1440} value={form.inventorySyncMinutes} onChange={(event) => update("inventorySyncMinutes", Number(event.target.value))} />
                        <span>分钟</span>
                      </div>
                    </Field>
                    <Field label="任务历史保留条数" required hint="50–5000；每次任务结束后只保留最近 N 条运行记录，保存时立即清理">
                      <div className="input-with-suffix">
                        <input className="form-input mono" type="number" min={50} max={5000} value={form.taskHistoryLimit} onChange={(event) => update("taskHistoryLimit", Number(event.target.value))} />
                        <span>条</span>
                      </div>
                    </Field>
                    <Field label="Webhook 类型" hint="决定推送载荷格式">
                      <Segmented
                        value={form.reportWebhookKind}
                        onChange={(value) => update("reportWebhookKind", value)}
                        options={[
                          { value: "feishu", label: "飞书" },
                          { value: "slack", label: "Slack" },
                          { value: "json", label: "通用 JSON" },
                        ]}
                      />
                    </Field>
                  </div>
                  <Switch
                    checked={form.weeklyReportEnabled}
                    onChange={(value) => update("weeklyReportEnabled", value)}
                    label="启用每周自动生成"
                    hint="关闭后仍可在报告页手动生成并归档；不会影响每日快照。"
                  />
                  <div className="form-actions">
                    <button className="btn btn-primary" onClick={save} disabled={saving || loading}>
                      {saving ? <Spinner label="保存中" /> : <><Save size={14} /> 保存调度设置</>}
                    </button>
                  </div>
                </div>
              </section>

              <section className="settings-note">
                <RefreshCw size={17} />
                <div>
                  <b>清单同步只做增量对账</b>
                  <span>定时同步会按 externalId 对齐全量上游对象：新对象创建、变更更新、上游消失的资源打上「已下线」标记而不删除；对象重新出现时标记自动清除。也可以在数据源卡片上手动点「同步」。</span>
                </div>
              </section>

              <section className="settings-note">
                <Webhook size={17} />
                <div>
                  <b>周报先归档，再推送</b>
                  <span>生成失败会留任务记录；Webhook 失败不会丢失报告，归档仍可下载，任务会标记失败并按 3 次退避重试。环境变量未设置时只归档、不推送。</span>
                </div>
              </section>

              <section className="settings-note">
                <Send size={17} />
                <div>
                  <b>部署时注入</b>
                  <span>例如：TIDEMARGIN_REPORT_WEBHOOK=https://open.feishu.cn/open-apis/bot/v2/hook/…。数据库和前端都不会保存 Webhook 明文。</span>
                </div>
              </section>
            </>
          )}

          {tab === "connectors" && (
            <section className="card">
              <div className="card-head">
                <div>
                  <div className="card-title">连接器注册表</div>
                  <div className="card-sub">静态注册、按能力组合；新增适配器需要实现 Go 接口并重新编译</div>
                </div>
                <Link className="card-link" to="/sources">管理连接 <ArrowUpRight size={12} /></Link>
              </div>
              <div className="card-body table-wrap">
                <table className="table">
                  <thead>
                    <tr><th>连接器</th><th>能力</th><th>状态</th><th>配置字段</th><th>读取范围</th></tr>
                  </thead>
                  <tbody>
                    {connectors.map((connector) => (
                      <tr key={connector.kind}>
                        <td>
                          <div className="row">
                            <span className={`source-icon ${connector.status === "stable" ? "ok" : connector.status}`} style={{ width: 28, height: 28 }}>
                              <ConnectorIcon kind={connector.kind} size={14} />
                            </span>
                            <div>
                              <div className="cell-main">{connector.name}</div>
                              <div className="cell-sub">{connector.vendor}</div>
                            </div>
                          </div>
                        </td>
                        <td>
                          <div className="chip-row">
                            {connector.capabilities.map((capability) => <span className="tag" key={capability}>{capabilityLabel[capability]}</span>)}
                          </div>
                        </td>
                        <td>
                          <Badge tone={connector.status === "stable" ? "green" : connector.status === "beta" ? "amber" : "neutral"}>
                            {connectorStatusLabel[connector.status] ?? connector.status}
                          </Badge>
                        </td>
                        <td className="mono">{connector.configFields.length}</td>
                        <td className="muted small">{connector.scopes.map((scope) => scope.name).join(", ") || "—"}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </section>
          )}

          {tab === "storage" && (
            <>
              <section className="card">
                <div className="card-head">
                  <div>
                    <div className="card-title">开发阶段：内置 SQLite</div>
                    <div className="card-sub">单文件、零外部依赖、备份就是复制文件</div>
                  </div>
                  <Badge tone="green"><CheckCircle2 size={12} /> 已启用</Badge>
                </div>
                <div className="card-body">
                  <div className="storage-grid">
                    <div className="storage-card">
                      <HardDrive size={18} />
                      <b>单二进制 + 单文件</b>
                      <span>适合本地演示、单团队部署和离线环境；不引入额外的数据库运维。</span>
                    </div>
                    <div className="storage-card">
                      <Database size={18} />
                      <b>仓储接口隔离</b>
                      <span>API 只依赖 store 契约；后续增加 PostgreSQL 实现时，前端和容量模型不变。</span>
                    </div>
                    <div className="storage-card">
                      <ShieldCheck size={18} />
                      <b>首次启动导入</b>
                      <span>空库可从 capacity.yaml 导入；之后以数据库为准，不用每次改 YAML。</span>
                    </div>
                  </div>
                </div>
              </section>
              <section className="settings-note">
                <Server size={17} />
                <div>
                  <b>后续：PostgreSQL</b>
                  <span>面向多实例、并发写入和审计留存的部署。当前版本先把 schema、迁移和读写路径收敛在 internal/store，避免 API 层绑定 SQLite。</span>
                </div>
              </section>
            </>
          )}
        </div>

        <aside className="settings-aside">
          <section className="card sticky-card">
            <div className="card-head">
              <div>
                <div className="card-title">实例状态</div>
                <div className="card-sub">来自 /api/health</div>
              </div>
              <Activity size={14} className="muted" />
            </div>
            <div className="card-body status-list">
              <div><span>版本</span><b className="mono">v{health?.version ?? "0.4.0"}</b></div>
              <div><span>模式</span><b className="mono">{health?.mode ?? "—"}</b></div>
              <div><span>存储</span><b className="mono">{health?.storage ?? "—"}</b></div>
              <div><span>数据源</span><b className="mono">{managed.length}</b></div>
              <div><span>健康</span><b className={health?.status === "ok" ? "text-green" : "text-amber"}>{health?.status ?? "—"}</b></div>
            </div>
            <div className="card-body" style={{ paddingTop: 0 }}>
              <button className="btn btn-ghost btn-block" onClick={reload} disabled={refreshing}>
                <RefreshCw size={13} className={refreshing ? "spin" : ""} /> 刷新状态
              </button>
            </div>
          </section>
        </aside>
      </div>
    </>
  );
}

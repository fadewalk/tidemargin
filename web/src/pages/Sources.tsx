import { useEffect, useState } from "react";
import {
  AlertTriangle,
  CheckCircle2,
  Cloud,
  Database,
  FileText,
  HardDrive,
  Plug,
  Server,
  Waypoints,
} from "lucide-react";
import { api } from "../api";
import type { DataSource } from "../types";

const kindLabel: Record<string, string> = {
  prometheus: "指标（Metrics）",
  synthetic: "合成数据（Synthetic）",
  cmdb: "资产与归属（CMDB）",
  cloud: "云监控（Cloud）",
  database: "数据库导出（Exporter）",
  config: "配置文件（capacity.yaml）",
};

const roleLabel: Record<string, string> = {
  metrics: "使用量",
  inventory: "资源目录",
  ownership: "归属与负责人",
};

const adapters = [
  {
    name: "capacity.yaml 资源目录",
    role: "资源清单 + 归属",
    status: "已接入",
    tone: "ok",
    icon: FileText,
    note: "资源、总量、阈值、归属和查询都在 YAML 中声明；不需要改 Go 代码。",
  },
  {
    name: "Prometheus / VictoriaMetrics",
    role: "指标",
    status: "已接入",
    tone: "ok",
    icon: Waypoints,
    note: "统一 /api/v1/query_range，按天聚合 P95/Max；只读。",
  },
  {
    name: "Kubernetes API / kube-state-metrics",
    role: "资源目录 + 指标",
    status: "下一步",
    tone: "next",
    icon: Server,
    note: "发现 namespace/cluster，读取 requests/limits 作为分配量。",
  },
  {
    name: "CMDB（蓝鲸 CMDB / NetBox）",
    role: "归属 + 负责人",
    status: "下一步",
    tone: "next",
    icon: Database,
    note: "把 group/project/env/module/owner 映射到资源，不重复造 CMDB。",
  },
  {
    name: "云监控（CloudWatch / Azure Monitor / GCP）",
    role: "指标",
    status: "规划",
    tone: "plan",
    icon: Cloud,
    note: "面向云资源池；需要处理 API 限流、指标延迟和账单口径。",
  },
  {
    name: "MySQL / Redis / Ceph exporter",
    role: "指标",
    status: "规划",
    tone: "plan",
    icon: HardDrive,
    note: "中间件和存储通常已有 exporter，优先复用而不是自采。",
  },
];

export function Sources() {
  const [sources, setSources] = useState<DataSource[]>([]);
  const [error, setError] = useState("");

  useEffect(() => {
    api
      .sources()
      .then(setSources)
      .catch((e) => setError(String(e)));
  }, []);

  return (
    <>
      <div className="page-head">
        <div>
          <div className="eyebrow">Data Sources</div>
          <h1 className="page-title">数据源</h1>
          <p className="page-sub">
            容量模型不绑定 Prometheus。指标、资源目录、归属关系可以来自不同系统；
            连接器只负责把外部事实归一化成 Resource / Point / Evidence。
          </p>
        </div>
      </div>

      {error && <div className="error">加载失败：{error}</div>}

      <div className="source-grid">
        {sources.map((s) => (
          <section className="card source-card" key={s.id}>
            <div className="source-head">
              <div className={`source-icon ${s.status}`}>
                <Plug size={16} />
              </div>
              <div style={{ minWidth: 0 }}>
                <div className="source-name">{s.name}</div>
                <div className="source-kind">
                  {kindLabel[s.kind] ?? s.kind} · {roleLabel[s.role] ?? s.role}
                </div>
              </div>
              <span className={`source-status ${s.status}`}>
                {s.status === "ok" ? <CheckCircle2 size={12} /> : <AlertTriangle size={12} />}
                {s.status === "ok" ? "正常" : s.status === "degraded" ? "降级" : "异常"}
              </span>
            </div>
            <div className="source-meta">
              <div>
                <span>覆盖资源</span>
                <b className="mono">{s.resources}</b>
              </div>
              <div>
                <span>最近同步</span>
                <b className="mono">
                  {s.lastSync ? new Date(s.lastSync).toLocaleString("zh-CN") : "—"}
                </b>
              </div>
            </div>
            {s.url && <pre className="code source-url">{s.url}</pre>}
            {s.note && <div className="source-note">{s.note}</div>}
          </section>
        ))}
      </div>

      {sources.length === 0 && !error && <div className="loading">正在读取数据源…</div>}

      <section className="card section-gap">
        <div className="card-head">
          <div>
            <div className="card-title">适配器路线</div>
            <div className="card-sub">
              一个资源可以由“指标源 + 资产源 + 归属源”共同描述，不需要把所有东西塞进一个系统。
            </div>
          </div>
        </div>
        <div className="card-body" style={{ paddingTop: 8 }}>
          <table className="table">
            <thead>
              <tr>
                <th>数据源</th>
                <th>提供什么</th>
                <th>状态</th>
                <th>说明</th>
              </tr>
            </thead>
            <tbody>
              {adapters.map((a) => {
                const Icon = a.icon;
                return (
                  <tr key={a.name}>
                    <td>
                      <div className="row">
                        <Icon size={14} className="muted" />
                        <span className="cell-main">{a.name}</span>
                      </div>
                    </td>
                    <td className="muted">{a.role}</td>
                    <td>
                      <span className={`adapter-status ${a.tone}`}>{a.status}</span>
                    </td>
                    <td className="muted">{a.note}</td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      </section>

      <section className="card section-gap">
        <div className="card-head">
          <div>
            <div className="card-title">连接器契约</div>
            <div className="card-sub">
              新增数据源不改变容量模型，也不改变前端；只实现查询、健康检查和证据字段。
            </div>
          </div>
        </div>
        <div className="card-body">
          <pre className="code">{`type Connector interface {
  ID() string
  Kind() string
  Health(ctx) error
  QueryRange(ctx, RangeQuery) (RangeResult, error)
}

type RangeResult struct {
  Points     []Point   // 已按天聚合的 P95 / Max
  Samples    int       // 实际样本数
  Expected   int       // 期望样本数
  ComputedAt time.Time
}`}</pre>
          <div className="source-note" style={{ marginTop: 10 }}>
            指标源只回答“用了多少”；资源总量、分配量和负责人来自资源目录。这样 Prometheus、
            VictoriaMetrics、CloudWatch 或自研监控可以互换，而水位、余量和评审逻辑不变。
          </div>
        </div>
      </section>
    </>
  );
}

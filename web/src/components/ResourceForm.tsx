import { useEffect, useMemo, useState } from "react";
import { Activity, Database, Tag } from "lucide-react";
import { api } from "../api";
import { useInstance } from "../instance";
import type { Domain, ResourceSpec, SourceView } from "../types";
import { Drawer, Field, Spinner, Switch, useToast } from "./ui";

interface Props {
  open: boolean;
  onClose: () => void;
  spec?: ResourceSpec | null;
  sources: SourceView[];
  onSaved: () => Promise<void> | void;
}

interface FormState {
  id: string;
  name: string;
  domain: Domain;
  domainText: string;
  type: string;
  group: string;
  project: string;
  env: string;
  module: string;
  owner: string;
  total: string;
  allocated: string;
  unit: string;
  tags: string;
  thresholdLow: string;
  thresholdHigh: string;
  targetHeadroomDays: string;
  safetyMargin: string;
  sourceId: string;
  query: string;
  window: string;
  step: string;
}

const blank: FormState = {
  id: "",
  name: "",
  domain: "k8s",
  domainText: "",
  type: "namespace",
  group: "示例集团",
  project: "",
  env: "prod",
  module: "",
  owner: "",
  total: "100",
  allocated: "0",
  unit: "vCPU",
  tags: "",
  thresholdLow: "40",
  thresholdHigh: "80",
  targetHeadroomDays: "30",
  safetyMargin: "90",
  sourceId: "",
  query: "",
  window: "30d",
  step: "1h",
};

const domains: Array<{ value: Domain; label: string; type: string; unit: string }> = [
  { value: "k8s", label: "Kubernetes", type: "namespace", unit: "vCPU" },
  { value: "vm", label: "虚拟机", type: "virtual-machine", unit: "vCPU" },
  { value: "redis", label: "Redis", type: "instance", unit: "GB" },
  { value: "mysql", label: "MySQL", type: "cluster", unit: "GB" },
  { value: "ceph", label: "Ceph", type: "pool", unit: "TB" },
  { value: "gpu", label: "GPU 池", type: "pool", unit: "卡" },
  { value: "mq", label: "消息队列", type: "cluster", unit: "connections" },
  { value: "object", label: "对象存储", type: "bucket-pool", unit: "TB" },
  { value: "custom", label: "其他 / 自定义", type: "resource", unit: "unit" },
];

function slug(value: string): string {
  return value
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "")
    .slice(0, 48);
}

function fromSpec(spec: ResourceSpec): FormState {
  const known = domains.some((domain) => domain.value === spec.domain);
  return {
    id: spec.id,
    name: spec.name,
    domain: known ? spec.domain : "custom",
    domainText: known ? "" : spec.domain,
    type: spec.type,
    group: spec.org.group,
    project: spec.org.project,
    env: spec.org.env,
    module: spec.org.module,
    owner: spec.owner,
    total: String(spec.total),
    allocated: String(spec.allocated),
    unit: spec.unit,
    tags: spec.tags.join(", "),
    thresholdLow: String(spec.threshold.low),
    thresholdHigh: String(spec.threshold.high),
    targetHeadroomDays: String(spec.threshold.targetHeadroomDays),
    safetyMargin: String(Math.round(spec.safetyMargin * 100)),
    sourceId: spec.sourceId ?? "",
    query: spec.query ?? "",
    window: spec.window || "30d",
    step: spec.step || "1h",
  };
}

export function ResourceForm({ open, onClose, spec, sources, onSaved }: Props) {
  const toast = useToast();
  const { settings } = useInstance();
  const [form, setForm] = useState<FormState>(blank);
  const [idTouched, setIdTouched] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");

  const metricSources = useMemo(
    () => sources.filter((source) => source.managed && source.capabilities.includes("metrics")),
    [sources],
  );

  useEffect(() => {
    if (!open) return;
    setError("");
    setIdTouched(Boolean(spec));
    const next = spec ? fromSpec(spec) : {
      ...blank,
      group: settings?.orgName ?? blank.group,
      targetHeadroomDays: String(settings?.defaultHeadroomDays ?? 30),
    };
    setForm(next);
    // settings are read when the drawer opens; editing an open form must not be reset.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, spec]);

  const update = <K extends keyof FormState>(key: K, value: FormState[K]) => {
    setForm((current) => ({ ...current, [key]: value }));
  };

  const changeDomain = (domain: Domain) => {
    const meta = domains.find((item) => item.value === domain);
    setForm((current) => ({
      ...current,
      domain,
      domainText: domain === "custom" ? current.domainText : "",
      type: meta?.type ?? current.type,
      unit: meta?.unit ?? current.unit,
    }));
  };

  const save = async () => {
    setError("");
    const total = Number(form.total);
    const allocated = Number(form.allocated);
    const low = Number(form.thresholdLow);
    const high = Number(form.thresholdHigh);
    const safety = Number(form.safetyMargin) / 100;
    if (!form.name.trim()) return setError("请填写资源名称");
    if (!form.id.trim()) return setError("请填写资源 ID");
    if (!/^[a-z0-9][a-z0-9-]{1,62}$/.test(form.id.trim())) return setError("资源 ID 只能使用小写字母、数字和连字符");
    if (form.domain === "custom" && !form.domainText.trim()) return setError("请填写自定义资源域");
    if (!Number.isFinite(total) || total <= 0) return setError("总量必须大于 0");
    if (!Number.isFinite(allocated) || allocated < 0) return setError("已分配量不能为负数");
    if (!Number.isFinite(low) || !Number.isFinite(high) || low >= high) return setError("阈值需要满足 low < high");
    if (!Number.isFinite(safety) || safety <= 0 || safety > 1) return setError("安全余量需要在 1%-100% 之间");
    if (form.sourceId && !form.query.trim()) return setError("绑定指标源时必须填写查询");

    const payload: ResourceSpec = {
      id: form.id.trim(),
      name: form.name.trim(),
      domain: form.domain === "custom" ? form.domainText.trim() : form.domain,
      type: form.type.trim() || "resource",
      org: {
        group: form.group.trim(),
        project: form.project.trim(),
        env: form.env.trim(),
        module: form.module.trim() || form.name.trim(),
      },
      owner: form.owner.trim(),
      total,
      allocated,
      unit: form.unit.trim() || "unit",
      tags: form.tags.split(",").map((tag) => tag.trim()).filter(Boolean),
      threshold: {
        low,
        high,
        targetHeadroomDays: Number(form.targetHeadroomDays) || 30,
      },
      safetyMargin: safety,
      sourceId: form.sourceId,
      query: form.sourceId ? form.query.trim() : "",
      window: form.window.trim() || "30d",
      step: form.step.trim() || "1h",
    };

    setSaving(true);
    try {
      if (spec) {
        await api.updateResourceSpec(spec.id, payload);
        toast("资源已更新", "success");
      } else {
        await api.createResourceSpec(payload);
        toast("资源已创建", "success");
      }
      await onSaved();
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setSaving(false);
    }
  };

  const bindingPreview = form.sourceId
    ? `${metricSources.find((source) => source.config.id === form.sourceId)?.name ?? form.sourceId} · ${form.query || "未填写查询"}`
    : "仅库存，不查询指标";

  return (
    <Drawer
      open={open}
      onClose={onClose}
      title={spec ? "编辑资源" : "新增资源"}
      subtitle="资源是容量模型的主语：总量、分配、归属和策略在这里定义，指标只是它的证据。"
      wide
      footer={
        <>
          <span className="footer-note">{bindingPreview}</span>
          <span className="spacer" />
          <button className="btn btn-ghost" onClick={onClose} disabled={saving}>取消</button>
          <button className="btn btn-primary" onClick={save} disabled={saving}>
            {saving && <Spinner />}
            {spec ? "保存修改" : "创建资源"}
          </button>
        </>
      }
    >
      <div className="form-section">
        <div className="section-label"><Database size={13} /> 识别</div>
        <div className="form-grid">
          <Field label="资源名称" required>
            <input
              className="form-input"
              value={form.name}
              placeholder="payments-api"
              onChange={(event) => {
                const name = event.target.value;
                setForm((current) => ({ ...current, name, id: idTouched ? current.id : slug(name) }));
              }}
            />
          </Field>
          <Field label="资源 ID" required hint="创建后不可修改">
            <input
              className="form-input mono"
              value={form.id}
              disabled={Boolean(spec)}
              onChange={(event) => {
                setIdTouched(true);
                update("id", event.target.value.toLowerCase());
              }}
            />
          </Field>
          <Field label="资源域" required>
            <select className="form-input" value={form.domain} onChange={(event) => changeDomain(event.target.value as Domain)}>
              {domains.map((domain) => <option value={domain.value} key={domain.value}>{domain.label}</option>)}
            </select>
          </Field>
          {form.domain === "custom" && (
            <Field label="自定义域标识" required hint="写入 domain 字段，例如 gpu / mq / object-store">
              <input
                className="form-input mono"
                value={form.domainText}
                placeholder="gpu-pool"
                onChange={(event) => update("domainText", event.target.value.toLowerCase())}
              />
            </Field>
          )}
          <Field label="类型" required hint="例如 namespace / virtual-machine / cluster / pool">
            <input className="form-input" value={form.type} onChange={(event) => update("type", event.target.value)} />
          </Field>
        </div>
      </div>

      <div className="form-section">
        <div className="section-label"><Activity size={13} /> 容量口径</div>
        <div className="form-grid form-grid-3">
          <Field label="总容量" required>
            <input className="form-input mono" type="number" min={0} value={form.total} onChange={(event) => update("total", event.target.value)} />
          </Field>
          <Field label="已分配" required hint="给团队/租户的配额">
            <input className="form-input mono" type="number" min={0} value={form.allocated} onChange={(event) => update("allocated", event.target.value)} />
          </Field>
          <Field label="单位" required>
            <input className="form-input" value={form.unit} onChange={(event) => update("unit", event.target.value)} placeholder="vCPU / GB / TB" />
          </Field>
          <Field label="低水位阈值" hint="%">
            <input className="form-input mono" type="number" value={form.thresholdLow} onChange={(event) => update("thresholdLow", event.target.value)} />
          </Field>
          <Field label="高水位阈值" hint="%">
            <input className="form-input mono" type="number" value={form.thresholdHigh} onChange={(event) => update("thresholdHigh", event.target.value)} />
          </Field>
          <Field label="安全余量" hint="可用上限，默认 90%">
            <input className="form-input mono" type="number" min={1} max={100} value={form.safetyMargin} onChange={(event) => update("safetyMargin", event.target.value)} />
          </Field>
          <Field label="目标余量" hint="天">
            <input className="form-input mono" type="number" value={form.targetHeadroomDays} onChange={(event) => update("targetHeadroomDays", event.target.value)} />
          </Field>
        </div>
      </div>

      <div className="form-section">
        <div className="section-label"><Tag size={13} /> 归属</div>
        <div className="form-grid form-grid-3">
          <Field label="集团 / 业务线">
            <input className="form-input" value={form.group} onChange={(event) => update("group", event.target.value)} />
          </Field>
          <Field label="项目">
            <input className="form-input" value={form.project} placeholder="支付平台" onChange={(event) => update("project", event.target.value)} />
          </Field>
          <Field label="环境">
            <input className="form-input" value={form.env} placeholder="prod" onChange={(event) => update("env", event.target.value)} />
          </Field>
          <Field label="模块">
            <input className="form-input" value={form.module} placeholder="payments-api" onChange={(event) => update("module", event.target.value)} />
          </Field>
          <Field label="负责人">
            <input className="form-input" value={form.owner} placeholder="platform-team" onChange={(event) => update("owner", event.target.value)} />
          </Field>
          <Field label="标签" hint="逗号分隔">
            <input className="form-input" value={form.tags} placeholder="core, pci" onChange={(event) => update("tags", event.target.value)} />
          </Field>
        </div>
      </div>

      <div className="form-section">
        <div className="section-label"><Activity size={13} /> 指标绑定（可选）</div>
        <div className="form-grid">
          <Field label="指标数据源" hint="不选则只做资源目录">
            <select className="form-input" value={form.sourceId} onChange={(event) => update("sourceId", event.target.value)}>
              <option value="">不绑定，仅库存</option>
              {metricSources.map((source) => (
                <option value={source.config.id} key={source.config.id}>
                  {source.name}{source.enabled ? "" : "（已停用）"}
                </option>
              ))}
            </select>
          </Field>
          <Field label="窗口 / 步长" hint="例如 30d / 1h">
            <div className="inline-fields">
              <input className="form-input mono" value={form.window} onChange={(event) => update("window", event.target.value)} />
              <input className="form-input mono" value={form.step} onChange={(event) => update("step", event.target.value)} />
            </div>
          </Field>
          <Field label="查询表达式" className="field-span-2" hint="必须聚合为单序列，并返回 0–100 的百分比；聚合放在 PromQL 里，不在代码里猜。">
            <textarea
              className="form-input form-textarea mono"
              rows={3}
              value={form.query}
              placeholder='sum(rate(container_cpu_usage_seconds_total{namespace="payments-api"}[5m])) / sum(kube_pod_container_resource_requests{namespace="payments-api",resource="cpu"}) * 100'
              onChange={(event) => update("query", event.target.value)}
            />
          </Field>
        </div>
        <div className="inline-note">
          容量结论来自“总量 + P95 使用 + 增长率 + 安全余量”。指标源只提供使用量，不负责解释容量。
        </div>
      </div>

      {error && <div className="form-error">{error}</div>}
    </Drawer>
  );
}

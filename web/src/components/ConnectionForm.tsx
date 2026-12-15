import { Fragment, useEffect, useMemo, useState } from "react";
import { CheckCircle2, FlaskConical, Link2, XCircle } from "lucide-react";
import { api } from "../api";
import type { ConnectorDescriptor, HealthReport, SourceConfig, SourceView } from "../types";
import { ConnectorIcon, capabilityLabel, connectorStatusLabel } from "./connector-meta";
import { Drawer, Field, Spinner, Switch, useToast } from "./ui";

interface Props {
  open: boolean;
  onClose: () => void;
  connectors: ConnectorDescriptor[];
  source?: SourceView | null;
  initialKind?: string;
  onSaved: () => Promise<void> | void;
}

interface FormState {
  id: string;
  name: string;
  kind: string;
  enabled: boolean;
  values: Record<string, string>;
}

function slug(value: string): string {
  return value
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "")
    .slice(0, 48);
}

function emptyState(kind: string, descriptor?: ConnectorDescriptor): FormState {
  const values: Record<string, string> = {};
  for (const field of descriptor?.configFields ?? []) {
    values[field.key] = field.default ?? "";
  }
  return { id: "", name: "", kind, enabled: true, values };
}

export function ConnectionForm({ open, onClose, connectors, source, initialKind, onSaved }: Props) {
  const toast = useToast();
  const [form, setForm] = useState<FormState>(emptyState(""));
  const [saving, setSaving] = useState(false);
  const [testing, setTesting] = useState(false);
  const [report, setReport] = useState<HealthReport | null>(null);
  const [error, setError] = useState("");

  const available = useMemo(() => connectors.filter((item) => item.status !== "planned"), [connectors]);
  const descriptor = useMemo(
    () => connectors.find((item) => item.kind === form.kind),
    [connectors, form.kind],
  );

  useEffect(() => {
    if (!open) return;
    setReport(null);
    setError("");
    if (source) {
      const config = source.config;
      const kind = config.kind || initialKind || available[0]?.kind || "";
      const descriptorForSource = connectors.find((item) => item.kind === kind);
      const values: Record<string, string> = {};
      for (const field of descriptorForSource?.configFields ?? []) {
        values[field.key] = config.options?.[field.key] ?? String((config as unknown as Record<string, unknown>)[field.key] ?? field.default ?? "");
      }
      setForm({
        id: config.id,
        name: config.name,
        kind,
        enabled: config.enabled,
        values,
      });
      return;
    }
    const kind = initialKind && available.some((item) => item.kind === initialKind)
      ? initialKind
      : available[0]?.kind ?? "";
    setForm(emptyState(kind, connectors.find((item) => item.kind === kind)));
  }, [open, source, initialKind, connectors, available]);

  // Switching kind should reset only the connector-specific values, not the
  // operator-entered name or id.
  const chooseKind = (kind: string) => {
    const next = connectors.find((item) => item.kind === kind);
    if (!next || next.status === "planned") return;
    setForm((current) => ({ ...current, kind, values: emptyState(kind, next).values }));
    setReport(null);
    setError("");
  };

  const buildConfig = (): SourceConfig => ({
    id: form.id.trim(),
    name: form.name.trim() || form.id.trim(),
    kind: form.kind,
    url: form.values.url?.trim() ?? "",
    usernameEnv: form.values.usernameEnv?.trim() ?? "",
    passwordEnv: form.values.passwordEnv?.trim() ?? "",
    timeout: form.values.timeout?.trim() || "12s",
    options: { ...form.values },
    enabled: form.enabled,
  });

  const validate = (): string => {
    if (!form.name.trim()) return "请填写连接名称";
    if (!form.id.trim()) return "请填写连接 ID";
    if (!/^[a-z0-9][a-z0-9-]{1,62}$/.test(form.id.trim())) {
      return "连接 ID 只能使用小写字母、数字和连字符，长度 2-63";
    }
    for (const field of descriptor?.configFields ?? []) {
      if (field.required && !form.values[field.key]?.trim()) {
        return `请填写${field.label}`;
      }
    }
    return "";
  };

  const runTest = async () => {
    const message = validate();
    if (message) {
      setError(message);
      return;
    }
    setTesting(true);
    setError("");
    try {
      const result = await api.testConnection(buildConfig());
      setReport(result);
      toast(result.ok ? "连接正常" : "连接失败，请查看检查项", result.ok ? "success" : "error");
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setTesting(false);
    }
  };

  const save = async () => {
    const message = validate();
    if (message) {
      setError(message);
      return;
    }
    setSaving(true);
    setError("");
    try {
      if (source) {
        await api.updateConnection(source.config.id, buildConfig());
        toast("数据源已更新", "success");
      } else {
        await api.createConnection(buildConfig());
        toast("数据源已接入，开始采集", "success");
      }
      await onSaved();
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setSaving(false);
    }
  };

  return (
    <Drawer
      open={open}
      onClose={onClose}
      title={source ? "编辑数据源" : "接入数据源"}
      subtitle="连接器只负责把外部事实归一化；资源总量、归属和阈值仍在资源目录中维护。"
      wide
      footer={
        <>
          <button className="btn btn-ghost" onClick={runTest} disabled={testing || saving || !descriptor || descriptor.status === "planned"}>
            {testing ? <Spinner label="测试中" /> : <><FlaskConical size={14} /> 测试连接</>}
          </button>
          <span className="spacer" />
          <button className="btn btn-ghost" onClick={onClose} disabled={saving}>取消</button>
          <button className="btn btn-primary" onClick={save} disabled={saving || !descriptor || descriptor.status === "planned"}>
            {saving && <Spinner />}
            {source ? "保存修改" : "接入"}
          </button>
        </>
      }
    >
      {!source && (
        <>
          <div className="section-label">选择连接器</div>
          <div className="connector-picker">
            {available.map((item) => (
              <button
                type="button"
                key={item.kind}
                className={`connector-option ${form.kind === item.kind ? "active" : ""}`}
                onClick={() => chooseKind(item.kind)}
              >
                <span className="connector-option-icon"><ConnectorIcon kind={item.kind} /></span>
                <span>
                  <b>{item.name}</b>
                  <small>{item.capabilities.map((capability) => capabilityLabel[capability]).join(" · ")}</small>
                </span>
                {form.kind === item.kind && <CheckCircle2 size={15} className="connector-check" />}
              </button>
            ))}
          </div>
        </>
      )}

      {descriptor && (
        <div className="connector-summary">
          <div className="connector-summary-main">
            <span className="connector-option-icon"><ConnectorIcon kind={descriptor.kind} size={18} /></span>
            <div>
              <b>{descriptor.name}</b>
              <div className="muted small">{descriptor.vendor} · {descriptor.description}</div>
            </div>
          </div>
          <div className="connector-summary-tags">
            {descriptor.capabilities.map((capability) => <span className="tag" key={capability}>{capabilityLabel[capability]}</span>)}
            <span className="tag">{connectorStatusLabel[descriptor.status] ?? descriptor.status}</span>
          </div>
        </div>
      )}

      <div className="form-section">
        <div className="section-label">基本信息</div>
        <div className="form-grid">
          <Field label="连接名称" required hint="显示在数据源卡片与资源详情中">
            <input
              className="form-input"
              value={form.name}
              placeholder="生产 Prometheus"
              onChange={(event) => {
                const name = event.target.value;
                setForm((current) => ({
                  ...current,
                  name,
                  id: current.id || (source ? current.id : slug(name)),
                }));
              }}
            />
          </Field>
          <Field label="连接 ID" required hint="写入数据库的主键，创建后不可修改">
            <input
              className="form-input mono"
              value={form.id}
              placeholder="prod-prometheus"
              disabled={Boolean(source)}
              onChange={(event) => setForm((current) => ({ ...current, id: event.target.value.toLowerCase() }))}
            />
          </Field>
        </div>
        <Switch
          checked={form.enabled}
          onChange={(enabled) => setForm((current) => ({ ...current, enabled }))}
          label="启用连接"
          hint="停用后不会发起查询，已绑定的资源会保留在目录中。"
        />
      </div>

      {descriptor && (
        <div className="form-section">
          <div className="section-label">连接参数</div>
          <div className="form-grid">
            {descriptor.configFields.map((field, index) => (
              <Fragment key={field.key}>
                {field.group && field.group !== descriptor.configFields[index - 1]?.group && (
                  <div className="form-subhead field-span-2">{field.group}</div>
                )}
                <Field
                  label={field.label}
                  required={field.required}
                  hint={field.help}
                  className={field.key === "url" ? "field-span-2" : ""}
                >
                {field.type === "select" ? (
                  <select
                    className="form-input"
                    value={form.values[field.key] ?? ""}
                    onChange={(event) => setForm((current) => ({
                      ...current,
                      values: { ...current.values, [field.key]: event.target.value },
                    }))}
                  >
                    <option value="">请选择</option>
                    {field.options?.map((option) => (
                      <option value={option.value} key={option.value}>{option.label}</option>
                    ))}
                  </select>
                ) : field.type === "toggle" ? (
                  <Switch
                    checked={form.values[field.key] === "true"}
                    onChange={(checked) => setForm((current) => ({
                      ...current,
                      values: { ...current.values, [field.key]: String(checked) },
                    }))}
                    label={field.label}
                  />
                ) : (
                  <input
                    className={`form-input ${field.type === "password" ? "mono" : ""}`}
                    type="text"
                    value={form.values[field.key] ?? ""}
                    placeholder={field.placeholder}
                    onChange={(event) => setForm((current) => ({
                      ...current,
                      values: { ...current.values, [field.key]: event.target.value },
                    }))}
                  />
                  )}
                </Field>
              </Fragment>
            ))}
          </div>
          <div className="inline-note">
            <Link2 size={13} />
            密钥只以环境变量名的形式保存，数据库和前端都不会接触明文。
          </div>
        </div>
      )}

      {descriptor && descriptor.scopes.length > 0 && (
        <div className="form-section">
          <div className="section-label">需要的只读范围</div>
          <div className="scope-list">
            {descriptor.scopes.map((scope) => (
              <div className="scope-item" key={scope.name}>
                <code>{scope.name}</code>
                <div>
                  <b>{scope.label}{scope.required && <i className="required">*</i>}</b>
                  <span>{scope.description}</span>
                </div>
              </div>
            ))}
          </div>
        </div>
      )}

      {report && (
        <div className={`test-report ${report.ok ? "ok" : "error"}`}>
          <div className="test-report-head">
            {report.ok ? <CheckCircle2 size={16} /> : <XCircle size={16} />}
            <b>{report.message}</b>
          </div>
          {report.checks.map((check) => (
            <div className="test-check" key={check.name}>
              <span className={`status-dot ${check.status === "ok" ? "ok" : "error"}`} />
              <span>{check.name}</span>
              <span className="muted">{check.message}</span>
            </div>
          ))}
        </div>
      )}

      {error && <div className="form-error">{error}</div>}
    </Drawer>
  );
}

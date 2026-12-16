import { useEffect, useMemo, useRef, useState } from "react";
import { AlertTriangle, Check, Link2, Search } from "lucide-react";
import { api } from "../api";
import type { BatchBindResponse, ResourceSpec, SourceView } from "../types";
import { Badge, Drawer, Field, Spinner, useToast } from "./ui";

interface Props {
  open: boolean;
  onClose: () => void;
  specs: ResourceSpec[];
  sources: SourceView[];
  onBound: () => Promise<void> | void;
}

type Scope = "unbound" | "imported" | "all";

const scopeOptions: Array<{ value: Scope; label: string; hint: string }> = [
  { value: "unbound", label: "未绑定指标", hint: "还没有指标源或查询语句的资源" },
  { value: "imported", label: "清单导入且未绑定", hint: "带 origin 标签、尚未绑定指标的清单对象" },
  { value: "all", label: "全部资源", hint: "包括已绑定指标的资源，写入会覆盖原绑定" },
];

const placeholders: Array<{ token: string; label: string }> = [
  { token: "{{name}}", label: "资源名称" },
  { token: "{{id}}", label: "本地 ID" },
  { token: "{{nativeId}}", label: "上游 ID" },
  { token: "{{externalId}}", label: "外部身份" },
  { token: "{{group}}", label: "业务组" },
  { token: "{{project}}", label: "项目" },
  { token: "{{env}}", label: "环境" },
  { token: "{{module}}", label: "模块" },
  { token: "{{owner}}", label: "负责人" },
];

const placeholderRE = /\{\{\s*([A-Za-z][A-Za-z0-9]*)\s*\}\}/g;
const allowedPlaceholders = new Set(placeholders.map((item) => item.token.slice(2, -2).toLowerCase()));

function nativeId(spec: ResourceSpec): string {
  if (!spec.externalId) return spec.id;
  const idx = spec.externalId.lastIndexOf(":");
  return idx >= 0 && idx + 1 < spec.externalId.length ? spec.externalId.slice(idx + 1) : spec.externalId;
}

function placeholderValue(name: string, spec: ResourceSpec): string | null {
  switch (name.toLowerCase()) {
    case "id":
      return spec.id;
    case "name":
      return spec.name;
    case "externalid":
      return spec.externalId ?? "";
    case "nativeid":
      return nativeId(spec);
    case "owner":
      return spec.owner ?? "";
    case "group":
      return spec.org?.group ?? "";
    case "project":
      return spec.org?.project ?? "";
    case "env":
      return spec.org?.env ?? "";
    case "module":
      return spec.org?.module ?? "";
    default:
      return null;
  }
}

function renderTemplate(template: string, spec: ResourceSpec): string {
  return template.replace(placeholderRE, (token, raw: string) => {
    const value = placeholderValue(raw, spec);
    return value === null ? token : value;
  });
}

function templateError(template: string): string {
  const trimmed = template.trim();
  if (!trimmed) return "";
  const matches = Array.from(trimmed.matchAll(placeholderRE));
  if (matches.length === 0) return "查询模板至少包含一个占位符，例如 {{name}}";
  for (const match of matches) {
    if (!allowedPlaceholders.has(match[1].toLowerCase())) {
      return `未知占位符 {{${match[1]}}}，请从下方占位符中选择`;
    }
  }
  return "";
}

function isUnbound(spec: ResourceSpec): boolean {
  return !spec.sourceId || !(spec.query ?? "").trim();
}

function scopeMatch(spec: ResourceSpec, scope: Scope): boolean {
  if (scope === "all") return true;
  if (scope === "imported") return isUnbound(spec) && (spec.tags ?? []).some((tag) => tag.startsWith("origin:"));
  return isUnbound(spec);
}

export function BatchBindDrawer({ open, onClose, specs, sources, onBound }: Props) {
  const toast = useToast();
  const [sourceId, setSourceId] = useState("");
  const [template, setTemplate] = useState("");
  const [windowValue, setWindowValue] = useState("30d");
  const [stepValue, setStepValue] = useState("1h");
  const [scope, setScope] = useState<Scope>("unbound");
  const [picked, setPicked] = useState<Set<string>>(new Set());
  const [keyword, setKeyword] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [result, setResult] = useState<BatchBindResponse | null>(null);
  const textareaRef = useRef<HTMLTextAreaElement | null>(null);

  const metricSources = useMemo(
    () => sources.filter((source) => source.managed && source.enabled && source.capabilities.includes("metrics")),
    [sources],
  );
  const scoped = useMemo(() => specs.filter((spec) => scopeMatch(spec, scope)), [specs, scope]);
  const visible = useMemo(() => {
    const needle = keyword.trim().toLowerCase();
    if (!needle) return scoped;
    return scoped.filter((spec) =>
      `${spec.name} ${spec.id} ${spec.externalId ?? ""} ${spec.org?.group ?? ""} ${spec.org?.project ?? ""} ${spec.owner ?? ""}`
        .toLowerCase()
        .includes(needle),
    );
  }, [scoped, keyword]);
  const previewRows = useMemo(() => {
    const rows: ResourceSpec[] = [];
    for (const spec of scoped) {
      if (picked.has(spec.id)) rows.push(spec);
      if (rows.length >= 5) break;
    }
    return rows;
  }, [scoped, picked]);
  const error = templateError(template);
  const unboundCount = useMemo(() => specs.filter(isUnbound).length, [specs]);
  const importedUnbound = useMemo(() => specs.filter((spec) => scopeMatch(spec, "imported")).length, [specs]);

  useEffect(() => {
    if (!open) return;
    setResult(null);
    setKeyword("");
    setSourceId((current) => (metricSources.some((source) => source.config.id === current) ? current : metricSources[0]?.config.id ?? ""));
    const initialScope: Scope = unboundCount > 0 ? "unbound" : "all";
    setScope(initialScope);
    setPicked(new Set(specs.filter((spec) => scopeMatch(spec, initialScope)).map((spec) => spec.id)));
    // Only seed when the drawer opens; editing inside must not reset selections.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open]);

  const changeScope = (next: Scope) => {
    setScope(next);
    setResult(null);
    setPicked(new Set(specs.filter((spec) => scopeMatch(spec, next)).map((spec) => spec.id)));
  };

  const toggle = (id: string) => {
    setResult(null);
    setPicked((current) => {
      const next = new Set(current);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  };

  const pickVisible = (select: boolean) => {
    setResult(null);
    setPicked((current) => {
      const next = new Set(current);
      for (const spec of visible) {
        if (select) next.add(spec.id);
        else next.delete(spec.id);
      }
      return next;
    });
  };

  const insertPlaceholder = (token: string) => {
    const el = textareaRef.current;
    const start = el?.selectionStart ?? template.length;
    const end = el?.selectionEnd ?? template.length;
    const next = template.slice(0, start) + token + template.slice(end);
    setTemplate(next);
    setResult(null);
    requestAnimationFrame(() => {
      if (!el) return;
      el.focus();
      const caret = start + token.length;
      el.setSelectionRange(caret, caret);
    });
  };

  const submit = async () => {
    if (submitting) return;
    if (!sourceId) {
      toast("请先选择指标数据源", "error");
      return;
    }
    if (!template.trim()) {
      toast("请填写查询模板", "error");
      return;
    }
    if (error) {
      toast(error, "error");
      return;
    }
    if (picked.size === 0) {
      toast("请至少选择一个资源", "error");
      return;
    }
    setSubmitting(true);
    try {
      const response = await api.batchBindResourceSpecs({
        ids: Array.from(picked),
        sourceId,
        query: template.trim(),
        window: windowValue.trim() || "30d",
        step: stepValue.trim() || "1h",
      });
      setResult(response);
      await onBound();
      if (response.skipped.length === 0) {
        toast(`已绑定 ${response.updated} 个资源的指标`, "success");
        onClose();
      } else {
        toast(`已绑定 ${response.updated} 个资源，跳过 ${response.skipped.length} 个`, "info");
      }
    } catch (err) {
      toast(err instanceof Error ? err.message : String(err), "error");
    } finally {
      setSubmitting(false);
    }
  };

  const footer = (
    <div className="drawer-footer-row">
      <span className="drawer-footer-hint">
        将绑定 <b className="mono">{picked.size}</b> 个资源
        {error ? <span className="text-red"> · {error}</span> : null}
      </span>
      <div className="drawer-footer-actions">
        <button className="btn btn-ghost" onClick={onClose}>取消</button>
        <button className="btn btn-primary" onClick={submit} disabled={submitting || picked.size === 0 || Boolean(error) || !template.trim() || !sourceId}>
          {submitting ? <Spinner label="绑定中" /> : <><Link2 size={14} /> 绑定 {picked.size} 个资源</>}
        </button>
      </div>
    </div>
  );

  return (
    <Drawer
      open={open}
      onClose={onClose}
      title="批量绑定指标"
      subtitle="用一份查询模板为清单资源生成指标查询；只改绑定，不动容量上限、归属与身份"
      footer={footer}
      wide
    >
      <div className="discover-note">
        <Link2 size={15} />
        <span>
          导入 CSV 或 CMDB 后，资源只有目录和归属，没有水位。选择指标源，再用带占位符的查询模板一次生成每条资源的查询语句。
        </span>
      </div>

      {metricSources.length === 0 ? (
        <div className="discover-empty">
          <p>还没有可用的指标数据源。</p>
          <span>请先在「数据源接入」添加 Prometheus / VictoriaMetrics 等指标连接。</span>
        </div>
      ) : (
        <>
          <div className="form-grid form-grid-3">
            <Field label="指标数据源" required hint="只列出已启用且提供指标能力的连接">
              <select className="form-input" value={sourceId} onChange={(event) => { setSourceId(event.target.value); setResult(null); }}>
                {metricSources.map((source) => (
                  <option key={source.config.id} value={source.config.id}>{source.name}</option>
                ))}
              </select>
            </Field>
            <Field label="统计窗口" hint="默认 30d">
              <input className="form-input mono" value={windowValue} onChange={(event) => setWindowValue(event.target.value)} placeholder="30d" />
            </Field>
            <Field label="步长" hint="默认 1h">
              <input className="form-input mono" value={stepValue} onChange={(event) => setStepValue(event.target.value)} placeholder="1h" />
            </Field>
          </div>

          <div className="csv-section-title">查询模板</div>
          <Field label="" hint="模板中的占位符会按每个资源替换；至少包含一个占位符" error={error || undefined}>
            <textarea
              ref={textareaRef}
              className="form-input mono bind-template"
              value={template}
              onChange={(event) => { setTemplate(event.target.value); setResult(null); }}
              placeholder='例如：cpu_ratio{instance="{{name}}"}'
              rows={3}
            />
          </Field>
          <div className="bind-chips">
            {placeholders.map((item) => (
              <button key={item.token} type="button" className="bind-chip" onClick={() => insertPlaceholder(item.token)} title={item.label}>
                <span className="mono">{item.token}</span>
                <em>{item.label}</em>
              </button>
            ))}
          </div>

          <div className="csv-section-title">选择资源</div>
          <div className="chip-row">
            {scopeOptions.map((option) => {
              const count = option.value === "unbound" ? unboundCount : option.value === "imported" ? importedUnbound : specs.length;
              return (
                <button key={option.value} type="button" className={`chip ${scope === option.value ? "active" : ""}`} onClick={() => changeScope(option.value)} title={option.hint}>
                  {option.label} · {count}
                </button>
              );
            })}
          </div>
          <div className="bind-pick-bar">
            <div className="search">
              <Search size={14} />
              <input className="input" placeholder="按资源名 / ID / 项目筛选" value={keyword} onChange={(event) => setKeyword(event.target.value)} />
            </div>
            <span className="bind-pick-count">已选 <b className="mono">{picked.size}</b> / {scoped.length}</span>
            <button type="button" className="btn btn-ghost btn-sm" onClick={() => pickVisible(true)} disabled={visible.length === 0}>全选当前</button>
            <button type="button" className="btn btn-ghost btn-sm" onClick={() => pickVisible(false)} disabled={visible.length === 0}>清空当前</button>
          </div>
          {visible.length === 0 ? (
            <div className="discover-empty">
              <p>{specs.length === 0 ? "内部资源目录为空。" : "这个范围内没有匹配的资源。"}</p>
              <span>{specs.length === 0 ? "演示模式下的合成资源没有可编辑配置；接入存储后可在这里批量绑定。" : "换一个范围或调整筛选关键词。"}</span>
            </div>
          ) : (
            <div className="bind-pick-list">
              {visible.slice(0, 200).map((spec) => {
                const checked = picked.has(spec.id);
                const bound = !isUnbound(spec);
                return (
                  <label key={spec.id} className={`bind-pick-row ${checked ? "checked" : ""}`}>
                    <input type="checkbox" checked={checked} onChange={() => toggle(spec.id)} />
                    <span className="bind-pick-main">
                      <b>{spec.name}</b>
                      <small className="mono">{spec.id}</small>
                    </span>
                    <span className="bind-pick-meta">
                      {spec.org?.group || spec.org?.project || "未标注"}
                      {bound ? <Badge tone="accent" subtle>已绑定</Badge> : <Badge tone="neutral" subtle>未绑定</Badge>}
                    </span>
                  </label>
                );
              })}
              {visible.length > 200 && <div className="bind-pick-more">仅展示前 200 条，请用筛选缩小范围（全选当前仍会选中全部 {visible.length} 条）。</div>}
            </div>
          )}

          {template.trim() && !error && previewRows.length > 0 && (
            <>
              <div className="csv-section-title">渲染预览 <span className="csv-analyzing">前 {previewRows.length} 条</span></div>
              <div className="bind-preview-wrap">
                <table className="table">
                  <thead>
                    <tr>
                      <th>资源</th>
                      <th>生成的查询</th>
                    </tr>
                  </thead>
                  <tbody>
                    {previewRows.map((spec) => (
                      <tr key={spec.id}>
                        <td>
                          <div className="cell-main">{spec.name}</div>
                          <div className="cell-sub mono">{spec.id}</div>
                        </td>
                        <td className="mono bind-query">{renderTemplate(template.trim(), spec)}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </>
          )}

          {result && result.skipped.length > 0 && (
            <div className="csv-skipped">
              <b>已绑定 {result.updated} 个，跳过 {result.skipped.length} 个</b>
              <ul>
                {result.skipped.map((item) => (
                  <li key={item.id}>{item.name ? `${item.name}（${item.id}）` : item.id}：{item.reason}</li>
                ))}
              </ul>
            </div>
          )}

          <div className="discover-hint">
            {scope === "all" ? (
              <>
                <AlertTriangle size={14} />
                <span>「全部资源」会覆盖已绑定资源的指标源与查询语句，容量上限和归属字段不受影响。</span>
              </>
            ) : (
              <>
                <Check size={14} />
                <span>只写入指标源、查询语句、窗口与步长；外部身份（externalId）、容量与归属保持不变，重新同步清单不会丢绑定。</span>
              </>
            )}
          </div>
        </>
      )}
    </Drawer>
  );
}

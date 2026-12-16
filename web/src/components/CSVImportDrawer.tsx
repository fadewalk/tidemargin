import { useEffect, useMemo, useRef, useState } from "react";
import { AlertTriangle, ArrowLeft, CheckCheck, FileSpreadsheet, RefreshCw, Upload } from "lucide-react";
import { api } from "../api";
import type { CsvMapping, CsvPreviewResponse, ResourceSpec } from "../types";
import { Badge, Drawer, Field, Spinner, useToast } from "./ui";

interface Props {
  open: boolean;
  onClose: () => void;
  onImported: () => Promise<void> | void;
}

const emptyMapping: CsvMapping = {
  id: "",
  name: "",
  domain: "",
  type: "",
  total: "",
  allocated: "",
  unit: "",
  group: "",
  project: "",
  env: "",
  module: "",
  owner: "",
  tags: "",
};

const mappingFields: { key: keyof CsvMapping; label: string; hint?: string; required?: boolean }[] = [
  { key: "id", label: "稳定 ID", required: true, hint: "对账依据；同一对象每次导出保持不变" },
  { key: "name", label: "名称", hint: "留空时回退为稳定 ID" },
  { key: "domain", label: "资源域", hint: "留空默认 vm" },
  { key: "type", label: "资源类型", hint: "留空默认 host" },
  { key: "total", label: "总容量", hint: "留空表示只同步归属，不算水位" },
  { key: "allocated", label: "已分配", hint: "仅展示，不等于已使用" },
  { key: "unit", label: "单位", hint: "留空默认 vCPU" },
  { key: "group", label: "业务组" },
  { key: "project", label: "项目" },
  { key: "env", label: "环境" },
  { key: "module", label: "模块" },
  { key: "owner", label: "负责人", hint: "留空标为“未标注”" },
  { key: "tags", label: "标签", hint: "逗号 / 分号 / 竖线分隔" },
];

type RowState = "new" | "update" | "conflict";

function decodeBuffer(buf: ArrayBuffer): string {
  try {
    return new TextDecoder("utf-8", { fatal: true }).decode(buf).replace(/^\uFEFF/, "");
  } catch {
    try {
      return new TextDecoder("gb18030").decode(buf);
    } catch {
      return new TextDecoder("utf-8").decode(buf);
    }
  }
}

function orgLabel(spec: ResourceSpec) {
  const parts = [spec.org?.group, spec.org?.project, spec.org?.module].filter(Boolean);
  return parts.length > 0 ? parts.join(" / ") : "未标注";
}

function quotaLabel(spec: ResourceSpec) {
  if (spec.total > 0) return `${spec.total} ${spec.unit}`;
  return "无配额";
}

function rowState(spec: ResourceSpec, data: CsvPreviewResponse): RowState {
  if (spec.externalId && data.existingExternalIds.includes(spec.externalId)) return "update";
  if (data.existingIds.includes(spec.id)) return "conflict";
  return "new";
}

export function CSVImportDrawer({ open, onClose, onImported }: Props) {
  const toast = useToast();
  const [csvText, setCsvText] = useState("");
  const [filename, setFilename] = useState("");
  const [sourceName, setSourceName] = useState("");
  const [columns, setColumns] = useState<string[]>([]);
  const [rowCount, setRowCount] = useState(0);
  const [mapping, setMapping] = useState<CsvMapping>(emptyMapping);
  const [preview, setPreview] = useState<CsvPreviewResponse | null>(null);
  const [loadingHeader, setLoadingHeader] = useState(false);
  const [analyzing, setAnalyzing] = useState(false);
  const [importing, setImporting] = useState(false);
  const [error, setError] = useState("");
  const [pasteOpen, setPasteOpen] = useState(false);
  const [pasteText, setPasteText] = useState("");
  const fileInput = useRef<HTMLInputElement>(null);
  const previewSeq = useRef(0);

  useEffect(() => {
    if (!open) return;
    setCsvText("");
    setFilename("");
    setSourceName("");
    setColumns([]);
    setRowCount(0);
    setMapping(emptyMapping);
    setPreview(null);
    setError("");
    setPasteOpen(false);
    setPasteText("");
    previewSeq.current += 1;
  }, [open]);

  const resetFile = () => {
    setCsvText("");
    setFilename("");
    setSourceName("");
    setColumns([]);
    setRowCount(0);
    setMapping(emptyMapping);
    setPreview(null);
    setError("");
    previewSeq.current += 1;
  };

  const loadText = async (text: string, name: string) => {
    if (!text.trim()) {
      setError("CSV 内容为空");
      return;
    }
    setError("");
    setFilename(name || "粘贴的 CSV");
    setCsvText(text);
    const label = name.replace(/\.[^.]+$/, "") || "CSV 清单";
    setSourceName(label);
    setPreview(null);
    setLoadingHeader(true);
    try {
      const res = await api.previewCSV({ csv: text, filename: name, source: label, mapping: emptyMapping });
      setColumns(res.columns);
      setRowCount(res.rowCount);
      setMapping(res.suggestedMapping);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
      setColumns([]);
      setCsvText("");
    } finally {
      setLoadingHeader(false);
    }
  };

  const onFile = async (file?: File | null) => {
    if (!file) return;
    if (file.size > 5 * 1024 * 1024) {
      setError("文件超过 5 MB 上限，请拆分后再导入");
      return;
    }
    try {
      const buf = await file.arrayBuffer();
      await loadText(decodeBuffer(buf), file.name);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  };

  // Re-run the dry-run preview whenever the mapping or source label changes.
  useEffect(() => {
    if (!open || !csvText || !mapping.id || !columns.includes(mapping.id)) {
      return;
    }
    const mySeq = ++previewSeq.current;
    setAnalyzing(true);
    setError("");
    const timer = setTimeout(async () => {
      try {
        const res = await api.previewCSV({ csv: csvText, filename, source: sourceName, mapping });
        if (mySeq !== previewSeq.current) return;
        setPreview(res);
      } catch (err) {
        if (mySeq !== previewSeq.current) return;
        setPreview(null);
        setError(err instanceof Error ? err.message : String(err));
      } finally {
        if (mySeq === previewSeq.current) setAnalyzing(false);
      }
    }, 320);
    return () => clearTimeout(timer);
  }, [open, csvText, filename, sourceName, mapping, columns]);

  const states = useMemo(() => {
    const map = new Map<string, RowState>();
    if (!preview) return map;
    for (const spec of preview.specs) map.set(spec.id, rowState(spec, preview));
    return map;
  }, [preview]);

  const stats = useMemo(() => {
    const specs = preview?.specs ?? [];
    let created = 0;
    let updated = 0;
    let conflicts = 0;
    let withoutQuota = 0;
    for (const spec of specs) {
      const state = states.get(spec.id) ?? "new";
      if (state === "new") created += 1;
      else if (state === "update") updated += 1;
      else conflicts += 1;
      if (state !== "conflict" && spec.total <= 0) withoutQuota += 1;
    }
    return { created, updated, conflicts, withoutQuota, writable: created + updated };
  }, [preview, states]);

  const updateMapping = (key: keyof CsvMapping, value: string) => {
    setMapping((current) => ({ ...current, [key]: value }));
  };

  const submit = async () => {
    if (!preview || stats.writable === 0) return;
    setImporting(true);
    try {
      const result = await api.importCSV({ csv: csvText, filename, source: sourceName, mapping });
      await onImported();
      const parts = [
        result.created.length > 0 ? `新建 ${result.created.length}` : "",
        result.updated.length > 0 ? `更新 ${result.updated.length}` : "",
        result.markedStale.length > 0 ? `下线 ${result.markedStale.length}` : "",
        result.skipped.length > 0 ? `跳过 ${result.skipped.length}` : "",
      ].filter(Boolean);
      const changed = result.created.length + result.updated.length + result.markedStale.length;
      toast(
        changed > 0 ? `CSV 导入完成：${parts.join(" · ")}` : "文件内容与目录一致，没有需要写入的变化",
        changed > 0 ? "success" : "info",
      );
      onClose();
    } catch (err) {
      toast(err instanceof Error ? err.message : String(err), "error");
    } finally {
      setImporting(false);
    }
  };

  const footer = (
    <>
      <span className="small muted-2">
        {preview && csvText ? (
          <>
            将写入 <b className="mono">{stats.writable}</b>
            {stats.conflicts > 0 ? <> · 冲突 <b className="mono">{stats.conflicts}</b></> : null}
            {preview.skippedRows.length > 0 ? <> · 跳过行 <b className="mono">{preview.skippedRows.length}</b></> : null}
          </>
        ) : (
          "上传 CSV 后自动分析映射与对账"
        )}
      </span>
      <span className="spacer" />
      <button className="btn btn-ghost" onClick={onClose} disabled={importing}>
        取消
      </button>
      <button className="btn btn-primary" onClick={submit} disabled={importing || analyzing || stats.writable === 0}>
        {importing ? <RefreshCw size={14} className="spin" /> : <CheckCheck size={14} />}
        写入 {stats.writable > 0 ? stats.writable : ""} 个资源
      </button>
    </>
  );

  return (
    <Drawer
      open={open}
      onClose={onClose}
      wide
      title="从 CSV 导入清单"
      subtitle="没有 API 的资产系统也能兜底接入：字段映射 + 身份对账，不会覆盖人工资源"
      footer={footer}
    >
      <div className="discover-note">
        <FileSpreadsheet size={15} />
        <div>
          每一行按 <code>externalId = &lt;来源&gt;:csv:&lt;稳定 ID&gt;</code> 对账：同一来源重复导入会就地更新，
          新行创建，人工资源与 ID 冲突会被跳过；上次导入过、这次文件里没有的行会被标记为「已下线」而不是删除。
          Excel 导出的 UTF-8 / GBK 文件都可以直接上传。
        </div>
      </div>

      {!csvText && (
        <>
          <div
            className="csv-drop"
            onDragOver={(event) => event.preventDefault()}
            onDrop={(event) => {
              event.preventDefault();
              void onFile(event.dataTransfer.files?.[0]);
            }}
          >
            <FileSpreadsheet size={28} />
            <b>选择或拖入 CSV / TSV 文件</b>
            <span>自动识别逗号、制表符与分号分隔；编码支持 UTF-8 与 GBK；单文件不超过 5 MB、5000 行</span>
            <div className="csv-drop-actions">
              <button className="btn btn-primary btn-sm" onClick={() => fileInput.current?.click()}>
                <Upload size={13} /> 选择文件
              </button>
              <button className="btn btn-ghost btn-sm" onClick={() => setPasteOpen((value) => !value)}>
                粘贴文本
              </button>
            </div>
            <input
              ref={fileInput}
              type="file"
              accept=".csv,.tsv,.txt,text/csv,text/tab-separated-values"
              hidden
              onChange={(event) => {
                void onFile(event.target.files?.[0]);
                event.target.value = "";
              }}
            />
          </div>

          {pasteOpen && (
            <div className="csv-paste">
              <textarea
                className="form-input mono"
                placeholder={"资产编号,主机名,业务组,总核数,已分配核数,负责人\n1001,vm-order-01,交易平台组,16,9,张三"}
                value={pasteText}
                onChange={(event) => setPasteText(event.target.value)}
              />
              <button
                className="btn btn-primary btn-sm"
                disabled={!pasteText.trim()}
                onClick={() => void loadText(pasteText, "粘贴的 CSV")}
              >
                <CheckCheck size={13} /> 载入并分析
              </button>
            </div>
          )}
        </>
      )}

      {loadingHeader && (
        <div className="discover-loading">
          <Spinner label="正在读取表头" />
        </div>
      )}

      {error && (
        <div className="discover-error" style={{ marginTop: 12 }}>
          <AlertTriangle size={15} />
          <div>
            <b>无法解析</b>
            <span>{error}</span>
          </div>
        </div>
      )}

      {csvText && !loadingHeader && (
        <>
          <div className="csv-file">
            <div className="csv-file-icon">
              <FileSpreadsheet size={16} />
            </div>
            <div className="csv-file-main">
              <div className="csv-file-name">{filename}</div>
              <div className="csv-file-meta">
                {rowCount} 行数据 · {columns.length} 列 · 来源标识 <code>{preview?.sourceId ?? "…"}</code>
              </div>
            </div>
            <button className="btn btn-ghost btn-sm" onClick={resetFile}>
              <ArrowLeft size={13} /> 更换文件
            </button>
          </div>

          <div className="form-grid">
            <Field label="来源名称" hint="用于生成 origin 标签与 externalId 前缀；同一来源重复导入才会互相对账">
              <input
                className="form-input"
                value={sourceName}
                onChange={(event) => setSourceName(event.target.value)}
                placeholder="例如 财务资产导出 2026Q4"
              />
            </Field>
            <Field label="来源标识" hint="由来源名称自动生成，只读">
              <input className="form-input mono" value={preview?.sourceId ?? "分析中…"} readOnly />
            </Field>
          </div>

          <div className="form-subhead">字段映射</div>
          <div className="form-grid form-grid-3">
            {mappingFields.map((item) => (
              <Field key={item.key} label={item.label} required={item.required} hint={item.hint}>
                <select
                  className="form-input"
                  value={mapping[item.key]}
                  onChange={(event) => updateMapping(item.key, event.target.value)}
                >
                  <option value="">不映射</option>
                  {columns.map((column) => (
                    <option key={column} value={column}>
                      {column}
                    </option>
                  ))}
                </select>
              </Field>
            ))}
          </div>

          <div className="csv-section-title">
            对账预览
            {analyzing && (
              <span className="csv-analyzing">
                <RefreshCw size={11} className="spin" /> 分析中
              </span>
            )}
          </div>

          {!mapping.id && (
            <div className="discover-empty">请先选择「稳定 ID」列，才能按身份对账。</div>
          )}

          {preview && mapping.id && (
            <>
              <div className="discover-summary">
                <div><span>数据行</span><b className="mono">{preview.rowCount}</b></div>
                <div><span>新增</span><b className="mono">{stats.created}</b></div>
                <div><span>将更新</span><b className="mono">{stats.updated}</b></div>
                {stats.conflicts > 0 && (
                  <div className="warn"><span>ID 冲突</span><b className="mono">{stats.conflicts}</b></div>
                )}
                {preview.markedStale.length > 0 && (
                  <div className="warn"><span>将下线</span><b className="mono">{preview.markedStale.length}</b></div>
                )}
                {stats.withoutQuota > 0 && (
                  <div className="warn"><span>无配额</span><b className="mono">{stats.withoutQuota}</b></div>
                )}
                {preview.skippedRows.length > 0 && (
                  <div className="warn"><span>跳过行</span><b className="mono">{preview.skippedRows.length}</b></div>
                )}
                <span className="small muted-2 discover-stamp mono">{preview.sourceId}</span>
              </div>

              {preview.specs.length === 0 ? (
                <div className="discover-empty">没有可写入的行。检查字段映射或上方跳过原因。</div>
              ) : (
                <div className="csv-preview-wrap">
                  <table className="table discover-table">
                    <thead>
                      <tr>
                        <th>资源</th>
                        <th>归属</th>
                        <th className="num">配额上限</th>
                        <th className="num">已分配</th>
                        <th>对账</th>
                      </tr>
                    </thead>
                    <tbody>
                      {preview.specs.map((spec) => {
                        const state = states.get(spec.id) ?? "new";
                        return (
                          <tr key={spec.id} className={state === "conflict" ? "row-disabled" : ""} title={spec.externalId ?? spec.id}>
                            <td>
                              <div className="discover-name">{spec.name}</div>
                              <div className="small muted-2 mono">{spec.id}</div>
                            </td>
                            <td>{orgLabel(spec)}</td>
                            <td className={`num mono ${spec.total > 0 ? "" : "muted-2"}`}>{quotaLabel(spec)}</td>
                            <td className="num mono muted-2">
                              {spec.allocated > 0 ? `${spec.allocated} ${spec.unit}` : "—"}
                            </td>
                            <td>
                              <div className="discover-tags">
                                {state === "new" && <Badge tone="accent" subtle>新增</Badge>}
                                {state === "update" && <Badge tone="green" subtle>将更新</Badge>}
                                {state === "conflict" && <Badge tone="red">ID 冲突</Badge>}
                                {spec.total <= 0 && state !== "conflict" && <Badge tone="amber">无配额</Badge>}
                              </div>
                            </td>
                          </tr>
                        );
                      })}
                    </tbody>
                  </table>
                </div>
              )}

              {preview.skippedRows.length > 0 && (
                <div className="csv-skipped">
                  <b>跳过的行（不会写入）</b>
                  <ul>
                    {preview.skippedRows.slice(0, 20).map((row, index) => (
                      <li key={`${row.row}-${index}`}>
                        第 {row.row} 行：{row.reason}
                      </li>
                    ))}
                    {preview.skippedRows.length > 20 && <li>… 其余 {preview.skippedRows.length - 20} 行省略</li>}
                  </ul>
                </div>
              )}

              {preview.markedStale.length > 0 && (
                <div className="discover-hint">
                  <AlertTriangle size={14} />
                  <span>
                    本次导入会把 {preview.markedStale.length} 个未出现在文件中的已有资源标记为「已下线」：
                    {preview.markedStale.slice(0, 6).map((spec) => spec.name).join("、")}
                    {preview.markedStale.length > 6 ? " 等" : ""}。不会删除，重新出现在文件中会自动恢复。
                  </span>
                </div>
              )}

              {stats.conflicts > 0 && (
                <div className="discover-hint">
                  <AlertTriangle size={14} />
                  <span>
                    {stats.conflicts} 行的本地 ID 已被人工资源占用且外部身份不同，写入时会跳过，不会覆盖人工数据。
                  </span>
                </div>
              )}
            </>
          )}
        </>
      )}
    </Drawer>
  );
}
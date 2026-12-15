import { useEffect, useMemo, useState } from "react";
import { AlertTriangle, Boxes, CheckCheck, RefreshCw } from "lucide-react";
import { api } from "../api";
import type { DiscoverResponse, ResourceSpec, SourceView } from "../types";
import { Badge, Drawer, Spinner, useToast } from "./ui";

interface Props {
  open: boolean;
  source: SourceView | null;
  onClose: () => void;
  onImported: () => Promise<void> | void;
}

type RowState = "new" | "update" | "conflict";

function orgLabel(spec: ResourceSpec) {
  const parts = [spec.org?.group, spec.org?.project, spec.org?.module].filter(Boolean);
  return parts.length > 0 ? parts.join(" / ") : "未标注";
}

function quotaLabel(spec: ResourceSpec) {
  if (spec.total > 0) return `${spec.total} ${spec.unit}`;
  return "无配额";
}

function rowState(spec: ResourceSpec, data: DiscoverResponse): RowState {
  if (spec.externalId && data.existingExternalIds.includes(spec.externalId)) return "update";
  if (data.existingIds.includes(spec.id)) return "conflict";
  return "new";
}

function defaultPickable(spec: ResourceSpec) {
  return spec.total > 0 && !spec.tags?.includes("system");
}

export function DiscoverDrawer({ open, source, onClose, onImported }: Props) {
  const toast = useToast();
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  const [data, setData] = useState<DiscoverResponse | null>(null);
  const [picked, setPicked] = useState<Set<string>>(new Set());
  const [importing, setImporting] = useState(false);

  const load = async (sourceId: string) => {
    setLoading(true);
    setError("");
    try {
      const result = await api.discoverConnection(sourceId);
      setData(result);
      setPicked(
        new Set(
          result.specs
            .filter((spec) => rowState(spec, result) !== "conflict" && defaultPickable(spec))
            .map((spec) => spec.id),
        ),
      );
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
      setData(null);
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    if (!open || !source) return;
    setData(null);
    setPicked(new Set());
    void load(source.config.id);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, source?.config.id]);

  const states = useMemo(() => {
    const map = new Map<string, RowState>();
    if (!data) return map;
    for (const spec of data.specs) map.set(spec.id, rowState(spec, data));
    return map;
  }, [data]);

  const selectable = useMemo(
    () => (data?.specs ?? []).filter((spec) => states.get(spec.id) !== "conflict"),
    [data, states],
  );
  const conflicts = useMemo(
    () => (data?.specs ?? []).filter((spec) => states.get(spec.id) === "conflict"),
    [data, states],
  );
  const newCount = (data?.specs ?? []).filter((spec) => states.get(spec.id) === "new").length;
  const updateCount = (data?.specs ?? []).filter((spec) => states.get(spec.id) === "update").length;
  const withoutQuota = selectable.filter((spec) => spec.total <= 0).length;

  const toggle = (id: string) => {
    setPicked((prev) => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  };

  const toggleAll = () => {
    if (picked.size === selectable.length) setPicked(new Set());
    else setPicked(new Set(selectable.map((spec) => spec.id)));
  };

  const submit = async () => {
    if (!source || picked.size === 0) return;
    setImporting(true);
    try {
      const result = await api.importDiscovered(source.config.id, Array.from(picked));
      await onImported();
      const created = result.created?.length ?? 0;
      const updated = result.updated?.length ?? 0;
      const skipped = result.skipped?.length ?? 0;
      const parts = [
        created > 0 ? `新建 ${created}` : "",
        updated > 0 ? `更新 ${updated}` : "",
        skipped > 0 ? `跳过 ${skipped}` : "",
      ].filter(Boolean);
      toast(parts.length > 0 ? parts.join(" · ") : "没有需要写入的变化", created + updated > 0 ? "success" : "error");
      if (created + updated === 0) {
        await load(source.config.id);
      } else {
        onClose();
      }
    } catch (err) {
      toast(err instanceof Error ? err.message : String(err), "error");
    } finally {
      setImporting(false);
    }
  };

  const footer = (
    <>
      <span className="small muted-2">
        已选 <b className="mono">{picked.size}</b> / 可写入 <b className="mono">{selectable.length}</b>
      </span>
      <span className="spacer" />
      <button className="btn btn-ghost" onClick={onClose} disabled={importing}>取消</button>
      <button className="btn btn-primary" onClick={submit} disabled={importing || picked.size === 0}>
        {importing ? <RefreshCw size={14} className="spin" /> : <CheckCheck size={14} />}
        写入 {picked.size > 0 ? picked.size : ""} 个资源
      </button>
    </>
  );

  return (
    <Drawer
      open={open}
      onClose={onClose}
      wide
      title={source ? `从 ${source.name} 发现资源` : "发现资源"}
      subtitle="读取上游清单与配额，按外部身份对账后写入资源目录"
      footer={footer}
    >
      <div className="discover-note">
        <Boxes size={15} />
        <div>
          发现只补齐「资源从哪来」：名称、归属与配额上限。身份以 <code>externalId</code> 为准——
          上游改名会就地更新，不会多出一行；本地已占用同一 ID 但来源不同的资源会被标为冲突并跳过。
          使用率仍需绑定指标序列后才会计算。
        </div>
      </div>

      {loading && (
        <div className="discover-loading">
          <Spinner label="正在读取上游清单" />
        </div>
      )}

      {!loading && error && (
        <div className="discover-error">
          <AlertTriangle size={15} />
          <div>
            <b>发现失败</b>
            <span>{error}</span>
          </div>
          <button className="btn btn-ghost btn-sm" onClick={() => source && load(source.config.id)}>
            <RefreshCw size={13} /> 重试
          </button>
        </div>
      )}

      {!loading && !error && data && (
        <>
          <div className="discover-summary">
            <div><span>上游资源</span><b className="mono">{data.specs.length}</b></div>
            <div><span>新增</span><b className="mono">{newCount}</b></div>
            <div><span>将更新</span><b className="mono">{updateCount}</b></div>
            {conflicts.length > 0 && (
              <div className="warn"><span>ID 冲突</span><b className="mono">{conflicts.length}</b></div>
            )}
            {withoutQuota > 0 && (
              <div className="warn"><span>无配额</span><b className="mono">{withoutQuota}</b></div>
            )}
            <span className="small muted-2 discover-stamp">
              {new Date(data.discoveredAt).toLocaleString("zh-CN")} 读取
            </span>
          </div>

          {data.specs.length === 0 ? (
            <div className="discover-empty">上游没有返回任何资源。检查连接账号的读取权限、列表路径与过滤条件。</div>
          ) : (
            <div className="table-wrap">
              <table className="table discover-table">
                <thead>
                  <tr>
                    <th className="pick">
                      <input
                        type="checkbox"
                        aria-label="全选"
                        checked={selectable.length > 0 && picked.size === selectable.length}
                        onChange={toggleAll}
                        disabled={selectable.length === 0}
                      />
                    </th>
                    <th>资源</th>
                    <th>归属</th>
                    <th className="num">配额上限</th>
                    <th className="num">已分配</th>
                    <th>对账</th>
                  </tr>
                </thead>
                <tbody>
                  {data.specs.map((spec) => {
                    const state = states.get(spec.id) ?? "new";
                    const selected = picked.has(spec.id);
                    const disabled = state === "conflict";
                    return (
                      <tr
                        key={spec.id}
                        className={`${disabled ? "row-disabled" : selected ? "row-picked" : ""} ${disabled ? "" : "clickable"}`}
                        onClick={() => !disabled && toggle(spec.id)}
                        title={spec.externalId ?? spec.id}
                      >
                        <td className="pick">
                          <input
                            type="checkbox"
                            aria-label={`选择 ${spec.name}`}
                            checked={selected}
                            disabled={disabled}
                            onChange={() => toggle(spec.id)}
                            onClick={(event) => event.stopPropagation()}
                          />
                        </td>
                        <td>
                          <div className="discover-name">{spec.name}</div>
                          <div className="small muted-2 mono">{orgLabel(spec)}</div>
                        </td>
                        <td>{spec.owner || "未标注"}</td>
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
                            {spec.tags?.includes("system") && <Badge tone="neutral">系统命名空间</Badge>}
                            {spec.tags?.includes("quota-unreadable") && <Badge tone="amber">配额不可读</Badge>}
                          </div>
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
          )}

          {conflicts.length > 0 && (
            <div className="discover-hint">
              <AlertTriangle size={14} />
              <span>
                {conflicts.length} 个上游对象的本地 ID 已被人工录入的资源占用，且外部身份不同。
                系统不会覆盖这类资源；如需接管，请先调整本地资源 ID 或来源。
              </span>
            </div>
          )}
        </>
      )}
    </Drawer>
  );
}
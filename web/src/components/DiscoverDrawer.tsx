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

function orgLabel(spec: ResourceSpec) {
  const parts = [spec.org?.group, spec.org?.project, spec.org?.module].filter(Boolean);
  return parts.length > 0 ? parts.join(" / ") : "未标注";
}

function quotaLabel(spec: ResourceSpec) {
  if (spec.total > 0) return `${spec.total} ${spec.unit}`;
  return "无配额";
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
      const existing = new Set(result.existingIds);
      setPicked(
        new Set(
          result.specs
            .filter((spec) => !existing.has(spec.id) && spec.total > 0 && !spec.tags?.includes("system"))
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

  const existing = useMemo(() => new Set(data?.existingIds ?? []), [data]);
  const present = useMemo(
    () => (data?.specs ?? []).filter((spec) => existing.has(spec.id)),
    [data, existing],
  );
  const importable = useMemo(
    () => (data?.specs ?? []).filter((spec) => !existing.has(spec.id)),
    [data, existing],
  );
  const withoutQuota = importable.filter((spec) => spec.total <= 0).length;

  const toggle = (id: string) => {
    setPicked((prev) => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  };

  const toggleAll = () => {
    if (picked.size === importable.length) setPicked(new Set());
    else setPicked(new Set(importable.map((spec) => spec.id)));
  };

  const submit = async () => {
    if (!source || picked.size === 0) return;
    setImporting(true);
    try {
      const result = await api.importDiscovered(source.config.id, Array.from(picked));
      await onImported();
      const skipped = result.skipped?.length ?? 0;
      toast(
        `已导入 ${result.created.length} 个资源${skipped > 0 ? `，跳过 ${skipped} 个` : ""}`,
        result.created.length > 0 ? "success" : "error",
      );
      if (result.created.length === 0) {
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
        已选 <b className="mono">{picked.size}</b> / 可导入 <b className="mono">{importable.length}</b>
      </span>
      <span className="spacer" />
      <button className="btn btn-ghost" onClick={onClose} disabled={importing}>取消</button>
      <button className="btn btn-primary" onClick={submit} disabled={importing || picked.size === 0}>
        {importing ? <RefreshCw size={14} className="spin" /> : <CheckCheck size={14} />}
        导入 {picked.size > 0 ? picked.size : ""} 个资源
      </button>
    </>
  );

  return (
    <Drawer
      open={open}
      onClose={onClose}
      wide
      title={source ? `从 ${source.name} 发现资源` : "发现资源"}
      subtitle="读取上游清单与配额，确认后写入资源目录"
      footer={footer}
    >
      <div className="discover-note">
        <Boxes size={15} />
        <div>
          发现只补齐「资源从哪来」：名称、归属与配额上限。使用率仍需绑定指标序列后才会计算，
          导入不会写入任何容量数字。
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
            <div><span>已导入</span><b className="mono">{present.length}</b></div>
            <div><span>可导入</span><b className="mono">{importable.length}</b></div>
            {withoutQuota > 0 && (
              <div className="warn"><span>无配额</span><b className="mono">{withoutQuota}</b></div>
            )}
            <span className="small muted-2 discover-stamp">
              {new Date(data.discoveredAt).toLocaleString("zh-CN")} 读取
            </span>
          </div>

          {data.specs.length === 0 ? (
            <div className="discover-empty">上游没有返回任何资源。检查连接账号的读取权限，或确认集群内已有业务命名空间。</div>
          ) : (
            <div className="table-wrap">
              <table className="table discover-table">
                <thead>
                  <tr>
                    <th className="pick">
                      <input
                        type="checkbox"
                        aria-label="全选"
                        checked={importable.length > 0 && picked.size === importable.length}
                        onChange={toggleAll}
                        disabled={importable.length === 0}
                      />
                    </th>
                    <th>资源</th>
                    <th>归属</th>
                    <th className="num">配额上限</th>
                    <th className="num">已分配</th>
                    <th>标记</th>
                  </tr>
                </thead>
                <tbody>
                  {data.specs.map((spec) => {
                    const already = existing.has(spec.id);
                    const selected = picked.has(spec.id);
                    return (
                      <tr
                        key={spec.id}
                        className={`${already ? "row-disabled" : selected ? "row-picked" : ""} ${already ? "" : "clickable"}`}
                        onClick={() => !already && toggle(spec.id)}
                      >
                        <td className="pick">
                          <input
                            type="checkbox"
                            aria-label={`选择 ${spec.name}`}
                            checked={selected}
                            disabled={already}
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
                            {already && <Badge tone="neutral">已存在</Badge>}
                            {spec.total <= 0 && !already && <Badge tone="amber">无配额</Badge>}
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
        </>
      )}
    </Drawer>
  );
}
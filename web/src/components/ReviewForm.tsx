import { useEffect, useMemo, useState } from "react";
import { AlertTriangle, CalendarDays, Check, Search } from "lucide-react";
import { api } from "../api";
import type { Resource, Review, ReviewInput } from "../types";
import { Badge, Drawer, Field, Spinner, useToast } from "./ui";
import { actionLabel, domainLabel, formatWater } from "../format";

const actions: Array<Review["action"]> = ["scale_up", "reclaim", "migrate", "observe"];

function defaultDueDate() {
  const date = new Date();
  date.setDate(date.getDate() + 14);
  return date.toISOString().slice(0, 10);
}

export function ReviewForm({
  open,
  review,
  resources,
  onClose,
  onSaved,
}: {
  open: boolean;
  review: Review | null;
  resources: Resource[];
  onClose: () => void;
  onSaved: () => Promise<void> | void;
}) {
  const toast = useToast();
  const editing = Boolean(review);
  const [title, setTitle] = useState("");
  const [summary, setSummary] = useState("");
  const [action, setAction] = useState<Review["action"]>("scale_up");
  const [dueDate, setDueDate] = useState(defaultDueDate());
  const [resourceIds, setResourceIds] = useState<string[]>([]);
  const [costDelta, setCostDelta] = useState("");
  const [riskDelta, setRiskDelta] = useState("");
  const [leadTime, setLeadTime] = useState("");
  const [confidence, setConfidence] = useState("中");
  const [q, setQ] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    if (!open) return;
    setTitle(review?.title ?? "");
    setSummary(review?.summary ?? "");
    setAction(review?.action ?? "scale_up");
    setDueDate(review?.dueDate ?? defaultDueDate());
    setResourceIds(review?.resourceIds ?? []);
    setCostDelta(review?.impact.costDelta ?? "");
    setRiskDelta(review?.impact.riskDelta ?? "");
    setLeadTime(review?.impact.leadTime ?? "");
    setConfidence(review?.impact.confidence ?? "中");
    setQ("");
    setError("");
  }, [open, review]);

  const filtered = useMemo(() => {
    const needle = q.trim().toLowerCase();
    if (!needle) return resources.slice(0, 24);
    return resources.filter((resource) =>
      `${resource.name} ${resource.org.project} ${resource.org.module} ${resource.owner}`.toLowerCase().includes(needle),
    ).slice(0, 24);
  }, [resources, q]);

  const toggleResource = (id: string) => {
    setResourceIds((current) => current.includes(id) ? current.filter((item) => item !== id) : [...current, id]);
  };

  const submit = async () => {
    setError("");
    if (title.trim().length < 4) return setError("评审标题至少 4 个字");
    if (summary.trim().length < 8) return setError("请写清楚结论摘要（至少 8 个字）");
    if (resourceIds.length === 0) return setError("至少选择一个关联资源");
    const body: ReviewInput = {
      title: title.trim(), summary: summary.trim(), action, dueDate, resourceIds,
      impact: {
        costDelta: costDelta.trim() || "待评估",
        riskDelta: riskDelta.trim() || "待评估",
        leadTime: leadTime.trim() || "待评估",
        confidence: confidence.trim() || "中",
      },
    };
    setBusy(true);
    try {
      if (editing && review) {
        await api.updateReview(review.id, body);
        toast("评审草稿已更新", "success");
      } else {
        await api.createReview(body);
        toast("评审草稿已创建", "success");
      }
      await onSaved();
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Drawer
      open={open}
      onClose={onClose}
      wide
      title={editing ? "编辑评审草稿" : "新建容量评审"}
      subtitle="把判断写下来：影响哪些资源、为什么现在做、做完怎么验证"
      footer={
        <>
          <button className="btn btn-ghost" onClick={onClose} disabled={busy}>取消</button>
          <button className="btn btn-primary" onClick={submit} disabled={busy}>
            {busy ? <Spinner label="保存中" /> : <><Check size={14} /> {editing ? "保存草稿" : "创建草稿"}</>}
          </button>
        </>
      }
    >
      <div className="form-stack">
        {error && <div className="auth-error form-error"><AlertTriangle size={14} />{error}</div>}

        <Field label="评审标题" required hint="一句话说清楚这次容量决策">
          <input className="form-input" value={title} onChange={(event) => setTitle(event.target.value)} placeholder="例如：支付 API 在双十一前扩容 20%" />
        </Field>

        <div className="form-grid">
          <Field label="容量动作" required>
            <div className="segmented">
              {actions.map((item) => (
                <button type="button" key={item} className={action === item ? "active" : ""} onClick={() => setAction(item)}>
                  {actionLabel[item]}
                </button>
              ))}
            </div>
          </Field>
          <Field label="期望完成" required hint="审批通过后的执行截止日">
            <div className="input-with-icon">
              <CalendarDays size={14} />
              <input className="form-input" type="date" value={dueDate} onChange={(event) => setDueDate(event.target.value)} />
            </div>
          </Field>
        </div>

        <Field label="结论摘要" required hint="审批人先看这一段：现状、动作、预期结果">
          <textarea className="form-input form-textarea" rows={4} value={summary} onChange={(event) => setSummary(event.target.value)} placeholder="当前 P95 水位 87%，按过去 30 天增长预计 16 天后触及高水位。建议扩容 20%，并在扩容后一周复核 P95。" />
        </Field>

        <Field label="关联资源" required hint={`已选择 ${resourceIds.length} 个；评审会带上资源当前的证据链`}>
          <div className="resource-picker">
            <div className="resource-picker-search">
              <Search size={13} />
              <input value={q} onChange={(event) => setQ(event.target.value)} placeholder="搜索资源、项目或负责人" />
              <span>{resourceIds.length} 已选</span>
            </div>
            <div className="resource-picker-list">
              {filtered.map((resource) => {
                const checked = resourceIds.includes(resource.id);
                return (
                  <button key={resource.id} type="button" className={`resource-pick ${checked ? "checked" : ""}`} onClick={() => toggleResource(resource.id)}>
                    <span className="resource-check">{checked && <Check size={11} />}</span>
                    <span className="resource-pick-copy">
                      <b>{resource.name}</b>
                      <i>{domainLabel(resource.domain)} · {resource.org.project} · {resource.owner || "未指定"}</i>
                    </span>
                    <Badge tone={resource.level === "high" ? "red" : resource.level === "unknown" ? "neutral" : "green"} subtle>
                      {resource.level === "unknown" ? "无数据" : formatWater(resource.waterLevel)}
                    </Badge>
                  </button>
                );
              })}
              {filtered.length === 0 && <div className="resource-pick-empty">没有匹配的资源</div>}
            </div>
          </div>
        </Field>

        <div className="form-section-title">影响评估 <span>可留空，默认标记为待评估</span></div>
        <div className="form-grid">
          <Field label="成本影响">
            <input className="form-input" value={costDelta} onChange={(event) => setCostDelta(event.target.value)} placeholder="+¥8k/月" />
          </Field>
          <Field label="风险变化">
            <input className="form-input" value={riskDelta} onChange={(event) => setRiskDelta(event.target.value)} placeholder="降低 / 不变" />
          </Field>
          <Field label="交付周期">
            <input className="form-input" value={leadTime} onChange={(event) => setLeadTime(event.target.value)} placeholder="3 天" />
          </Field>
          <Field label="证据置信度">
            <input className="form-input" value={confidence} onChange={(event) => setConfidence(event.target.value)} placeholder="高 / 中 / 低" />
          </Field>
        </div>
      </div>
    </Drawer>
  );
}

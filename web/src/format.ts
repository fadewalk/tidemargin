import type { Domain, Level, ReviewStatus } from "./types";

const knownDomains: Record<string, { label: string; short: string }> = {
  k8s: { label: "Kubernetes", short: "K8s" },
  vm: { label: "虚拟机", short: "VM" },
  redis: { label: "Redis", short: "Redis" },
  mysql: { label: "MySQL", short: "MySQL" },
  ceph: { label: "Ceph", short: "Ceph" },
  gpu: { label: "GPU", short: "GPU" },
  mq: { label: "消息队列", short: "MQ" },
  object: { label: "对象存储", short: "对象存储" },
};

export function domainLabel(domain: Domain): string {
  return knownDomains[domain]?.label ?? domain;
}

export function domainShort(domain: Domain): string {
  return knownDomains[domain]?.short ?? domain;
}

export const levelLabel: Record<Level, string> = {
  low: "低水位",
  normal: "正常",
  high: "高水位",
  unknown: "无数据",
};

export const statusLabel: Record<ReviewStatus, string> = {
  draft: "草稿",
  pending: "待审批",
  approved: "已批准",
  rejected: "已拒绝",
  executed: "已执行",
};

export const actionLabel: Record<string, string> = {
  scale_up: "扩容",
  reclaim: "回收",
  migrate: "迁移",
  observe: "观察",
};

export function levelClass(level: Level): string {
  return `level-${level}`;
}

export function formatNumber(value: number, digits = 1): string {
  if (!Number.isFinite(value)) return "—";
  return value.toLocaleString("zh-CN", {
    maximumFractionDigits: digits,
    minimumFractionDigits: 0,
  });
}

export function formatWater(value: number): string {
  if (!Number.isFinite(value) || value <= 0) return "—";
  return `${value.toFixed(1)}%`;
}

// Headroom label. A capped 365 is not a forecast: flat and falling resources
// say so instead of pretending to have a year of runway.
export function headroomValue(res: { headroomDays: number; growthTrend?: string }): string {
  if (res.growthTrend === "flat") return "持平";
  if (res.growthTrend === "falling") return "回落";
  if (res.headroomDays >= 365) return "> 365";
  if (res.headroomDays <= 0) return "0";
  return String(res.headroomDays);
}

export function needsDaysUnit(res: { growthTrend?: string }): boolean {
  return res.growthTrend !== "flat" && res.growthTrend !== "falling";
}

export function formatHeadroom(res: { headroomDays: number; growthTrend?: string }): string {
  return needsDaysUnit(res) ? `${headroomValue(res)} 天` : headroomValue(res);
}

// Sparklines must not end on the still-accumulating bucket: a half day of
// samples reads low and looks like a cliff.
export function completeSeries<T extends { partial?: boolean }>(points: T[]): T[] {
  let end = points.length;
  while (end > 0 && points[end - 1].partial) end--;
  return points.slice(0, end);
}

export function trendLabel(trend?: string): string {
  if (trend === "flat") return "无明显增长";
  if (trend === "falling") return "水位回落";
  if (trend === "rising") return "持续上升";
  return "趋势未知";
}

export function formatDays(days: number): string {
  if (days >= 365) return "> 365 天";
  if (days <= 0) return "0 天";
  return `${days} 天`;
}

export function qualityLabel(q: string): string {
  if (q === "good") return "完整";
  if (q === "partial") return "部分缺失";
  if (q === "unknown") return "未接入指标";
  return "已失联";
}

export function qualityClass(q: string): string {
  if (q === "good") return "quality-good";
  if (q === "partial") return "quality-partial";
  if (q === "unknown") return "quality-unknown";
  return "quality-stale";
}

export function timeAgo(iso: string): string {
  const then = new Date(iso).getTime();
  if (Number.isNaN(then)) return iso;
  const diff = Date.now() - then;
  const hours = Math.round(diff / 3_600_000);
  if (hours < 1) return "刚刚";
  if (hours < 24) return `${hours} 小时前`;
  return `${Math.round(hours / 24)} 天前`;
}

export function formatDateTime(iso: string): string {
  const value = new Date(iso);
  if (Number.isNaN(value.getTime())) return iso || "—";
  return value.toLocaleString("zh-CN", {
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
  });
}

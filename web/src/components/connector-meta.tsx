import {
  Activity,
  Boxes,
  Cloud,
  Database,
  HardDrive,
  Server,
  Waypoints,
  type LucideIcon,
} from "lucide-react";
import type { Capability } from "../types";

const icons: Record<string, LucideIcon> = {
  prometheus: Waypoints,
  victoriametrics: Activity,
  kubernetes: Server,
  cmdb: Database,
  cloud: Cloud,
  exporter: HardDrive,
  config: Boxes,
  inventory: Boxes,
  synthetic: Boxes,
};

export function ConnectorIcon({ kind, size = 16 }: { kind: string; size?: number }) {
  const Icon = icons[kind] ?? Boxes;
  return <Icon size={size} strokeWidth={1.9} />;
}

export const capabilityLabel: Record<Capability | string, string> = {
  metrics: "指标",
  inventory: "资产目录",
  ownership: "归属关系",
};

export const kindLabel: Record<string, string> = {
  prometheus: "Prometheus",
  victoriametrics: "VictoriaMetrics",
  kubernetes: "Kubernetes",
  cmdb: "CMDB",
  cloud: "Cloud Monitor",
  exporter: "Middleware Exporter",
  config: "内置资源目录",
  inventory: "资源目录",
  synthetic: "合成数据",
};

export const statusLabel: Record<string, string> = {
  ok: "正常",
  degraded: "降级",
  error: "异常",
  disabled: "已停用",
};

export const connectorStatusLabel: Record<string, string> = {
  stable: "可用",
  beta: "测试中",
  planned: "规划中",
};

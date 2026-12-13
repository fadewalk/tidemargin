export type Level = "low" | "normal" | "high" | "unknown";
export type Domain = "k8s" | "vm" | "redis" | "mysql" | "ceph";

export interface Org {
  group: string;
  project: string;
  env: string;
  module: string;
}

export interface Point {
  date: string;
  p95: number;
  max: number;
}

export interface Threshold {
  low: number;
  high: number;
  targetHeadroomDays: number;
}

export interface Evidence {
  query: string;
  window: string;
  step: string;
  computedAt: string;
  samples: number;
  expected: number;
}

export interface Resource {
  id: string;
  name: string;
  domain: Domain;
  type: string;
  org: Org;
  owner: string;
  total: number;
  allocated: number;
  used: number;
  unit: string;
  waterLevel: number;
  level: Level;
  headroomDays: number;
  growthPerDay: number;
  safetyMargin: number;
  dataQuality: "good" | "partial" | "stale" | "unknown";
  updatedAt: string;
  sourceId: string;
  sourceKind: string;
  tags: string[];
  series: Point[];
  forecast: Point[];
  threshold: Threshold;
  evidence: Evidence;
}

export interface Impact {
  costDelta: string;
  riskDelta: string;
  leadTime: string;
  confidence: string;
}

export interface TimelineEvent {
  at: string;
  actor: string;
  event: string;
}

export type ReviewStatus = "draft" | "pending" | "approved" | "rejected" | "executed";

export interface Review {
  id: string;
  title: string;
  status: ReviewStatus;
  owner: string;
  reviewer: string;
  createdAt: string;
  dueDate: string;
  summary: string;
  action: "scale_up" | "reclaim" | "migrate" | "observe";
  resourceIds: string[];
  resources: Resource[];
  impact: Impact;
  evidence: Evidence[];
  timeline: TimelineEvent[];
}

export interface HeatmapCell {
  group: string;
  module: string;
  level: Level;
  waterLevel: number;
  resourceId: string;
  domain: Domain;
}

export interface KPIs {
  resources: number;
  domains: number;
  atRisk: number;
  reclaimableCount: number;
  headroomP25: number;
  pendingReviews: number;
  dataQuality: number;
  cpuTotal: number;
  cpuUsed: number;
  storageTotalTb: number;
  storageUsedTb: number;
}

export interface Overview {
  kpis: KPIs;
  heatmap: HeatmapCell[];
  topRisks: Resource[];
  pendingReviews: Review[];
  reclaim: Resource[];
}

export interface ReportSection {
  title: string;
  items: string[];
}

export interface Report {
  id: string;
  title: string;
  period: string;
  generatedAt: string;
  summary: string;
  sections: ReportSection[];
  risks: Resource[];
  decisions: Review[];
}

export interface WhatIfResponse {
  resourceId: string;
  currentHeadroomDays: number;
  projectedHeadroomDays: number;
  currentWaterLevel: number;
  projectedWaterLevel: number;
  verdict: string;
}

export interface DataSource {
  id: string;
  name: string;
  kind: "prometheus" | "cmdb" | "cloud" | "database" | "synthetic" | string;
  role: "metrics" | "inventory" | "ownership" | string;
  url?: string;
  status: "ok" | "degraded" | "error";
  resources: number;
  lastSync?: string;
  note?: string;
}

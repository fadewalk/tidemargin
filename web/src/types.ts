export type Level = "low" | "normal" | "high" | "unknown";
// Domains are open-ended: the built-in list covers common infrastructure,
// but capacity reviews also apply to GPU pools, message queues, object storage,
// and whatever else owns a quota. Keep the type as string so the catalog can
// grow without a schema migration.
export type Domain = string;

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
  partial?: boolean;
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
  growthTrend: "" | "rising" | "flat" | "falling";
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

export interface ResourceSnapshot {
  resourceId: string;
  date: string;
  p95: number;
  max: number;
  used: number;
  total: number;
  allocated: number;
  waterLevel: number;
  level: Level;
  headroomDays: number;
  dataQuality: "good" | "partial" | "stale" | "unknown";
  recordedAt: string;
}

export interface SnapshotHistory {
  resourceId: string;
  retentionDays: number;
  count: number;
  firstDate: string;
  lastDate: string;
  partialDate?: string;
  points: ResourceSnapshot[];
}

export type TaskStatus = "running" | "success" | "failed";

export interface TaskRun {
  id: string;
  kind: "snapshot_daily" | string;
  trigger: "manual" | "scheduler" | string;
  status: TaskStatus;
  startedAt: string;
  finishedAt?: string;
  durationMs: number;
  resources: number;
  message?: string;
}

export interface ReviewInput {
  title: string;
  summary: string;
  action: Review["action"];
  dueDate: string;
  resourceIds: string[];
  impact: Impact;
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
  updatedAt?: string;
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
  coverage?: number;
  incomplete?: boolean;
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

export type SourceStatus = "ok" | "degraded" | "error" | "disabled";

export interface SourceConfig {
  id: string;
  name: string;
  kind: string;
  url: string;
  usernameEnv?: string;
  passwordEnv?: string;
  timeout: string;
  options?: Record<string, string>;
  enabled: boolean;
  createdAt?: string;
  updatedAt?: string;
}

export interface SourceView extends Omit<DataSource, "status"> {
  status: SourceStatus | string;
  enabled: boolean;
  capabilities: string[];
  config: SourceConfig;
  managed: boolean;
}

export type Capability = "metrics" | "inventory" | "ownership";

export interface ConfigOption {
  value: string;
  label: string;
}

export interface ConfigField {
  key: string;
  label: string;
  group?: string;
  type: "text" | "password" | "url" | "number" | "select" | "toggle";
  placeholder?: string;
  help?: string;
  required: boolean;
  secret?: boolean;
  default?: string;
  options?: ConfigOption[];
}

export interface Scope {
  name: string;
  label: string;
  description: string;
  required: boolean;
}

export interface ConnectorDescriptor {
  kind: string;
  name: string;
  vendor: string;
  description: string;
  status: "stable" | "beta" | "planned" | string;
  capabilities: Capability[];
  configFields: ConfigField[];
  scopes: Scope[];
  docs?: string;
}

export interface HealthStep {
  name: string;
  status: "ok" | "error" | string;
  message: string;
}

export interface HealthReport {
  ok: boolean;
  kind: string;
  message: string;
  checks: HealthStep[];
}

export interface ResourceSpec {
  id: string;
  /** 上游稳定身份，身份对账以此为准；本地手工录入时为空。 */
  externalId?: string;
  name: string;
  domain: Domain;
  type: string;
  org: Org;
  owner: string;
  total: number;
  allocated: number;
  unit: string;
  tags: string[];
  threshold: Threshold;
  safetyMargin: number;
  sourceId?: string;
  query?: string;
  window: string;
  step: string;
  createdAt?: string;
  updatedAt?: string;
}

export interface Settings {
  orgName: string;
  refreshSeconds: number;
  defaultTheme: "dark" | "light" | string;
  retentionDays: number;
  defaultHeadroomDays: number;
  snapshotHour: number;
  reportHour: number;
  weeklyReportEnabled: boolean;
  reportWebhookEnv: string;
  reportWebhookKind: "feishu" | "slack" | "json" | string;
  inventorySyncMinutes: number;
  taskHistoryLimit: number;
}

export interface ReportArchiveMeta {
  id: string;
  title: string;
  period: string;
  generatedAt: string;
  summary: string;
  deliveryStatus: "sent" | "failed" | "not_configured" | "pending" | string;
  deliveryMessage?: string;
}

export interface BatchBindRequest {
  ids: string[];
  sourceId: string;
  query: string;
  window?: string;
  step?: string;
}

export interface BatchBindSkip {
  id: string;
  name?: string;
  reason: string;
}

export interface BatchBindResponse {
  sourceId: string;
  updated: number;
  ids: string[];
  skipped: BatchBindSkip[];
}

export interface DiscoverResponse {
  sourceId: string;
  discoveredAt: string;
  specs: ResourceSpec[];
  existingIds: string[];
  existingExternalIds: string[];
}

export interface ImportSkip {
  id: string;
  reason: string;
}

export interface ImportResponse {
  created: ResourceSpec[];
  updated: ResourceSpec[];
  skipped: ImportSkip[];
}

export interface CsvMapping {
  id: string;
  name: string;
  domain: string;
  type: string;
  total: string;
  allocated: string;
  unit: string;
  group: string;
  project: string;
  env: string;
  module: string;
  owner: string;
  tags: string;
}

export interface CsvRequest {
  csv: string;
  filename: string;
  source: string;
  mapping: CsvMapping;
}

export interface CsvRowSkip {
  row: number;
  reason: string;
}

export interface CsvPreviewResponse {
  sourceId: string;
  sourceName: string;
  columns: string[];
  rowCount: number;
  suggestedMapping: CsvMapping;
  specs: ResourceSpec[];
  existingIds: string[];
  existingExternalIds: string[];
  markedStale: ResourceSpec[];
  skippedRows: CsvRowSkip[];
}

export interface CsvImportResponse {
  sourceId: string;
  sourceName: string;
  importedAt: string;
  created: ResourceSpec[];
  updated: ResourceSpec[];
  skipped: ImportSkip[];
  markedStale: ResourceSpec[];
  skippedRows: CsvRowSkip[];
}

export interface SyncResponse {
  sourceId: string;
  syncedAt: string;
  created: ResourceSpec[];
  updated: ResourceSpec[];
  skipped: ImportSkip[];
  markedStale: ResourceSpec[];
}

export interface BuildInfo {
  status: "ok" | "degraded" | string;
  version: string;
  mode: string;
  sources: number;
  storage: "sqlite" | "demo" | string;
  managed: boolean;
}

export type Role = "admin" | "editor" | "viewer";

export type Permission =
  | "view"
  | "sources:manage"
  | "resources:manage"
  | "settings:manage"
  | "users:manage"
  | "reviews:write"
  | "reviews:approve"
  | "audit:read";

export interface User {
  id: string;
  username: string;
  displayName: string;
  email?: string;
  role: Role;
  source: "local" | "ldap" | string;
  enabled: boolean;
  lastLoginAt?: string;
  createdAt?: string;
  updatedAt?: string;
}

export interface AuthStatus {
  setupRequired: boolean;
  setupTokenRequired?: boolean;
  authenticated: boolean;
  authDisabled?: boolean;
  ldapEnabled: boolean;
  user?: User;
  permissions?: string[];
}

export interface AuditEvent {
  id: number;
  at: string;
  actorId?: string;
  actorName?: string;
  action: string;
  target?: string;
  detail?: string;
}

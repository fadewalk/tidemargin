import type {
  AuditEvent,
  AuthStatus,
  BuildInfo,
  ConnectorDescriptor,
  DiscoverResponse,
  ImportResponse,
  BatchBindRequest,
  BatchBindResponse,
  SyncResponse,
  CsvPreviewResponse,
  CsvImportResponse,
  CsvRequest,
  DataSource,
  HealthReport,
  Overview,
  Report,
  ReportArchiveMeta,
  Resource,
  ResourceSpec,
  SnapshotHistory,
  Review,
  Settings,
  SourceConfig,
  SourceView,
  TaskRun,
  WhatIfResponse,
  User,
  ReviewInput,
} from "./types";

export class ApiError extends Error {
  status: number;
  code?: string;

  constructor(message: string, status: number, code?: string) {
    super(message);
    this.name = "ApiError";
    this.status = status;
    this.code = code;
  }
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(path, {
    ...init,
    credentials: "same-origin",
    headers: { Accept: "application/json", ...(init?.body ? { "Content-Type": "application/json" } : {}), ...(init?.headers ?? {}) },
  });
  if (!res.ok) {
    let message = `${res.status} ${res.statusText}`;
    let code: string | undefined;
    try {
      const body = (await res.json()) as { error?: string; code?: string };
      if (body.error) message = body.error;
      code = body.code;
    } catch {
      // keep the HTTP status when the body is not JSON
    }
    if (res.status === 401 && !path.startsWith("/api/auth/")) {
      window.dispatchEvent(new CustomEvent("tidemargin:unauthorized"));
    }
    throw new ApiError(message, res.status, code);
  }
  if (res.status === 204) return undefined as T;
  return (await res.json()) as T;
}

function get<T>(path: string): Promise<T> {
  return request<T>(path);
}

function send<T>(path: string, method: "POST" | "PUT" | "DELETE", body?: unknown): Promise<T> {
  return request<T>(path, {
    method,
    body: body === undefined ? undefined : JSON.stringify(body),
  });
}

export const api = {
  health: () => get<BuildInfo>("/api/health"),
  overview: () => get<Overview>("/api/overview"),
  resources: (params = "") => get<Resource[]>(`/api/resources${params}`),
  resource: (id: string) => get<Resource>(`/api/resources/${encodeURIComponent(id)}`),
  resourceSnapshots: (id: string, days = 0) =>
    get<SnapshotHistory>(`/api/resources/${encodeURIComponent(id)}/snapshots${days > 0 ? `?days=${days}` : ""}`),
  reviews: (params = "") => get<Review[]>(`/api/reviews${params}`),
  review: (id: string) => get<Review>(`/api/reviews/${encodeURIComponent(id)}`),
  createReview: (body: ReviewInput) => send<Review>("/api/reviews", "POST", body),
  updateReview: (id: string, body: ReviewInput) =>
    send<Review>(`/api/reviews/${encodeURIComponent(id)}`, "PUT", body),
  transitionReview: (id: string, status: string, note = "") =>
    send<Review>(`/api/reviews/${encodeURIComponent(id)}/transition`, "POST", { status, note }),
  deleteReview: (id: string) => send<void>(`/api/reviews/${encodeURIComponent(id)}`, "DELETE"),
  report: () => get<Report>("/api/report"),
  reports: (limit = 20) => get<ReportArchiveMeta[]>(`/api/reports?limit=${limit}`),
  tasks: (limit = 50) => get<TaskRun[]>(`/api/tasks?limit=${limit}`),
  runTask: (kind = "snapshot_daily") => send<TaskRun>("/api/tasks/run", "POST", { kind }),
  sources: () => get<DataSource[]>("/api/sources"),
  whatIf: (resourceId: string, addCapacity: number, loadGrowthPct: number) =>
    send<WhatIfResponse>("/api/what-if", "POST", { resourceId, addCapacity, loadGrowthPct }),

  connectors: () => get<ConnectorDescriptor[]>("/api/connectors"),
  connections: () => get<SourceView[]>("/api/connections"),
  connection: (id: string) => get<SourceView>(`/api/connections/${encodeURIComponent(id)}`),
  createConnection: (body: SourceConfig) => send<SourceView>("/api/connections", "POST", body),
  updateConnection: (id: string, body: SourceConfig) =>
    send<SourceView>(`/api/connections/${encodeURIComponent(id)}`, "PUT", body),
  deleteConnection: (id: string) => send<void>(`/api/connections/${encodeURIComponent(id)}`, "DELETE"),
  testConnection: (body: SourceConfig) => send<HealthReport>("/api/connections/test", "POST", body),
  testStoredConnection: (id: string) =>
    send<HealthReport>(`/api/connections/${encodeURIComponent(id)}/test`, "POST"),
  discoverConnection: (id: string) =>
    get<DiscoverResponse>(`/api/connections/${encodeURIComponent(id)}/discover`),
  importDiscovered: (id: string, ids: string[]) =>
    send<ImportResponse>(`/api/connections/${encodeURIComponent(id)}/import`, "POST", { ids }),
  syncConnection: (id: string) =>
    send<SyncResponse>(`/api/connections/${encodeURIComponent(id)}/sync`, "POST"),
  previewCSV: (body: CsvRequest) =>
    send<CsvPreviewResponse>("/api/inventory/csv/preview", "POST", body),
  importCSV: (body: CsvRequest) =>
    send<CsvImportResponse>("/api/inventory/csv/import", "POST", body),

  resourceSpecs: () => get<ResourceSpec[]>("/api/resource-specs"),
  resourceSpec: (id: string) => get<ResourceSpec>(`/api/resource-specs/${encodeURIComponent(id)}`),
  createResourceSpec: (body: ResourceSpec) => send<ResourceSpec>("/api/resource-specs", "POST", body),
  updateResourceSpec: (id: string, body: ResourceSpec) =>
    send<ResourceSpec>(`/api/resource-specs/${encodeURIComponent(id)}`, "PUT", body),
  deleteResourceSpec: (id: string) => send<void>(`/api/resource-specs/${encodeURIComponent(id)}`, "DELETE"),
  batchBindResourceSpecs: (body: BatchBindRequest) =>
    send<BatchBindResponse>("/api/resource-specs/batch-bind", "POST", body),

  settings: () => get<Settings>("/api/settings"),
  saveSettings: (body: Settings) => send<Settings>("/api/settings", "PUT", body),
  reload: () => send<{ ok: boolean }>("/api/admin/reload", "POST"),

  authStatus: () => get<AuthStatus>("/api/auth/status"),
  login: (username: string, password: string, remember: boolean) =>
    send<{ user: User; expiresAt: string }>("/api/auth/login", "POST", { username, password, remember }),
  setup: (username: string, displayName: string, password: string, setupToken: string) =>
    send<{ user: User; expiresAt: string }>("/api/auth/setup", "POST", { username, displayName, password, setupToken }),
  logout: () => send<void>("/api/auth/logout", "POST"),

  users: () => get<User[]>("/api/users"),
  createUser: (body: { username: string; displayName: string; email: string; password: string; role: string }) =>
    send<User>("/api/users", "POST", body),
  updateUser: (id: string, body: { displayName: string; email: string; role: string; enabled: boolean }) =>
    send<User>(`/api/users/${encodeURIComponent(id)}`, "PUT", body),
  resetUserPassword: (id: string, password: string) =>
    send<void>(`/api/users/${encodeURIComponent(id)}/password`, "POST", { password }),
  deleteUser: (id: string) => send<void>(`/api/users/${encodeURIComponent(id)}`, "DELETE"),
  audit: (limit = 100) => get<AuditEvent[]>(`/api/audit?limit=${limit}`),
};

import type {
  DataSource,
  Overview,
  Report,
  Resource,
  Review,
  WhatIfResponse,
} from "./types";

async function get<T>(path: string): Promise<T> {
  const res = await fetch(path, { headers: { Accept: "application/json" } });
  if (!res.ok) {
    throw new Error(`${res.status} ${res.statusText}: ${path}`);
  }
  return (await res.json()) as T;
}

async function post<T>(path: string, body: unknown): Promise<T> {
  const res = await fetch(path, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  if (!res.ok) {
    throw new Error(`${res.status} ${res.statusText}: ${path}`);
  }
  return (await res.json()) as T;
}

export const api = {
  overview: () => get<Overview>("/api/overview"),
  resources: (params = "") => get<Resource[]>(`/api/resources${params}`),
  resource: (id: string) => get<Resource>(`/api/resources/${encodeURIComponent(id)}`),
  reviews: (params = "") => get<Review[]>(`/api/reviews${params}`),
  review: (id: string) => get<Review>(`/api/reviews/${encodeURIComponent(id)}`),
  report: () => get<Report>("/api/report"),
  sources: () => get<DataSource[]>("/api/sources"),
  whatIf: (resourceId: string, addCapacity: number, loadGrowthPct: number) =>
    post<WhatIfResponse>("/api/what-if", { resourceId, addCapacity, loadGrowthPct }),
};

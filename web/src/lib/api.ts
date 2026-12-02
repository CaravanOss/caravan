// Types and client for the Ward HTTP API (internal/server).

export type SyncStatus = "Synced" | "OutOfSync" | "Unknown";
export type HealthStatus = "Healthy" | "Progressing" | "Suspended" | "Unknown" | "Missing" | "Degraded";
export type Phase = "Running" | "Succeeded" | "Failed";

export interface Commit {
  sha: string;
  author: string;
  message: string;
  time: string;
}

export interface HealthReport {
  status: HealthStatus;
  message?: string;
}

export interface Change {
  path: string;
  type: "Added" | "Deleted" | "Edited";
  old?: string;
  new?: string;
  annotations?: string[];
}

export interface Allocations {
  desired: number;
  running: number;
  pending: number;
  failed: number;
  complete: number;
  lost: number;
  unhealthy: number;
}

export interface Deployment {
  id: string;
  status: string;
  description?: string;
  jobVersion: number;
  canPromote: boolean;
  desiredCanaries: number;
  desiredTotal: number;
  placed: number;
  healthy: number;
  unhealthy: number;
}

export interface Resource {
  kind: "Job";
  namespace: string;
  name: string;
  file?: string;
  type?: string;
  wave: number;
  hook?: string;
  sync: SyncStatus;
  health: HealthReport;
  managed: boolean;
  orphan?: boolean;
  ownedBy?: string;
  exists: boolean;
  version: number;
  changes?: Change[];
  impact?: string[];
  placementFailures?: string[];
  warnings?: string;
  allocations: Allocations;
  deployment?: Deployment;
}

export interface Step {
  resource: string;
  action: string;
  phase: Phase;
  message?: string;
  time: string;
}

export interface Operation {
  id: string;
  kind: string;
  phase: Phase;
  message: string;
  revision?: Commit;
  initiatedBy: string;
  startedAt: string;
  finishedAt?: string;
  steps: Step[];
  dryRun?: boolean;
}

export interface Condition {
  type: "Error" | "Warning";
  title: string;
  message: string;
}

export interface Application {
  name: string;
  project: string;
  source: { repo: string; revision: string; path: string; varFiles?: string[] };
  destination: { cluster: string; namespace: string };
  policy: { autoSync: boolean; prune: boolean; selfHeal: boolean };
  sync: { status: SyncStatus; target?: Commit; deployed?: Commit; changes: number };
  health: HealthReport;
  operation?: Operation;
  conditions: Condition[];
  resources: Resource[];
  refreshedAt?: string;
}

export interface Status {
  version: string;
  commit: string;
  authRequired: boolean;
  cluster: {
    address: string;
    region: string;
    version: string;
    leader: string;
    connected: boolean;
    error?: string;
  };
  applications: {
    total: number;
    synced: number;
    outOfSync: number;
    healthy: number;
    progressing: number;
    degraded: number;
  };
}

export interface SyncRequest {
  prune: boolean;
  dryRun: boolean;
  confirmPrune: boolean;
}

const TOKEN_KEY = "ward.token";

export function getToken(): string {
  return localStorage.getItem(TOKEN_KEY) ?? "";
}

export function setToken(token: string) {
  if (token) localStorage.setItem(TOKEN_KEY, token);
  else localStorage.removeItem(TOKEN_KEY);
}

export class ApiError extends Error {
  constructor(
    public status: number,
    public code: string,
    message: string,
  ) {
    super(message);
  }
}

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  const headers: Record<string, string> = { Accept: "application/json" };
  const token = getToken();
  if (token) headers.Authorization = `Bearer ${token}`;
  if (method !== "GET") headers["Content-Type"] = "application/json";

  let res: Response;
  try {
    res = await fetch(path, {
      method,
      headers,
      body: method === "GET" ? undefined : JSON.stringify(body ?? {}),
    });
  } catch {
    throw new ApiError(0, "network", "Cannot reach the Ward agent. Is it running?");
  }
  if (!res.ok) {
    let code = "error";
    let message = res.statusText;
    try {
      const data = await res.json();
      code = data.error?.code ?? code;
      message = data.error?.message ?? message;
    } catch {
      // Not JSON.
    }
    throw new ApiError(res.status, code, message);
  }
  return res.json() as Promise<T>;
}

const app = (name: string) => `/api/v1/applications/${encodeURIComponent(name)}`;

export const api = {
  status: () => request<Status>("GET", "/api/v1/status"),
  applications: () =>
    request<{ applications: Application[] }>("GET", "/api/v1/applications").then((r) => r.applications),
  application: (name: string) => request<Application>("GET", app(name)),
  history: (name: string) =>
    request<{ operations: Operation[] }>("GET", `${app(name)}/history`).then((r) => r.operations),
  refresh: (name: string) => request<unknown>("POST", `${app(name)}/refresh`),
  sync: (name: string, req: SyncRequest) =>
    request<{ operationId: string }>("POST", `${app(name)}/sync`, req),
  promote: (name: string, job: string) =>
    request<unknown>("POST", `${app(name)}/jobs/${encodeURIComponent(job)}/promote`),
};

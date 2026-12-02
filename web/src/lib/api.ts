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
  sync: {
    status: SyncStatus;
    target?: Commit;
    deployed?: Commit;
    changes: number;
    /** True after a rollback: target is the pinned commit, latest the newest one. */
    pinned?: boolean;
    latest?: Commit;
  };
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
  /** "ui": configured in this interface; "file": configured by a file, read-only here. */
  mode: "ui" | "file";
  externalUrl?: string;
  setupNeeded: boolean;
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
  prune?: boolean;
  dryRun?: boolean;
  confirmPrune?: boolean;
  /** A commit, branch or tag to deploy instead of the latest commit (rollback). */
  revision?: string;
}

/** Sent back unchanged, it keeps the secret stored by the agent. */
export const SECRET = "__secret__";

export interface ClusterDoc {
  name: string;
  address: string;
  token?: string;
  region: string;
  caCert: string;
  tlsServerName: string;
  tlsSkipVerify: boolean;
}

export interface SettingsDoc {
  pollInterval: string;
  webhookSecret?: string;
  stateNamespace: string;
  externalUrl: string;
  metricsToken?: string;
}

export interface CommitStatusDoc {
  provider: "" | "github" | "gitlab" | "gitea";
  token?: string;
  apiUrl: string;
  repository: string;
}

export interface RepositoryDoc {
  name: string;
  url: string;
  username: string;
  password?: string;
  sshKey?: string;
  commitStatus?: CommitStatusDoc;
}

export interface ApplicationDoc {
  name: string;
  project: string;
  repo: string;
  revision: string;
  path: string;
  include: string[];
  varFiles: string[];
  vars: Record<string, string>;
  namespace: string;
  autoSync: boolean;
  prune: boolean;
  selfHeal: boolean;
  createNamespace: boolean;
  adoptExisting: boolean;
  prunePurge: boolean;
  maxPrune: number;
  healthTimeout: string;
  retryLimit?: number;
  ignoreDifferences: { job: string; paths: string[] }[];
}

export type NotificationType = "slack" | "discord" | "webhook";

export interface NotificationDoc {
  name: string;
  type: NotificationType;
  url?: string;
  secret?: string;
  events: string[];
  applications: string[];
}

export interface ConfigDocument {
  cluster: ClusterDoc;
  settings: SettingsDoc;
  repositories: RepositoryDoc[];
  applications: ApplicationDoc[];
  notifications: NotificationDoc[];
}

export interface ConfigView {
  mode: "ui" | "file";
  file?: string;
  tokenFixed: boolean;
  events: string[];
  document: ConfigDocument;
}

export interface ClusterTest {
  address: string;
  region: string;
  version: string;
  leader: string;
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
const cfg = (kind: string, name?: string) => `/api/v1/config/${kind}${name ? "/" + encodeURIComponent(name) : ""}`;

export const configApi = {
  get: () => request<ConfigView>("GET", "/api/v1/config"),
  setCluster: (c: ClusterDoc) => request<ConfigView>("PUT", cfg("cluster"), c),
  testCluster: (c: ClusterDoc, stateNamespace?: string) => request<ClusterTest>("POST", cfg("cluster") + "/test", { ...c, stateNamespace }),
  setSettings: (s: SettingsDoc) => request<ConfigView>("PUT", cfg("settings"), s),
  putRepository: (name: string | undefined, r: RepositoryDoc) =>
    request<ConfigView>(name ? "PUT" : "POST", cfg("repositories", name), r),
  deleteRepository: (name: string) => request<ConfigView>("DELETE", cfg("repositories", name)),
  testRepository: (r: RepositoryDoc, revision?: string) => request<Commit>("POST", cfg("repositories") + "/test", { ...r, revision }),
  putApplication: (name: string | undefined, a: ApplicationDoc) =>
    request<ConfigView>(name ? "PUT" : "POST", cfg("applications", name), a),
  deleteApplication: (name: string, stopJobs: boolean) =>
    request<ConfigView>("DELETE", cfg("applications", name) + (stopJobs ? "?stopJobs=true" : "")),
  putNotification: (name: string | undefined, n: NotificationDoc) =>
    request<ConfigView>(name ? "PUT" : "POST", cfg("notifications", name), n),
  deleteNotification: (name: string) => request<ConfigView>("DELETE", cfg("notifications", name)),
  testNotification: (n: NotificationDoc) => request<{ status: string }>("POST", cfg("notifications") + "/test", n),
  rotateToken: () => request<{ token: string }>("POST", "/api/v1/config/token"),
};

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

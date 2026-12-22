// Client for the control plane API ("caravan server"). It speaks the Connect
// protocol with JSON, so no generated code is needed: field names are the
// lowerCamelCase of proto/caravan/v1, fields at their default value are
// omitted, and 64-bit integers are strings.
import { ApiError, getToken, type ApplicationDoc, type Phase, type RepositoryDoc, type Step, SECRET } from "./api";

export interface CpAgent {
  id: string;
  hostname?: string;
  version?: string;
  enrolledAt?: string;
  certificateExpiresAt?: string;
  lastSeenAt?: string;
  connected?: boolean;
  configVersion?: string;
  configError?: string;
}

export interface CpCluster {
  id: string;
  name: string;
  labels?: Record<string, string>;
  createdAt?: string;
  agents?: CpAgent[];
  configVersion?: string;
}

export interface CpApplicationStatus {
  name: string;
  cluster?: string;
  project?: string;
  namespace?: string;
  syncStatus?: string;
  healthStatus?: string;
  healthMessage?: string;
  targetRevision?: string;
  deployedRevision?: string;
  revisionMessage?: string;
  autoSync?: boolean;
  operationPhase?: string;
  operationMessage?: string;
  reportedAt?: string;
  /** Only when one application is asked for. */
  operation?: CpOperation;
}

export interface CpOperation {
  id: string;
  phase?: Phase;
  message?: string;
  dryRun?: boolean;
  finishedAt?: string;
  steps?: Partial<Step>[];
}

export interface CpSyncPolicy {
  autoSync?: boolean;
  prune?: boolean;
  selfHeal?: boolean;
  createNamespace?: boolean;
  adoptExisting?: boolean;
  prunePurge?: boolean;
  maxPrune?: number;
  healthTimeout?: string;
  retryLimit?: number;
}

export interface CpApplication {
  name: string;
  cluster?: string;
  project?: string;
  repo?: string;
  revision?: string;
  path?: string;
  include?: string[];
  varFiles?: string[];
  vars?: Record<string, string>;
  namespace?: string;
  syncPolicy?: CpSyncPolicy;
  ignoreDifferences?: { job?: string; paths?: string[] }[];
}

export interface CpRepository {
  name: string;
  url?: string;
  username?: string;
  password?: string;
  sshKey?: string;
  passwordSet?: boolean;
  sshKeySet?: boolean;
  commitStatus?: { provider?: string; apiUrl?: string; repository?: string; token?: string; tokenSet?: boolean };
}

/** What serves this interface: an agent, or a control plane. */
export interface ServerInfo {
  /** Not set by an agent. */
  controlPlane?: boolean;
  version: string;
  commit: string;
}

// Connect error codes and the HTTP statuses the interface reacts to.
const httpStatus: Record<string, number> = {
  unauthenticated: 401,
  permission_denied: 403,
  not_found: 404,
  already_exists: 409,
  invalid_argument: 400,
  failed_precondition: 412,
  deadline_exceeded: 504,
  unavailable: 503,
};

async function call<T>(service: string, method: string, body: unknown = {}): Promise<T> {
  const headers: Record<string, string> = { "Content-Type": "application/json", "Connect-Protocol-Version": "1" };
  const token = getToken();
  if (token) headers.Authorization = `Bearer ${token}`;
  let res: Response;
  try {
    res = await fetch(`/caravan.v1.${service}/${method}`, { method: "POST", headers, body: JSON.stringify(body) });
  } catch {
    throw new ApiError(0, "network", "Cannot reach the Caravan control plane. Is it running?");
  }
  if (!res.ok) {
    let code = "unknown";
    let message = res.statusText;
    try {
      const data = await res.json();
      code = data.code ?? code;
      message = data.message ?? message;
    } catch {
      // Not JSON.
    }
    throw new ApiError(httpStatus[code] ?? res.status, code, message.charAt(0).toUpperCase() + message.slice(1));
  }
  return res.json() as Promise<T>;
}

/** Asks the server what it is. An agent may require its token, a control plane does not. */
export async function serverInfo(): Promise<ServerInfo> {
  const token = getToken();
  let res: Response;
  try {
    res = await fetch("/api/v1/status", { headers: token ? { Authorization: `Bearer ${token}` } : {} });
  } catch {
    throw new ApiError(0, "network", "Cannot reach Caravan. Is it running?");
  }
  if (!res.ok) throw new ApiError(res.status, "error", res.statusText || `The server answered ${res.status}.`);
  return res.json();
}

const clusters = (m: string, b?: unknown) => call<any>("ClusterService", m, b); // eslint-disable-line @typescript-eslint/no-explicit-any
const apps = (m: string, b?: unknown) => call<any>("ApplicationService", m, b); // eslint-disable-line @typescript-eslint/no-explicit-any
const repos = (m: string, b?: unknown) => call<any>("RepositoryService", m, b); // eslint-disable-line @typescript-eslint/no-explicit-any

export const cp = {
  clusters: async (): Promise<CpCluster[]> => (await clusters("ListClusters")).clusters ?? [],
  cluster: async (name: string): Promise<CpCluster> => (await clusters("GetCluster", { name })).cluster,
  createCluster: async (name: string, labels: Record<string, string>): Promise<CpCluster> =>
    (await clusters("CreateCluster", { name, labels })).cluster,
  deleteCluster: (name: string) => clusters("DeleteCluster", { name }),
  enrollmentToken: async (cluster: string): Promise<{ token: string; expiresAt: string }> => clusters("CreateEnrollmentToken", { cluster }),
  statuses: async (cluster?: string): Promise<CpApplicationStatus[]> =>
    (await clusters("ListApplicationStatuses", { cluster: cluster ?? "" })).applications ?? [],
  /** The last operation of an application, with its steps. */
  operation: async (cluster: string, application: string): Promise<CpOperation | null> =>
    (await clusters("ListApplicationStatuses", { cluster, application })).applications?.[0]?.operation ?? null,
  sync: async (cluster: string, application: string, o: { prune?: boolean; confirmPrune?: boolean; dryRun?: boolean; revision?: string } = {}): Promise<string> =>
    (await clusters("SyncApplication", { cluster, application, ...o })).operationId ?? "",
  refresh: (cluster: string, application: string) => clusters("RefreshApplication", { cluster, application }),

  applications: async (cluster?: string): Promise<CpApplication[]> => (await apps("ListApplications", { cluster: cluster ?? "" })).applications ?? [],
  /** With createOnly, fails if the name is taken instead of replacing it. */
  putApplication: async (a: CpApplication, createOnly: boolean): Promise<CpApplication> =>
    (await apps("PutApplication", { application: a, createOnly })).application,
  deleteApplication: (name: string) => apps("DeleteApplication", { name }),

  repositories: async (): Promise<CpRepository[]> => (await repos("ListRepositories")).repositories ?? [],
  putRepository: async (r: CpRepository, createOnly: boolean): Promise<CpRepository> =>
    (await repos("PutRepository", { repository: r, createOnly })).repository,
  deleteRepository: (name: string) => repos("DeleteRepository", { name }),
};

// Conversions to and from the documents the shared forms edit.

export function toApplicationDoc(a: CpApplication): ApplicationDoc {
  const p = a.syncPolicy ?? {};
  return {
    name: a.name,
    project: a.project ?? "",
    repo: a.repo ?? "",
    revision: a.revision ?? "",
    path: a.path ?? "",
    include: a.include ?? [],
    varFiles: a.varFiles ?? [],
    vars: a.vars ?? {},
    namespace: a.namespace ?? "",
    autoSync: !!p.autoSync,
    prune: !!p.prune,
    selfHeal: !!p.selfHeal,
    createNamespace: !!p.createNamespace,
    adoptExisting: !!p.adoptExisting,
    prunePurge: !!p.prunePurge,
    maxPrune: p.maxPrune ?? 0,
    healthTimeout: p.healthTimeout ?? "",
    retryLimit: p.retryLimit,
    ignoreDifferences: (a.ignoreDifferences ?? []).map((r) => ({ job: r.job ?? "", paths: r.paths ?? [] })),
  };
}

export function fromApplicationDoc(d: ApplicationDoc, cluster: string): CpApplication {
  return {
    name: d.name,
    cluster,
    project: d.project,
    repo: d.repo,
    revision: d.revision,
    path: d.path,
    include: d.include,
    varFiles: d.varFiles,
    vars: d.vars,
    namespace: d.namespace,
    syncPolicy: {
      autoSync: d.autoSync,
      prune: d.prune,
      selfHeal: d.selfHeal,
      createNamespace: d.createNamespace,
      adoptExisting: d.adoptExisting,
      prunePurge: d.prunePurge,
      maxPrune: d.maxPrune,
      healthTimeout: d.healthTimeout,
      retryLimit: d.retryLimit,
    },
    ignoreDifferences: d.ignoreDifferences,
  };
}

/** A saved secret shows as SECRET in the forms, which keep it unless replaced. */
export function toRepositoryDoc(r: CpRepository): RepositoryDoc {
  return {
    name: r.name,
    url: r.url ?? "",
    username: r.username ?? "",
    password: r.passwordSet ? SECRET : "",
    sshKey: r.sshKeySet ? SECRET : "",
    commitStatus: r.commitStatus && {
      provider: (r.commitStatus.provider ?? "") as NonNullable<RepositoryDoc["commitStatus"]>["provider"],
      apiUrl: r.commitStatus.apiUrl ?? "",
      repository: r.commitStatus.repository ?? "",
      token: r.commitStatus.tokenSet ? SECRET : "",
    },
  };
}

/** An unset secret keeps the stored one; an empty one removes it. */
export function fromRepositoryDoc(d: RepositoryDoc): CpRepository {
  const secret = (v?: string) => (v === SECRET ? undefined : (v ?? ""));
  return {
    name: d.name,
    url: d.url,
    username: d.username,
    password: secret(d.password),
    sshKey: secret(d.sshKey),
    commitStatus: d.commitStatus && {
      provider: d.commitStatus.provider,
      apiUrl: d.commitStatus.apiUrl,
      repository: d.commitStatus.repository,
      token: secret(d.commitStatus.token),
    },
  };
}

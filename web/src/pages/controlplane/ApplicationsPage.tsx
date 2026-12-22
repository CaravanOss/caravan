// The applications of every cluster, with what their agents last reported.
import { RiAddLine, RiApps2Line, RiFlashlightFill, RiFolder3Line, RiGitCommitLine, RiRefreshLine, RiSearchLine, RiServerLine, RiUploadCloud2Line } from "@remixicon/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useMemo, useRef, useState } from "react";
import { Button } from "@/components/base/buttons/button";
import { Checkbox } from "@/components/base/checkbox/checkbox";
import { Kbd } from "@/components/base/kbd/kbd";
import { Modal, ModalBody, ModalFooter, ModalHeader } from "@/components/base/modal/modal";
import { Select, SelectItem } from "@/components/base/select/select";
import { toast } from "@/components/base/toast/toast";
import { errorMessage } from "@/components/caravan/form";
import { PageBody, TopBar } from "@/components/caravan/layout";
import { EmptyState, Notice, PageLoading, Time } from "@/components/caravan/ui";
import { cp, type CpApplication, type CpApplicationStatus, type CpCluster } from "@/lib/controlplane";
import type { Step } from "@/lib/api";
import { shortSha } from "@/lib/format";
import { useHotkeys } from "@/lib/hotkeys";
import { Link, useSearchParam } from "@/lib/router";
import { OperationSteps } from "../application/OperationSteps";
import { ErrorPanel } from "../ErrorPanel";
import { StatusBadges } from "./shared";

const key = (cluster = "", name = "") => `${cluster}/${name}`;

const linkButton =
  "inline-flex h-7 items-center gap-1 rounded-lg bg-button-primary px-2 text-body-2-medium text-text-white shadow-xs outline-none focus-visible:ring-2 focus-visible:ring-border-focus-ring";

export function CpApplicationsPage() {
  const apps = useQuery({ queryKey: ["cp", "applications"], queryFn: () => cp.applications(), refetchInterval: 10000 });
  const clusters = useQuery({ queryKey: ["cp", "clusters"], queryFn: cp.clusters, refetchInterval: 10000 });
  const statuses = useQuery({ queryKey: ["cp", "statuses"], queryFn: () => cp.statuses(), refetchInterval: 10000 });
  const [cluster, setCluster] = useSearchParam("cluster", "");
  const [search, setSearch] = useState("");
  const searchRef = useRef<HTMLInputElement>(null);
  useHotkeys({ "/": () => searchRef.current?.focus() });

  const reported = useMemo(() => new Map((statuses.data ?? []).map((s) => [key(s.cluster, s.name), s])), [statuses.data]);
  const visible = useMemo(() => {
    const q = search.trim().toLowerCase();
    return (apps.data ?? [])
      .filter((a) => !cluster || a.cluster === cluster)
      .filter((a) => !q || [a.name, a.cluster, a.project, a.namespace, a.path].some((v) => v?.toLowerCase().includes(q)))
      .sort((a, b) => a.name.localeCompare(b.name));
  }, [apps.data, cluster, search]);

  const loading = apps.isLoading || clusters.isLoading || statuses.isLoading;
  const failed = apps.data ? undefined : apps.error;
  const any = !!apps.data?.length;

  return (
    <>
      <TopBar
        actions={
          any ? (
            <Link to="/applications/new" title="New application (N)" className={linkButton}>
              <RiAddLine className="size-4" aria-hidden />
              New application
            </Link>
          ) : undefined
        }
      >
        <RiApps2Line className="size-4 text-foreground-icon-secondary" aria-hidden />
        <span className="text-text-primary">Applications</span>
      </TopBar>

      {loading && !failed && <PageLoading />}
      {failed && (
        <PageBody>
          <ErrorPanel error={failed} />
        </PageBody>
      )}

      {!loading && apps.data && !any && (
        <EmptyState
          icon={RiApps2Line}
          title="No application yet"
          className="py-20"
          action={
            clusters.data?.length === 0 ? (
              <Link to="/" className={linkButton}>
                Go to the clusters
              </Link>
            ) : (
              <Link to="/applications/new" className={linkButton}>
                <RiAddLine className="size-4" aria-hidden />
                New application
              </Link>
            )
          }
        >
          {clusters.data?.length === 0
            ? "Create a cluster and enrol its agent first, then choose what to deploy to it."
            : "An application deploys the Nomad job files of a Git folder to one cluster."}
        </EmptyState>
      )}

      {!loading && any && (
        <>
          <div className="flex flex-wrap items-center justify-between gap-3 border-b border-separator-border px-4 py-2 sm:px-5">
            <div className="w-full sm:w-56">
              <Select aria-label="Cluster" selectedKey={cluster || "__all"} onSelectionChange={(k) => setCluster(k === "__all" ? "" : String(k))}>
                {[
                  <SelectItem key="__all" id="__all">
                    All clusters
                  </SelectItem>,
                  ...(clusters.data ?? []).map((c) => (
                    <SelectItem key={c.name} id={c.name}>
                      {c.name}
                    </SelectItem>
                  )),
                ]}
              </Select>
            </div>
            <label className="flex h-7 w-full items-center gap-2 rounded-md border border-separator-border px-2 focus-within:border-accent-500 sm:w-64">
              <RiSearchLine className="size-3.5 shrink-0 text-foreground-icon-secondary" aria-hidden />
              <input
                ref={searchRef}
                type="search"
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                onKeyDown={(e) => e.key === "Escape" && (setSearch(""), e.currentTarget.blur())}
                placeholder="Filter by name, project, namespace…"
                aria-label="Filter applications"
                className="min-w-0 flex-1 bg-transparent text-body-2-regular text-text-primary outline-none placeholder:text-text-placeholder"
              />
              {!search && <Kbd className="px-1.5">/</Kbd>}
            </label>
          </div>

          {(statuses.error || clusters.error) && (
            <div className="px-4 pt-3 sm:px-5">
              <Notice tone="warning" title="The state of the applications may be out of date">
                {errorMessage(statuses.error ?? clusters.error)}
              </Notice>
            </div>
          )}

          {visible.length === 0 ? (
            <EmptyState icon={RiSearchLine} title="No application matches" className="py-20">
              {search ? "Try another search." : "This cluster has no application."}
            </EmptyState>
          ) : (
            <ul aria-label="Applications">
              {visible.map((a) => (
                <AppRow
                  key={key(a.cluster, a.name)}
                  app={a}
                  status={reported.get(key(a.cluster, a.name))}
                  statusKnown={!!statuses.data}
                  blocked={blockedReason(clusters.data, a.cluster)}
                />
              ))}
            </ul>
          )}
        </>
      )}
    </>
  );
}

/** Why the agent of a cluster cannot take commands, if it cannot. */
function blockedReason(clusters: CpCluster[] | undefined, name = ""): string | undefined {
  if (!clusters) return "The state of the cluster is unknown.";
  const agents = clusters.find((c) => c.name === name)?.agents ?? [];
  if (agents.some((a) => a.connected)) return undefined;
  return agents.length === 0 ? `No agent is enrolled in ${name}.` : `The agent of ${name} is not connected.`;
}

function summary(s: CpApplicationStatus): { text: string; error: boolean } {
  if (s.operationPhase === "Running") return { text: s.operationMessage || "Syncing…", error: false };
  if (s.operationPhase === "Failed") return { text: s.operationMessage || "The last sync failed.", error: true };
  if (s.healthMessage) return { text: s.healthMessage, error: s.healthStatus === "Degraded" };
  return { text: s.revisionMessage ?? "", error: false };
}

function AppRow({ app, status, statusKnown, blocked }: { app: CpApplication; status?: CpApplicationStatus; statusKnown: boolean; blocked?: string }) {
  const qc = useQueryClient();
  const [syncing, setSyncing] = useState(false);
  const cluster = app.cluster ?? "";
  const refresh = useMutation({
    mutationFn: () => cp.refresh(cluster, app.name),
    onSuccess: () => {
      toast("Refresh requested", { status: "success", description: `${app.name} · ${cluster}` });
      qc.invalidateQueries({ queryKey: ["cp"] });
    },
    onError: (e) => toast("The refresh failed", { status: "error", description: e.message }),
  });
  const sha = status?.deployedRevision || status?.targetRevision;
  const line = status && summary(status);

  return (
    <li className="flex flex-wrap items-center gap-x-4 gap-y-2 border-b border-separator-border px-4 py-2.5 transition-colors hover:bg-background-secondary-default sm:px-5">
      <div className="min-w-48 flex-1">
        <p className="flex flex-wrap items-center gap-2">
          <Link
            to={`/applications/${encodeURIComponent(app.name)}/settings`}
            title={`Settings of ${app.name}`}
            className="truncate rounded text-body-2-medium text-text-primary outline-none hover:underline focus-visible:ring-2 focus-visible:ring-border-focus-ring"
          >
            {app.name}
          </Link>
          {app.syncPolicy?.autoSync && (
            <span title="Auto-sync: new commits are deployed automatically" className="text-accent-500">
              <RiFlashlightFill className="size-3.5" aria-label="Auto-sync" />
            </span>
          )}
          <Link
            to={`/clusters/${encodeURIComponent(cluster)}`}
            title="Cluster"
            className="inline-flex h-5 items-center gap-1 rounded-full border border-separator-border px-2 text-caption-1-medium text-text-secondary hover:text-text-primary"
          >
            <RiServerLine className="size-3" aria-hidden />
            {cluster}
          </Link>
          <span className="inline-flex h-5 items-center gap-1 rounded-full border border-separator-border px-2 text-caption-1-medium text-text-secondary" title="Nomad namespace">
            <RiFolder3Line className="size-3" aria-hidden />
            {status?.namespace || app.namespace || "default"}
          </span>
        </p>
        {line?.text && (
          <p title={line.text} className={line.error ? "mt-1 line-clamp-2 text-caption-1-regular text-error" : "mt-1 line-clamp-1 text-caption-1-regular text-text-secondary"}>
            {line.text}
          </p>
        )}
        {(blocked || status) && (
          <p className="mt-0.5 text-caption-1-regular text-text-tertiary">
            {blocked} {status && <Time iso={status.reportedAt} prefix="Reported " />}
          </p>
        )}
      </div>
      {sha && (
        <span
          className="hidden items-center gap-1 font-mono text-caption-1-regular text-text-tertiary lg:flex"
          title={status?.deployedRevision ? "Deployed commit" : "Latest commit in Git"}
        >
          <RiGitCommitLine className="size-3.5 shrink-0" aria-hidden />
          {shortSha(sha)}
        </span>
      )}
      {statusKnown && <StatusBadges status={status} />}
      <span className="flex shrink-0 gap-1" title={blocked}>
        <Button
          size="small"
          variant="secondary"
          iconOnly
          aria-label={`Refresh ${app.name}`}
          title={blocked ?? "Compare Git and Nomad now"}
          leadingIcon={RiRefreshLine}
          disabled={!!blocked || refresh.isPending}
          onClick={() => refresh.mutate()}
        />
        <Button size="small" variant="secondary" leadingIcon={RiUploadCloud2Line} title={blocked} disabled={!!blocked} onClick={() => setSyncing(true)}>
          Sync
        </Button>
      </span>
      {syncing && <CpSyncDialog app={app} onClose={() => setSyncing(false)} />}
    </li>
  );
}

/** Confirms a sync. The control plane does not know which jobs it changes. */
function CpSyncDialog({ app, onClose }: { app: CpApplication; onClose: () => void }) {
  const qc = useQueryClient();
  const cluster = app.cluster ?? "";
  const [prune, setPrune] = useState(false);
  const [confirmPrune, setConfirmPrune] = useState(false);
  const [dryRun, setDryRun] = useState(false);
  const [preview, setPreview] = useState<string>();
  const sync = useMutation({
    mutationFn: () => cp.sync(cluster, app.name, { prune, confirmPrune: prune && confirmPrune, dryRun }),
    onSuccess: (id) => {
      qc.invalidateQueries({ queryKey: ["cp"] });
      if (dryRun) {
        setPreview(id);
        return;
      }
      toast("Sync started", { status: "success", description: `${app.name} · ${cluster}` });
      onClose();
    },
  });
  if (preview) {
    return (
      <PreviewDialog
        app={app}
        operation={preview}
        onBack={() => {
          setPreview(undefined);
          setDryRun(false);
        }}
        onClose={onClose}
      />
    );
  }
  const destructive = prune && !dryRun;
  return (
    <Modal isOpen onOpenChange={(o) => !o && onClose()} size="md" aria-label={`Sync ${app.name}`}>
      <ModalHeader
        icon={RiUploadCloud2Line}
        title={`Sync ${app.name}`}
        description={
          <>
            The agent of <strong className="text-text-primary">{cluster}</strong> will apply the latest commit of{" "}
            <strong className="text-text-primary">{app.revision || "the default branch"}</strong> to Nomad.
          </>
        }
      />
      <ModalBody>
        <div className="space-y-3 pt-2">
          <Option checked={prune} onChange={setPrune} label="Delete jobs removed from Git" hint="Stops them in Nomad, with their allocations." />
          {prune && (
            <div className="ps-6">
              <Option
                checked={confirmPrune}
                onChange={setConfirmPrune}
                label="Allow deletions over the safety limit"
                hint="Otherwise the sync fails if it would delete more jobs than the application's limit, or all of them because Git has none left."
              />
            </div>
          )}
          <Option checked={dryRun} onChange={setDryRun} label="Preview only (dry run)" hint="Shows what would happen without changing anything in Nomad." />
        </div>
        {destructive && (
          <Notice tone="error" className="mt-4">
            This sync will stop the jobs of {app.name} that are no longer in Git{confirmPrune ? ", however many there are" : ""}. Preview it first if unsure.
          </Notice>
        )}
        {sync.error && (
          <Notice tone="error" title="The sync could not start" className="mt-4">
            {errorMessage(sync.error)}
          </Notice>
        )}
      </ModalBody>
      <ModalFooter>
        <Button variant="secondary" size="small" onClick={onClose}>
          Cancel
        </Button>
        <Button variant={destructive ? "danger" : "primary"} size="small" leadingIcon={RiUploadCloud2Line} disabled={sync.isPending} onClick={() => sync.mutate()}>
          {sync.isPending ? "Starting…" : dryRun ? "Preview the sync" : "Sync now"}
        </Button>
      </ModalFooter>
    </Modal>
  );
}

/** Waits for a dry run to end on the agent, and shows what a sync would do. */
function PreviewDialog({ app, operation, onBack, onClose }: { app: CpApplication; operation: string; onBack: () => void; onClose: () => void }) {
  const cluster = app.cluster ?? "";
  const [late, setLate] = useState(false);
  const op = useQuery({
    queryKey: ["cp", "operation", cluster, app.name, operation],
    // The agent reports its last operation: an earlier one at first.
    queryFn: async () => {
      const last = await cp.operation(cluster, app.name);
      return last?.id === operation && last.finishedAt ? last : null;
    },
    refetchInterval: (q) => (q.state.data ? false : 1000),
    refetchOnWindowFocus: false,
  });
  const done = op.data;
  useEffect(() => {
    const timer = setTimeout(() => setLate(true), 30000);
    return () => clearTimeout(timer);
  }, []);
  const steps: Step[] = (done?.steps ?? []).map((s) => ({ resource: "", action: "", phase: "Succeeded", time: "", ...s }));
  return (
    <Modal isOpen onOpenChange={(o) => !o && onClose()} size="md" aria-label={`Preview of ${app.name}`}>
      <ModalHeader
        icon={RiUploadCloud2Line}
        title={`Preview of ${app.name}`}
        description={
          <>
            What a sync would do on <strong className="text-text-primary">{cluster}</strong>. Nothing was changed.
          </>
        }
      />
      <ModalBody>
        <div className="space-y-4 pt-2" aria-live="polite">
          {!done && !op.error && <p className="text-body-2-regular text-text-secondary">Waiting for the agent…</p>}
          {!done && op.error && <Notice tone="error">{errorMessage(op.error)}</Notice>}
          {!done && late && (
            <Notice tone="warning" title="The agent has not reported the result yet">
              It may be busy with another sync, or older than this control plane. The result is also in the application's history on the agent.
            </Notice>
          )}
          {done?.phase === "Failed" && (
            <Notice tone="error" title="The sync would fail">
              {done.message}
            </Notice>
          )}
          {done?.phase === "Succeeded" && steps.length === 0 && (
            <p className="text-body-2-regular text-text-secondary">Everything already matches Git: a sync would change nothing.</p>
          )}
          <OperationSteps steps={steps} />
        </div>
      </ModalBody>
      <ModalFooter>
        <Button variant="secondary" size="small" onClick={onClose}>
          Close
        </Button>
        <Button size="small" onClick={onBack}>
          Back to the sync
        </Button>
      </ModalFooter>
    </Modal>
  );
}

function Option({ checked, onChange, label, hint }: { checked: boolean; onChange: (v: boolean) => void; label: string; hint: string }) {
  return (
    <Checkbox isSelected={checked} onChange={onChange} className="items-start">
      <span className="flex flex-col">
        <span className="text-body-2-medium text-text-primary">{label}</span>
        <span className="text-body-2-regular text-text-secondary">{hint}</span>
      </span>
    </Checkbox>
  );
}

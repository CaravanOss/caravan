import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  RiArrowGoBackLine,
  RiArrowRightSLine,
  RiExternalLinkLine,
  RiSettings3Line,
  RiFlashlightFill,
  RiGitCommitLine,
  RiHistoryLine,
  RiRefreshLine,
  RiStackLine,
  RiUploadCloud2Line,
} from "@remixicon/react";
import { useEffect, useState, type ReactNode } from "react";
import { Tab, TabList, TabPanel, Tabs } from "@/components/base/tabs/tabs";
import { toast } from "@/components/base/toast/toast";
import { Button } from "@/components/base/buttons/button";
import { PageBody, TopBar } from "@/components/caravan/layout";
import { HealthBadge, StatusGlyph, SyncBadge, appState, appStates, phaseStyles, type Glyph } from "@/components/caravan/status";
import { Eyebrow, Notice, PageLoading, Time } from "@/components/caravan/ui";
import { api, ApiError, type Application, type Commit, type Operation } from "@/lib/api";
import { duration, initiator, shortSha } from "@/lib/format";
import { useHotkeys } from "@/lib/hotkeys";
import { Link, useRouter, useSearchParam } from "@/lib/router";
import { summarize, type Tone } from "@/lib/summary";
import { cx } from "@/utils/cx";
import { ChangesTab } from "./application/ChangesTab";
import { HistoryTab } from "./application/HistoryTab";
import { JobsTab } from "./application/JobsTab";
import { OperationSteps } from "./application/OperationSteps";
import { SyncDialog } from "./application/SyncDialog";
import { ErrorPanel } from "./ErrorPanel";

type TabId = "changes" | "jobs" | "history";

const toneGlyph: Record<Tone, Glyph> = { ok: "ok", info: "progress", warning: "pending", error: "error" };

export function ApplicationPage({ name }: { name: string }) {
  const qc = useQueryClient();
  const { navigate } = useRouter();
  const [tabParam, setTab] = useSearchParam("tab", "");
  const [syncParam, setSyncParam] = useSearchParam("sync", "");
  const [syncOpen, setSyncOpen] = useState(false);

  const app = useQuery({
    queryKey: ["application", name],
    queryFn: () => api.application(name),
    refetchInterval: (q) => (q.state.data?.operation?.phase === "Running" ? 1000 : 3000),
  });

  const refresh = useMutation({
    mutationFn: () => api.refresh(name),
    onSuccess: () => {
      toast("Comparing Git and Nomad…", { status: "information", duration: 2500 });
      setTimeout(() => qc.invalidateQueries({ queryKey: ["application", name] }), 1500);
    },
    onError: (e) => toast(e.message, { status: "error" }),
  });

  // "?sync=1" (from the command menu) opens the sync dialog.
  useEffect(() => {
    if (syncParam && app.data) {
      setSyncOpen(true);
      setSyncParam("");
    }
  }, [syncParam, app.data, setSyncParam]);

  const status = useQuery({ queryKey: ["status"], queryFn: api.status, staleTime: 30000 });
  // A managed agent shows them read-only.
  const showSettings = status.data?.mode === "ui" || status.data?.managed;

  const a = app.data;
  const running = a?.operation?.phase === "Running";
  const changes = a ? a.resources.filter((r) => r.sync === "OutOfSync").length : 0;
  const tab: TabId = tabParam === "changes" || tabParam === "jobs" || tabParam === "history" ? tabParam : changes > 0 ? "changes" : "jobs";

  useHotkeys(
    {
      s: () => !running && setSyncOpen(true),
      r: () => refresh.mutate(),
      "1": () => setTab("changes"),
      "2": () => setTab("jobs"),
      "3": () => setTab("history"),
      Escape: () => navigate("/"),
    },
    !!a,
  );

  if (app.isLoading) return <PageLoading />;
  if (app.error || !a) {
    const notFound = app.error instanceof ApiError && app.error.status === 404;
    return (
      <>
        <TopBar>
          <Crumbs name={name} />
        </TopBar>
        <PageBody>
          <ErrorPanel error={notFound ? new Error(`There is no application named "${name}".`) : app.error} />
        </PageBody>
      </>
    );
  }

  const state = appStates.find((s) => s.id === appState(a))!;
  const summary = summarize(a);

  return (
    <>
      <TopBar
        actions={
          <>
            {showSettings && (
              <Link
                to={`/applications/${encodeURIComponent(a.name)}/settings`}
                title="Application settings"
                aria-label="Application settings"
                className="grid size-7 place-items-center rounded-lg text-foreground-icon-secondary outline-none hover:bg-background-secondary-default hover:text-foreground-icon-primary focus-visible:ring-2 focus-visible:ring-border-focus-ring"
              >
                <RiSettings3Line className="size-4" aria-hidden />
              </Link>
            )}
            <Button
              variant="secondary"
              size="small"
              leadingIcon={RiRefreshLine}
              onClick={() => refresh.mutate()}
              disabled={refresh.isPending}
              title="Fetch Git and compare it with Nomad now (R)"
              className="h-7 text-body-2-medium"
            >
              Refresh
            </Button>
            <Button
              size="small"
              leadingIcon={RiUploadCloud2Line}
              disabled={running}
              onClick={() => setSyncOpen(true)}
              title="Apply the Git state to Nomad (S)"
              className="h-7 text-body-2-medium"
            >
              {running ? "Syncing…" : changes > 0 ? `Sync ${changes} change${changes > 1 ? "s" : ""}` : "Sync"}
            </Button>
          </>
        }
      >
        <Crumbs name={a.name} glyph={<StatusGlyph glyph={state.glyph} />} />
      </TopBar>

      <div className="flex flex-col lg:min-h-[calc(100%-3rem)] lg:flex-row">
        <div className="min-w-0 flex-1">
          <div className="mx-auto max-w-4xl px-4 py-6 sm:px-8">
            {/* Title and plain-language status */}
            <h1 className="text-title-2-semibold text-text-primary">{a.name}</h1>
            <p className="mt-1 text-body-regular text-text-secondary">
              Deploys <span className="text-text-primary">{a.source.path}</span> from Git to the{" "}
              <span className="text-text-primary">{a.destination.namespace}</span> namespace.
            </p>

            <div
              className={cx(
                "mt-5 flex items-start gap-3 rounded-lg border px-3.5 py-3",
                summary.tone === "error"
                  ? "border-error/30 bg-error/8"
                  : summary.tone === "warning"
                    ? "border-warn/30 bg-warn/8"
                    : summary.tone === "info"
                      ? "border-info/25 bg-info/8"
                      : "border-ok/25 bg-ok/8",
              )}
            >
              <span className="mt-0.5">
                <StatusGlyph glyph={toneGlyph[summary.tone]} />
              </span>
              <div className="min-w-0 flex-1">
                <p className="text-body-2-medium text-text-primary">{summary.text}</p>
                {a.health.message && summary.text !== a.health.message && a.health.status !== "Healthy" && (
                  <p className="mt-0.5 text-body-2-regular text-text-secondary">{a.health.message}</p>
                )}
              </div>
              {a.sync.status === "OutOfSync" && tab !== "changes" && !running && (
                <button type="button" onClick={() => setTab("changes")} className="shrink-0 cursor-pointer text-body-2-medium text-text-primary hover:underline">
                  Review changes
                </button>
              )}
            </div>

            {a.sync.pinned && a.sync.target && (
              <Notice
                tone="warning"
                className="mt-3"
                title={`Rolled back to commit ${shortSha(a.sync.target.sha)}`}
                action={
                  <Button size="small" variant="secondary" leadingIcon={RiArrowGoBackLine} disabled={running} onClick={() => setSyncOpen(true)} className="h-7">
                    Deploy the latest commit
                  </Button>
                }
              >
                Caravan keeps this commit deployed and does not deploy newer ones
                {a.sync.latest ? ` (latest: ${shortSha(a.sync.latest.sha)}, “${a.sync.latest.message}”)` : ""}.
              </Notice>
            )}

            {a.conditions.filter((c) => !c.title.startsWith("Rolled back to commit")).length > 0 && (
              <div className="mt-3 space-y-2">
                {a.conditions.filter((c) => !c.title.startsWith("Rolled back to commit")).map((c, i) => (
                  <Notice key={i} tone={c.type === "Error" ? "error" : "warning"} title={c.title}>
                    {c.message}
                  </Notice>
                ))}
              </div>
            )}

            {a.operation && <OperationCard op={a.operation} />}

            <Tabs selectedKey={tab} onSelectionChange={(k) => setTab(String(k))} className="mt-8">
              <TabList aria-label="Application details">
                <Tab id="changes" icon={RiGitCommitLine} count={changes > 0 ? changes : undefined}>
                  Changes
                </Tab>
                <Tab id="jobs" icon={RiStackLine} count={a.resources.length}>
                  Jobs
                </Tab>
                <Tab id="history" icon={RiHistoryLine}>
                  History
                </Tab>
              </TabList>
              <TabPanel id="changes">
                <ChangesTab app={a} onSync={() => setSyncOpen(true)} />
              </TabPanel>
              <TabPanel id="jobs">
                <JobsTab app={a} />
              </TabPanel>
              <TabPanel id="history">
                <HistoryTab app={a} />
              </TabPanel>
            </Tabs>
          </div>
        </div>

        <PropertiesPanel app={a} />
      </div>

      <SyncDialog app={a} open={syncOpen} onClose={() => setSyncOpen(false)} />
    </>
  );
}

function Crumbs({ name, glyph }: { name: string; glyph?: ReactNode }) {
  return (
    <>
      <Link to="/" className="rounded-md px-1 hover:bg-background-secondary-hover hover:text-text-primary">
        Applications
      </Link>
      <RiArrowRightSLine className="size-4 shrink-0 text-text-tertiary" aria-hidden />
      <span className="flex min-w-0 items-center gap-1.5 px-1 text-text-primary">
        {glyph}
        <span className="truncate">{name}</span>
      </span>
    </>
  );
}

/** The running sync step by step, or the outcome of the last one. */
function OperationCard({ op }: { op: Operation }) {
  const running = op.phase === "Running";
  const failed = op.phase === "Failed";
  const [open, setOpen] = useState(running || failed);
  useEffect(() => {
    if (running || failed) setOpen(true);
  }, [running, failed]);
  const what = op.dryRun ? "Dry run" : "Sync";
  const title = running ? `${what} in progress` : failed ? `${what} failed` : `${what} succeeded`;
  return (
    <section
      className={cx(
        "mt-3 rounded-lg border",
        running ? "border-info/30" : failed ? "border-error/30" : "border-separator-border",
      )}
    >
      <button type="button" onClick={() => setOpen(!open)} aria-expanded={open} className="flex w-full cursor-pointer items-center gap-3 px-3.5 py-2.5 text-start">
        <StatusGlyph glyph={phaseStyles[op.phase].glyph} />
        <span className="min-w-0 flex-1">
          <span className="text-body-2-medium text-text-primary">{title}</span>
          <span className="text-body-2-regular text-text-tertiary">
            {" · "}
            {initiator(op.initiatedBy)}
            {op.revision && (
              <>
                {" · "}
                <span className="font-mono">{shortSha(op.revision.sha)}</span>
              </>
            )}
            {" · "}
            {running ? `running for ${duration(op.startedAt)}` : <Time iso={op.finishedAt} />}
          </span>
          {failed && <span className="mt-0.5 block text-body-2-regular text-error">{op.message}</span>}
        </span>
        <RiArrowRightSLine className={cx("size-4 shrink-0 text-text-tertiary transition-transform", open && "rotate-90")} aria-hidden />
      </button>
      {open && op.steps.length > 0 && <OperationSteps steps={op.steps} className="border-t border-separator-border px-3.5 py-3" />}
    </section>
  );
}

/** Linear-style properties panel on the right. */
function PropertiesPanel({ app }: { app: Application }) {
  const sameCommit = app.sync.deployed && app.sync.target && app.sync.deployed.sha === app.sync.target.sha;
  const repoUrl = /^https?:\/\//.test(app.source.repo) ? app.source.repo.replace(/\.git$/, "") : undefined;
  return (
    <aside className="shrink-0 border-t border-separator-border bg-background-secondary-default/50 px-5 py-6 lg:w-80 lg:border-l lg:border-t-0">
      <div className="space-y-7">
        <Group title="Status">
          <Row label="Sync">
            <SyncBadge status={app.sync.status} />
          </Row>
          <Row label="Health">
            <HealthBadge status={app.health.status} />
          </Row>
          <Row label="Checked">
            <Time iso={app.refreshedAt} />
          </Row>
        </Group>

        <Group title="Sync policy">
          <Toggle on={app.policy.autoSync} label="Auto-sync" on_="New commits are deployed automatically." off="Changes are deployed only when someone syncs." />
          <Toggle on={app.policy.prune} label="Prune" on_="Jobs removed from Git are stopped automatically." off="Jobs removed from Git are stopped only by a sync with pruning." />
          <Toggle on={app.policy.selfHeal} label="Self-heal" on_="Changes made directly in Nomad are reverted." off="Changes made directly in Nomad are reported, not reverted." />
        </Group>

        <Group title="Source">
          <Row label="Repository">
            {repoUrl ? (
              <a href={repoUrl} target="_blank" rel="noreferrer" title={app.source.repo} className="inline-flex max-w-full items-center gap-1 hover:underline">
                <span className="truncate">{app.source.repo.replace(/^https?:\/\//, "").replace(/\.git$/, "")}</span>
                <RiExternalLinkLine className="size-3 shrink-0 text-text-tertiary" aria-hidden />
              </a>
            ) : (
              <span className="block truncate" title={app.source.repo}>
                {app.source.repo}
              </span>
            )}
          </Row>
          <Row label="Revision">
            <span className="font-mono text-caption-1-regular">{app.source.revision}</span>
          </Row>
          <Row label="Path">
            <span className="font-mono text-caption-1-regular">{app.source.path}</span>
          </Row>
          {app.source.varFiles && app.source.varFiles.length > 0 && (
            <Row label="Variables">
              <span className="font-mono text-caption-1-regular" title={app.source.varFiles.join(", ")}>
                {app.source.varFiles.map((f) => (f.startsWith(app.source.path + "/") ? f.slice(app.source.path.length + 1) : f)).join(", ")}
              </span>
            </Row>
          )}
        </Group>

        <Group title="Destination">
          <Row label="Cluster">{app.destination.cluster}</Row>
          <Row label="Namespace">{app.destination.namespace}</Row>
          <Row label="Project">{app.project}</Row>
        </Group>

        <Group title="Revisions">
          {app.sync.pinned ? (
            <>
              <CommitLine label="Pinned (rollback)" commit={app.sync.target} />
              <CommitLine label="Latest in Git" commit={app.sync.latest ?? app.sync.target} />
            </>
          ) : (
            <CommitLine label="Latest in Git" commit={app.sync.target} />
          )}
          <CommitLine label="Deployed" commit={app.sync.deployed} empty="Not synced yet" note={sameCommit ? (app.sync.pinned ? "Same as the pin" : "Same as Git") : undefined} />
        </Group>
      </div>
    </aside>
  );
}

function Group({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section>
      <Eyebrow className="mb-2">{title}</Eyebrow>
      <dl className="space-y-1">{children}</dl>
    </section>
  );
}

function Row({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="grid min-h-7 grid-cols-[6rem_1fr] items-center gap-2">
      <dt className="text-body-2-regular text-text-secondary">{label}</dt>
      <dd className="min-w-0 break-words text-body-2-regular text-text-primary">{children}</dd>
    </div>
  );
}

function Toggle({ on, label, on_, off }: { on: boolean; label: string; on_: string; off: string }) {
  return (
    <div className="grid min-h-7 grid-cols-[6rem_1fr] items-center gap-2" title={on ? on_ : off}>
      <dt className="text-body-2-regular text-text-secondary">{label}</dt>
      <dd className="flex items-center gap-1.5 text-body-2-regular">
        {on ? (
          <>
            <RiFlashlightFill className="size-3.5 text-accent-500" aria-hidden />
            <span className="text-text-primary">On</span>
          </>
        ) : (
          <>
            <span className="size-3.5 rounded-full border-[1.5px] border-dashed border-muted" aria-hidden />
            <span className="text-text-tertiary">Off</span>
          </>
        )}
      </dd>
    </div>
  );
}

function CommitLine({ label, commit, empty, note }: { label: string; commit?: Commit; empty?: string; note?: string }) {
  return (
    <div className="py-1">
      <dt className="text-body-2-regular text-text-secondary">{label}</dt>
      <dd className="mt-1 min-w-0">
        {commit ? (
          <div className="rounded-md border border-separator-border bg-background-full px-2.5 py-2">
            <p className="truncate text-body-2-medium text-text-primary" title={commit.message}>
              {commit.message || "(no message)"}
            </p>
            <p className="mt-0.5 flex flex-wrap items-center gap-x-1.5 text-caption-1-regular text-text-tertiary">
              <span className="font-mono">{shortSha(commit.sha)}</span>
              {commit.author && <span>· {commit.author}</span>}
              {commit.time && (
                <span>
                  · <Time iso={commit.time} />
                </span>
              )}
            </p>
            {note && <p className="mt-1 text-caption-1-medium text-ok">{note}</p>}
          </div>
        ) : (
          <p className="text-body-2-regular text-text-tertiary">{empty ?? "Unknown"}</p>
        )}
      </dd>
    </div>
  );
}


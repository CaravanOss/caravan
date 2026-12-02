import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  AlertTriangle,
  ArrowLeft,
  CheckCircle2,
  ChevronRight,
  Info,
  Loader2,
  RefreshCw,
  UploadCloud,
  XCircle,
} from "lucide-react";
import { useState } from "react";
import { PageHeader } from "../components/layout";
import { HealthBadge, SyncBadge } from "../components/status";
import { useToast } from "../components/toast";
import { Button, PageLoading, Tabs, cx } from "../components/ui";
import { api, ApiError, type Application, type Operation } from "../lib/api";
import { duration, initiator, timeAgo } from "../lib/format";
import { Link } from "../lib/router";
import { summarize, type Tone } from "../lib/summary";
import { ChangesTab } from "./application/ChangesTab";
import { HistoryTab } from "./application/HistoryTab";
import { JobsTab } from "./application/JobsTab";
import { OverviewTab } from "./application/OverviewTab";
import { SyncDialog } from "./application/SyncDialog";
import { ErrorPanel } from "./ErrorPanel";

type Tab = "overview" | "changes" | "jobs" | "history";

function initialTab(): Tab {
  const t = new URLSearchParams(window.location.search).get("tab");
  return t === "changes" || t === "jobs" || t === "history" ? t : "overview";
}

export function ApplicationPage({ name }: { name: string }) {
  const qc = useQueryClient();
  const toast = useToast();
  const [tab, setTabState] = useState<Tab>(initialTab);
  // Keep the tab in the URL so it can be shared and survives a reload.
  const setTab = (t: Tab) => {
    setTabState(t);
    const url = new URL(window.location.href);
    if (t === "overview") url.searchParams.delete("tab");
    else url.searchParams.set("tab", t);
    window.history.replaceState(null, "", url);
  };
  const [syncOpen, setSyncOpen] = useState(false);

  const app = useQuery({
    queryKey: ["application", name],
    queryFn: () => api.application(name),
    refetchInterval: (q) => (q.state.data?.operation?.phase === "Running" ? 1000 : 3000),
  });

  const refresh = useMutation({
    mutationFn: () => api.refresh(name),
    onSuccess: () => {
      toast("success", "Comparing Git and Nomad…");
      setTimeout(() => qc.invalidateQueries({ queryKey: ["application", name] }), 1500);
    },
    onError: (e) => toast("error", e.message),
  });

  if (app.isLoading) return <PageLoading />;
  if (app.error) {
    if (app.error instanceof ApiError && app.error.status === 404) {
      return (
        <>
          <BackLink />
          <ErrorPanel error={new Error(`There is no application named "${name}".`)} />
        </>
      );
    }
    return <ErrorPanel error={app.error} />;
  }
  const a = app.data!;
  const running = a.operation?.phase === "Running";
  const changes = a.resources.filter((r) => r.sync === "OutOfSync").length;

  return (
    <>
      <PageHeader
        title={a.name}
        description={
          <span>
            Deploys <span className="font-medium text-slate-800">{a.source.path}</span> from Git to namespace{" "}
            <span className="font-medium text-slate-800">{a.destination.namespace}</span>
          </span>
        }
        actions={
          <>
            <Button icon={<RefreshCw className="size-4" />} loading={refresh.isPending} onClick={() => refresh.mutate()} title="Fetch Git and compare it with Nomad now">
              Refresh
            </Button>
            <Button
              variant="primary"
              icon={<UploadCloud className="size-4" />}
              disabled={running}
              onClick={() => setSyncOpen(true)}
              title="Apply the Git state to Nomad"
            >
              {running ? "Syncing…" : changes > 0 ? `Sync ${changes} change${changes > 1 ? "s" : ""}` : "Sync"}
            </Button>
          </>
        }
      >
        <BackLink />
      </PageHeader>

      <div className="mb-6 flex flex-wrap items-center gap-2">
        <SyncBadge status={a.sync.status} />
        <HealthBadge status={a.health.status} />
        <span className="text-xs text-slate-500">Checked {timeAgo(a.refreshedAt)}</span>
      </div>

      <StatusBanner app={a} onReview={() => setTab("changes")} />
      {a.operation && <OperationPanel op={a.operation} />}

      <div className="mt-6">
        <Tabs<Tab>
          active={tab}
          onChange={setTab}
          tabs={[
            { id: "overview", label: "Overview" },
            { id: "changes", label: "Changes", count: changes, attention: changes > 0 },
            { id: "jobs", label: "Jobs", count: a.resources.length },
            { id: "history", label: "History" },
          ]}
        />
        <div className="mt-6">
          {tab === "overview" && <OverviewTab app={a} />}
          {tab === "changes" && <ChangesTab app={a} onSync={() => setSyncOpen(true)} />}
          {tab === "jobs" && <JobsTab app={a} />}
          {tab === "history" && <HistoryTab name={a.name} />}
        </div>
      </div>

      <SyncDialog app={a} open={syncOpen} onClose={() => setSyncOpen(false)} />
    </>
  );
}

function BackLink() {
  return (
    <Link to="/" className="mb-3 inline-flex items-center gap-1 text-sm text-slate-500 hover:text-slate-800">
      <ArrowLeft className="size-4" /> Applications
    </Link>
  );
}

const bannerStyles: Record<Tone, { box: string; icon: React.ReactNode }> = {
  ok: { box: "border-emerald-200 bg-emerald-50 text-emerald-900", icon: <CheckCircle2 className="size-5 text-emerald-600" /> },
  info: { box: "border-sky-200 bg-sky-50 text-sky-900", icon: <Info className="size-5 text-sky-600" /> },
  warning: { box: "border-amber-200 bg-amber-50 text-amber-900", icon: <AlertTriangle className="size-5 text-amber-600" /> },
  error: { box: "border-red-200 bg-red-50 text-red-900", icon: <XCircle className="size-5 text-red-600" /> },
};

/** Explains the state of the application in plain words, with the problems to fix. */
function StatusBanner({ app, onReview }: { app: Application; onReview: () => void }) {
  const summary = summarize(app);
  const style = bannerStyles[summary.tone];
  return (
    <div className="space-y-3">
      <div className={cx("flex items-start gap-3 rounded-xl border px-4 py-3", style.box)}>
        <span className="mt-0.5 shrink-0">{style.icon}</span>
        <div className="flex-1 text-sm">
          <p className="font-medium">{summary.text}</p>
          {app.health.message && summary.text !== app.health.message && app.health.status !== "Healthy" && (
            <p className="mt-1 opacity-80">{app.health.message}</p>
          )}
        </div>
        {app.sync.status === "OutOfSync" && (
          <button onClick={onReview} className="shrink-0 text-sm font-medium underline-offset-2 hover:underline">
            Review changes
          </button>
        )}
      </div>
      {app.conditions.map((c, i) => (
        <div
          key={i}
          className={cx(
            "flex items-start gap-3 rounded-xl border px-4 py-3 text-sm",
            c.type === "Error" ? "border-red-200 bg-white" : "border-amber-200 bg-white",
          )}
        >
          {c.type === "Error" ? (
            <XCircle className="mt-0.5 size-5 shrink-0 text-red-600" />
          ) : (
            <AlertTriangle className="mt-0.5 size-5 shrink-0 text-amber-500" />
          )}
          <div className="min-w-0">
            <p className="font-medium text-slate-900">{c.title}</p>
            <p className="mt-1 whitespace-pre-wrap break-words text-slate-600">{c.message}</p>
          </div>
        </div>
      ))}
    </div>
  );
}

/** Shows the running sync step by step, or the outcome of the last one. */
function OperationPanel({ op }: { op: Operation }) {
  const [open, setOpen] = useState(op.phase !== "Succeeded");
  const running = op.phase === "Running";
  const failed = op.phase === "Failed";
  if (!running && !failed && !open) {
    return (
      <button onClick={() => setOpen(true)} className="mt-3 flex items-center gap-2 text-sm text-slate-600 hover:text-slate-900">
        <CheckCircle2 className="size-4 text-emerald-600" />
        Last {op.dryRun ? "dry run" : "sync"} succeeded {timeAgo(op.finishedAt)} · {initiator(op.initiatedBy)}
        <ChevronRight className="size-4" />
      </button>
    );
  }
  return (
    <div
      className={cx(
        "mt-3 rounded-xl border bg-white",
        running ? "border-sky-200" : failed ? "border-red-200" : "border-slate-200",
      )}
    >
      <button onClick={() => setOpen(!open)} className="flex w-full items-center gap-3 px-4 py-3 text-left text-sm">
        {running ? (
          <Loader2 className="size-5 animate-spin text-sky-600" />
        ) : failed ? (
          <XCircle className="size-5 text-red-600" />
        ) : (
          <CheckCircle2 className="size-5 text-emerald-600" />
        )}
        <span className="flex-1">
          <span className="font-medium text-slate-900">
            {running ? "Sync in progress" : failed ? `${op.dryRun ? "Dry run" : "Sync"} failed` : `${op.dryRun ? "Dry run" : "Sync"} succeeded`}
          </span>
          <span className="text-slate-500">
            {" "}
            · {initiator(op.initiatedBy)} · {running ? `running for ${duration(op.startedAt)}` : timeAgo(op.finishedAt)}
          </span>
          {failed && <span className="mt-1 block text-red-700">{op.message}</span>}
        </span>
        <ChevronRight className={cx("size-4 text-slate-400 transition-transform", open && "rotate-90")} />
      </button>
      {open && op.steps.length > 0 && (
        <ol className="space-y-2 border-t border-slate-100 px-4 py-3">
          {op.steps.map((s, i) => (
            <li key={i} className="flex items-start gap-3 text-sm">
              {s.phase === "Running" ? (
                <Loader2 className="mt-0.5 size-4 shrink-0 animate-spin text-sky-600" />
              ) : s.phase === "Failed" ? (
                <XCircle className="mt-0.5 size-4 shrink-0 text-red-600" />
              ) : (
                <CheckCircle2 className="mt-0.5 size-4 shrink-0 text-emerald-600" />
              )}
              <span className="min-w-0">
                <span className="font-medium text-slate-800">{s.resource || "Application"}</span>{" "}
                <span className="text-slate-600">— {s.message}</span>
              </span>
            </li>
          ))}
        </ol>
      )}
    </div>
  );
}

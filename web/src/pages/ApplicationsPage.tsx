import { useQuery } from "@tanstack/react-query";
import { Boxes, FolderGit2, Search, Zap } from "lucide-react";
import { useMemo, useState } from "react";
import { PageHeader } from "../components/layout";
import { HealthBadge, SyncBadge } from "../components/status";
import { Code, EmptyState, PageLoading, cx } from "../components/ui";
import { api, type Application } from "../lib/api";
import { timeAgo } from "../lib/format";
import { Link } from "../lib/router";
import { summarize, toneText } from "../lib/summary";
import { ErrorPanel } from "./ErrorPanel";

type Filter = "all" | "attention" | "outOfSync" | "progressing" | "healthy";

const filters: { id: Filter; label: string; test: (a: Application) => boolean; tone: string }[] = [
  { id: "all", label: "All applications", test: () => true, tone: "text-slate-900" },
  {
    id: "attention",
    label: "Need attention",
    test: (a) => a.health.status === "Degraded" || a.health.status === "Missing" || a.conditions.some((c) => c.type === "Error"),
    tone: "text-red-600",
  },
  { id: "outOfSync", label: "Out of sync", test: (a) => a.sync.status === "OutOfSync", tone: "text-amber-600" },
  {
    id: "progressing",
    label: "Deploying",
    test: (a) => a.health.status === "Progressing" || a.health.status === "Suspended" || a.operation?.phase === "Running",
    tone: "text-sky-600",
  },
  {
    id: "healthy",
    label: "Healthy & synced",
    test: (a) => a.health.status === "Healthy" && a.sync.status === "Synced",
    tone: "text-emerald-600",
  },
];

export function ApplicationsPage() {
  const apps = useQuery({ queryKey: ["applications"], queryFn: api.applications, refetchInterval: 5000 });
  const [filter, setFilter] = useState<Filter>("all");
  const [search, setSearch] = useState("");

  const visible = useMemo(() => {
    const f = filters.find((x) => x.id === filter)!;
    const q = search.trim().toLowerCase();
    return (apps.data ?? []).filter(
      (a) =>
        f.test(a) &&
        (!q || a.name.includes(q) || a.destination.namespace.includes(q) || a.source.path.toLowerCase().includes(q)),
    );
  }, [apps.data, filter, search]);

  return (
    <>
      <PageHeader title="Applications" description="Ward keeps these applications running in Nomad exactly as they are described in Git." />

      {apps.isLoading && <PageLoading />}
      {apps.error && <ErrorPanel error={apps.error} />}

      {apps.data && apps.data.length === 0 && (
        <EmptyState icon={<Boxes className="size-6" />} title="No application yet">
          <p>
            Declare an <Code>application</Code> block in the agent configuration file, then restart the agent. See the{" "}
            <a className="font-medium text-indigo-600 hover:underline" href="https://github.com/Ward-Oss/ward#quick-start" target="_blank" rel="noreferrer">
              quick start
            </a>
            .
          </p>
        </EmptyState>
      )}

      {apps.data && apps.data.length > 0 && (
        <>
          <div className="mb-6 grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-5">
            {filters.map((f) => {
              const count = apps.data.filter(f.test).length;
              return (
                <button
                  key={f.id}
                  onClick={() => setFilter(f.id)}
                  aria-pressed={filter === f.id}
                  className={cx(
                    "rounded-xl border bg-white px-4 py-3 text-left shadow-sm transition",
                    filter === f.id ? "border-indigo-500 ring-2 ring-indigo-500/20" : "border-slate-200 hover:border-slate-300",
                  )}
                >
                  <div className={cx("text-2xl font-semibold", count === 0 ? "text-slate-300" : f.tone)}>{count}</div>
                  <div className="text-xs font-medium text-slate-600">{f.label}</div>
                </button>
              );
            })}
          </div>

          <div className="relative mb-4 max-w-sm">
            <Search className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-slate-400" />
            <input
              type="search"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder="Search by name, namespace or path"
              className="w-full rounded-lg border border-slate-300 bg-white py-2 pl-9 pr-3 text-sm placeholder:text-slate-400 focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-500/20"
            />
          </div>

          {visible.length === 0 ? (
            <p className="rounded-xl border border-dashed border-slate-300 bg-white py-10 text-center text-sm text-slate-500">
              No application matches this filter.
            </p>
          ) : (
            <ul className="grid gap-4 md:grid-cols-2">
              {visible.map((a) => (
                <li key={a.name}>
                  <AppCard app={a} />
                </li>
              ))}
            </ul>
          )}
        </>
      )}
    </>
  );
}

function AppCard({ app }: { app: Application }) {
  const summary = summarize(app);
  return (
    <Link
      to={`/applications/${encodeURIComponent(app.name)}`}
      className="group block h-full rounded-xl border border-slate-200 bg-white p-5 shadow-sm transition hover:border-indigo-300 hover:shadow-md"
    >
      <div className="flex items-start justify-between gap-3">
        <div className="min-w-0">
          <h2 className="truncate text-base font-semibold text-slate-900 group-hover:text-indigo-700">{app.name}</h2>
          <p className="mt-0.5 truncate text-xs text-slate-500">
            {app.destination.cluster} / {app.destination.namespace}
          </p>
        </div>
        {app.policy.autoSync && (
          <span className="inline-flex items-center gap-1 rounded-full bg-indigo-50 px-2 py-0.5 text-xs font-medium text-indigo-700" title="Changes in Git are applied automatically">
            <Zap className="size-3" /> Auto-sync
          </span>
        )}
      </div>

      <div className="mt-4 flex flex-wrap gap-2">
        <SyncBadge status={app.sync.status} />
        <HealthBadge status={app.health.status} />
      </div>

      <p className={cx("mt-3 line-clamp-2 text-sm", toneText[summary.tone])}>{summary.text}</p>

      <div className="mt-4 flex items-center justify-between gap-3 border-t border-slate-100 pt-3 text-xs text-slate-500">
        <span className="flex min-w-0 items-center gap-1.5">
          <FolderGit2 className="size-3.5 shrink-0" />
          <span className="truncate">
            {app.source.path} @ {app.source.revision}
          </span>
        </span>
        <span className="shrink-0">
          {app.operation ? `Last sync ${timeAgo(app.operation.finishedAt ?? app.operation.startedAt)}` : "Never synced"}
        </span>
      </div>
    </Link>
  );
}

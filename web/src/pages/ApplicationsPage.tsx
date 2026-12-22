import { useQuery } from "@tanstack/react-query";
import {
  RiAddLine,
  RiApps2Line,
  RiNodeTree,
  RiFlashlightFill,
  RiFolder3Line,
  RiGitCommitLine,
  RiKanbanView,
  RiListUnordered,
  RiSearchLine,
} from "@remixicon/react";
import { useEffect, useMemo, useRef, useState } from "react";
import { Counter } from "@/components/base/badges/counter";
import { Kbd } from "@/components/base/kbd/kbd";
import { GetStarted } from "@/components/caravan/get-started";
import { PageBody, TopBar } from "@/components/caravan/layout";
import { appState, appStates, StatusGlyph, type AppState } from "@/components/caravan/status";
import { EmptyState, PageLoading, Time } from "@/components/caravan/ui";
import { api, type Application } from "@/lib/api";
import { shortSha } from "@/lib/format";
import { useHotkeys } from "@/lib/hotkeys";
import { Link, useRouter, useSearchParam } from "@/lib/router";
import { summarize } from "@/lib/summary";
import { cx } from "@/utils/cx";
import { ApplicationsMap } from "./ApplicationsMap";
import { ErrorPanel } from "./ErrorPanel";

type View = "all" | "attention" | "outOfSync" | "deploying" | "healthy";

const views: { id: View; label: string; states: AppState[] | null }[] = [
  { id: "all", label: "All", states: null },
  { id: "attention", label: "Needs attention", states: ["attention"] },
  { id: "outOfSync", label: "Out of sync", states: ["outOfSync", "syncing"] },
  { id: "deploying", label: "Deploying", states: ["deploying", "syncing"] },
  { id: "healthy", label: "Healthy", states: ["healthy"] },
];

const viewTitles: Record<View, string> = {
  all: "All applications",
  attention: "Needs attention",
  outOfSync: "Out of sync",
  deploying: "Deploying",
  healthy: "Healthy",
};

export function ApplicationsPage() {
  const status = useQuery({ queryKey: ["status"], queryFn: api.status, staleTime: 30000 });
  const editable = status.data?.mode === "ui" && !status.data.managed;
  const { navigate } = useRouter();
  const apps = useQuery({ queryKey: ["applications"], queryFn: api.applications, refetchInterval: 5000 });
  const [viewParam, setView] = useSearchParam("view", "all");
  const [layout, setLayout] = useSearchParam("layout", "list");
  const view = (views.some((v) => v.id === viewParam) ? viewParam : "all") as View;
  const [search, setSearch] = useState("");
  const [cursor, setCursor] = useState(-1);
  const searchRef = useRef<HTMLInputElement>(null);

  const visible = useMemo(() => {
    const states = views.find((v) => v.id === view)!.states;
    const q = search.trim().toLowerCase();
    return (apps.data ?? [])
      .filter((a) => !states || states.includes(appState(a)))
      .filter(
        (a) =>
          !q ||
          a.name.toLowerCase().includes(q) ||
          a.project.toLowerCase().includes(q) ||
          a.destination.namespace.toLowerCase().includes(q) ||
          a.source.path.toLowerCase().includes(q),
      );
  }, [apps.data, view, search]);

  // Rows in display order (grouped), for keyboard navigation.
  const groups = useMemo(
    () =>
      appStates
        .map((s) => ({ ...s, apps: visible.filter((a) => appState(a) === s.id).sort((a, b) => a.name.localeCompare(b.name)) }))
        .filter((g) => g.apps.length > 0),
    [visible],
  );
  const ordered = useMemo(() => groups.flatMap((g) => g.apps), [groups]);

  useEffect(() => setCursor(-1), [view, search]);

  useHotkeys({
    "/": () => searchRef.current?.focus(),
    j: () => setCursor((c) => Math.min(c + 1, ordered.length - 1)),
    k: () => setCursor((c) => Math.max(c - 1, 0)),
    ArrowDown: () => setCursor((c) => Math.min(c + 1, ordered.length - 1)),
    ArrowUp: () => setCursor((c) => Math.max(c - 1, 0)),
    Enter: () => {
      const a = ordered[cursor];
      // Without a selection, Enter keeps its usual meaning (follow the focused link).
      if (!a || document.activeElement?.closest("a, button")) return false;
      navigate(`/applications/${encodeURIComponent(a.name)}`);
    },
  });

  useEffect(() => {
    if (cursor >= 0) document.querySelector(`[data-row="${cursor}"]`)?.scrollIntoView({ block: "nearest" });
  }, [cursor]);

  const counts = useMemo(() => {
    const all = apps.data ?? [];
    return Object.fromEntries(
      views.map((v) => [v.id, v.states ? all.filter((a) => v.states!.includes(appState(a))).length : all.length]),
    ) as Record<View, number>;
  }, [apps.data]);

  return (
    <>
      <TopBar
        actions={
          apps.data && apps.data.length > 0 ? (
            <>
              {editable && (
                <Link
                  to="/applications/new"
                  title="New application (N)"
                  className="inline-flex h-7 items-center gap-1 rounded-lg bg-button-primary px-2 text-body-2-medium text-text-white shadow-xs outline-none focus-visible:ring-2 focus-visible:ring-border-focus-ring"
                >
                  <RiAddLine className="size-4" aria-hidden />
                  New application
                </Link>
              )}
              <div role="group" aria-label="Layout" className="flex rounded-lg border border-separator-border p-0.5">
                {[
                  { id: "list", label: "List", Icon: RiListUnordered },
                  { id: "board", label: "Board", Icon: RiKanbanView },
                  { id: "map", label: "Map", Icon: RiNodeTree },
                ].map(({ id, label, Icon }) => (
                  <button
                    key={id}
                    type="button"
                    aria-pressed={layout === id}
                    title={`${label} layout`}
                    onClick={() => setLayout(id)}
                    className={cx(
                      "grid h-6 w-7 cursor-pointer place-items-center rounded-md",
                      layout === id ? "bg-background-tertiary-default text-foreground-icon-primary" : "text-foreground-icon-secondary hover:text-foreground-icon-primary",
                    )}
                  >
                    <Icon className="size-3.5" aria-hidden />
                  </button>
                ))}
              </div>
            </>
          ) : undefined
        }
      >
        <RiApps2Line className="size-4 text-foreground-icon-secondary" aria-hidden />
        <span className="text-text-primary">{viewTitles[view]}</span>
      </TopBar>

      {apps.isLoading && <PageLoading />}
      {apps.error && (
        <PageBody>
          <ErrorPanel error={apps.error} />
        </PageBody>
      )}

      {apps.data && apps.data.length === 0 && <GetStarted />}

      {apps.data && apps.data.length > 0 && (
        <>
          {/* View tabs and search, like Linear's view header */}
          <div className="flex flex-wrap items-center justify-between gap-3 border-b border-separator-border px-4 py-2 sm:px-5">
            <div role="tablist" aria-label="Filter" className="flex flex-wrap gap-1">
              {views.map((v) => (
                <button
                  key={v.id}
                  role="tab"
                  type="button"
                  aria-selected={view === v.id}
                  onClick={() => setView(v.id)}
                  className={cx(
                    "inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-md border px-2.5 text-body-2-medium transition-colors",
                    view === v.id
                      ? "border-separator-border-strong bg-background-tertiary-default text-text-primary"
                      : "border-transparent text-text-secondary hover:bg-background-secondary-hover hover:text-text-primary",
                  )}
                >
                  {v.label}
                  <span className={cx("tabular-nums", counts[v.id] === 0 ? "text-text-tertiary" : "text-text-secondary")}>{counts[v.id]}</span>
                </button>
              ))}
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

          {visible.length === 0 ? (
            <EmptyState icon={RiSearchLine} title="No application matches" className="py-20">
              {search ? "Try another search." : "Nothing is in this state right now."}
            </EmptyState>
          ) : layout === "board" ? (
            <Board groups={groups} />
          ) : layout === "map" ? (
            <ApplicationsMap apps={visible} status={status.data} />
          ) : (
            <div role="list" aria-label="Applications">
              {(() => {
                let index = -1;
                return groups.map((g) => (
                  <section key={g.id} aria-label={g.label}>
                    <h2 className="sticky top-12 z-10 flex h-9 items-center gap-2 border-b border-separator-border bg-background-secondary-default px-4 text-body-2-medium text-text-primary sm:px-5">
                      <StatusGlyph glyph={g.glyph} />
                      {g.label}
                      <span className="text-text-tertiary">{g.apps.length}</span>
                    </h2>
                    {g.apps.map((a) => {
                      index++;
                      return <AppRow key={a.name} app={a} index={index} active={index === cursor} />;
                    })}
                  </section>
                ));
              })()}
            </div>
          )}
        </>
      )}
    </>
  );
}

function AppRow({ app, index, active }: { app: Application; index: number; active: boolean }) {
  const summary = summarize(app);
  const state = appStates.find((s) => s.id === appState(app))!;
  const sha = app.sync.target?.sha;
  return (
    <Link
      to={`/applications/${encodeURIComponent(app.name)}`}
      role="listitem"
      data-row={index}
      className={cx(
        "group flex items-center gap-[var(--row-gap)] border-b border-separator-border px-4 py-[var(--row-py)] outline-none sm:px-5",
        "transition-colors hover:bg-background-secondary-default focus-visible:bg-background-secondary-default",
        active && "bg-background-secondary-default shadow-[inset_2px_0_0_var(--color-accent-500)]",
      )}
    >
      <span title={state.label}>
        <StatusGlyph glyph={state.glyph} />
      </span>
      <span className="w-44 shrink-0 truncate text-body-2-medium text-text-primary">{app.name}</span>
      <span
        className={cx(
          "min-w-0 flex-1 truncate text-body-2-regular",
          summary.tone === "error" ? "text-error" : summary.tone === "warning" ? "text-text-primary" : "text-text-secondary",
        )}
      >
        {summary.text}
      </span>
      <span className="hidden items-center gap-2 md:flex">
        {app.policy.autoSync && (
          <span title="Auto-sync: new commits are deployed automatically" className="text-accent-500">
            <RiFlashlightFill className="size-3.5" aria-label="Auto-sync" />
          </span>
        )}
        <span className="inline-flex h-5 items-center gap-1 rounded-full border border-separator-border px-2 text-caption-1-medium text-text-secondary" title="Project">
          {app.project}
        </span>
        <span className="inline-flex h-5 items-center gap-1 rounded-full border border-separator-border px-2 text-caption-1-medium text-text-secondary" title="Nomad namespace">
          <RiFolder3Line className="size-3" aria-hidden />
          {app.destination.namespace}
        </span>
      </span>
      <span className="hidden w-20 items-center gap-1 font-mono text-caption-1-regular text-text-tertiary lg:flex" title={app.sync.target ? `Latest commit in Git: ${app.sync.target.message}` : undefined}>
        {sha && (
          <>
            <RiGitCommitLine className="size-3.5 shrink-0" aria-hidden />
            {shortSha(sha)}
          </>
        )}
      </span>
      <Time
        iso={app.operation?.finishedAt ?? app.operation?.startedAt}
        empty="never synced"
        className="hidden w-28 shrink-0 text-right text-caption-1-regular text-text-tertiary sm:block"
      />
    </Link>
  );
}

function Board({ groups }: { groups: { id: AppState; label: string; glyph: Parameters<typeof StatusGlyph>[0]["glyph"]; apps: Application[] }[] }) {
  return (
    <div className="flex gap-3 overflow-x-auto p-4 sm:p-5">
      {groups.map((g) => (
        <section key={g.id} aria-label={g.label} className="flex w-72 shrink-0 flex-col gap-2">
          <h2 className="flex h-8 items-center gap-2 px-1 text-body-2-medium text-text-primary">
            <StatusGlyph glyph={g.glyph} />
            {g.label}
            <Counter>{g.apps.length}</Counter>
          </h2>
          {g.apps.map((a) => {
            const summary = summarize(a);
            return (
              <Link
                key={a.name}
                to={`/applications/${encodeURIComponent(a.name)}`}
                className="flex flex-col gap-2 rounded-lg border border-separator-border bg-background-full p-3 shadow-card outline-none transition-colors hover:border-separator-border-strong focus-visible:ring-2 focus-visible:ring-border-focus-ring"
              >
                <span className="flex items-center justify-between gap-2">
                  <span className="truncate text-body-2-medium text-text-primary">{a.name}</span>
                  {a.policy.autoSync && <RiFlashlightFill className="size-3.5 shrink-0 text-accent-500" aria-label="Auto-sync" />}
                </span>
                <span className={cx("line-clamp-2 text-caption-1-regular", summary.tone === "error" ? "text-error" : "text-text-secondary")}>
                  {summary.text}
                </span>
                <span className="flex items-center justify-between gap-2 text-caption-1-regular text-text-tertiary">
                  <span className="truncate">
                    {a.project} · {a.destination.namespace}
                  </span>
                  <Time iso={a.operation?.finishedAt ?? a.operation?.startedAt} empty="never synced" className="shrink-0" />
                </span>
              </Link>
            );
          })}
        </section>
      ))}
    </div>
  );
}

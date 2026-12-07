// The map: Git repositories on the left, Caravan in the middle, the
// applications in the Nomad cluster on the right. Edges show what is moving:
// a sync in progress, a commit waiting to be deployed, an application failing.
import {
  RiFlashlightFill,
  RiFolder3Line,
  RiGitBranchLine,
  RiGitCommitLine,
  RiGithubFill,
  RiGitlabFill,
  RiGitRepositoryLine,
  RiPulseLine,
  RiStackLine,
} from "@remixicon/react";
import { useLayoutEffect, useMemo, useRef, useState, type ComponentType } from "react";
import { appState, appStates, phaseStyles, StatusGlyph, type AppState } from "@/components/caravan/status";
import { Logo } from "@/components/caravan/sidebar";
import { Time } from "@/components/caravan/ui";
import type { Application, Commit, Status } from "@/lib/api";
import { plural, shortSha } from "@/lib/format";
import { Link } from "@/lib/router";
import { cx } from "@/utils/cx";

type Tone = "idle" | "hot" | "info" | "warn" | "error";

const toneOf: Record<AppState, Tone> = {
  syncing: "hot",
  deploying: "info",
  outOfSync: "warn",
  attention: "error",
  healthy: "idle",
  unknown: "idle",
};
const toneRank: Record<Tone, number> = { idle: 0, info: 1, warn: 2, hot: 3, error: 4 };

const nodeRing: Record<Tone, string> = {
  idle: "border-separator-border",
  hot: "border-accent-500/60 shadow-[0_0_0_4px_color-mix(in_oklab,var(--color-accent-500)_12%,transparent)]",
  info: "border-info/50 shadow-[0_0_0_4px_color-mix(in_oklab,var(--color-info)_10%,transparent)]",
  warn: "border-warn/55 shadow-[0_0_0_4px_color-mix(in_oklab,var(--color-warn)_10%,transparent)]",
  error: "border-error/55 shadow-[0_0_0_4px_color-mix(in_oklab,var(--color-error)_10%,transparent)]",
};

interface Repo {
  url: string;
  name: string;
  Icon: ComponentType<{ className?: string }>;
  revisions: string[];
  latest?: Commit;
  apps: Application[];
  tone: Tone;
}

function repoName(url: string): string {
  return url
    .replace(/^[a-z+]+:\/\//, "")
    .replace(/^[^@/]+@/, "")
    .replace(/^[^/:]+[/:]/, "")
    .replace(/\.git$/, "");
}

function repoIcon(url: string) {
  if (/github\.com/i.test(url)) return RiGithubFill;
  if (/gitlab/i.test(url)) return RiGitlabFill;
  return RiGitRepositoryLine;
}

const newest = (a?: Commit, b?: Commit) => (!a ? b : !b ? a : new Date(b.time) > new Date(a.time) ? b : a);

function allocations(a: Application) {
  let running = 0;
  let desired = 0;
  for (const r of a.resources) {
    running += r.allocations.running;
    desired += r.allocations.desired;
  }
  return { running, desired };
}

interface Edge {
  id: string;
  d: string;
  tone: Tone;
  app?: string;
  repo?: string;
}

export function ApplicationsMap({ apps, status }: { apps: Application[]; status?: Status }) {
  const canvas = useRef<HTMLDivElement>(null);
  const hub = useRef<HTMLDivElement>(null);
  const [edges, setEdges] = useState<Edge[]>([]);
  const [size, setSize] = useState({ w: 0, h: 0 });
  const [hover, setHover] = useState<{ app?: string; repo?: string } | null>(null);

  const sorted = useMemo(() => {
    const rank = (a: Application) => appStates.findIndex((s) => s.id === appState(a));
    return [...apps].sort((a, b) => rank(a) - rank(b) || a.name.localeCompare(b.name));
  }, [apps]);

  const repos = useMemo<Repo[]>(() => {
    const byUrl = new Map<string, Repo>();
    for (const a of sorted) {
      let r = byUrl.get(a.source.repo);
      if (!r) {
        r = { url: a.source.repo, name: repoName(a.source.repo), Icon: repoIcon(a.source.repo), revisions: [], apps: [], tone: "idle" };
        byUrl.set(a.source.repo, r);
      }
      r.apps.push(a);
      if (!r.revisions.includes(a.source.revision)) r.revisions.push(a.source.revision);
      r.latest = newest(r.latest, a.sync.latest ?? a.sync.target);
      const t = toneOf[appState(a)];
      if (toneRank[t] > toneRank[r.tone]) r.tone = t;
    }
    return [...byUrl.values()];
  }, [sorted]);

  const activity = useMemo(
    () =>
      apps
        .filter((a) => a.operation)
        .map((a) => ({ app: a.name, op: a.operation! }))
        .sort((x, y) => new Date(y.op.startedAt).getTime() - new Date(x.op.startedAt).getTime())
        .slice(0, 4),
    [apps],
  );

  const counts = useMemo(() => {
    const c = { syncing: 0, outOfSync: 0, attention: 0 };
    for (const a of apps) {
      const s = appState(a);
      if (s === "syncing") c.syncing++;
      else if (s === "outOfSync") c.outOfSync++;
      else if (s === "attention") c.attention++;
    }
    return c;
  }, [apps]);

  // Draw the edges between the cards once they are laid out, and again
  // whenever the canvas changes size.
  useLayoutEffect(() => {
    const root = canvas.current;
    const center = hub.current;
    if (!root || !center) return;
    const draw = () => {
      const box = root.getBoundingClientRect();
      const rel = (el: Element) => {
        const r = el.getBoundingClientRect();
        return { l: r.left - box.left, r: r.right - box.left, t: r.top - box.top, b: r.bottom - box.top, cy: r.top - box.top + r.height / 2 };
      };
      const curve = (x1: number, y1: number, x2: number, y2: number) => {
        const dx = Math.max(40, (x2 - x1) / 2);
        return `M${x1} ${y1} C${x1 + dx} ${y1}, ${x2 - dx} ${y2}, ${x2} ${y2}`;
      };
      const h = rel(center);
      const hubH = h.b - h.t;
      const next: Edge[] = [];
      repos.forEach((repo, i) => {
        const el = root.querySelector(`[data-repo="${CSS.escape(repo.url)}"]`);
        if (!el) return;
        const r = rel(el);
        const y2 = h.cy + (i - (repos.length - 1) / 2) * Math.min(12, hubH / (repos.length + 1));
        next.push({ id: `r:${repo.url}`, d: curve(r.r, r.cy, h.l, y2), tone: repo.tone, repo: repo.url });
      });
      sorted.forEach((a, i) => {
        const el = root.querySelector(`[data-app="${CSS.escape(a.name)}"]`);
        if (!el) return;
        const r = rel(el);
        const y1 = h.cy + (i - (sorted.length - 1) / 2) * Math.min(10, hubH / (sorted.length + 1));
        next.push({ id: `a:${a.name}`, d: curve(h.r, y1, r.l, r.cy), tone: toneOf[appState(a)], app: a.name, repo: a.source.repo });
      });
      setEdges(next);
      setSize({ w: root.scrollWidth, h: root.scrollHeight });
    };
    draw();
    const ro = new ResizeObserver(draw);
    ro.observe(root);
    return () => ro.disconnect();
  }, [repos, sorted]);

  const focused = (e: Edge) => !hover || (hover.app ? e.app === hover.app || (e.repo === hover.repo && !e.app) : e.repo === hover.repo);

  return (
    <div className="caravan-map overflow-x-auto">
      <div
        ref={canvas}
        className="relative grid min-w-[960px] grid-cols-[minmax(230px,270px)_1fr_minmax(300px,340px)] items-center gap-x-20 px-6 py-10 sm:px-8"
      >
        {/* edges */}
        <svg className="pointer-events-none absolute inset-0 overflow-visible" width={size.w} height={size.h} aria-hidden>
          {edges.map((e) => (
            <g key={e.id} data-tone={e.tone} className={cx("caravan-map-edge", hover && (focused(e) ? "is-focus" : "is-dim"))}>
              <path d={e.d} />
              {(e.tone === "hot" || e.tone === "info") && (
                <circle r="3">
                  <animateMotion dur={e.tone === "hot" ? "1.2s" : "2.4s"} repeatCount="indefinite" path={e.d} />
                </circle>
              )}
            </g>
          ))}
        </svg>

        {/* repositories */}
        <div className="relative z-10 flex flex-col gap-4">
          {repos.map((r) => (
            <div
              key={r.url}
              data-repo={r.url}
              onMouseEnter={() => setHover({ repo: r.url })}
              onMouseLeave={() => setHover(null)}
              className={cx("rounded-xl border bg-background-full p-3.5 shadow-card transition-[border-color,box-shadow] duration-300", nodeRing[r.tone === "warn" ? "warn" : "idle"])}
            >
              <div className="flex items-center gap-2">
                <r.Icon className="size-4 shrink-0 text-foreground-icon-secondary" />
                <span className="truncate text-body-2-medium text-text-primary" title={r.url}>
                  {r.name}
                </span>
              </div>
              <div className="mt-2.5 flex flex-wrap items-center gap-1.5">
                {r.revisions.map((rev) => (
                  <span key={rev} className="inline-flex h-5 items-center gap-1 rounded-md bg-background-secondary-default px-1.5 font-mono text-caption-2-medium text-text-secondary">
                    <RiGitBranchLine className="size-3" aria-hidden />
                    {rev}
                  </span>
                ))}
                {r.latest && (
                  <span className="inline-flex items-center gap-1 font-mono text-caption-2-medium text-text-tertiary">
                    <RiGitCommitLine className="size-3" aria-hidden />
                    {shortSha(r.latest.sha)}
                  </span>
                )}
              </div>
              {r.latest && (
                <p className="mt-2 truncate text-caption-1-regular text-text-secondary" title={r.latest.message}>
                  {r.latest.message.split("\n")[0]}
                </p>
              )}
              <p className="mt-1 text-caption-2-regular text-text-tertiary">
                {plural(r.apps.length, "application")}
                {r.latest && (
                  <>
                    {" · "}
                    <Time iso={r.latest.time} />
                  </>
                )}
              </p>
            </div>
          ))}
        </div>

        {/* Caravan and the activity */}
        <div className="relative z-10 flex flex-col items-center gap-6">
          <div ref={hub} className="relative w-60 rounded-xl border border-accent-500/50 bg-background-full p-3.5 shadow-[0_0_0_4px_color-mix(in_oklab,var(--color-accent-500)_10%,transparent),0_8px_28px_-12px_color-mix(in_oklab,var(--color-accent-500)_60%,transparent)]">
            <div className="flex items-center gap-2.5">
              <Logo className="h-6 w-9" />
              <span className="text-body-2-semibold text-text-primary">Caravan</span>
              {status?.version && <span className="ml-auto font-mono text-caption-2-regular text-text-tertiary">{status.version}</span>}
            </div>
            <p className="mt-2.5 flex items-center gap-2 text-caption-1-regular text-text-secondary">
              <StatusGlyph glyph={counts.syncing ? "running" : counts.attention ? "error" : counts.outOfSync ? "pending" : "ok"} />
              {counts.syncing
                ? `Syncing ${plural(counts.syncing, "application")}`
                : counts.attention
                  ? `${plural(counts.attention, "application")} need${counts.attention === 1 ? "s" : ""} attention`
                  : counts.outOfSync
                    ? `${counts.outOfSync} out of sync`
                    : `Watching ${plural(apps.length, "application")}`}
            </p>
          </div>

          {activity.length > 0 && (
            <div className="w-72 rounded-xl border border-separator-border bg-background-full/90 p-3 shadow-card backdrop-blur">
              <p className="mb-1.5 flex items-center gap-1.5 text-caption-1-medium text-text-primary">
                <RiPulseLine className="size-3.5 text-foreground-icon-secondary" aria-hidden />
                Activity
              </p>
              <ul className="flex flex-col gap-1.5">
                {activity.map(({ app, op }) => (
                  <li key={op.id} className="caravan-map-row flex items-center gap-2 text-caption-1-regular text-text-secondary">
                    <StatusGlyph glyph={phaseStyles[op.phase].glyph} className="size-3" />
                    <Link to={`/applications/${encodeURIComponent(app)}`} className="shrink-0 font-medium text-text-primary hover:underline">
                      {app}
                    </Link>
                    <span className="min-w-0 flex-1 truncate font-mono text-caption-2-regular text-text-tertiary" title={op.message}>
                      {op.phase === "Running" ? <span className="font-sans text-caption-1-regular text-info">syncing</span> : op.phase === "Failed" ? <span className="font-sans text-caption-1-regular text-error">failed</span> : op.revision && shortSha(op.revision.sha)}
                    </span>
                    <Time iso={op.finishedAt ?? op.startedAt} className="shrink-0 text-caption-2-regular text-text-tertiary" />
                  </li>
                ))}
              </ul>
            </div>
          )}
        </div>

        {/* the Nomad cluster and its applications */}
        <div className="relative z-10 rounded-2xl border border-dashed border-separator-border-strong bg-background-secondary-default/40 px-3 pb-3 pt-6">
          <span className="absolute -top-3 left-4 inline-flex h-6 items-center gap-1.5 rounded-md border border-separator-border bg-background-full px-2 font-mono text-caption-2-medium text-text-secondary">
            <span className={cx("size-2 rotate-45 rounded-[2px]", status?.cluster.connected === false ? "bg-error" : "bg-ok")} aria-hidden />
            nomad · {status?.cluster.region || "global"}
          </span>
          <div className="flex flex-col gap-3">
            {sorted.map((a) => {
              const state = appStates.find((s) => s.id === appState(a))!;
              const tone = toneOf[state.id];
              const { running, desired } = allocations(a);
              return (
                <Link
                  key={a.name}
                  to={`/applications/${encodeURIComponent(a.name)}`}
                  data-app={a.name}
                  onMouseEnter={() => setHover({ app: a.name, repo: a.source.repo })}
                  onMouseLeave={() => setHover(null)}
                  onFocus={() => setHover({ app: a.name, repo: a.source.repo })}
                  onBlur={() => setHover(null)}
                  className={cx(
                    "group block rounded-xl border bg-background-full p-3.5 shadow-card outline-none transition-[border-color,box-shadow,transform] duration-300",
                    "hover:-translate-y-px focus-visible:ring-2 focus-visible:ring-border-focus-ring",
                    nodeRing[tone],
                  )}
                >
                  <div className="flex items-center gap-2">
                    <RiStackLine className="size-4 shrink-0 text-foreground-icon-secondary" aria-hidden />
                    <span className="truncate text-body-2-medium text-text-primary">{a.name}</span>
                    {a.policy.autoSync && <RiFlashlightFill className="size-3.5 shrink-0 text-accent-500" aria-label="Auto-sync" />}
                    <span className="ml-auto inline-flex h-5 shrink-0 items-center gap-1 rounded-md bg-background-secondary-default px-1.5 font-mono text-caption-2-medium text-text-tertiary" title="Nomad namespace">
                      <RiFolder3Line className="size-3" aria-hidden />
                      {a.destination.namespace}
                    </span>
                  </div>
                  <div className="mt-2.5 flex items-center gap-2">
                    <span className="inline-flex h-6 items-center gap-1.5 rounded-md border border-separator-border px-2 text-caption-1-medium text-text-primary">
                      <StatusGlyph glyph={state.glyph} />
                      {a.sync.pinned && state.id === "healthy" ? `Pinned · ${shortSha(a.sync.target?.sha)}` : state.label}
                    </span>
                    {a.sync.status === "OutOfSync" && a.sync.changes > 0 && state.id !== "syncing" && (
                      <span className="text-caption-1-regular text-text-secondary">{plural(a.sync.changes, "change")}</span>
                    )}
                    {desired > 0 && (
                      <span className="ml-auto font-mono text-caption-2-regular text-text-tertiary" title="Running allocations / desired">
                        {running}/{desired}
                      </span>
                    )}
                  </div>
                </Link>
              );
            })}
          </div>
        </div>
      </div>
    </div>
  );
}

import { RiArrowDownSLine, RiArrowRightSLine, RiExternalLinkLine, RiFileTextLine, RiTerminalBoxLine } from "@remixicon/react";
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { Button } from "@/components/base/buttons/button";
import { StatusGlyph } from "@/components/caravan/status";
import { EmptyState, Eyebrow, Notice, Time } from "@/components/caravan/ui";
import { api, type AllocationInfo, type AllocationStats, type Resource, type TaskInfo } from "@/lib/api";
import { plural } from "@/lib/format";
import { cx } from "@/utils/cx";
import { useJobParams } from "../JobPage";
import { allocGlyph, formatBytes, shortId, sortAllocs, taskGlyph, useAllocations } from "./shared";

export function OverviewTab({ app, resource: r, consoleOn }: { app: string; resource: Resource; consoleOn: boolean }) {
  const allocs = useAllocations(app, r.namespace, r.name);
  const [showStopped, setShowStopped] = useState(false);

  const list = allocs.data ? sortAllocs(allocs.data) : [];
  const active = list.filter((a) => a.status === "running" || a.status === "pending");
  const stopped = list.filter((a) => a.status !== "running" && a.status !== "pending");

  return (
    <div className="space-y-6">
      {r.health.message && r.health.status !== "Healthy" && (
        <Notice tone={r.health.status === "Degraded" ? "error" : "info"} title={r.health.status}>
          {r.health.message}
        </Notice>
      )}
      {r.placementFailures && r.placementFailures.length > 0 && (
        <Notice tone="warning" title="Nomad cannot place every allocation">
          {r.placementFailures.join("\n")}
        </Notice>
      )}

      <section>
        <div className="mb-2 flex items-baseline justify-between">
          <Eyebrow>Allocations</Eyebrow>
          {allocs.data && (
            <span className="text-caption-1-regular text-text-tertiary">
              {active.length} active{stopped.length > 0 && ` · ${stopped.length} stopped`}
            </span>
          )}
        </div>
        {allocs.error && <Notice tone="error">{allocs.error.message}</Notice>}
        {allocs.isLoading && <div className="h-24 animate-pulse rounded-lg bg-background-secondary-default" />}
        {allocs.data && list.length === 0 && (
          <div className="rounded-lg border border-dashed border-separator-border">
            <EmptyState icon={RiFileTextLine} title="No allocation">
              {r.exists ? "Nomad has not placed this job anywhere yet." : "The job does not exist in Nomad yet: sync the application to create it."}
            </EmptyState>
          </div>
        )}
        {active.length > 0 && (
          <ul className="overflow-hidden rounded-lg border border-separator-border">
            {active.map((a, i) => (
              <AllocationRow key={a.id} app={app} alloc={a} defaultOpen={i === 0 && active.length <= 3} consoleOn={consoleOn} />
            ))}
          </ul>
        )}
        {stopped.length > 0 && (
          <div className="mt-3">
            <button
              type="button"
              onClick={() => setShowStopped((v) => !v)}
              aria-expanded={showStopped}
              className="flex cursor-pointer items-center gap-1 text-body-2-medium text-text-secondary hover:text-text-primary"
            >
              {showStopped ? <RiArrowDownSLine className="size-4" aria-hidden /> : <RiArrowRightSLine className="size-4" aria-hidden />}
              {plural(stopped.length, "stopped allocation")}
            </button>
            {showStopped && (
              <ul className="mt-2 overflow-hidden rounded-lg border border-separator-border">
                {stopped.map((a) => (
                  <AllocationRow key={a.id} app={app} alloc={a} consoleOn={false} />
                ))}
              </ul>
            )}
          </div>
        )}
      </section>
    </div>
  );
}

function AllocationRow({ app, alloc: a, defaultOpen = false, consoleOn }: { app: string; alloc: AllocationInfo; defaultOpen?: boolean; consoleOn: boolean }) {
  const [open, setOpen] = useState(defaultOpen);
  const { set } = useJobParams();
  const running = a.status === "running";
  const stats = useQuery({
    queryKey: ["stats", app, a.id],
    queryFn: () => api.allocationStats(app, a.namespace, a.id),
    enabled: open && running,
    refetchInterval: 3000,
    retry: false,
  });
  const g = allocGlyph[a.status] ?? allocGlyph.unknown;
  const restarts = a.tasks.reduce((n, t) => n + t.restarts, 0);
  const mainTask = a.tasks.find((t) => !t.lifecycle)?.name ?? a.tasks[0]?.name ?? "";

  return (
    <li className="border-b border-separator-border last:border-b-0">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1 px-3.5 py-2.5">
        <button
          type="button"
          onClick={() => setOpen((v) => !v)}
          aria-expanded={open}
          className="flex min-w-0 cursor-pointer items-center gap-2.5 text-start"
        >
          {open ? <RiArrowDownSLine className="size-4 shrink-0 text-text-tertiary" aria-hidden /> : <RiArrowRightSLine className="size-4 shrink-0 text-text-tertiary" aria-hidden />}
          <span title={g.label}>
            <StatusGlyph glyph={g.glyph} />
          </span>
          <span className="font-mono text-body-2-medium text-text-primary">{shortId(a.id)}</span>
          <span className="truncate text-body-2-regular text-text-secondary">
            {g.label} on {a.node || "no node yet"}
          </span>
        </button>
        <span className="ms-auto flex flex-wrap items-center gap-x-3 gap-y-1 text-caption-1-regular text-text-tertiary">
          {a.ports.map((p) => (
            <PortLink key={p.label} port={p} />
          ))}
          {restarts > 0 && <span className="text-warn">{plural(restarts, "restart")}</span>}
          {a.healthy === false && <span className="text-error">unhealthy</span>}
          <span className="font-mono">v{a.version}</span>
          <Time iso={a.createdAt} />
        </span>
      </div>

      {open && (
        <div className="space-y-3 border-t border-separator-border bg-background-secondary-default/40 px-3.5 py-3 sm:ps-10">
          <div className="flex flex-wrap gap-2">
            <Button size="xs" variant="secondary" leadingIcon={RiFileTextLine} onClick={() => set({ tab: "logs", alloc: a.id, task: mainTask })}>
              Logs
            </Button>
            {consoleOn && running && (
              <Button size="xs" variant="secondary" leadingIcon={RiTerminalBoxLine} onClick={() => set({ tab: "console", alloc: a.id, task: mainTask })}>
                Console
              </Button>
            )}
            <span className="ms-auto self-center font-mono text-caption-1-regular text-text-tertiary" title="Allocation ID">
              {a.id}
            </span>
          </div>
          {a.tasks.map((t) => (
            <TaskCard key={t.name} task={t} stats={stats.data} />
          ))}
        </div>
      )}
    </li>
  );
}

function PortLink({ port: p }: { port: AllocationInfo["ports"][number] }) {
  const host = p.hostIp && p.hostIp !== "0.0.0.0" ? p.hostIp : "";
  const text = `${p.label} ${host ? `${host}:` : ":"}${p.value}${p.to ? ` → ${p.to}` : ""}`;
  if (!host) return <span className="font-mono">{text}</span>;
  return (
    <a
      href={`http://${host}:${p.value}`}
      target="_blank"
      rel="noreferrer"
      className="inline-flex items-center gap-0.5 font-mono text-text-secondary hover:text-text-primary hover:underline"
      title="Open in a new tab"
    >
      {text}
      <RiExternalLinkLine className="size-3" aria-hidden />
    </a>
  );
}

function TaskCard({ task: t, stats }: { task: TaskInfo; stats?: AllocationStats }) {
  const [allEvents, setAllEvents] = useState(false);
  const usage = stats?.tasks[t.name];
  const events = [...t.events].reverse();
  const shown = allEvents ? events : events.slice(0, 4);
  return (
    <div className="rounded-lg border border-separator-border bg-background-full">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1 px-3 py-2">
        <StatusGlyph glyph={t.failed ? "failed" : (taskGlyph[t.state] ?? "unknown")} />
        <span className="text-body-2-medium text-text-primary">{t.name}</span>
        <span className="text-caption-1-regular text-text-tertiary">
          {[t.driver, t.lifecycle && `${t.lifecycle} task`, t.state, t.restarts > 0 && plural(t.restarts, "restart")].filter(Boolean).join(" · ")}
        </span>
        {t.startedAt && t.state === "running" && (
          <span className="ms-auto text-caption-1-regular text-text-tertiary">
            started <Time iso={t.startedAt} />
          </span>
        )}
      </div>
      {t.state === "running" && (
        <div className="grid gap-3 border-t border-separator-border px-3 py-2.5 sm:grid-cols-2">
          <Meter label="CPU" used={usage?.cpuMhz} max={t.cpu} format={(v) => `${Math.round(v)} MHz`} />
          <Meter label="Memory" used={usage?.memoryBytes} max={t.memory * 1024 * 1024} format={formatBytes} />
        </div>
      )}
      {events.length > 0 && (
        <ol className="border-t border-separator-border px-3 py-2">
          {shown.map((e, i) => (
            <li key={i} className="grid grid-cols-[6.5rem_1fr] gap-2 py-0.5 text-caption-1-regular sm:grid-cols-[6.5rem_9rem_1fr]">
              <span className="text-text-tertiary">
                <Time iso={e.time} />
              </span>
              <span className={cx("font-medium", /fail|kill|error|oom|terminated/i.test(e.type) ? "text-error" : "text-text-secondary")}>{e.type}</span>
              <span className="col-span-2 break-words text-text-secondary sm:col-span-1">{e.message}</span>
            </li>
          ))}
          {events.length > 4 && (
            <li>
              <button type="button" onClick={() => setAllEvents((v) => !v)} className="mt-1 cursor-pointer text-caption-1-medium text-text-secondary hover:text-text-primary">
                {allEvents ? "Show fewer events" : `Show all ${events.length} events`}
              </button>
            </li>
          )}
        </ol>
      )}
    </div>
  );
}

function Meter({ label, used, max, format }: { label: string; used?: number; max: number; format: (v: number) => string }) {
  const pct = used !== undefined && max > 0 ? Math.min(100, (used / max) * 100) : 0;
  const tone = pct > 90 ? "bg-error" : pct > 70 ? "bg-warn" : "bg-accent-500";
  return (
    <div>
      <div className="mb-1 flex justify-between text-caption-1-regular">
        <span className="text-text-secondary">{label}</span>
        <span className="tabular-nums text-text-tertiary">
          {used === undefined ? "…" : format(used)} / {format(max)}
        </span>
      </div>
      <div className="h-1.5 overflow-hidden rounded-full bg-background-tertiary-default" role="meter" aria-label={label} aria-valuenow={Math.round(pct)} aria-valuemin={0} aria-valuemax={100}>
        <div className={cx("h-full rounded-full transition-[width] duration-500", tone)} style={{ width: `${pct}%` }} />
      </div>
    </div>
  );
}

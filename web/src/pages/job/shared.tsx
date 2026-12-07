import { useQuery } from "@tanstack/react-query";
import { Select, SelectItem } from "@/components/base/select/select";
import type { Glyph } from "@/components/caravan/status";
import { api, type AllocationInfo } from "@/lib/api";
import { timeAgo } from "@/lib/format";

export const allocGlyph: Record<string, { glyph: Glyph; label: string }> = {
  running: { glyph: "ok", label: "Running" },
  pending: { glyph: "progress", label: "Starting" },
  complete: { glyph: "ok", label: "Complete" },
  failed: { glyph: "failed", label: "Failed" },
  lost: { glyph: "error", label: "Lost" },
  unknown: { glyph: "unknown", label: "Unknown" },
};

export const taskGlyph: Record<string, Glyph> = { running: "ok", pending: "progress", dead: "paused" };

export const shortId = (id: string) => id.slice(0, 8);

/** The allocations of a job, refreshed while the page is open. */
export function useAllocations(app: string, ns: string, job: string) {
  return useQuery({
    queryKey: ["allocations", app, ns, job],
    queryFn: () => api.jobAllocations(app, ns, job),
    refetchInterval: 4000,
  });
}

/** Running allocations first, then the newest. */
export function sortAllocs(allocs: AllocationInfo[]): AllocationInfo[] {
  const rank = (a: AllocationInfo) => (a.status === "running" ? 0 : a.status === "pending" ? 1 : 2);
  return [...allocs].sort((a, b) => rank(a) - rank(b) || b.createdAt.localeCompare(a.createdAt));
}

export function AllocationPicker({
  allocs,
  value,
  onChange,
  runningOnly,
}: {
  allocs: AllocationInfo[];
  value: string | null;
  onChange: (id: string) => void;
  runningOnly?: boolean;
}) {
  const list = sortAllocs(allocs).filter((a) => !runningOnly || a.status === "running");
  return (
    <Select
      aria-label="Allocation"
      size="sm"
      selectedKey={value}
      onSelectionChange={(k) => k && onChange(String(k))}
      placeholder={list.length ? "Choose an allocation" : "No allocation"}
      isDisabled={list.length === 0}
      triggerClassName="min-w-56"
    >
      {list.map((a) => (
        <SelectItem key={a.id} id={a.id} textValue={shortId(a.id)}>
          <span className="flex items-center gap-2">
            <span className="font-mono">{shortId(a.id)}</span>
            <span className="text-text-tertiary">
              {allocGlyph[a.status]?.label ?? a.status} · {a.node || "no node"} · v{a.version} · {timeAgo(a.createdAt)}
            </span>
          </span>
        </SelectItem>
      ))}
    </Select>
  );
}

export function TaskPicker({ alloc, value, onChange }: { alloc?: AllocationInfo; value: string | null; onChange: (t: string) => void }) {
  const tasks = alloc?.tasks ?? [];
  if (tasks.length <= 1) return null;
  return (
    <Select aria-label="Task" size="sm" selectedKey={value} onSelectionChange={(k) => k && onChange(String(k))} triggerClassName="min-w-32">
      {tasks.map((t) => (
        <SelectItem key={t.name} id={t.name}>
          {t.name}
          {t.lifecycle ? <span className="text-text-tertiary"> · {t.lifecycle}</span> : null}
        </SelectItem>
      ))}
    </Select>
  );
}

/** Picks a sensible default allocation and task, and keeps them valid. */
export function pickDefaults(allocs: AllocationInfo[] | undefined, allocId: string, task: string) {
  const sorted = allocs ? sortAllocs(allocs) : [];
  const alloc = sorted.find((a) => a.id === allocId) ?? sorted[0];
  const t = alloc?.tasks.find((x) => x.name === task) ?? alloc?.tasks.find((x) => !x.lifecycle) ?? alloc?.tasks[0];
  return { alloc, task: t?.name ?? "" };
}

export function formatBytes(n: number): string {
  if (n < 1024) return `${n} B`;
  const units = ["KiB", "MiB", "GiB"];
  let v = n / 1024;
  let i = 0;
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i++;
  }
  return `${v < 10 ? v.toFixed(1) : Math.round(v)} ${units[i]}`;
}

// eslint-disable-next-line no-control-regex
const ansi = /\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07]*\x07/g;
export const stripAnsi = (s: string) => s.replace(ansi, "");

import { useQuery } from "@tanstack/react-query";
import { ChevronRight, History } from "lucide-react";
import { useState } from "react";
import { PhaseBadge } from "../../components/status";
import { EmptyState, PageLoading } from "../../components/ui";
import { api, type Operation } from "../../lib/api";
import { dateTime, duration, initiator, shortSha, timeAgo } from "../../lib/format";
import { ErrorPanel } from "../ErrorPanel";

export function HistoryTab({ name }: { name: string }) {
  const history = useQuery({ queryKey: ["history", name], queryFn: () => api.history(name), refetchInterval: 5000 });
  if (history.isLoading) return <PageLoading />;
  if (history.error) return <ErrorPanel error={history.error} />;
  const ops = history.data ?? [];
  if (ops.length === 0) {
    return (
      <EmptyState icon={<History className="size-6" />} title="No sync yet">
        Syncs started by you, by auto-sync or by self-heal will appear here.
      </EmptyState>
    );
  }
  return (
    <ol className="overflow-hidden rounded-xl border border-slate-200 bg-white shadow-sm">
      {ops.map((op) => (
        <HistoryItem key={op.id} op={op} />
      ))}
    </ol>
  );
}

function HistoryItem({ op }: { op: Operation }) {
  const [open, setOpen] = useState(false);
  return (
    <li className="border-b border-slate-100 last:border-0">
      <button onClick={() => setOpen(!open)} className="flex w-full flex-wrap items-center gap-x-4 gap-y-1 px-5 py-3 text-left hover:bg-slate-50">
        <ChevronRight className={`size-4 text-slate-400 transition-transform ${open ? "rotate-90" : ""}`} />
        <PhaseBadge phase={op.phase} size="sm" />
        <span className="text-sm font-medium text-slate-900">{op.dryRun ? "Dry run" : "Sync"}</span>
        {op.revision && (
          <span className="font-mono text-xs text-slate-500" title={op.revision.message}>
            {shortSha(op.revision.sha)}
          </span>
        )}
        <span className="text-sm text-slate-600">{initiator(op.initiatedBy)}</span>
        <span className="ml-auto text-xs text-slate-500" title={dateTime(op.startedAt)}>
          {timeAgo(op.startedAt)} · {duration(op.startedAt, op.finishedAt)}
        </span>
      </button>
      {open && (
        <div className="space-y-2 bg-slate-50 px-12 pb-4 pt-1 text-sm">
          <p className={op.phase === "Failed" ? "text-red-700" : "text-slate-700"}>{op.message}</p>
          {op.revision?.message && <p className="text-xs text-slate-500">Commit: {op.revision.message}</p>}
          {op.steps.length > 0 && (
            <ul className="space-y-1">
              {op.steps.map((s, i) => (
                <li key={i} className="text-xs text-slate-600">
                  <span className={s.phase === "Failed" ? "font-medium text-red-700" : "font-medium text-slate-800"}>{s.resource || "Application"}</span> — {s.message}
                </li>
              ))}
            </ul>
          )}
        </div>
      )}
    </li>
  );
}

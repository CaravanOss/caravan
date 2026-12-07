import { useQuery } from "@tanstack/react-query";
import { RiArrowGoBackLine, RiArrowRightSLine, RiHistoryLine } from "@remixicon/react";
import { useState } from "react";
import { Button } from "@/components/base/buttons/button";
import { StatusGlyph, phaseStyles } from "@/components/caravan/status";
import { EmptyState, PageLoading, Time } from "@/components/caravan/ui";
import { api, type Application, type Commit, type Operation } from "@/lib/api";
import { duration, initiator, shortSha } from "@/lib/format";
import { cx } from "@/utils/cx";
import { ErrorPanel } from "../ErrorPanel";
import { OperationSteps } from "./OperationSteps";
import { RollbackDialog } from "./RollbackDialog";

/** The sync history as an activity feed. */
export function HistoryTab({ app }: { app: Application }) {
  const name = app.name;
  const [rollback, setRollback] = useState<Commit | null>(null);
  const history = useQuery({ queryKey: ["history", name], queryFn: () => api.history(name), refetchInterval: 5000 });
  if (history.isLoading) return <PageLoading />;
  if (history.error) return <ErrorPanel error={history.error} />;
  const ops = history.data ?? [];
  if (ops.length === 0) {
    return (
      <EmptyState icon={RiHistoryLine} title="No sync yet">
        Syncs started by you, by auto-sync or by self-heal will appear here.
      </EmptyState>
    );
  }
  return (
    <ol className="relative">
      <span aria-hidden className="absolute bottom-3 left-[6.5px] top-3 w-px bg-separator-border" />
      {ops.map((op) => (
        <HistoryItem key={op.id} op={op} app={app} onRollback={setRollback} />
      ))}
      {rollback && <RollbackDialog app={app} commit={rollback} onClose={() => setRollback(null)} />}
    </ol>
  );
}

function HistoryItem({ op, app, onRollback }: { op: Operation; app: Application; onRollback: (c: Commit) => void }) {
  const [open, setOpen] = useState(false);
  const what = op.dryRun ? "Dry run" : op.kind === "rollback" ? "Rollback" : "Sync";
  // Any commit that was deployed successfully can be deployed again, except the one running now.
  const canRollback =
    op.phase === "Succeeded" && !op.dryRun && !!op.revision && op.revision.sha !== app.sync.deployed?.sha && app.operation?.phase !== "Running";
  const verb = op.phase === "Running" ? "in progress" : op.phase === "Failed" ? "failed" : "succeeded";
  return (
    <li className="relative pb-1">
      <button type="button" onClick={() => setOpen(!open)} aria-expanded={open} className="group flex w-full cursor-pointer items-start gap-3 rounded-md py-1.5 pe-2 text-start">
        <span className="relative mt-0.5 bg-background-full">
          <StatusGlyph glyph={phaseStyles[op.phase].glyph} />
        </span>
        <span className="min-w-0 flex-1 text-body-2-regular">
          <span className="text-text-primary">
            <span className="font-medium">{initiator(op.initiatedBy)}</span> · {what} {verb}
          </span>
          {op.revision && (
            <span className="ms-2 font-mono text-caption-1-regular text-text-tertiary" title={op.revision.message}>
              {shortSha(op.revision.sha)}
            </span>
          )}
          {op.phase === "Failed" && !open && <span className="mt-0.5 block truncate text-error">{op.message}</span>}
        </span>
        <span className="shrink-0 pt-px text-caption-1-regular text-text-tertiary">
          <Time iso={op.startedAt} /> · {duration(op.startedAt, op.finishedAt)}
        </span>
        <RiArrowRightSLine className={cx("mt-0.5 size-4 shrink-0 text-text-tertiary transition-transform group-hover:text-text-secondary", open && "rotate-90")} aria-hidden />
      </button>
      {open && (
        <div className="mb-2 ms-6.5 space-y-2">
          <p className={cx("text-body-2-regular", op.phase === "Failed" ? "text-error" : "text-text-secondary")}>{op.message}</p>
          {op.revision?.message && <p className="text-caption-1-regular text-text-tertiary">Commit: {op.revision.message}</p>}
          <OperationSteps steps={op.steps} />
          {canRollback && (
            <Button variant="secondary" size="small" leadingIcon={RiArrowGoBackLine} onClick={() => onRollback(op.revision!)}>
              Roll back to this commit
            </Button>
          )}
        </div>
      )}
    </li>
  );
}

// The steps of a sync, shown as stacked step cards: a numbered label, the
// job, a status word and what happened.
import { StatusGlyph, phaseStyles } from "@/components/caravan/status";
import type { Step } from "@/lib/api";
import { cx } from "@/utils/cx";

const actionLabels: Record<string, string> = {
  create: "Create",
  update: "Update",
  delete: "Prune",
  "run hook": "Hook",
  none: "Check",
};

function label(action: string) {
  return actionLabels[action] ?? action.replace(/^\w/, (c) => c.toUpperCase());
}

/** Drops a "Running" step once a later step reports the end of the same action. */
function collapse(steps: Step[]): Step[] {
  return steps.filter(
    (s, i) => s.phase !== "Running" || !steps.slice(i + 1).some((n) => n.resource === s.resource && n.action === s.action),
  );
}

export function OperationSteps({ steps: all, className }: { steps: Step[]; className?: string }) {
  const steps = collapse(all);
  if (steps.length === 0) return null;
  return (
    <ol className={cx("flex flex-col", className)}>
      {steps.map((s, i) => {
        const style = phaseStyles[s.phase];
        const last = i === steps.length - 1;
        return (
          <li key={i} className="relative flex gap-3 pb-2 last:pb-0">
            {/* The line linking the steps */}
            {!last && <span aria-hidden className="absolute left-[6.5px] top-5 bottom-0 w-px bg-separator-border" />}
            <span className="relative mt-2.5 bg-background-full">
              <StatusGlyph glyph={style.glyph} />
            </span>
            <div
              className={cx(
                "min-w-0 flex-1 rounded-lg border px-3 py-2",
                s.phase === "Failed" ? "border-error/30 bg-error/5" : "border-separator-border bg-background-secondary-default/60",
              )}
            >
              <div className="flex items-center justify-between gap-3">
                <span className="flex min-w-0 items-center gap-2">
                  <span className="shrink-0 font-mono text-caption-2-medium uppercase tracking-wider text-text-tertiary">
                    {String(i + 1).padStart(2, "0")} / {label(s.action)}
                  </span>
                  <span className="truncate text-body-2-medium text-text-primary">{s.resource || "Application"}</span>
                </span>
                <span
                  className={cx(
                    "shrink-0 text-caption-1-medium",
                    s.phase === "Failed" ? "text-error" : s.phase === "Running" ? "text-info" : "text-text-tertiary",
                  )}
                >
                  {s.phase === "Running" ? "Running…" : s.phase === "Failed" ? "Failed" : "Done"}
                </span>
              </div>
              {s.message && <p className="mt-0.5 whitespace-pre-wrap break-words text-body-2-regular text-text-secondary">{s.message}</p>}
            </div>
          </li>
        );
      })}
    </ol>
  );
}

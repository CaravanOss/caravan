import { AlertTriangle, CheckCircle2, FileCode2, MinusCircle, PencilLine, PlusCircle, UploadCloud, Zap } from "lucide-react";
import { Button, EmptyState, cx } from "../../components/ui";
import type { Application, Change, Resource } from "../../lib/api";
import { readablePath } from "../../lib/format";

export function ChangesTab({ app, onSync }: { app: Application; onSync: () => void }) {
  const changed = app.resources.filter((r) => r.sync === "OutOfSync");
  if (changed.length === 0) {
    return (
      <EmptyState icon={<CheckCircle2 className="size-6 text-emerald-600" />} title="Nothing to deploy">
        Every job running in Nomad matches Git.
      </EmptyState>
    );
  }
  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-slate-200 bg-white px-4 py-3 text-sm text-slate-600">
        <span>
          These changes are in Git but not yet in Nomad. {app.policy.autoSync ? "Auto-sync will apply them." : "Click Sync to apply them."}
        </span>
        <Button variant="primary" icon={<UploadCloud className="size-4" />} onClick={onSync} disabled={app.operation?.phase === "Running"}>
          Sync
        </Button>
      </div>
      {changed.map((r) => (
        <ResourceChanges key={`${r.namespace}/${r.name}`} resource={r} />
      ))}
    </div>
  );
}

function kindOf(r: Resource): { label: string; icon: React.ReactNode; className: string } {
  if (r.orphan)
    return { label: "Will be stopped (removed from Git)", icon: <MinusCircle className="size-4" />, className: "text-red-700 bg-red-50" };
  if (!r.exists) return { label: "New job", icon: <PlusCircle className="size-4" />, className: "text-emerald-700 bg-emerald-50" };
  return { label: "Modified", icon: <PencilLine className="size-4" />, className: "text-amber-800 bg-amber-50" };
}

function ResourceChanges({ resource: r }: { resource: Resource }) {
  const kind = kindOf(r);
  const changes = r.changes ?? [];
  return (
    <section className="overflow-hidden rounded-xl border border-slate-200 bg-white shadow-sm">
      <header className="flex flex-wrap items-center gap-3 border-b border-slate-100 px-5 py-3">
        <span className={cx("inline-flex items-center gap-1.5 rounded-full px-2.5 py-1 text-xs font-medium", kind.className)}>
          {kind.icon}
          {kind.label}
        </span>
        <h3 className="font-semibold text-slate-900">{r.name}</h3>
        {r.file && (
          <span className="flex items-center gap-1 text-xs text-slate-500">
            <FileCode2 className="size-3.5" />
            {r.file}
          </span>
        )}
      </header>

      <div className="space-y-4 px-5 py-4">
        {r.ownedBy && (
          <Notice tone="error">
            This job belongs to application <strong>{r.ownedBy}</strong>. It cannot be managed by two applications.
          </Notice>
        )}
        {!r.managed && r.exists && !r.orphan && !r.ownedBy && (
          <Notice tone="warning">
            This job already exists in Nomad but was not deployed by Ward. Syncing will make Ward manage it from now on.
          </Notice>
        )}

        {r.orphan ? (
          <p className="text-sm text-slate-600">
            The file of this job was removed from Git. A sync with <strong>Delete jobs removed from Git</strong> enabled will stop it.
          </p>
        ) : !r.exists ? (
          <p className="text-sm text-slate-600">This job will be created in Nomad.</p>
        ) : changes.length > 0 ? (
          <ChangeTable changes={changes} />
        ) : (
          <p className="text-sm text-slate-600">The job differs from Git.</p>
        )}

        {r.impact && r.impact.length > 0 && (
          <div className="rounded-lg bg-slate-50 px-4 py-3">
            <p className="flex items-center gap-1.5 text-xs font-semibold uppercase tracking-wide text-slate-500">
              <Zap className="size-3.5" /> What Nomad will do
            </p>
            <ul className="mt-1.5 list-inside list-disc text-sm text-slate-700">
              {r.impact.map((i) => (
                <li key={i}>{i}</li>
              ))}
            </ul>
          </div>
        )}
        {r.placementFailures && r.placementFailures.length > 0 && (
          <Notice tone="error">
            <p className="font-medium">Nomad will not be able to place every allocation:</p>
            <ul className="mt-1 list-inside list-disc">
              {r.placementFailures.map((p) => (
                <li key={p}>{p}</li>
              ))}
            </ul>
          </Notice>
        )}
        {r.warnings && <Notice tone="warning">{r.warnings}</Notice>}
      </div>
    </section>
  );
}

function ChangeTable({ changes }: { changes: Change[] }) {
  return (
    <div className="overflow-x-auto">
      <table className="w-full text-sm">
        <thead>
          <tr className="text-left text-xs uppercase tracking-wide text-slate-500">
            <th className="pb-2 pr-4 font-medium">Setting</th>
            <th className="pb-2 pr-4 font-medium">In Nomad now</th>
            <th className="pb-2 font-medium">In Git</th>
          </tr>
        </thead>
        <tbody className="divide-y divide-slate-100">
          {changes.map((c, i) => (
            <tr key={i} className="align-top">
              <td className="py-2 pr-4">
                <span className="flex flex-wrap items-center gap-1 text-slate-800">
                  {readablePath(c.path).map((part, j, all) => (
                    <span key={j} className={j === all.length - 1 ? "font-medium" : "text-slate-500"}>
                      {part}
                      {j < all.length - 1 && <span className="mx-1 text-slate-300">›</span>}
                    </span>
                  ))}
                </span>
              </td>
              <td className="py-2 pr-4">
                {c.type === "Added" ? <Empty /> : <Value value={c.old} className="bg-red-50 text-red-800 line-through decoration-red-300" />}
              </td>
              <td className="py-2">
                {c.type === "Deleted" ? <Empty /> : <Value value={c.new} className="bg-emerald-50 text-emerald-800" />}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

function Value({ value, className }: { value?: string; className: string }) {
  return <code className={cx("break-all rounded px-1.5 py-0.5 font-mono text-xs", className)}>{value === "" || value === undefined ? '""' : value}</code>;
}

function Empty() {
  return <span className="text-xs italic text-slate-400">not set</span>;
}

function Notice({ tone, children }: { tone: "warning" | "error"; children: React.ReactNode }) {
  return (
    <div
      className={cx(
        "flex gap-2 rounded-lg px-3 py-2.5 text-sm",
        tone === "error" ? "bg-red-50 text-red-800" : "bg-amber-50 text-amber-900",
      )}
    >
      <AlertTriangle className="mt-0.5 size-4 shrink-0" />
      <div>{children}</div>
    </div>
  );
}

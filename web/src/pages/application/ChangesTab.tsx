import { RiArrowRightLine, RiCheckboxCircleLine, RiFileCodeLine, RiUploadCloud2Line } from "@remixicon/react";
import { Button } from "@/components/base/buttons/button";
import { EmptyState, Notice } from "@/components/caravan/ui";
import type { Application, Change, Resource } from "@/lib/api";
import { readablePath } from "@/lib/format";
import { cx } from "@/utils/cx";

export function ChangesTab({ app, onSync }: { app: Application; onSync: () => void }) {
  const changed = app.resources.filter((r) => r.sync === "OutOfSync");
  if (changed.length === 0) {
    return (
      <EmptyState icon={RiCheckboxCircleLine} title="Nothing to deploy">
        Every job running in Nomad matches Git.
      </EmptyState>
    );
  }
  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <p className="text-body-2-regular text-text-secondary">
          These changes are in Git but not yet in Nomad. {app.policy.autoSync ? "Auto-sync will apply them." : "Sync to apply them."}
        </p>
        <Button size="small" leadingIcon={RiUploadCloud2Line} onClick={onSync} disabled={app.operation?.phase === "Running"} className="h-7 text-body-2-medium">
          Sync
        </Button>
      </div>
      {changed.map((r) => (
        <ResourceChanges key={`${r.namespace}/${r.name}`} resource={r} />
      ))}
    </div>
  );
}

function kindOf(r: Resource): { label: string; className: string } {
  if (r.orphan) return { label: "Removed from Git", className: "text-removed border-error/30 bg-error/8" };
  if (!r.exists) return { label: "New job", className: "text-added border-ok/30 bg-ok/8" };
  return { label: "Modified", className: "text-warn border-warn/30 bg-warn/8" };
}

function ResourceChanges({ resource: r }: { resource: Resource }) {
  const kind = kindOf(r);
  const changes = r.changes ?? [];
  return (
    <section className="overflow-hidden rounded-lg border border-separator-border">
      <header className="flex flex-wrap items-center gap-2.5 border-b border-separator-border bg-background-secondary-default px-3.5 py-2">
        <span className={cx("inline-flex h-5 items-center rounded-md border px-1.5 text-caption-1-medium", kind.className)}>{kind.label}</span>
        <h3 className="text-body-2-medium text-text-primary">{r.name}</h3>
        {r.file && (
          <span className="ms-auto flex items-center gap-1 font-mono text-caption-1-regular text-text-tertiary">
            <RiFileCodeLine className="size-3.5" aria-hidden />
            {r.file}
          </span>
        )}
      </header>

      <div className="space-y-3 p-3.5">
        {r.ownedBy && (
          <Notice tone="error">
            This job belongs to the application <strong>{r.ownedBy}</strong>. A job cannot be managed by two applications.
          </Notice>
        )}
        {!r.managed && r.exists && !r.orphan && !r.ownedBy && (
          <Notice tone="warning">This job already exists in Nomad but was not deployed by Caravan. Syncing makes Caravan manage it from now on.</Notice>
        )}

        {r.orphan ? (
          <p className="text-body-2-regular text-text-secondary">
            The file of this job was removed from Git. A sync with <strong className="text-text-primary">Delete jobs removed from Git</strong> stops it.
          </p>
        ) : !r.exists ? (
          <p className="text-body-2-regular text-text-secondary">This job will be created in Nomad.</p>
        ) : changes.length > 0 ? (
          <Diff changes={changes} />
        ) : (
          <p className="text-body-2-regular text-text-secondary">The job differs from Git.</p>
        )}

        {r.impact && r.impact.length > 0 && (
          <div>
            <p className="mb-1 text-caption-1-medium text-text-tertiary">What Nomad will do</p>
            <ul className="space-y-0.5">
              {r.impact.map((i) => (
                <li key={i} className="flex items-start gap-2 text-body-2-regular text-text-primary">
                  <RiArrowRightLine className="mt-0.5 size-3.5 shrink-0 text-accent-500" aria-hidden />
                  {i}
                </li>
              ))}
            </ul>
          </div>
        )}
        {r.placementFailures && r.placementFailures.length > 0 && (
          <Notice tone="error" title="Nomad will not be able to place every allocation">
            <ul className="list-inside list-disc">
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

/** The changes as a code diff: the setting, then the value in Nomad (−) and in Git (+). */
function Diff({ changes }: { changes: Change[] }) {
  return (
    <div className="overflow-x-auto rounded-md border border-separator-border font-mono text-caption-1-regular" role="table" aria-label="Changes">
      {changes.map((c, i) => (
        <div key={i} role="rowgroup" className="border-b border-separator-border last:border-b-0">
          <div role="row" className="flex items-center gap-1 bg-background-secondary-default px-3 py-1 font-sans text-caption-1-medium text-text-secondary">
            {readablePath(c.path).map((part, j, all) => (
              <span key={j} className={j === all.length - 1 ? "text-text-primary" : undefined}>
                {part}
                {j < all.length - 1 && <span className="mx-1 text-text-tertiary">›</span>}
              </span>
            ))}
          </div>
          {c.type !== "Added" && <Line sign="−" value={c.old} label="In Nomad now" className="bg-error/8 text-removed" />}
          {c.type !== "Deleted" && <Line sign="+" value={c.new} label="In Git" className="bg-ok/8 text-added" />}
          {c.type === "Added" && <Line sign=" " value={undefined} label="In Nomad now" className="text-text-tertiary" empty="not set in Nomad" />}
          {c.type === "Deleted" && <Line sign=" " value={undefined} label="In Git" className="text-text-tertiary" empty="removed in Git" />}
        </div>
      ))}
    </div>
  );
}

function Line({ sign, value, label, className, empty }: { sign: string; value?: string; label: string; className: string; empty?: string }) {
  return (
    <div role="row" className={cx("flex gap-3 px-3 py-1", className)}>
      <span aria-hidden className="w-3 shrink-0 select-none text-center">
        {sign}
      </span>
      <span className="sr-only">{label}: </span>
      <span className="min-w-0 whitespace-pre-wrap break-all">{empty ? <em className="font-sans not-italic">{empty}</em> : value === "" || value === undefined ? '""' : value}</span>
      <span aria-hidden className="ms-auto shrink-0 select-none font-sans text-caption-2-medium opacity-60">
        {label}
      </span>
    </div>
  );
}

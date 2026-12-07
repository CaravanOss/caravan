import { useMutation, useQueryClient } from "@tanstack/react-query";
import { RiAnchorLine, RiArrowUpCircleLine, RiStackLine } from "@remixicon/react";
import { Button } from "@/components/base/buttons/button";
import { toast } from "@/components/base/toast/toast";
import { HealthBadge, StatusGlyph, SyncBadge, healthStyles } from "@/components/caravan/status";
import { EmptyState } from "@/components/caravan/ui";
import { api, type Application, type Resource } from "@/lib/api";
import { Link } from "@/lib/router";
import { cx } from "@/utils/cx";

export function JobsTab({ app }: { app: Application }) {
  if (app.resources.length === 0) {
    return (
      <EmptyState icon={RiStackLine} title="No job">
        No job file was found in <strong>{app.source.path}</strong>.
      </EmptyState>
    );
  }
  return (
    <div className="overflow-hidden rounded-lg border border-separator-border">
      {app.resources.map((r) => (
        <JobRow key={`${r.namespace}/${r.name}`} app={app.name} resource={r} />
      ))}
    </div>
  );
}

function JobRow({ app, resource: r }: { app: string; resource: Resource }) {
  const qc = useQueryClient();
  const promote = useMutation({
    mutationFn: () => api.promote(app, r.name),
    onSuccess: () => {
      toast(`Canaries of ${r.name} promoted`, { status: "success" });
      qc.invalidateQueries({ queryKey: ["application", app] });
    },
    onError: (e) => toast(e.message, { status: "error" }),
  });

  const a = r.allocations;
  const batch = r.type === "batch" || r.type === "sysbatch";
  const health = healthStyles[r.health.status] ?? healthStyles.Unknown;
  const showMessage = r.health.message && (r.health.status !== "Healthy" || batch || r.hook || !r.exists);

  return (
    <section className="border-b border-separator-border px-3.5 py-3 last:border-b-0">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
        <span title={health.label}>
          <StatusGlyph glyph={health.glyph} />
        </span>
        <h3 className="text-body-2-medium text-text-primary">
          {r.exists || r.file ? (
            <Link
              to={`/applications/${encodeURIComponent(app)}/jobs/${encodeURIComponent(r.namespace)}/${encodeURIComponent(r.name)}`}
              className="rounded-sm outline-none hover:underline focus-visible:ring-2 focus-visible:ring-border-focus-ring"
              title="Allocations, logs, definition and console"
            >
              {r.name}
            </Link>
          ) : (
            r.name
          )}
        </h3>
        <span className="flex flex-wrap items-center gap-1.5">
          {r.type && <Tag>{r.type}</Tag>}
          {r.hook && (
            <Tag className="border-paused/30 text-paused" title="Run by Caravan during syncs">
              <RiAnchorLine className="size-3" aria-hidden /> {r.hook} hook
            </Tag>
          )}
          {r.wave !== 0 && <Tag title="Jobs are deployed in increasing wave order">wave {r.wave}</Tag>}
          {r.orphan && <Tag className="border-error/30 text-error">removed from Git</Tag>}
          {!r.managed && r.exists && !r.orphan && !r.hook && <Tag className="border-warn/30 text-warn">not managed yet</Tag>}
        </span>
        <span className="ms-auto flex items-center gap-2">
          {r.exists && !r.hook && (batch ? <BatchCount a={a} /> : <AllocationBar a={a} />)}
          {r.exists && <span className="hidden font-mono text-caption-1-regular text-text-tertiary sm:inline">v{r.version}</span>}
          {!r.hook && <SyncBadge status={r.sync} />}
          <HealthBadge status={r.health.status} />
        </span>
      </div>

      <div className="ms-6.5">
        <p className="mt-1 font-mono text-caption-1-regular text-text-tertiary">{r.file ?? "No longer in Git"}</p>
        {showMessage && <p className="mt-1.5 text-body-2-regular text-text-secondary">{r.health.message}</p>}

        {r.deployment && (
          <div className="mt-2.5 flex flex-wrap items-center justify-between gap-3 rounded-md border border-separator-border bg-background-secondary-default px-3 py-2">
            <div className="text-body-2-regular">
              <span className="text-text-primary">Deployment {r.deployment.status}</span>
              <span className="text-text-secondary">
                {" "}
                · {r.deployment.healthy}/{r.deployment.desiredTotal} healthy
                {r.deployment.desiredCanaries > 0 && ` · ${r.deployment.desiredCanaries} canary`}
              </span>
              {r.deployment.description && <p className="text-caption-1-regular text-text-tertiary">{r.deployment.description}</p>}
            </div>
            {r.deployment.canPromote && (
              <Button size="small" leadingIcon={RiArrowUpCircleLine} disabled={promote.isPending} onClick={() => promote.mutate()} className="h-7 text-body-2-medium">
                Promote canaries
              </Button>
            )}
          </div>
        )}
      </div>
    </section>
  );
}

function AllocationBar({ a }: { a: Resource["allocations"] }) {
  const total = Math.max(a.desired, a.running + a.pending + a.failed, 1);
  const pct = (n: number) => `${(Math.max(n, 0) / total) * 100}%`;
  const extra = [a.pending > 0 && `${a.pending} starting`, a.failed > 0 && `${a.failed} failed`, a.lost > 0 && `${a.lost} lost`].filter(Boolean).join(", ");
  return (
    <span className="flex items-center gap-2" title={`${a.running} of ${a.desired} allocations running${extra ? `, ${extra}` : ""}`}>
      <span className="flex h-1.5 w-16 overflow-hidden rounded-full bg-background-tertiary-default" role="img" aria-label={`${a.running} of ${a.desired} allocations running`}>
        <span className="bg-ok" style={{ width: pct(a.running - a.unhealthy) }} />
        <span className="bg-error" style={{ width: pct(a.unhealthy + a.failed) }} />
        <span className="bg-info" style={{ width: pct(a.pending) }} />
      </span>
      <span className="text-caption-1-medium tabular-nums text-text-secondary">
        {a.running}/{a.desired}
      </span>
    </span>
  );
}

function BatchCount({ a }: { a: Resource["allocations"] }) {
  return (
    <span className="text-caption-1-regular text-text-secondary">
      {a.complete} done
      {a.running > 0 && ` · ${a.running} running`}
      {a.failed > 0 && <span className="text-error"> · {a.failed} failed</span>}
    </span>
  );
}

function Tag({ children, className, title }: { children: React.ReactNode; className?: string; title?: string }) {
  return (
    <span
      title={title}
      className={cx("inline-flex h-5 items-center gap-1 rounded-md border border-separator-border px-1.5 text-caption-1-medium text-text-secondary", className)}
    >
      {children}
    </span>
  );
}

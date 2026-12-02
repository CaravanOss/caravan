import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Anchor, ArrowUpCircle, Layers } from "lucide-react";
import { HealthBadge, SyncBadge } from "../../components/status";
import { useToast } from "../../components/toast";
import { Button, EmptyState, cx } from "../../components/ui";
import { api, type Application, type Resource } from "../../lib/api";

export function JobsTab({ app }: { app: Application }) {
  if (app.resources.length === 0) {
    return (
      <EmptyState icon={<Layers className="size-6" />} title="No job">
        No job file was found in <strong>{app.source.path}</strong>.
      </EmptyState>
    );
  }
  return (
    <div className="space-y-3">
      {app.resources.map((r) => (
        <JobRow key={`${r.namespace}/${r.name}`} app={app.name} resource={r} />
      ))}
    </div>
  );
}

function JobRow({ app, resource: r }: { app: string; resource: Resource }) {
  const qc = useQueryClient();
  const toast = useToast();
  const promote = useMutation({
    mutationFn: () => api.promote(app, r.name),
    onSuccess: () => {
      toast("success", `Canaries of ${r.name} promoted.`);
      qc.invalidateQueries({ queryKey: ["application", app] });
    },
    onError: (e) => toast("error", e.message),
  });

  const a = r.allocations;
  const batch = r.type === "batch" || r.type === "sysbatch";

  return (
    <section className="rounded-xl border border-slate-200 bg-white p-5 shadow-sm">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0">
          <div className="flex flex-wrap items-center gap-2">
            <h3 className="font-semibold text-slate-900">{r.name}</h3>
            {r.type && <Tag>{r.type}</Tag>}
            {r.hook && (
              <Tag className="bg-violet-50 text-violet-700" title="Run by Ward during syncs">
                <Anchor className="size-3" /> {r.hook} hook
              </Tag>
            )}
            {r.wave !== 0 && <Tag title="Jobs are deployed in increasing wave order">wave {r.wave}</Tag>}
            {r.orphan && <Tag className="bg-red-50 text-red-700">removed from Git</Tag>}
            {!r.managed && r.exists && !r.orphan && !r.hook && <Tag className="bg-amber-50 text-amber-800">not managed yet</Tag>}
          </div>
          <p className="mt-1 text-xs text-slate-500">
            {r.file ?? "No longer in Git"}
            {r.exists && ` · version ${r.version}`}
          </p>
        </div>
        <div className="flex flex-wrap gap-2">
          {!r.hook && <SyncBadge status={r.sync} size="sm" />}
          <HealthBadge status={r.health.status} size="sm" />
        </div>
      </div>

      {/* The allocation bar already says it when everything runs fine. */}
      {r.health.message && (r.health.status !== "Healthy" || batch || r.hook || !r.exists) && (
        <p className="mt-3 text-sm text-slate-700">{r.health.message}</p>
      )}

      {r.exists && !r.hook && (
        <div className="mt-4">
          {batch ? (
            <p className="text-xs text-slate-600">
              {a.complete} completed · {a.running} running · {a.failed} failed
            </p>
          ) : (
            <AllocationBar a={a} />
          )}
        </div>
      )}

      {r.deployment && (
        <div className="mt-4 flex flex-wrap items-center justify-between gap-3 rounded-lg bg-slate-50 px-4 py-3 text-sm">
          <div>
            <span className="font-medium text-slate-800">Deployment {r.deployment.status}</span>
            <span className="text-slate-600">
              {" "}
              · {r.deployment.healthy}/{r.deployment.desiredTotal} healthy
              {r.deployment.desiredCanaries > 0 && ` · ${r.deployment.desiredCanaries} canary`}
            </span>
            {r.deployment.description && <p className="text-xs text-slate-500">{r.deployment.description}</p>}
          </div>
          {r.deployment.canPromote && (
            <Button variant="primary" icon={<ArrowUpCircle className="size-4" />} loading={promote.isPending} onClick={() => promote.mutate()}>
              Promote canaries
            </Button>
          )}
        </div>
      )}
    </section>
  );
}

function AllocationBar({ a }: { a: Resource["allocations"] }) {
  const total = Math.max(a.desired, a.running + a.pending + a.failed, 1);
  const pct = (n: number) => `${(n / total) * 100}%`;
  return (
    <div>
      <div className="flex h-2 overflow-hidden rounded-full bg-slate-100" role="img" aria-label={`${a.running} of ${a.desired} allocations running`}>
        <div className="bg-emerald-500" style={{ width: pct(a.running - a.unhealthy) }} />
        <div className="bg-red-400" style={{ width: pct(a.unhealthy + a.failed) }} />
        <div className="bg-sky-400" style={{ width: pct(a.pending) }} />
      </div>
      <p className="mt-1.5 text-xs text-slate-600">
        <strong className="text-slate-800">
          {a.running}/{a.desired}
        </strong>{" "}
        allocations running
        {a.pending > 0 && ` · ${a.pending} starting`}
        {a.failed > 0 && ` · ${a.failed} failed`}
        {a.lost > 0 && ` · ${a.lost} lost`}
      </p>
    </div>
  );
}

function Tag({ children, className, title }: { children: React.ReactNode; className?: string; title?: string }) {
  return (
    <span title={title} className={cx("inline-flex items-center gap-1 rounded-md px-1.5 py-0.5 text-xs font-medium", className ?? "bg-slate-100 text-slate-600")}>
      {children}
    </span>
  );
}

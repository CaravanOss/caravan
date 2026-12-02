import { useQuery } from "@tanstack/react-query";
import { CheckCircle2, XCircle } from "lucide-react";
import { PageHeader } from "../components/layout";
import { Card, Field, PageLoading } from "../components/ui";
import { api } from "../lib/api";
import { ErrorPanel } from "./ErrorPanel";

export function ClusterPage() {
  const status = useQuery({ queryKey: ["status"], queryFn: api.status, refetchInterval: 10000 });
  if (status.isLoading) return <PageLoading />;
  if (status.error) return <ErrorPanel error={status.error} />;
  const s = status.data!;
  const c = s.cluster;

  return (
    <>
      <PageHeader title="Cluster" description="The Nomad cluster managed by this Ward agent." />
      <div
        className={
          c.connected
            ? "mb-6 flex items-center gap-3 rounded-xl border border-emerald-200 bg-emerald-50 px-4 py-3 text-sm text-emerald-900"
            : "mb-6 flex items-start gap-3 rounded-xl border border-red-200 bg-red-50 px-4 py-3 text-sm text-red-900"
        }
      >
        {c.connected ? <CheckCircle2 className="size-5 text-emerald-600" /> : <XCircle className="size-5 shrink-0 text-red-600" />}
        <div>
          <p className="font-medium">{c.connected ? "Ward is connected to Nomad." : "Ward cannot reach Nomad."}</p>
          {c.error && <p className="mt-1">{c.error}</p>}
          {!c.connected && (
            <p className="mt-1 opacity-80">Check the address and token in the cluster block of the agent configuration.</p>
          )}
        </div>
      </div>

      <div className="grid gap-6 lg:grid-cols-2">
        <Card title="Nomad">
          <dl className="grid gap-4 sm:grid-cols-2">
            <Field label="Address">{c.address || "—"}</Field>
            <Field label="Version">{c.version || "—"}</Field>
            <Field label="Region">{c.region || "—"}</Field>
            <Field label="Leader">{c.leader || "—"}</Field>
          </dl>
        </Card>
        <Card title="Ward">
          <dl className="grid gap-4 sm:grid-cols-2">
            <Field label="Version">{s.version}</Field>
            <Field label="Build">
              <span className="font-mono text-xs">{s.commit}</span>
            </Field>
            <Field label="Applications">{s.applications.total}</Field>
            <Field label="API authentication">{s.authRequired ? "Token required" : "Disabled"}</Field>
          </dl>
        </Card>
      </div>
    </>
  );
}

import { useQuery } from "@tanstack/react-query";
import { RiServerLine, RiShieldCheckLine } from "@remixicon/react";
import { PageBody, TopBar } from "@/components/caravan/layout";
import { StatusGlyph } from "@/components/caravan/status";
import { Notice, PageLoading, Panel, Property } from "@/components/caravan/ui";
import { api } from "@/lib/api";
import { Link } from "@/lib/router";
import { ErrorPanel } from "./ErrorPanel";

export function ClusterPage() {
  const status = useQuery({ queryKey: ["status"], queryFn: api.status, refetchInterval: 10000 });
  return (
    <>
      <TopBar>
        <RiServerLine className="size-4 text-foreground-icon-secondary" aria-hidden />
        <span className="text-text-primary">Cluster</span>
      </TopBar>
      {status.isLoading && <PageLoading />}
      {status.error && (
        <PageBody>
          <ErrorPanel error={status.error} />
        </PageBody>
      )}
      {status.data && <Content s={status.data} />}
    </>
  );
}

function Content({ s }: { s: NonNullable<Awaited<ReturnType<typeof api.status>>> }) {
  const c = s.cluster;
  const apps = s.applications;
  return (
    <PageBody className="space-y-6">
      <div>
        <h1 className="text-title-2-semibold text-text-primary">Cluster</h1>
        <p className="mt-1 text-body-regular text-text-secondary">The Nomad cluster managed by this Caravan agent.</p>
      </div>

      {c.connected ? (
        <div className="flex items-center gap-3 rounded-lg border border-ok/25 bg-ok/8 px-3.5 py-3">
          <StatusGlyph glyph="ok" />
          <p className="text-body-2-medium text-text-primary">Caravan is connected to Nomad.</p>
        </div>
      ) : (
        <Notice tone="error" title={s.setupNeeded ? "Caravan is not connected to Nomad yet" : "Caravan cannot reach Nomad"}>
          {c.error && !s.setupNeeded && <p>{c.error}</p>}
          {s.mode === "ui" ? (
            <p>
              <Link to="/settings/nomad" className="font-medium text-text-primary underline">
                Set the address and the token in Settings
              </Link>
              .
            </p>
          ) : (
            <p>Check the address and the token in the cluster block of the agent configuration file.</p>
          )}
        </Notice>
      )}

      <div className="grid gap-3 sm:grid-cols-3">
        <Stat label="Applications" value={apps.total} />
        <Stat label="Synced" value={apps.synced} of={apps.total} />
        <Stat label="Healthy" value={apps.healthy} of={apps.total} />
      </div>

      <div className="grid gap-4 lg:grid-cols-2">
        <Panel title="Nomad" icon={RiServerLine}>
          <dl>
            <Property label="Address">
              <span className="font-mono text-caption-1-regular">{c.address || "—"}</span>
            </Property>
            <Property label="Version">{c.version || "—"}</Property>
            <Property label="Region">{c.region || "—"}</Property>
            <Property label="Leader">
              <span className="font-mono text-caption-1-regular">{c.leader || "—"}</span>
            </Property>
          </dl>
        </Panel>
        <Panel title="Caravan agent" icon={RiShieldCheckLine}>
          <dl>
            <Property label="Version">{s.version}</Property>
            <Property label="Build">
              <span className="font-mono text-caption-1-regular">{s.commit}</span>
            </Property>
            <Property label="API access">{s.authRequired ? "Token required" : "No token required"}</Property>
            <Property label="Configuration">{s.mode === "ui" ? "Edited in this interface" : "Configuration file"}</Property>
          </dl>
        </Panel>
      </div>
    </PageBody>
  );
}

function Stat({ label, value, of }: { label: string; value: number; of?: number }) {
  return (
    <div className="rounded-lg border border-separator-border px-4 py-3">
      <p className="text-caption-1-medium text-text-tertiary">{label}</p>
      <p className="mt-1 text-title-2-semibold tabular-nums text-text-primary">
        {value}
        {of !== undefined && <span className="text-body-regular text-text-tertiary"> / {of}</span>}
      </p>
    </div>
  );
}

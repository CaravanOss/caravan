// One cluster of the control plane: its agents and its applications.
import { RiApps2Line, RiArrowRightSLine, RiDeleteBinLine, RiKey2Line, RiServerLine, RiShieldCheckLine } from "@remixicon/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { Button } from "@/components/base/buttons/button";
import { Modal, ModalBody, ModalFooter, ModalHeader } from "@/components/base/modal/modal";
import { toast } from "@/components/base/toast/toast";
import { errorMessage } from "@/components/caravan/form";
import { PageBody, TopBar } from "@/components/caravan/layout";
import { Pill } from "@/components/caravan/status";
import { EmptyState, Notice, PageLoading, Panel, Time } from "@/components/caravan/ui";
import { ApiError } from "@/lib/api";
import { cp, type CpAgent, type CpApplicationStatus, type CpCluster } from "@/lib/controlplane";
import { dateTime, plural, shortSha } from "@/lib/format";
import { Link, useRouter } from "@/lib/router";
import { ErrorPanel } from "../ErrorPanel";
import { AgentStateBadge, EnrolDialog, StatusBadges, configState } from "./shared";

export function ClusterDetailPage({ name }: { name: string }) {
  const cluster = useQuery({ queryKey: ["cp", "cluster", name], queryFn: () => cp.cluster(name), refetchInterval: 10000 });
  const [enrolling, setEnrolling] = useState(false);
  const [deleting, setDeleting] = useState(false);
  const missing = cluster.error instanceof ApiError && cluster.error.status === 404;
  const c = missing ? undefined : cluster.data;
  return (
    <>
      <TopBar
        actions={
          c && (
            <>
              <Button size="small" variant="secondary" iconOnly aria-label={`Delete ${name}`} leadingIcon={RiDeleteBinLine} onClick={() => setDeleting(true)} />
              <Button size="small" leadingIcon={RiKey2Line} onClick={() => setEnrolling(true)}>
                Enrol an agent
              </Button>
            </>
          )
        }
      >
        <RiServerLine className="size-4 shrink-0 text-foreground-icon-secondary" aria-hidden />
        <Link to="/" className="hover:text-text-primary">
          Clusters
        </Link>
        <RiArrowRightSLine className="size-4 shrink-0" aria-hidden />
        <span className="truncate text-text-primary">{name}</span>
      </TopBar>
      {cluster.isLoading && <PageLoading />}
      {missing && (
        <PageBody>
          <EmptyState icon={RiServerLine} title="Cluster not found">
            <Link to="/" className="text-accent-500 hover:underline">
              Back to the clusters
            </Link>
          </EmptyState>
        </PageBody>
      )}
      {!missing && (cluster.error || c) && (
        <PageBody className="space-y-6">
          {cluster.error && <ErrorPanel error={cluster.error} />}
          {c && <Content cluster={c} onEnrol={() => setEnrolling(true)} />}
        </PageBody>
      )}
      {enrolling && <EnrolDialog cluster={name} onClose={() => setEnrolling(false)} />}
      {deleting && <DeleteDialog name={name} onClose={() => setDeleting(false)} />}
    </>
  );
}

function Content({ cluster, onEnrol }: { cluster: CpCluster; onEnrol: () => void }) {
  const agents = cluster.agents ?? [];
  const labels = Object.entries(cluster.labels ?? {});
  return (
    <>
      <div>
        <div className="flex flex-wrap items-center gap-3">
          <h1 className="min-w-0 break-words text-title-2-semibold text-text-primary">{cluster.name}</h1>
          <AgentStateBadge cluster={cluster} />
        </div>
        <p className="mt-1 flex flex-wrap gap-x-3 text-body-2-regular text-text-secondary">
          {cluster.createdAt && <Time iso={cluster.createdAt} prefix="Created " />}
          {labels.map(([k, v]) => (
            <span key={k} className="break-all font-mono text-caption-1-regular">
              {k}={v}
            </span>
          ))}
        </p>
      </div>

      <Panel title="Agents" icon={RiShieldCheckLine} bodyClassName="p-0">
        {agents.length === 0 ? (
          <EmptyState
            icon={RiKey2Line}
            title="No agent yet"
            action={
              <Button size="small" leadingIcon={RiKey2Line} onClick={onEnrol}>
                Enrol an agent
              </Button>
            }
          >
            An agent next to the Nomad cluster deploys its applications. Nothing is deployed until one is enrolled.
          </EmptyState>
        ) : (
          <ul className="divide-y divide-separator-border">
            {agents.map((a) => (
              <AgentRow key={a.id} cluster={cluster} agent={a} />
            ))}
          </ul>
        )}
      </Panel>

      <Applications cluster={cluster.name} />
    </>
  );
}

function AgentRow({ cluster, agent }: { cluster: CpCluster; agent: CpAgent }) {
  const config = configState(cluster, agent);
  const expired = !!agent.certificateExpiresAt && new Date(agent.certificateExpiresAt).getTime() < Date.now();
  return (
    <li className="space-y-3 px-4 py-3">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
        <div className="min-w-0 flex-1 basis-60">
          <p className="truncate text-body-2-medium text-text-primary">{agent.hostname || agent.id}</p>
          <p className="mt-0.5 flex flex-wrap gap-x-3 text-caption-1-regular text-text-tertiary">
            <span>Version {agent.version || "unknown"}</span>
            {agent.lastSeenAt && <Time iso={agent.lastSeenAt} prefix="Last seen " />}
            {agent.certificateExpiresAt && (
              <span className={expired ? "text-error" : undefined}>
                Certificate {expired ? "expired" : "expires"} {dateTime(agent.certificateExpiresAt)}
              </span>
            )}
          </p>
        </div>
        <div className="flex flex-wrap gap-1.5">
          <Pill glyph={agent.connected ? "ok" : agent.lastSeenAt ? "error" : "pending"}>
            {agent.connected ? "Connected" : agent.lastSeenAt ? "Disconnected" : "Never connected"}
          </Pill>
          <Pill glyph={config.glyph} title="The configuration this agent runs, compared with the control plane's.">
            {config.label}
          </Pill>
        </div>
      </div>
      {agent.configError && (
        <Notice tone="error" title="The agent refused the configuration">
          {agent.configError}
        </Notice>
      )}
    </li>
  );
}

function Applications({ cluster }: { cluster: string }) {
  const apps = useQuery({ queryKey: ["cp", "applications"], queryFn: () => cp.applications(), refetchInterval: 10000 });
  const statuses = useQuery({ queryKey: ["cp", "statuses", cluster], queryFn: () => cp.statuses(cluster), refetchInterval: 10000 });
  const configured = apps.data?.filter((a) => a.cluster === cluster);
  const byName = new Map(statuses.data?.map((s) => [s.name, s]));
  const error = apps.error ?? statuses.error;
  return (
    <Panel
      title="Applications"
      icon={RiApps2Line}
      bodyClassName="p-0"
      action={
        <Link to={`/applications/new?cluster=${encodeURIComponent(cluster)}`} className="text-body-2-medium text-accent-500 hover:underline">
          New application
        </Link>
      }
    >
      {error && (
        <div className="p-4">
          <ErrorPanel error={error} />
        </div>
      )}
      {!configured && !error && <p className="p-4 text-body-2-regular text-text-secondary">Loading…</p>}
      {configured?.length === 0 && (
        <EmptyState icon={RiApps2Line} title="No application">
          Create an application and choose this cluster to deploy it here.
        </EmptyState>
      )}
      {configured && configured.length > 0 && (
        <ul className="divide-y divide-separator-border">
          {configured.map((a) => {
            const s = byName.get(a.name);
            return (
              <li key={a.name}>
                <Link
                  to={`/applications/${encodeURIComponent(a.name)}/settings`}
                  className="flex flex-wrap items-center gap-x-3 gap-y-2 px-4 py-3 outline-none hover:bg-background-secondary-default focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-border-focus-ring"
                >
                  <span className="min-w-0 flex-1 basis-60">
                    <span className="block truncate text-body-2-medium text-text-primary">{a.name}</span>
                    <span className="mt-0.5 flex flex-wrap gap-x-3 text-caption-1-regular text-text-tertiary">
                      <span className="break-all">{a.repo}</span>
                      {s && <Revision status={s} />}
                    </span>
                  </span>
                  {statuses.data && <StatusBadges status={s} />}
                </Link>
              </li>
            );
          })}
        </ul>
      )}
    </Panel>
  );
}

function Revision({ status }: { status: CpApplicationStatus }) {
  if (!status.deployedRevision) return <span>Not deployed yet</span>;
  return (
    <span>
      Deployed <span className="font-mono">{shortSha(status.deployedRevision)}</span>
    </span>
  );
}

/**
 * Deleting a cluster deletes its agents and applications from the control
 * plane. It does not reach the agent, which keeps its last configuration.
 */
function DeleteDialog({ name, onClose }: { name: string; onClose: () => void }) {
  const qc = useQueryClient();
  const { navigate } = useRouter();
  const apps = useQuery({ queryKey: ["cp", "applications"], queryFn: () => cp.applications() });
  const count = apps.data?.filter((a) => a.cluster === name).length;
  const del = useMutation({
    mutationFn: () => cp.deleteCluster(name),
    onSuccess: () => {
      navigate("/");
      qc.removeQueries({ queryKey: ["cp", "cluster", name] });
      qc.invalidateQueries({ queryKey: ["cp"] });
      toast(`Cluster ${name} deleted`, { status: "success" });
    },
  });
  return (
    <Modal isOpen onOpenChange={(o) => !o && onClose()} size="sm" aria-label={`Delete ${name}`}>
      <ModalHeader icon={RiDeleteBinLine} title={`Delete ${name}?`} description="This cannot be undone." />
      <ModalBody>
        <div className="space-y-3 text-body-2-regular text-text-secondary">
          <p>
            The control plane forgets the cluster and {count === undefined ? "all its applications" : count === 0 ? "its settings" : `its ${plural(count, "application")}`}. Its
            agents and unused enrolment tokens are revoked.
          </p>
          <Notice tone="warning" title="Nothing stops in Nomad">
            Jobs keep running, and an agent that is still running keeps deploying the last configuration it received. Stop the agent to end that.
          </Notice>
          {del.error && <Notice tone="error">{errorMessage(del.error)}</Notice>}
        </div>
      </ModalBody>
      <ModalFooter>
        <Button variant="secondary" size="small" onClick={onClose}>
          Cancel
        </Button>
        <Button variant="danger" size="small" disabled={del.isPending} onClick={() => del.mutate()}>
          {del.isPending ? "Deleting…" : "Delete cluster"}
        </Button>
      </ModalFooter>
    </Modal>
  );
}

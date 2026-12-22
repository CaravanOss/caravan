// The home page of the control plane: every cluster and its agent.
import { RiAddLine, RiArrowRightSLine, RiServerLine } from "@remixicon/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState, type FormEvent } from "react";
import { Button } from "@/components/base/buttons/button";
import { Input } from "@/components/base/input/input";
import { Modal, ModalBody, ModalFooter, ModalHeader } from "@/components/base/modal/modal";
import { toast } from "@/components/base/toast/toast";
import { KeyValueInput, errorMessage } from "@/components/caravan/form";
import { PageBody, TopBar } from "@/components/caravan/layout";
import { EmptyState, Notice, PageLoading } from "@/components/caravan/ui";
import { cp, type CpCluster } from "@/lib/controlplane";
import { plural } from "@/lib/format";
import { Link, useRouter } from "@/lib/router";
import { ErrorPanel } from "../ErrorPanel";
import { AgentStateBadge } from "./shared";

export function ClustersPage() {
  const clusters = useQuery({ queryKey: ["cp", "clusters"], queryFn: cp.clusters, refetchInterval: 10000 });
  const apps = useQuery({ queryKey: ["cp", "applications"], queryFn: () => cp.applications(), refetchInterval: 10000 });
  const [creating, setCreating] = useState(false);
  const list = clusters.data;
  const newCluster = (
    <Button size="small" leadingIcon={RiAddLine} onClick={() => setCreating(true)}>
      New cluster
    </Button>
  );
  return (
    <>
      <TopBar actions={list && list.length > 0 && newCluster}>
        <RiServerLine className="size-4 text-foreground-icon-secondary" aria-hidden />
        <span className="text-text-primary">Clusters</span>
      </TopBar>
      {clusters.isLoading && <PageLoading />}
      {(clusters.error || list) && (
        <PageBody className="space-y-6">
          {clusters.error && <ErrorPanel error={clusters.error} />}
          {list && (
            <>
              <div>
                <h1 className="text-title-2-semibold text-text-primary">Clusters</h1>
                <p className="mt-1 text-body-regular text-text-secondary">The Nomad clusters this control plane deploys to, each through its own agent.</p>
              </div>
              {list.length === 0 ? (
                <div className="rounded-xl border border-dashed border-separator-border">
                  <EmptyState icon={RiServerLine} title="No cluster yet" action={newCluster}>
                    Add a cluster, then enrol the agent that runs next to it.
                  </EmptyState>
                </div>
              ) : (
                <ul className="divide-y divide-separator-border overflow-hidden rounded-xl border border-separator-border">
                  {list.map((c) => (
                    <ClusterRow key={c.id} cluster={c} apps={apps.data?.filter((a) => a.cluster === c.name).length} />
                  ))}
                </ul>
              )}
            </>
          )}
        </PageBody>
      )}
      {creating && <CreateDialog onClose={() => setCreating(false)} />}
    </>
  );
}

function ClusterRow({ cluster, apps }: { cluster: CpCluster; apps?: number }) {
  const labels = Object.entries(cluster.labels ?? {});
  const refused = cluster.agents?.some((a) => a.configError);
  return (
    <li>
      <Link
        to={`/clusters/${encodeURIComponent(cluster.name)}`}
        className="flex items-center gap-3 px-4 py-3 outline-none hover:bg-background-secondary-default focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-border-focus-ring"
      >
        <RiServerLine className="size-4.5 shrink-0 text-foreground-icon-secondary" aria-hidden />
        <span className="min-w-0 flex-1">
          <span className="block truncate text-body-2-medium text-text-primary">{cluster.name}</span>
          <span className="mt-0.5 flex flex-wrap gap-x-3 text-caption-1-regular text-text-tertiary">
            {apps !== undefined && <span>{plural(apps, "application")}</span>}
            {refused && <span className="text-error">Configuration refused</span>}
            {labels.map(([k, v]) => (
              <span key={k} className="break-all font-mono">
                {k}={v}
              </span>
            ))}
          </span>
        </span>
        <AgentStateBadge cluster={cluster} />
        <RiArrowRightSLine className="size-4 shrink-0 text-foreground-icon-secondary" aria-hidden />
      </Link>
    </li>
  );
}

function CreateDialog({ onClose }: { onClose: () => void }) {
  const qc = useQueryClient();
  const { navigate } = useRouter();
  const [name, setName] = useState("");
  const [labels, setLabels] = useState<Record<string, string>>({});
  const create = useMutation({
    mutationFn: () => cp.createCluster(name, labels),
    onSuccess: (c) => {
      qc.invalidateQueries({ queryKey: ["cp"] });
      toast(`Cluster ${c.name} created`, { status: "success" });
      onClose();
      navigate(`/clusters/${encodeURIComponent(c.name)}`);
    },
  });
  const submit = (e: FormEvent) => {
    e.preventDefault();
    create.mutate();
  };
  return (
    <Modal isOpen onOpenChange={(o) => !o && onClose()} size="lg" aria-label="New cluster">
      <form onSubmit={submit}>
        <ModalHeader icon={RiServerLine} title="New cluster" description="Enrol its agent next, from the page of the cluster." />
        <ModalBody>
          <div className="space-y-4 pt-2">
            <Input
              label="Name"
              isRequired
              autoFocus
              value={name}
              onChange={(v) => setName(v.trim())}
              placeholder="production"
              hint="Lowercase letters, digits and dashes. It cannot be changed later."
            />
            <KeyValueInput label="Labels" value={labels} onChange={setLabels} hint="Optional, to describe the cluster: region = eu-west." />
            {create.error && <Notice tone="error">{errorMessage(create.error)}</Notice>}
          </div>
        </ModalBody>
        <ModalFooter>
          <Button variant="secondary" size="small" onClick={onClose}>
            Cancel
          </Button>
          <Button type="submit" size="small" disabled={!name || create.isPending}>
            {create.isPending ? "Creating…" : "Create cluster"}
          </Button>
        </ModalFooter>
      </form>
    </Modal>
  );
}

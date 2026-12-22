// Creates or edits an application of the control plane: the shared form,
// plus the cluster that runs it.
import { RiApps2Line, RiDeleteBinLine } from "@remixicon/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { Button } from "@/components/base/buttons/button";
import { Modal, ModalBody, ModalFooter, ModalHeader } from "@/components/base/modal/modal";
import { Select, SelectItem } from "@/components/base/select/select";
import { toast } from "@/components/base/toast/toast";
import { FormSection, errorMessage } from "@/components/caravan/form";
import { PageBody, TopBar } from "@/components/caravan/layout";
import { Notice, PageLoading } from "@/components/caravan/ui";
import type { ApplicationDoc } from "@/lib/api";
import { cp, fromApplicationDoc, toApplicationDoc, type CpApplication, type CpCluster, type CpRepository } from "@/lib/controlplane";
import { Link, useRouter, useSearchParam } from "@/lib/router";
import { ApplicationEditor } from "../ApplicationForm";
import { ErrorPanel } from "../ErrorPanel";

/** Create (no name) or edit an application. */
export function CpApplicationForm({ name }: { name?: string }) {
  const apps = useQuery({ queryKey: ["cp", "applications"], queryFn: () => cp.applications() });
  const clusters = useQuery({ queryKey: ["cp", "clusters"], queryFn: cp.clusters });
  const repos = useQuery({ queryKey: ["cp", "repositories"], queryFn: cp.repositories });
  const ready = apps.data && clusters.data && repos.data;
  const error = apps.error ?? clusters.error ?? repos.error;
  return (
    <>
      <TopBar>
        <RiApps2Line className="size-4 text-foreground-icon-secondary" aria-hidden />
        <Link to="/applications" className="hover:text-text-primary">
          Applications
        </Link>
        <span aria-hidden className="text-text-tertiary">
          /
        </span>
        <span className="text-text-primary">{name ?? "New application"}</span>
      </TopBar>
      <PageBody>
        {/* Once loaded, a failed background refresh must not discard the form. */}
        {ready ? (
          <FormBody name={name} apps={apps.data} clusters={clusters.data} repos={repos.data} />
        ) : error ? (
          <ErrorPanel error={error} />
        ) : (
          <PageLoading />
        )}
      </PageBody>
    </>
  );
}

function FormBody({ name, apps, clusters, repos }: { name?: string; apps: CpApplication[]; clusters: CpCluster[]; repos: CpRepository[] }) {
  // Kept from the first render: the lists are refreshed while the form is open.
  const [existing] = useState(() => (name ? apps.find((a) => a.name === name) : undefined));
  const { navigate } = useRouter();
  const qc = useQueryClient();
  const [wanted] = useSearchParam("cluster", "");
  const [cluster, setCluster] = useState(() => existing?.cluster ?? clusters.find((c) => c.name === wanted)?.name ?? (clusters.length === 1 ? clusters[0].name : ""));
  const [deleting, setDeleting] = useState(false);

  const save = useMutation({
    mutationFn: async (d: ApplicationDoc) => {
      // Saving replaces the application with that name, in any cluster.
      const taken = existing ? undefined : (await cp.applications()).find((a) => a.name === d.name);
      if (taken) throw new Error(`There is already an application named ${d.name}, in ${taken.cluster}. Choose another name.`);
      return cp.putApplication(fromApplicationDoc(d, cluster));
    },
    onSuccess: (_, d) => {
      qc.invalidateQueries({ queryKey: ["cp"] });
      toast(existing ? "Application saved" : `Application ${d.name} created`, { status: "success" });
      navigate("/applications");
    },
  });

  if (name && !existing) return <ErrorPanel error={new Error(`Application ${name} does not exist.`)} />;
  const moved = existing && cluster !== existing.cluster;

  return (
    <ApplicationEditor
      existing={existing && toApplicationDoc(existing)}
      repos={repos.map((r) => ({ name: r.name, url: r.url ?? "" }))}
      repositoriesLink="/repositories"
      notice={
        clusters.length === 0 && (
          <Notice tone="warning" title="There is no cluster yet">
            An application runs in a cluster.{" "}
            <Link to="/" className="text-accent-500 hover:underline">
              Create one
            </Link>{" "}
            first.
          </Notice>
        )
      }
      extra={
        <>
          <Select
            label="Cluster"
            selectedKey={cluster || null}
            onSelectionChange={(k) => k != null && setCluster(String(k))}
            placeholder="Choose a cluster"
            isDisabled={clusters.length === 0}
          >
            {clusters.map((c) => (
              <SelectItem key={c.name} id={c.name}>
                {c.name}
              </SelectItem>
            ))}
          </Select>
          {moved && (
            <Notice tone="warning" title={`This moves the application to ${cluster}`}>
              Its jobs keep running in {existing.cluster}, no longer managed by Caravan. Stop them there if you do not need them.
            </Notice>
          )}
        </>
      }
      canSave={cluster !== ""}
      onSave={(d) => save.mutate(d)}
      saving={save.isPending}
      error={save.error}
      onCancel={() => navigate("/applications")}
      danger={
        existing && (
          <FormSection title="Delete" description="Caravan stops managing the application.">
            <div>
              <Button variant="secondary" size="small" leadingIcon={RiDeleteBinLine} onClick={() => setDeleting(true)} className="text-error">
                Delete this application…
              </Button>
            </div>
            {deleting && <DeleteDialog name={existing.name} cluster={existing.cluster ?? ""} onClose={() => setDeleting(false)} />}
          </FormSection>
        )
      }
    />
  );
}

function DeleteDialog({ name, cluster, onClose }: { name: string; cluster: string; onClose: () => void }) {
  const { navigate } = useRouter();
  const qc = useQueryClient();
  const del = useMutation({
    mutationFn: () => cp.deleteApplication(name),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ["cp"] });
      toast(`${name} deleted; its jobs keep running`, { status: "success" });
      navigate("/applications");
    },
  });
  return (
    <Modal isOpen onOpenChange={(o) => !o && onClose()} size="sm" aria-label={`Delete ${name}`}>
      <ModalHeader
        icon={RiDeleteBinLine}
        title={`Delete ${name}?`}
        description={`Caravan forgets this application and its settings. Its jobs keep running in ${cluster}, no longer managed by Caravan.`}
      />
      <ModalBody>{del.error && <Notice tone="error">{errorMessage(del.error)}</Notice>}</ModalBody>
      <ModalFooter>
        <Button variant="secondary" size="small" onClick={onClose}>
          Cancel
        </Button>
        <Button variant="danger" size="small" disabled={del.isPending} onClick={() => del.mutate()}>
          {del.isPending ? "Deleting…" : "Delete"}
        </Button>
      </ModalFooter>
    </Modal>
  );
}

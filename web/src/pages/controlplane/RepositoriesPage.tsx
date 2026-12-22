// The Git repositories of the organization and their credentials.
import { RiAddLine, RiDeleteBinLine, RiGitRepositoryLine, RiPencilLine } from "@remixicon/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { Button } from "@/components/base/buttons/button";
import { Modal, ModalBody, ModalFooter, ModalHeader } from "@/components/base/modal/modal";
import { toast } from "@/components/base/toast/toast";
import { errorMessage } from "@/components/caravan/form";
import { PageBody, TopBar } from "@/components/caravan/layout";
import { EmptyState, Notice, PageLoading } from "@/components/caravan/ui";
import type { RepositoryDoc } from "@/lib/api";
import { cp, fromRepositoryDoc, toRepositoryDoc, type CpRepository } from "@/lib/controlplane";
import { RepositoryEditor } from "../settings/RepositoriesSettings";
import { ErrorPanel } from "../ErrorPanel";

const providers: Record<string, string> = { github: "GitHub", gitlab: "GitLab", gitea: "Gitea / Forgejo", forgejo: "Gitea / Forgejo" };

export function CpRepositoriesPage() {
  const repos = useQuery({ queryKey: ["cp", "repositories"], queryFn: cp.repositories, refetchInterval: 10000 });
  const apps = useQuery({ queryKey: ["cp", "applications"], queryFn: () => cp.applications(), refetchInterval: 10000 });
  const [editing, setEditing] = useState<CpRepository | "new" | null>(null);
  const [deleting, setDeleting] = useState<CpRepository | null>(null);
  const usedBy = (r: CpRepository) => (apps.data ?? []).filter((a) => a.repo === r.url).map((a) => a.name);

  return (
    <>
      <TopBar
        actions={
          repos.data && (
            <Button size="small" leadingIcon={RiAddLine} onClick={() => setEditing("new")}>
              Add repository
            </Button>
          )
        }
      >
        <RiGitRepositoryLine className="size-4 text-foreground-icon-secondary" aria-hidden />
        <span className="text-text-primary">Repositories</span>
      </TopBar>
      {repos.isLoading && <PageLoading />}
      {(repos.data || repos.error) && (
        <PageBody>
          {!repos.data && <ErrorPanel error={repos.error} />}
          {repos.data && (
            <>
              <p className="mb-4 text-body-2-regular text-text-secondary">
                Public repositories work without credentials. Add a repository here to give the agents a token or an SSH key, or to report syncs on
                commits. An agent only receives the credentials its applications need.
              </p>
              {repos.data.length === 0 ? (
                <div className="rounded-xl border border-dashed border-separator-border">
                  <EmptyState icon={RiGitRepositoryLine} title="No repository credentials">
                    Agents read public repositories directly. Private ones need a repository here.
                  </EmptyState>
                </div>
              ) : (
                <ul className="divide-y divide-separator-border overflow-hidden rounded-xl border border-separator-border">
                  {repos.data.map((r) => {
                    const users = usedBy(r);
                    return (
                      <li key={r.name} className="flex items-center gap-3 px-4 py-3">
                        <RiGitRepositoryLine className="size-4.5 shrink-0 text-foreground-icon-secondary" aria-hidden />
                        <div className="min-w-0 flex-1">
                          <p className="text-body-2-medium text-text-primary">{r.name}</p>
                          <p className="truncate font-mono text-caption-1-regular text-text-secondary">{r.url}</p>
                          <p className="mt-0.5 flex flex-wrap gap-x-3 text-caption-1-regular text-text-tertiary">
                            <span>{r.sshKeySet ? "SSH key" : r.passwordSet || r.username ? "HTTPS token" : "No credentials"}</span>
                            {r.commitStatus && <span>Commit statuses on {providers[r.commitStatus.provider ?? ""] ?? r.commitStatus.provider}</span>}
                            {apps.data && <span>{users.length === 0 ? "Not used by an application" : `Used by ${users.join(", ")}`}</span>}
                          </p>
                        </div>
                        <div className="flex shrink-0 gap-1">
                          <Button size="small" variant="secondary" iconOnly aria-label={`Edit ${r.name}`} leadingIcon={RiPencilLine} onClick={() => setEditing(r)} />
                          <Button size="small" variant="secondary" iconOnly aria-label={`Remove ${r.name}`} leadingIcon={RiDeleteBinLine} onClick={() => setDeleting(r)} />
                        </div>
                      </li>
                    );
                  })}
                </ul>
              )}
            </>
          )}
        </PageBody>
      )}
      {editing && <EditDialog repo={editing === "new" ? undefined : editing} onClose={() => setEditing(null)} />}
      {deleting && <DeleteDialog repo={deleting} users={usedBy(deleting)} onClose={() => setDeleting(null)} />}
    </>
  );
}

function EditDialog({ repo, onClose }: { repo?: CpRepository; onClose: () => void }) {
  const qc = useQueryClient();
  const save = useMutation({
    mutationFn: async (d: RepositoryDoc) => {
      // Saving replaces the repository with that name.
      if (!repo && (await cp.repositories()).some((r) => r.name === d.name)) {
        throw new Error(`There is already a repository named ${d.name}. Choose another name.`);
      }
      return cp.putRepository(fromRepositoryDoc(d));
    },
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ["cp"] });
      toast(repo ? "Repository saved" : "Repository added", { status: "success" });
      onClose();
    },
  });
  return (
    <RepositoryEditor
      repo={repo && toRepositoryDoc(repo)}
      onClose={onClose}
      onSave={(d) => save.mutate(d)}
      saving={save.isPending}
      error={save.error}
      description="Credentials are encrypted in the control plane's database, sent only to the agents that need them, and never shown again."
      lockName
    />
  );
}

function DeleteDialog({ repo, users, onClose }: { repo: CpRepository; users: string[]; onClose: () => void }) {
  const qc = useQueryClient();
  const remove = useMutation({
    mutationFn: () => cp.deleteRepository(repo.name),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ["cp"] });
      toast(`Repository ${repo.name} removed`, { status: "success" });
      onClose();
    },
  });
  return (
    <Modal isOpen onOpenChange={(o) => !o && onClose()} size="sm" aria-label="Remove the repository">
      <ModalHeader icon={RiDeleteBinLine} title={`Remove ${repo.name}?`} description="Caravan forgets its credentials and stops posting commit statuses." />
      <ModalBody>
        {users.length > 0 ? (
          <Notice tone="warning">
            It is used by {users.join(", ")}. Delete these applications or change their repository first.
          </Notice>
        ) : (
          remove.error && <Notice tone="error">{errorMessage(remove.error)}</Notice>
        )}
      </ModalBody>
      <ModalFooter>
        <Button variant="secondary" size="small" onClick={onClose}>
          Cancel
        </Button>
        <Button variant="danger" size="small" disabled={remove.isPending || users.length > 0} onClick={() => remove.mutate()}>
          Remove
        </Button>
      </ModalFooter>
    </Modal>
  );
}

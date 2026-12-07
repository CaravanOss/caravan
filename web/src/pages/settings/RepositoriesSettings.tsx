import { RiAddLine, RiCheckboxCircleLine, RiDeleteBinLine, RiGitRepositoryLine, RiPencilLine, RiPlugLine } from "@remixicon/react";
import { useMutation } from "@tanstack/react-query";
import { useState, type FormEvent } from "react";
import { Button } from "@/components/base/buttons/button";
import { Input } from "@/components/base/input/input";
import { Modal, ModalBody, ModalFooter, ModalHeader } from "@/components/base/modal/modal";
import { SegmentedControl, SegmentedControlItem } from "@/components/base/segmented-control/segmented-control";
import { Select, SelectItem } from "@/components/base/select/select";
import { SecretInput, TestResult, ToggleRow, errorMessage, useConfigChange } from "@/components/caravan/form";
import { Code, EmptyState, Notice } from "@/components/caravan/ui";
import { configApi, type ConfigView, type RepositoryDoc } from "@/lib/api";
import { shortSha } from "@/lib/format";
import { SettingsLayout } from "./SettingsLayout";

export function RepositoriesSettings() {
  return <SettingsLayout section="repositories">{(view) => <Repositories view={view} />}</SettingsLayout>;
}

const providers = { github: "GitHub", gitlab: "GitLab", gitea: "Gitea / Forgejo" } as const;

function authKind(r: RepositoryDoc): "none" | "https" | "ssh" {
  if (r.sshKey) return "ssh";
  if (r.password || r.username) return "https";
  return "none";
}

function Repositories({ view }: { view: ConfigView }) {
  const readOnly = view.mode === "file";
  const [editing, setEditing] = useState<RepositoryDoc | "new" | null>(null);
  const [deleting, setDeleting] = useState<string | null>(null);
  const repos = view.document.repositories;
  const usedBy = (url: string) => view.document.applications.filter((a) => a.repo === url).map((a) => a.name);
  const remove = useConfigChange((name: string) => configApi.deleteRepository(name), (n) => `Repository ${n} removed`, () => setDeleting(null));

  return (
    <div className="mt-6">
      <div className="mb-3 flex flex-wrap items-center justify-between gap-3">
        <p className="text-body-2-regular text-text-secondary">
          Public repositories work without credentials. Add a repository here to give Caravan a token or an SSH key, or to report syncs on
          commits.
        </p>
        {!readOnly && (
          <Button size="small" leadingIcon={RiAddLine} onClick={() => setEditing("new")}>
            Add repository
          </Button>
        )}
      </div>
      {repos.length === 0 ? (
        <div className="rounded-xl border border-dashed border-separator-border">
          <EmptyState icon={RiGitRepositoryLine} title="No repository credentials">
            Caravan reads public repositories directly. Private ones need a repository here.
          </EmptyState>
        </div>
      ) : (
        <ul className="divide-y divide-separator-border overflow-hidden rounded-xl border border-separator-border">
          {repos.map((r) => {
            const apps = usedBy(r.url);
            const auth = authKind(r);
            return (
              <li key={r.name} className="flex items-center gap-3 px-4 py-3">
                <RiGitRepositoryLine className="size-4.5 shrink-0 text-foreground-icon-secondary" aria-hidden />
                <div className="min-w-0 flex-1">
                  <p className="text-body-2-medium text-text-primary">{r.name}</p>
                  <p className="truncate font-mono text-caption-1-regular text-text-secondary">{r.url}</p>
                  <p className="mt-0.5 flex flex-wrap gap-x-3 text-caption-1-regular text-text-tertiary">
                    <span>{auth === "ssh" ? "SSH key" : auth === "https" ? "HTTPS token" : "No credentials"}</span>
                    {r.commitStatus && <span>Commit statuses on {providers[r.commitStatus.provider as keyof typeof providers] ?? r.commitStatus.provider}</span>}
                    <span>{apps.length === 0 ? "Not used by an application" : `Used by ${apps.join(", ")}`}</span>
                  </p>
                </div>
                {!readOnly && (
                  <div className="flex shrink-0 gap-1">
                    <Button size="small" variant="secondary" iconOnly aria-label={`Edit ${r.name}`} leadingIcon={RiPencilLine} onClick={() => setEditing(r)} />
                    <Button size="small" variant="secondary" iconOnly aria-label={`Remove ${r.name}`} leadingIcon={RiDeleteBinLine} onClick={() => setDeleting(r.name)} />
                  </div>
                )}
              </li>
            );
          })}
        </ul>
      )}

      {editing && <RepositoryDialog repo={editing === "new" ? undefined : editing} onClose={() => setEditing(null)} />}

      <Modal isOpen={deleting !== null} onOpenChange={(o) => !o && setDeleting(null)} size="sm" aria-label="Remove the repository">
        <ModalHeader icon={RiDeleteBinLine} title={`Remove ${deleting}?`} description="Caravan forgets its credentials and stops posting commit statuses." />
        <ModalBody>
          {deleting && usedBy(repos.find((r) => r.name === deleting)?.url ?? "").length > 0 && (
            <Notice tone="warning">
              Applications still use this repository. If it is private, they will fail to fetch it until you add credentials again.
            </Notice>
          )}
          {remove.error && <Notice tone="error">{errorMessage(remove.error)}</Notice>}
        </ModalBody>
        <ModalFooter>
          <Button variant="secondary" size="small" onClick={() => setDeleting(null)}>
            Cancel
          </Button>
          <Button variant="danger" size="small" disabled={remove.isPending} onClick={() => deleting && remove.mutate(deleting)}>
            Remove
          </Button>
        </ModalFooter>
      </Modal>
    </div>
  );
}

const empty: RepositoryDoc = { name: "", url: "", username: "", password: "", sshKey: "" };

function RepositoryDialog({ repo, onClose }: { repo?: RepositoryDoc; onClose: () => void }) {
  const [r, setR] = useState<RepositoryDoc>(repo ?? empty);
  const [auth, setAuth] = useState(repo ? authKind(repo) : "none");
  const [statuses, setStatuses] = useState(!!repo?.commitStatus);
  const set = <K extends keyof RepositoryDoc>(k: K, v: RepositoryDoc[K]) => setR((p) => ({ ...p, [k]: v }));
  const cs = r.commitStatus ?? { provider: "", token: "", apiUrl: "", repository: "" };
  const setCs = (patch: Partial<typeof cs>) => setR((p) => ({ ...p, commitStatus: { ...cs, ...patch } }));

  // What is sent: only the credentials of the chosen method.
  const body = (): RepositoryDoc => ({
    ...r,
    username: auth === "https" ? r.username : "",
    password: auth === "https" ? r.password : "",
    sshKey: auth === "ssh" ? r.sshKey : "",
    commitStatus: statuses ? cs : undefined,
  });
  const save = useConfigChange((b: RepositoryDoc) => configApi.putRepository(repo?.name, b), repo ? "Repository saved" : "Repository added", onClose);
  const test = useMutation({ mutationFn: () => configApi.testRepository(body()) });
  const submit = (e: FormEvent) => {
    e.preventDefault();
    save.mutate(body());
  };
  const ssh = r.url.startsWith("git@") || r.url.startsWith("ssh://");

  return (
    <Modal isOpen onOpenChange={(o) => !o && onClose()} size="lg" aria-label={repo ? `Edit ${repo.name}` : "Add a repository"}>
      <form onSubmit={submit} className="flex min-h-0 flex-1 flex-col">
        <ModalHeader
          icon={RiGitRepositoryLine}
          title={repo ? `Edit ${repo.name}` : "Add a repository"}
          description="Credentials are encrypted in Caravan's data directory and never shown again."
        />
        <ModalBody>
          <div className="space-y-4 pt-2">
            <div className="grid gap-4 sm:grid-cols-[1fr_2fr]">
              <Input label="Name" isRequired value={r.name} onChange={(v) => set("name", v.trim())} placeholder="deploy" hint="Lowercase letters, digits and dashes." />
              <Input
                label="URL"
                isRequired
                value={r.url}
                onChange={(v) => set("url", v.trim())}
                placeholder="https://github.com/acme/deploy.git"
                fieldClassName="font-mono"
                hint="HTTPS or SSH URL, the one you would give to git clone."
              />
            </div>

            <div className="flex flex-col gap-1.5">
              <span className="text-body-2-medium text-text-primary">Authentication</span>
              <SegmentedControl
                selectedKeys={[auth]}
                onSelectionChange={(keys) => {
                  const v = [...keys][0];
                  if (v) setAuth(v as typeof auth);
                }}
                aria-label="Authentication"
              >
                <SegmentedControlItem id="none">None (public)</SegmentedControlItem>
                <SegmentedControlItem id="https">HTTPS token</SegmentedControlItem>
                <SegmentedControlItem id="ssh">SSH key</SegmentedControlItem>
              </SegmentedControl>
            </div>
            {auth === "https" && (
              <div className="grid gap-4 sm:grid-cols-[1fr_2fr]">
                <Input label="Username" value={r.username} onChange={(v) => set("username", v)} placeholder="git" hint="Often ignored with a token." />
                <SecretInput
                  label="Token or password"
                  isRequired
                  value={r.password}
                  onChange={(v) => set("password", v)}
                  hint="A read-only access token is enough to deploy."
                />
              </div>
            )}
            {auth === "ssh" && (
              <>
                <SecretInput
                  label="Private key"
                  multiline
                  isRequired
                  value={r.sshKey}
                  onChange={(v) => set("sshKey", v)}
                  placeholder="-----BEGIN OPENSSH PRIVATE KEY-----"
                  hint="A deploy key without passphrase, with read access. The host key is trusted on first use."
                />
                {!ssh && r.url && <Notice tone="warning">An SSH key needs an SSH URL, such as git@github.com:acme/deploy.git.</Notice>}
              </>
            )}

            <div className="space-y-3 border-t border-separator-border pt-4">
              <ToggleRow
                label="Report syncs on commits"
                description="Caravan marks each commit as deploying, deployed or failed in GitHub, GitLab, Gitea or Forgejo."
                isSelected={statuses}
                onChange={setStatuses}
              />
              {statuses && (
                <div className="space-y-4">
                  <div className="grid gap-4 sm:grid-cols-2">
                    <Select
                      label="Provider"
                      selectedKey={cs.provider || "auto"}
                      onSelectionChange={(k) => setCs({ provider: k === "auto" ? "" : (k as typeof cs.provider) })}
                    >
                      <SelectItem id="auto">Detect from the URL</SelectItem>
                      <SelectItem id="github">GitHub</SelectItem>
                      <SelectItem id="gitlab">GitLab</SelectItem>
                      <SelectItem id="gitea">Gitea / Forgejo</SelectItem>
                    </Select>
                    <SecretInput
                      label="API token"
                      isRequired
                      value={cs.token}
                      onChange={(v) => setCs({ token: v })}
                      hint="GitHub: commit statuses (write). GitLab: api scope. Gitea: repository (write)."
                    />
                  </div>
                  <div className="grid gap-4 sm:grid-cols-2">
                    <Input label="Repository path" value={cs.repository} onChange={(v) => setCs({ repository: v.trim() })} placeholder="Read from the URL" fieldClassName="font-mono" />
                    <Input label="API URL" value={cs.apiUrl} onChange={(v) => setCs({ apiUrl: v.trim() })} placeholder="Guessed from the URL" hint="For self-hosted servers." />
                  </div>
                </div>
              )}
            </div>

            {test.data && (
              <TestResult ok>
                Fetched the default branch: commit <Code>{shortSha(test.data.sha)}</Code> {test.data.message && <>“{test.data.message}”</>}.
              </TestResult>
            )}
            {test.error && <TestResult ok={false}>{errorMessage(test.error)}</TestResult>}
            {save.error && <Notice tone="error">{errorMessage(save.error)}</Notice>}
          </div>
        </ModalBody>
        <ModalFooter>
          <Button variant="secondary" size="small" leadingIcon={RiPlugLine} className="me-auto" disabled={!r.url || test.isPending} onClick={() => test.mutate()}>
            {test.isPending ? "Fetching…" : "Test access"}
          </Button>
          <Button variant="secondary" size="small" onClick={onClose}>
            Cancel
          </Button>
          <Button type="submit" size="small" leadingIcon={RiCheckboxCircleLine} disabled={save.isPending || !r.name || !r.url}>
            {save.isPending ? "Saving…" : repo ? "Save" : "Add repository"}
          </Button>
        </ModalFooter>
      </form>
    </Modal>
  );
}

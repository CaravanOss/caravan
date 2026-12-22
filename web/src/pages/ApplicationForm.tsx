import { RiApps2Line, RiDeleteBinLine, RiGitBranchLine, RiPlugLine } from "@remixicon/react";
import { useMutation } from "@tanstack/react-query";
import { useState, type FormEvent, type ReactNode } from "react";
import { Button } from "@/components/base/buttons/button";
import { Checkbox } from "@/components/base/checkbox/checkbox";
import { Input } from "@/components/base/input/input";
import { Modal, ModalBody, ModalFooter, ModalHeader } from "@/components/base/modal/modal";
import { Select, SelectItem } from "@/components/base/select/select";
import { FormFooter, FormSection, KeyValueInput, ListInput, ManagedNotice, ReadOnlyNotice, TestResult, ToggleRow, errorMessage, useConfig, useConfigChange } from "@/components/caravan/form";
import { PageBody, TopBar } from "@/components/caravan/layout";
import { Code, Notice, PageLoading } from "@/components/caravan/ui";
import { configApi, type ApplicationDoc, type Commit, type ConfigView } from "@/lib/api";
import { shortSha } from "@/lib/format";
import { Link, useRouter } from "@/lib/router";
import { ErrorPanel } from "./ErrorPanel";

const blank: ApplicationDoc = {
  name: "",
  project: "",
  repo: "",
  revision: "",
  path: "",
  include: [],
  varFiles: [],
  vars: {},
  namespace: "",
  autoSync: false,
  prune: false,
  selfHeal: false,
  createNamespace: false,
  adoptExisting: false,
  prunePurge: false,
  maxPrune: 0,
  healthTimeout: "",
  ignoreDifferences: [],
};

/** Create (no name) or edit an application. */
export function ApplicationForm({ name }: { name?: string }) {
  const config = useConfig();
  const title = name ? "Settings" : "New application";
  return (
    <>
      <TopBar>
        <RiApps2Line className="size-4 text-foreground-icon-secondary" aria-hidden />
        <Link to="/" className="hover:text-text-primary">
          Applications
        </Link>
        <span aria-hidden className="text-text-tertiary">
          /
        </span>
        {name && (
          <>
            <Link to={`/applications/${encodeURIComponent(name)}`} className="hover:text-text-primary">
              {name}
            </Link>
            <span aria-hidden className="text-text-tertiary">
              /
            </span>
          </>
        )}
        <span className="text-text-primary">{title}</span>
      </TopBar>
      <PageBody>
        {config.isLoading && <PageLoading />}
        {config.error && <ErrorPanel error={config.error} />}
        {config.data && <FormBody view={config.data} name={name} />}
      </PageBody>
    </>
  );
}

function FormBody({ view, name }: { view: ConfigView; name?: string }) {
  const existing = name ? view.document.applications.find((a) => a.name === name) : undefined;
  if (name && !existing) return <ErrorPanel error={new Error(`Application ${name} does not exist.`)} />;
  if (!name && view.managed) return <ManagedNotice />;
  return <AppForm view={view} existing={existing} />;
}

function AppForm({ view, existing }: { view: ConfigView; existing?: ApplicationDoc }) {
  const { navigate } = useRouter();
  const [deleting, setDeleting] = useState(false);
  const readOnly = view.managed || view.mode === "file";
  const save = useConfigChange(
    (b: ApplicationDoc) => configApi.putApplication(existing?.name, b),
    existing ? "Application saved" : (b) => `Application ${b.name} created`,
    (b: ApplicationDoc) => navigate(`/applications/${encodeURIComponent(b.name)}`),
  );
  return (
    <ApplicationEditor
      existing={existing}
      repos={view.document.repositories}
      repositoriesLink="/settings/repositories"
      readOnly={readOnly}
      notice={view.managed ? <ManagedNotice /> : readOnly && <ReadOnlyNotice file={view.file} />}
      onSave={(a) => save.mutate(a)}
      saving={save.isPending}
      error={save.error}
      onCancel={() => navigate(existing ? `/applications/${encodeURIComponent(existing.name)}` : "/")}
      testRepository={(a) => configApi.testRepository(view.document.repositories.find((r) => r.url === a.repo) ?? { name: "", url: a.repo, username: "" }, a.revision || undefined)}
      danger={
        existing &&
        !readOnly && (
          <FormSection title="Delete" description="Caravan stops managing the application.">
            <div>
              <Button variant="secondary" size="small" leadingIcon={RiDeleteBinLine} onClick={() => setDeleting(true)} className="text-error">
                Delete this application…
              </Button>
            </div>
            {deleting && <DeleteDialog name={existing.name} onClose={() => setDeleting(false)} />}
          </FormSection>
        )
      }
    />
  );
}

export interface ApplicationEditorProps {
  existing?: ApplicationDoc;
  repos: { name: string; url: string }[];
  /** Where repositories with credentials are added. */
  repositoriesLink: string;
  readOnly?: boolean;
  notice?: ReactNode;
  /** Fields shown after the name, such as the cluster. */
  extra?: ReactNode;
  /** Sections shown before the footer, such as deletion. */
  danger?: ReactNode;
  onSave: (a: ApplicationDoc) => void;
  saving: boolean;
  error: unknown;
  canSave?: boolean;
  onCancel: () => void;
  /** Checks that the repository can be read; the check is hidden without it. */
  testRepository?: (a: ApplicationDoc, repo?: { name: string; url: string }) => Promise<Commit>;
}

/** The fields of an application, shared by the agent and the control plane. */
export function ApplicationEditor({
  existing,
  repos,
  repositoriesLink,
  readOnly = false,
  notice,
  extra,
  danger,
  onSave,
  saving,
  error,
  canSave = true,
  onCancel,
  testRepository,
}: ApplicationEditorProps) {
  const [a, setA] = useState<ApplicationDoc>(() => ({ ...blank, ...existing }));
  const set = <K extends keyof ApplicationDoc>(k: K, v: ApplicationDoc[K]) => setA((p) => ({ ...p, [k]: v }));
  const knownRepo = repos.find((r) => r.url === a.repo);
  const [otherUrl, setOtherUrl] = useState(!knownRepo && (a.repo !== "" || repos.length === 0));

  // Only rules for every job are edited here; rules for one job are kept as they are.
  const globalIgnore = a.ignoreDifferences.filter((r) => !r.job).flatMap((r) => r.paths);
  const jobIgnore = a.ignoreDifferences.filter((r) => r.job);
  const setGlobalIgnore = (paths: string[]) => set("ignoreDifferences", [...(paths.length ? [{ job: "", paths }] : []), ...jobIgnore]);

  const test = useMutation({ mutationFn: () => testRepository!(a, knownRepo) });
  const submit = (e: FormEvent) => {
    e.preventDefault();
    onSave(a);
  };

  return (
    <form onSubmit={submit}>
      <header className="mb-2">
        <h1 className="text-title-2-semibold text-text-primary">{existing ? `${existing.name} settings` : "New application"}</h1>
        <p className="mt-1 text-body-regular text-text-secondary">
          An application deploys the Nomad job files of one folder of a Git repository to one namespace, and keeps them in sync.
        </p>
      </header>
      {notice}

      <FormSection title="Application">
        <div className="grid gap-4 sm:grid-cols-2">
          <Input
            label="Name"
            isRequired
            value={a.name}
            onChange={(v) => set("name", v.trim().toLowerCase())}
            placeholder="payments-api"
            hint={existing ? "The name cannot change: it identifies the jobs Caravan manages." : "Lowercase letters, digits and dashes."}
            isDisabled={!!existing || readOnly}
            autoFocus={!existing}
          />
          <Input label="Project" value={a.project} onChange={(v) => set("project", v.trim())} placeholder="default" hint="Groups applications in the list." isDisabled={readOnly} />
        </div>
        {extra}
      </FormSection>

      <FormSection
        title="Source"
        description={
          <>
            Caravan reads every <Code>*.nomad.hcl</Code> file of the folder at the latest commit of the revision.
          </>
        }
      >
        {repos.length > 0 && (
          <Select
            label="Repository"
            selectedKey={otherUrl ? "__other" : (knownRepo?.url ?? null)}
            onSelectionChange={(k) => {
              if (k === "__other") {
                setOtherUrl(true);
              } else {
                setOtherUrl(false);
                set("repo", String(k));
              }
            }}
            isDisabled={readOnly}
            placeholder="Choose a repository"
          >
            {repos.map((r) => (
              <SelectItem key={r.url} id={r.url} textValue={r.name}>
                <span className="flex min-w-0 flex-col">
                  <span>{r.name}</span>
                  <span className="truncate font-mono text-caption-1-regular text-text-tertiary">{r.url}</span>
                </span>
              </SelectItem>
            ))}
            <SelectItem id="__other">Another repository (public)…</SelectItem>
          </Select>
        )}
        {(otherUrl || repos.length === 0) && (
          <Input
            label="Repository URL"
            isRequired
            value={a.repo}
            onChange={(v) => set("repo", v.trim())}
            placeholder="https://github.com/acme/deploy.git"
            fieldClassName="font-mono"
            hint={
              <>
                A private repository needs credentials: <Link to={repositoriesLink} className="text-accent-500 hover:underline">add it with its credentials</Link> first.
              </>
            }
            isDisabled={readOnly}
          />
        )}
        <div className="grid gap-4 sm:grid-cols-2">
          <Input
            label="Revision"
            value={a.revision}
            onChange={(v) => set("revision", v.trim())}
            placeholder="Default branch"
            leadingIcon={RiGitBranchLine}
            hint="A branch, a tag or a commit."
            isDisabled={readOnly}
          />
          <Input label="Folder" value={a.path} onChange={(v) => set("path", v.trim())} placeholder="Repository root" hint="For example apps/payments." isDisabled={readOnly} fieldClassName="font-mono" />
        </div>
        <ListInput
          label="Variable files"
          value={a.varFiles}
          onChange={(v) => set("varFiles", v)}
          placeholder="prod.vars.hcl"
          hint="One per line, relative to the folder. Passed to every job file, like nomad job run -var-file."
          isDisabled={readOnly}
        />
        <KeyValueInput
          label="Variables"
          value={a.vars}
          onChange={(v) => set("vars", v)}
          hint="Override the variable files, like nomad job run -var. Numbers and true/false are typed."
          isDisabled={readOnly}
        />
        <ListInput
          label="File patterns"
          value={a.include}
          onChange={(v) => set("include", v)}
          placeholder="*.nomad.hcl"
          hint="Leave empty for *.nomad.hcl, *.nomad and *.nomad.json."
          isDisabled={readOnly}
        />
        {test.data && (
          <TestResult ok>
            Caravan can read the repository: the revision is at commit <Code>{shortSha(test.data.sha)}</Code> {test.data.message && <>“{test.data.message}”</>}.
          </TestResult>
        )}
        {test.error && <TestResult ok={false}>{errorMessage(test.error)}</TestResult>}
        {!readOnly && testRepository && (
          <div>
            <Button variant="secondary" size="small" leadingIcon={RiPlugLine} disabled={!a.repo || test.isPending} onClick={() => test.mutate()}>
              {test.isPending ? "Fetching…" : "Check the repository"}
            </Button>
          </div>
        )}
      </FormSection>

      <FormSection title="Destination" description="The Nomad namespace the jobs run in. Jobs can also set their own namespace.">
        <Input label="Namespace" value={a.namespace} onChange={(v) => set("namespace", v.trim())} placeholder="default" isDisabled={readOnly} />
        <ToggleRow
          label="Create the namespace"
          description="Create it during the first sync if it does not exist."
          isSelected={a.createNamespace}
          onChange={(v) => set("createNamespace", v)}
          isDisabled={readOnly}
        />
      </FormSection>

      <FormSection title="Sync policy" description="Without auto-sync, Caravan shows the changes and waits for someone to click Sync.">
        <ToggleRow
          label="Auto-sync"
          description="Deploy every new commit automatically."
          isSelected={a.autoSync}
          onChange={(v) => setA((p) => ({ ...p, autoSync: v, prune: v && p.prune, selfHeal: v && p.selfHeal }))}
          isDisabled={readOnly}
        />
        <ToggleRow
          label="Delete jobs removed from Git"
          description="During automatic syncs. A manual sync asks each time."
          isSelected={a.prune}
          onChange={(v) => set("prune", v)}
          isDisabled={readOnly || !a.autoSync}
        />
        <ToggleRow
          label="Self-heal"
          description="Undo changes made directly in Nomad, such as a job stopped or scaled by hand."
          isSelected={a.selfHeal}
          onChange={(v) => set("selfHeal", v)}
          isDisabled={readOnly || !a.autoSync}
        />
        <ToggleRow
          label="Take over existing jobs"
          description="Let automatic syncs manage jobs that already exist in Nomad. Otherwise the first sync must be manual."
          isSelected={a.adoptExisting}
          onChange={(v) => set("adoptExisting", v)}
          isDisabled={readOnly}
        />
      </FormSection>

      <FormSection title="Safety" description="Limits that protect production from mistakes in Git.">
        <div className="grid gap-4 sm:grid-cols-3">
          <Input
            label="Maximum deletions"
            inputMode="numeric"
            value={String(a.maxPrune)}
            onChange={(v) => set("maxPrune", Math.max(0, parseInt(v, 10) || 0))}
            hint="Per sync without confirmation. 0: no limit."
            isDisabled={readOnly}
          />
          <Input label="Health timeout" value={a.healthTimeout} onChange={(v) => set("healthTimeout", v.trim())} placeholder="10m" hint="Wait for each wave." isDisabled={readOnly} />
          <Input
            label="Retries"
            inputMode="numeric"
            value={a.retryLimit === undefined ? "" : String(a.retryLimit)}
            onChange={(v) => set("retryLimit", v === "" ? undefined : Math.max(0, parseInt(v, 10) || 0))}
            placeholder="5"
            hint="Of a failed automatic sync."
            isDisabled={readOnly}
          />
        </div>
        <ToggleRow
          label="Purge deleted jobs"
          description="Remove deleted jobs from Nomad's history, like nomad job stop -purge."
          isSelected={a.prunePurge}
          onChange={(v) => set("prunePurge", v)}
          isDisabled={readOnly}
        />
        <ListInput
          label="Ignored differences"
          value={globalIgnore}
          onChange={setGlobalIgnore}
          placeholder="TaskGroups[*].Count"
          hint={
            <>
              Paths that never make the application out of sync, one per line. For example <Code>TaskGroups[*].Count</Code> when an autoscaler
              changes counts.
              {jobIgnore.length > 0 && ` ${jobIgnore.length} rule(s) for specific jobs are kept.`}
            </>
          }
          isDisabled={readOnly}
        />
      </FormSection>

      {danger}

      {!readOnly && (
        <FormFooter
          error={error}
          pending={saving}
          label={existing ? "Save changes" : "Create application"}
          isDisabled={!a.name || !a.repo || !canSave}
          onCancel={onCancel}
        />
      )}
    </form>
  );
}

function DeleteDialog({ name, onClose }: { name: string; onClose: () => void }) {
  const [stopJobs, setStopJobs] = useState(false);
  const { navigate } = useRouter();
  const del = useConfigChange(
    (stop: boolean) => configApi.deleteApplication(name, stop),
    (stop) => (stop ? `${name} deleted and its jobs stopped` : `${name} deleted; its jobs keep running`),
    () => navigate("/"),
  );
  return (
    <Modal isOpen onOpenChange={(o) => !o && onClose()} size="sm" aria-label={`Delete ${name}`}>
      <ModalHeader icon={RiDeleteBinLine} title={`Delete ${name}?`} description="Caravan forgets this application, its settings and its sync history." />
      <ModalBody>
        <Checkbox isSelected={stopJobs} onChange={setStopJobs} className="items-start">
          <span className="flex flex-col">
            <span className="text-body-2-medium text-text-primary">Also stop its jobs in Nomad</span>
            <span className="text-body-2-regular text-text-secondary">Otherwise they keep running, no longer managed by Caravan.</span>
          </span>
        </Checkbox>
        {stopJobs && (
          <Notice tone="error" className="mt-3">
            The jobs of {name} will stop, with their allocations.
          </Notice>
        )}
        {del.error && (
          <Notice tone="error" className="mt-3">
            {errorMessage(del.error)}
          </Notice>
        )}
      </ModalBody>
      <ModalFooter>
        <Button variant="secondary" size="small" onClick={onClose}>
          Cancel
        </Button>
        <Button variant="danger" size="small" disabled={del.isPending} onClick={() => del.mutate(stopJobs)}>
          {del.isPending ? "Deleting…" : stopJobs ? "Delete and stop jobs" : "Delete"}
        </Button>
      </ModalFooter>
    </Modal>
  );
}

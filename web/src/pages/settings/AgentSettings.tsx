import { RiFileCopyLine, RiKey2Line, RiRefreshLine } from "@remixicon/react";
import { useMutation } from "@tanstack/react-query";
import { useState, type FormEvent } from "react";
import { Button } from "@/components/base/buttons/button";
import { Input } from "@/components/base/input/input";
import { Modal, ModalBody, ModalFooter, ModalHeader } from "@/components/base/modal/modal";
import { toast } from "@/components/base/toast/toast";
import { FormFooter, FormSection, SecretInput, ToggleRow, errorMessage, useConfigChange } from "@/components/caravan/form";
import { Code, Notice } from "@/components/caravan/ui";
import { configApi, setToken, type ConfigView, type SettingsDoc } from "@/lib/api";
import { SettingsLayout } from "./SettingsLayout";

export function AgentSettings() {
  return <SettingsLayout section="agent">{(view) => <AgentForm view={view} />}</SettingsLayout>;
}

function copy(text: string) {
  navigator.clipboard?.writeText(text).then(
    () => toast("Copied", { status: "success" }),
    () => toast("Cannot copy: select the text instead", { status: "error" }),
  );
}

function CopyField({ label, value, hint }: { label: string; value: string; hint?: React.ReactNode }) {
  return (
    <div className="flex flex-col gap-1">
      <span className="text-body-2-medium text-text-primary">{label}</span>
      <div className="flex items-center gap-2 rounded-2lg border border-separator-border bg-background-secondary-default py-1 ps-3 pe-1">
        <code className="min-w-0 flex-1 truncate font-mono text-caption-1-regular text-text-primary">{value}</code>
        <Button size="xs" variant="secondary" leadingIcon={RiFileCopyLine} onClick={() => copy(value)}>
          Copy
        </Button>
      </div>
      {hint && <p className="text-caption-1-regular text-text-tertiary">{hint}</p>}
    </div>
  );
}

function AgentForm({ view }: { view: ConfigView }) {
  const readOnly = view.mode === "file";
  const [s, setS] = useState<SettingsDoc>(view.document.settings);
  const set = <K extends keyof SettingsDoc>(k: K, v: SettingsDoc[K]) => setS((p) => ({ ...p, [k]: v }));
  const save = useConfigChange(configApi.setSettings, "Settings saved");
  const submit = (e: FormEvent) => {
    e.preventDefault();
    save.mutate(s);
  };
  const base = (s.externalUrl || window.location.origin).replace(/\/$/, "");
  const nsChanged = s.stateNamespace !== view.document.settings.stateNamespace;

  return (
    <form onSubmit={submit}>
      <FormSection title="Address" description="Where people open Caravan. Used for links in notifications and commit statuses.">
        <Input
          label="External URL"
          value={s.externalUrl}
          onChange={(v) => set("externalUrl", v.trim())}
          placeholder={window.location.origin}
          type="url"
          isDisabled={readOnly}
          hint="Leave empty to send messages without links."
        />
      </FormSection>

      <FormSection
        title="Git webhooks"
        description="Without webhooks, Caravan checks Git every few minutes. With them, a push is deployed within seconds."
      >
        <CopyField
          label="Payload URL"
          value={`${base}/api/v1/webhooks/git`}
          hint="Add it as a push webhook in GitHub, GitLab, Gitea or Forgejo, with content type application/json."
        />
        <SecretInput
          label="Webhook secret"
          value={s.webhookSecret}
          onChange={(v) => set("webhookSecret", v)}
          hint="Set the same secret in the Git provider. Without a webhook secret, the endpoint requires the API token."
          isDisabled={readOnly}
        />
        <Input
          label="Poll interval"
          value={s.pollInterval}
          onChange={(v) => set("pollInterval", v.trim())}
          placeholder="3m"
          hint="How often Caravan compares Git with Nomad without a webhook. At least 10s; examples: 30s, 3m, 1h."
          isDisabled={readOnly}
        />
      </FormSection>

      <FormSection title="Metrics" description="Prometheus metrics: sync results and durations, the status of each application, Nomad reachability.">
        <CopyField label="Metrics URL" value={`${base}/metrics`} />
        <SecretInput
          label="Metrics token"
          value={s.metricsToken}
          onChange={(v) => set("metricsToken", v)}
          hint={
            <>
              Optional. When set, Prometheus must send it as a bearer token (<Code>authorization: {"{"} credentials: … {"}"}</Code>). Without it, anyone
              who can reach Caravan can read the metrics, which include application names.
            </>
          }
          isDisabled={readOnly}
        />
      </FormSection>

      <FormSection title="Console" description="A terminal in the running tasks, from the page of each job.">
        <ToggleRow
          label="Allow the console"
          description="Like nomad alloc exec: anyone with the API token can run commands in the applications' containers. Nomad's token also needs the alloc-exec capability."
          isSelected={s.console}
          onChange={(v) => set("console", v)}
          isDisabled={readOnly}
        />
      </FormSection>

      <FormSection title="API token" description="Needed to sign in to this interface and to use the caravan command and the API.">
        <TokenRotation view={view} />
      </FormSection>

      <FormSection title="Advanced">
        <Input
          label="State namespace"
          value={s.stateNamespace}
          onChange={(v) => set("stateNamespace", v.trim())}
          placeholder="default"
          hint="Nomad namespace where Caravan records which jobs it manages, as Nomad Variables under caravan/apps/."
          isDisabled={readOnly}
        />
        {nsChanged && (
          <Notice tone="warning">
            Caravan will no longer find the records kept in the previous namespace: existing jobs will appear as not managed. Move the Variables
            first if applications are already deployed.
          </Notice>
        )}
      </FormSection>

      {!readOnly && <FormFooter error={save.error} pending={save.isPending} />}
    </form>
  );
}

function TokenRotation({ view }: { view: ConfigView }) {
  const [confirm, setConfirm] = useState(false);
  const [token, setNewToken] = useState<string | null>(null);
  const rotate = useMutation({
    mutationFn: configApi.rotateToken,
    onSuccess: (r) => {
      setToken(r.token); // Keep this browser signed in.
      setNewToken(r.token);
      setConfirm(false);
    },
  });

  if (view.mode === "file") {
    return (
      <p className="text-body-2-regular text-text-secondary">
        Set by <Code>api_token</Code> in the configuration file.
      </p>
    );
  }
  if (view.tokenFixed) {
    return (
      <p className="text-body-2-regular text-text-secondary">
        Set by the <Code>CARAVAN_API_TOKEN</Code> environment variable of the agent. Change it there.
      </p>
    );
  }
  return (
    <div className="space-y-3">
      {token ? (
        <>
          <Notice tone="warning" title="Copy the new token now">
            It is shown only once. The previous token no longer works: update the caravan command (<Code>CARAVAN_TOKEN</Code>) and your CI.
          </Notice>
          <CopyField label="New API token" value={token} />
        </>
      ) : (
        <p className="text-body-2-regular text-text-secondary">
          The token was shown in the agent logs when it first started. Lost it? Create a new one here, or run <Code>caravan token reset</Code> where the
          agent runs.
        </p>
      )}
      <Button variant="secondary" size="small" leadingIcon={RiRefreshLine} onClick={() => setConfirm(true)}>
        Create a new token
      </Button>
      <Modal isOpen={confirm} onOpenChange={(o) => !o && setConfirm(false)} size="sm" aria-label="Create a new API token">
        <ModalHeader icon={RiKey2Line} title="Create a new API token?" description="The current token stops working at once, for every browser, script and CI job using it." />
        {rotate.error && (
          <ModalBody>
            <Notice tone="error">{errorMessage(rotate.error)}</Notice>
          </ModalBody>
        )}
        <ModalFooter>
          <Button variant="secondary" size="small" onClick={() => setConfirm(false)}>
            Cancel
          </Button>
          <Button variant="danger" size="small" disabled={rotate.isPending} onClick={() => rotate.mutate()}>
            Replace the token
          </Button>
        </ModalFooter>
      </Modal>
    </div>
  );
}

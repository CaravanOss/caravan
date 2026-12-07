import { RiPlugLine } from "@remixicon/react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { useState, type FormEvent } from "react";
import { Button } from "@/components/base/buttons/button";
import { Input } from "@/components/base/input/input";
import { Textarea } from "@/components/base/textarea/textarea";
import { FormFooter, FormSection, SecretInput, TestResult, ToggleRow, errorMessage, useConfigChange } from "@/components/caravan/form";
import { StatusGlyph } from "@/components/caravan/status";
import { Code, Notice } from "@/components/caravan/ui";
import { api, configApi, type ClusterDoc, type ConfigView } from "@/lib/api";
import { SettingsLayout } from "./SettingsLayout";

export function NomadSettings() {
  return <SettingsLayout section="nomad">{(view) => <NomadForm view={view} />}</SettingsLayout>;
}

function NomadForm({ view }: { view: ConfigView }) {
  const readOnly = view.mode === "file";
  const [c, setC] = useState<ClusterDoc>(view.document.cluster);
  const set = <K extends keyof ClusterDoc>(k: K, v: ClusterDoc[K]) => setC((p) => ({ ...p, [k]: v }));
  const status = useQuery({ queryKey: ["status"], queryFn: api.status, refetchInterval: 10000 });

  const test = useMutation({ mutationFn: () => configApi.testCluster(c, view.document.settings.stateNamespace) });
  const save = useConfigChange(configApi.setCluster, "Nomad connection saved");
  const submit = (e: FormEvent) => {
    e.preventDefault();
    save.mutate(c);
  };
  const insecure = c.address.startsWith("http://") && !/^http:\/\/(127\.0\.0\.1|localhost|\[::1\])[:/]/.test(c.address);

  return (
    <form onSubmit={submit}>
      {status.data && (
        <div className="mb-2 mt-4 flex items-center gap-3 rounded-lg border border-separator-border px-3.5 py-3">
          <StatusGlyph glyph={status.data.cluster.connected ? "ok" : "error"} />
          <p className="min-w-0 flex-1 text-body-2-regular text-text-primary">
            {status.data.cluster.connected ? (
              <>
                Connected to Nomad {status.data.cluster.version} at <Code>{status.data.cluster.address}</Code>, region {status.data.cluster.region}.
              </>
            ) : status.data.setupNeeded ? (
              "Caravan is not connected yet: enter the address of your Nomad cluster below."
            ) : (
              <>Caravan cannot reach Nomad: {status.data.cluster.error}</>
            )}
          </p>
        </div>
      )}

      <FormSection title="Connection" description="The Nomad HTTP API. Caravan only uses the API, like the nomad command does.">
        <Input
          label="Address"
          isRequired
          value={c.address}
          onChange={(v) => set("address", v.trim())}
          placeholder="https://nomad.example.com:4646"
          hint="From a container, Nomad on the same machine is usually at http://host.docker.internal:4646."
          isDisabled={readOnly}
          type="url"
        />
        <SecretInput
          label="ACL token"
          value={c.token}
          onChange={(v) => set("token", v)}
          placeholder="Secret ID of a Nomad ACL token"
          hint={
            <>
              Leave empty if ACLs are disabled. The token needs to read and submit jobs in the namespaces of your applications, and to read
              and write Nomad Variables under <Code>caravan/</Code>.
            </>
          }
          isDisabled={readOnly}
        />
        <Input label="Region" value={c.region} onChange={(v) => set("region", v.trim())} placeholder="Default region of the server" isDisabled={readOnly} />
        {insecure && (
          <Notice tone="warning">The address uses plain HTTP over the network: the token travels unencrypted. Prefer HTTPS with TLS enabled in Nomad.</Notice>
        )}
      </FormSection>

      <FormSection title="TLS" description="Only needed when Nomad uses a certificate from a private authority.">
        <Textarea
          label="CA certificate"
          value={c.caCert}
          onChange={(v) => set("caCert", v)}
          placeholder="-----BEGIN CERTIFICATE-----"
          rows={3}
          fieldClassName="font-mono text-caption-1-regular"
          hint="PEM content of the certificate authority that signed Nomad's certificate."
          isDisabled={readOnly}
        />
        <Input
          label="Server name"
          value={c.tlsServerName ?? ""}
          onChange={(v) => set("tlsServerName", v.trim())}
          placeholder="server.global.nomad"
          hint="Name to check in Nomad's certificate when the address is an IP or a name the certificate does not list. Certificates made by nomad tls cert create are valid for server.<region>.nomad."
          isDisabled={readOnly}
          fieldClassName="font-mono"
        />
        <ToggleRow
          label="Skip certificate verification"
          description="Accepts any certificate. Only for tests: anyone on the network could impersonate Nomad."
          isSelected={c.tlsSkipVerify}
          onChange={(v) => set("tlsSkipVerify", v)}
          isDisabled={readOnly}
        />
      </FormSection>

      {(test.data || test.error) && (
        <div className="pb-4">
          {test.data ? (
            <TestResult ok>
              Reached Nomad {test.data.version} (region {test.data.region}, leader {test.data.leader}). The token can read Nomad Variables.
            </TestResult>
          ) : (
            <TestResult ok={false}>{errorMessage(test.error)}</TestResult>
          )}
        </div>
      )}

      {!readOnly && (
        <FormFooter
          error={save.error}
          pending={save.isPending}
          isDisabled={!c.address}
          label="Save and connect"
          extra={
            <Button variant="secondary" size="small" leadingIcon={RiPlugLine} disabled={!c.address || test.isPending} onClick={() => test.mutate()}>
              {test.isPending ? "Testing…" : "Test connection"}
            </Button>
          }
        />
      )}
    </form>
  );
}

// Pieces shared by the pages of the control plane.
import { RiCheckboxCircleLine, RiFileCopyLine, RiKey2Line } from "@remixicon/react";
import { useMutation } from "@tanstack/react-query";
import { useState } from "react";
import { Button } from "@/components/base/buttons/button";
import { Modal, ModalBody, ModalFooter, ModalHeader } from "@/components/base/modal/modal";
import { errorMessage } from "@/components/caravan/form";
import { HealthBadge, Pill, SyncBadge, type Glyph } from "@/components/caravan/status";
import { Code, Notice } from "@/components/caravan/ui";
import type { HealthStatus, SyncStatus } from "@/lib/api";
import { cp, type CpAgent, type CpApplicationStatus, type CpCluster } from "@/lib/controlplane";
import { dateTime } from "@/lib/format";

/** The state of a cluster's agents, as one glyph and word. */
export function agentState(c: CpCluster): { glyph: Glyph; label: string; description: string } {
  const agents = c.agents ?? [];
  if (agents.length === 0) return { glyph: "missing", label: "No agent", description: "Enrol an agent in this cluster to deploy to it." };
  if (agents.some((a) => a.connected)) return { glyph: "ok", label: "Connected", description: "Its agent is connected." };
  if (agents.some((a) => a.lastSeenAt)) return { glyph: "error", label: "Disconnected", description: "Its agent keeps deploying the last configuration it received." };
  return { glyph: "pending", label: "Never connected", description: "The agent is enrolled but has not connected yet." };
}

/** Whether an agent runs the cluster's configuration. */
export function configState(c: CpCluster, a: CpAgent): { glyph: Glyph; label: string } {
  if (a.configError) return { glyph: "error", label: "Configuration refused" };
  const want = c.configVersion ?? "0";
  const has = a.configVersion ?? "0";
  if (has === want) return { glyph: "ok", label: "Up to date" };
  if (has === "0") return { glyph: "pending", label: "Not received" };
  return { glyph: "progress", label: "Updating" };
}

export function AgentStateBadge({ cluster }: { cluster: CpCluster }) {
  const s = agentState(cluster);
  return (
    <Pill glyph={s.glyph} title={s.description}>
      {s.label}
    </Pill>
  );
}

const syncs: SyncStatus[] = ["Synced", "OutOfSync", "Unknown"];
const healths: HealthStatus[] = ["Healthy", "Progressing", "Suspended", "Unknown", "Missing", "Degraded"];

/** The sync and health an agent reported, or that it has not yet. */
export function StatusBadges({ status }: { status?: CpApplicationStatus }) {
  if (!status) {
    return (
      <Pill glyph="pending" title="The agent has not reported this application yet.">
        Waiting for the agent
      </Pill>
    );
  }
  const sync = syncs.find((s) => s === status.syncStatus) ?? "Unknown";
  const health = healths.find((h) => h === status.healthStatus) ?? "Unknown";
  return (
    <span className="flex flex-wrap gap-1.5">
      <SyncBadge status={sync} />
      <HealthBadge status={health} />
    </span>
  );
}

/** Creates an enrolment token and shows how to use it, once. */
export function EnrolDialog({ cluster, onClose }: { cluster: string; onClose: () => void }) {
  const token = useMutation({ mutationFn: () => cp.enrollmentToken(cluster) });
  const [copied, setCopied] = useState(false);
  const command = token.data ? `caravan agent join --token ${token.data.token}` : "";
  return (
    <Modal isOpen onOpenChange={(o) => !o && onClose()} size="lg" aria-label={`Enrol an agent in ${cluster}`}>
      <ModalHeader
        icon={RiKey2Line}
        title={`Enrol an agent in ${cluster}`}
        description="The agent runs next to the Nomad cluster and connects out to this control plane: nothing in the cluster has to accept connections."
      />
      <ModalBody>
        <div className="space-y-4 pt-2">
          <ol className="list-decimal space-y-2 ps-5 text-body-2-regular text-text-secondary">
            <li>Create a single-use token, valid for one hour.</li>
            <li>
              Where the agent runs, enrol it with the token. Its data directory must not declare applications: they come from here.
            </li>
            <li>
              Start it with <Code>caravan agent</Code>, or restart it if it was already running. It shows up as connected within seconds.
            </li>
          </ol>
          {token.data ? (
            <div className="space-y-2">
              <pre className="overflow-x-auto whitespace-pre-wrap break-all rounded-lg border border-separator-border bg-background-secondary-default p-3 font-mono text-caption-1-regular text-text-primary">
                {command}
              </pre>
              <p className="text-caption-1-regular text-text-tertiary">
                Valid until {dateTime(token.data.expiresAt)}. It is shown only once; anyone holding it can enrol an agent.
              </p>
            </div>
          ) : (
            token.error && <Notice tone="error">{errorMessage(token.error)}</Notice>
          )}
        </div>
      </ModalBody>
      <ModalFooter>
        <Button variant="secondary" size="small" onClick={onClose}>
          {token.data ? "Done" : "Cancel"}
        </Button>
        {token.data ? (
          <Button
            size="small"
            leadingIcon={copied ? RiCheckboxCircleLine : RiFileCopyLine}
            onClick={() => navigator.clipboard?.writeText(command).then(() => setCopied(true))}
          >
            {copied ? "Copied" : "Copy the command"}
          </Button>
        ) : (
          <Button size="small" leadingIcon={RiKey2Line} disabled={token.isPending} onClick={() => token.mutate()}>
            {token.isPending ? "Creating…" : "Create a token"}
          </Button>
        )}
      </ModalFooter>
    </Modal>
  );
}

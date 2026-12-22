import { RiAddLine, RiArrowRightLine, RiCheckLine, RiGitRepositoryLine, RiRocket2Line, RiServerLine } from "@remixicon/react";
import { useQuery } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { api, configApi } from "@/lib/api";
import { Link } from "@/lib/router";
import { cx } from "@/utils/cx";
import { Code, type IconType } from "./ui";

/** First steps of an agent configured in the web interface. */
export function GetStarted() {
  const status = useQuery({ queryKey: ["status"], queryFn: api.status, refetchInterval: 5000 });
  const config = useQuery({ queryKey: ["config"], queryFn: configApi.get });
  if (!status.data) return null;

  if (status.data.managed) {
    return (
      <div className="mx-auto max-w-lg px-6 py-24 text-center">
        <h2 className="text-headline-medium text-text-primary">No application yet</h2>
        <p className="mt-1.5 text-body-regular text-text-secondary">
          This agent gets its applications from its control plane. Create one there for this cluster and it shows up here.
        </p>
        {!status.data.cluster.connected && status.data.mode === "ui" && (
          <p className="mt-3 text-body-regular text-text-secondary">
            It is not connected to Nomad yet:{" "}
            <Link to="/settings/nomad" className="text-accent-500 hover:underline">
              set up the connection
            </Link>
            .
          </p>
        )}
      </div>
    );
  }

  if (status.data.mode === "file") {
    return (
      <div className="mx-auto max-w-lg px-6 py-24 text-center">
        <h2 className="text-headline-medium text-text-primary">No application yet</h2>
        <p className="mt-1.5 text-body-regular text-text-secondary">
          This agent is configured by a file. Declare an <Code>application</Code> block in it, then restart the agent.
        </p>
      </div>
    );
  }

  const connected = status.data.cluster.connected;
  const repos = config.data?.document.repositories.length ?? 0;
  return (
    <div className="mx-auto max-w-xl px-6 py-16">
      <span className="mb-4 grid size-11 place-items-center rounded-xl border border-separator-border bg-background-secondary-default">
        <RiRocket2Line className="size-5 text-accent-500" aria-hidden />
      </span>
      <h2 className="text-title-3-semibold text-text-primary">Set up Caravan</h2>
      <p className="mt-1 text-body-regular text-text-secondary">Three steps to deploy from Git. Everything is saved by the agent; nothing to edit by hand.</p>
      <ol className="mt-6 divide-y divide-separator-border overflow-hidden rounded-xl border border-separator-border">
        <Step
          n={1}
          icon={RiServerLine}
          done={connected}
          title="Connect to Nomad"
          to="/settings/nomad"
          action={connected ? "Change" : "Connect"}
        >
          {connected ? `Connected to Nomad ${status.data.cluster.version} at ${status.data.cluster.address}.` : "Give Caravan the address of your Nomad cluster and an ACL token."}
        </Step>
        <Step
          n={2}
          icon={RiGitRepositoryLine}
          done={repos > 0}
          optional
          title="Add a private repository"
          to="/settings/repositories"
          action={repos > 0 ? "Manage" : "Add"}
        >
          {repos > 0 ? `${repos} repositor${repos > 1 ? "ies" : "y"} with credentials.` : "Skip this step if the repository with your job files is public."}
        </Step>
        <Step n={3} icon={RiAddLine} done={false} title="Create an application" to="/applications/new" action="Create" disabled={!connected}>
          Choose the folder of job files to deploy and how to sync it.
        </Step>
      </ol>
    </div>
  );
}

function Step({
  n,
  icon: Icon,
  done,
  optional,
  title,
  to,
  action,
  disabled,
  children,
}: {
  n: number;
  icon: IconType;
  done: boolean;
  optional?: boolean;
  title: string;
  to: string;
  action: string;
  disabled?: boolean;
  children: ReactNode;
}) {
  return (
    <li className="flex items-center gap-3.5 px-4 py-3.5">
      <span
        className={cx(
          "grid size-7 shrink-0 place-items-center rounded-full border text-caption-1-medium",
          done ? "border-ok/40 bg-ok/10 text-ok" : "border-separator-border text-text-secondary",
        )}
        aria-hidden
      >
        {done ? <RiCheckLine className="size-4" /> : n}
      </span>
      <div className="min-w-0 flex-1">
        <p className="flex items-center gap-1.5 text-body-2-medium text-text-primary">
          <Icon className="size-4 text-foreground-icon-secondary" aria-hidden />
          {title}
          {optional && <span className="text-caption-1-regular text-text-tertiary">optional</span>}
          {done && <span className="sr-only">(done)</span>}
        </p>
        <p className="mt-0.5 break-words text-body-2-regular text-text-secondary">{children}</p>
      </div>
      {disabled ? (
        <span className="shrink-0 text-body-2-medium text-text-tertiary" title="Connect to Nomad first">
          {action}
        </span>
      ) : (
        <Link
          to={to}
          className={cx(
            "inline-flex shrink-0 items-center gap-1 rounded-lg px-2.5 py-1 text-body-2-medium outline-none focus-visible:ring-2 focus-visible:ring-border-focus-ring",
            done ? "text-text-secondary hover:text-text-primary" : "bg-button-primary text-text-white shadow-xs",
          )}
        >
          {action}
          {!done && <RiArrowRightLine className="size-3.5" aria-hidden />}
        </Link>
      )}
    </li>
  );
}

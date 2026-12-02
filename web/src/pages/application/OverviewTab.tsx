import { Check, GitCommitHorizontal, Minus } from "lucide-react";
import type { ReactNode } from "react";
import { Card, Field } from "../../components/ui";
import type { Application, Commit } from "../../lib/api";
import { dateTime, shortSha, timeAgo } from "../../lib/format";

export function OverviewTab({ app }: { app: Application }) {
  const sameCommit = app.sync.deployed && app.sync.target && app.sync.deployed.sha === app.sync.target.sha;
  return (
    <div className="grid gap-6 lg:grid-cols-2">
      <Card title="Source (Git)">
        <dl className="grid gap-4 sm:grid-cols-2">
          <Field label="Repository">
            <span className="font-mono text-xs">{app.source.repo}</span>
          </Field>
          <Field label="Branch, tag or commit">{app.source.revision}</Field>
          <Field label="Path">{app.source.path}</Field>
          <Field label="Variable files">{app.source.varFiles?.length ? app.source.varFiles.join(", ") : "None"}</Field>
        </dl>
      </Card>

      <Card title="Destination (Nomad)">
        <dl className="grid gap-4 sm:grid-cols-2">
          <Field label="Cluster">{app.destination.cluster}</Field>
          <Field label="Namespace">{app.destination.namespace}</Field>
          <Field label="Project">{app.project}</Field>
        </dl>
      </Card>

      <Card title="Revisions">
        <div className="space-y-4">
          <CommitRow label="Latest commit in Git" commit={app.sync.target} />
          <CommitRow
            label="Last synced commit"
            commit={app.sync.deployed}
            empty="Ward has not synced this application yet."
            note={sameCommit ? "Same as the latest commit." : undefined}
          />
        </div>
      </Card>

      <Card title="Sync policy">
        <ul className="space-y-3">
          <Policy
            on={app.policy.autoSync}
            label="Auto-sync"
            on_="New commits are deployed automatically."
            off="Changes are deployed only when someone clicks Sync."
          />
          <Policy
            on={app.policy.prune}
            label="Prune"
            on_="Jobs removed from Git are stopped automatically."
            off="Jobs removed from Git are only stopped by a manual sync with pruning."
          />
          <Policy
            on={app.policy.selfHeal}
            label="Self-heal"
            on_="Changes made directly in Nomad are reverted to match Git."
            off="Changes made directly in Nomad are reported but not reverted."
          />
        </ul>
      </Card>
    </div>
  );
}

function CommitRow({ label, commit, empty, note }: { label: string; commit?: Commit; empty?: string; note?: string }) {
  return (
    <div>
      <div className="text-xs font-medium uppercase tracking-wide text-slate-500">{label}</div>
      {commit ? (
        <div className="mt-1 flex items-start gap-2">
          <GitCommitHorizontal className="mt-0.5 size-4 shrink-0 text-slate-400" />
          <div className="min-w-0 text-sm">
            <p className="truncate text-slate-900" title={commit.message}>
              {commit.message || "(no message)"}
            </p>
            <p className="text-xs text-slate-500">
              <span className="font-mono">{shortSha(commit.sha)}</span>
              {commit.author && ` · ${commit.author}`}
              {commit.time && <span title={dateTime(commit.time)}> · {timeAgo(commit.time)}</span>}
            </p>
            {note && <p className="mt-0.5 text-xs text-emerald-700">{note}</p>}
          </div>
        </div>
      ) : (
        <p className="mt-1 text-sm text-slate-500">{empty ?? "Unknown"}</p>
      )}
    </div>
  );
}

function Policy({ on, label, on_, off }: { on: boolean; label: string; on_: ReactNode; off: ReactNode }) {
  return (
    <li className="flex items-start gap-3">
      <span className={on ? "mt-0.5 rounded-full bg-emerald-100 p-0.5 text-emerald-700" : "mt-0.5 rounded-full bg-slate-100 p-0.5 text-slate-500"}>
        {on ? <Check className="size-3.5" /> : <Minus className="size-3.5" />}
      </span>
      <div className="text-sm">
        <span className="font-medium text-slate-900">
          {label}: {on ? "on" : "off"}
        </span>
        <p className="text-slate-600">{on ? on_ : off}</p>
      </div>
    </li>
  );
}

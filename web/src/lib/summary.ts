import type { Application } from "./api";
import { plural, shortSha } from "./format";

export type Tone = "ok" | "info" | "warning" | "error";

/** One sentence telling the user what state an application is in and what to do next. */
export function summarize(app: Application): { tone: Tone; text: string } {
  const error = app.conditions.find((c) => c.type === "Error");
  if (error) return { tone: "error", text: error.title };
  if (app.operation?.phase === "Running") return { tone: "info", text: "Sync in progress…" };
  if (app.sync.status === "Unknown") return { tone: "info", text: "Waiting for the first comparison with Git…" };
  // A failed sync blocks deployments until someone acts: say so first.
  if (app.operation?.phase === "Failed" && app.sync.status === "OutOfSync") {
    return { tone: "error", text: "The last sync failed. See the details below." };
  }

  const changes = app.sync.changes;
  if (app.sync.status === "OutOfSync") {
    const what = `${plural(changes, "job")} ${changes === 1 ? "differs" : "differ"} from Git.`;
    return {
      tone: "warning",
      text: app.policy.autoSync ? `${what} Auto-sync will apply the changes.` : `${what} Review the changes, then sync.`,
    };
  }
  switch (app.health.status) {
    case "Degraded":
    case "Missing":
      return { tone: "error", text: app.health.message || "Something is failing." };
    case "Progressing":
      return { tone: "info", text: app.health.message || "Deployment in progress." };
    case "Suspended":
      return { tone: "info", text: app.health.message || "Waiting for an action." };
  }
  const sha = shortSha(app.sync.target?.sha);
  return { tone: "ok", text: sha ? `Up to date with commit ${sha}.` : "Up to date." };
}

export const toneText: Record<Tone, string> = {
  ok: "text-emerald-700",
  info: "text-sky-700",
  warning: "text-amber-800",
  error: "text-red-700",
};

// Status icons and badges. Every status pairs a colour with a distinct shape
// and a word, so it stays readable for colour-blind users.
import type { ReactNode } from "react";
import type { Application, HealthStatus, Phase, SyncStatus } from "@/lib/api";
import { cx } from "@/utils/cx";

export type Glyph = "ok" | "pending" | "progress" | "running" | "paused" | "error" | "missing" | "unknown" | "failed";

const glyphColor: Record<Glyph, string> = {
  ok: "text-ok",
  pending: "text-warn",
  progress: "text-info",
  running: "text-info",
  paused: "text-paused",
  error: "text-error",
  failed: "text-error",
  missing: "text-warn",
  unknown: "text-muted",
};

/** A 14px status shape drawn like Linear's issue states. */
export function StatusGlyph({ glyph, className }: { glyph: Glyph; className?: string }) {
  const common = { viewBox: "0 0 14 14", className: cx("size-3.5 shrink-0", glyphColor[glyph], className), "aria-hidden": true } as const;
  switch (glyph) {
    case "ok":
      return (
        <svg {...common}>
          <circle cx="7" cy="7" r="6.25" fill="currentColor" />
          <path d="M4.3 7.2l1.8 1.8 3.6-3.8" fill="none" stroke="var(--color-background-full)" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" />
        </svg>
      );
    case "error":
    case "failed":
      return (
        <svg {...common}>
          <circle cx="7" cy="7" r="6.25" fill="currentColor" />
          {glyph === "error" ? (
            <path d="M7 3.8v3.6M7 9.6v.2" stroke="var(--color-background-full)" strokeWidth="1.6" strokeLinecap="round" />
          ) : (
            <path d="M4.9 4.9l4.2 4.2M9.1 4.9l-4.2 4.2" stroke="var(--color-background-full)" strokeWidth="1.5" strokeLinecap="round" />
          )}
        </svg>
      );
    case "pending":
      return (
        <svg {...common}>
          <circle cx="7" cy="7" r="5.75" fill="none" stroke="currentColor" strokeWidth="1.5" />
          <path d="M7 7V3.5A3.5 3.5 0 0 1 10.5 7z" fill="currentColor" />
        </svg>
      );
    case "progress":
      return (
        <svg {...common}>
          <circle cx="7" cy="7" r="5.75" fill="none" stroke="currentColor" strokeWidth="1.5" />
          <path d="M7 3.5a3.5 3.5 0 0 1 0 7z" fill="currentColor" />
        </svg>
      );
    case "running":
      return (
        <svg {...common} className={cx(common.className, "animate-spin [animation-duration:1.4s]")}>
          <circle cx="7" cy="7" r="5.75" fill="none" stroke="currentColor" strokeOpacity="0.25" strokeWidth="1.5" />
          <path d="M7 1.25A5.75 5.75 0 0 1 12.75 7" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" />
        </svg>
      );
    case "paused":
      return (
        <svg {...common}>
          <circle cx="7" cy="7" r="5.75" fill="none" stroke="currentColor" strokeWidth="1.5" />
          <path d="M5.6 5v4M8.4 5v4" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" />
        </svg>
      );
    case "missing":
    case "unknown":
      return (
        <svg {...common}>
          <circle cx="7" cy="7" r="5.75" fill="none" stroke="currentColor" strokeWidth="1.5" strokeDasharray="2.2 2" />
        </svg>
      );
  }
}

interface StatusStyle {
  label: string;
  glyph: Glyph;
  description: string;
}

export const syncStyles: Record<SyncStatus, StatusStyle> = {
  Synced: { label: "Synced", glyph: "ok", description: "Nomad matches Git." },
  OutOfSync: { label: "Out of sync", glyph: "pending", description: "Nomad differs from Git. A sync will apply the changes." },
  Unknown: { label: "Unknown", glyph: "unknown", description: "Caravan could not compare Git and Nomad." },
};

export const healthStyles: Record<HealthStatus, StatusStyle> = {
  Healthy: { label: "Healthy", glyph: "ok", description: "Everything is running as expected." },
  Progressing: { label: "Progressing", glyph: "progress", description: "A deployment is in progress." },
  Suspended: { label: "Waiting", glyph: "paused", description: "Waiting for an action, such as promoting canaries." },
  Missing: { label: "Missing", glyph: "missing", description: "The job does not exist or is stopped in Nomad." },
  Degraded: { label: "Degraded", glyph: "error", description: "Something is failing." },
  Unknown: { label: "Unknown", glyph: "unknown", description: "Caravan could not determine the health." },
};

export const phaseStyles: Record<Phase, StatusStyle> = {
  Running: { label: "Running", glyph: "running", description: "" },
  Succeeded: { label: "Succeeded", glyph: "ok", description: "" },
  Failed: { label: "Failed", glyph: "failed", description: "" },
};

export function Pill({ glyph, children, title, className }: { glyph?: Glyph; children: ReactNode; title?: string; className?: string }) {
  return (
    <span
      title={title}
      className={cx(
        "inline-flex h-6 shrink-0 items-center gap-1.5 rounded-md border border-separator-border bg-background-full px-2",
        "whitespace-nowrap text-caption-1-medium text-text-primary",
        className,
      )}
    >
      {glyph && <StatusGlyph glyph={glyph} />}
      {children}
    </span>
  );
}

export function SyncBadge({ status }: { status: SyncStatus }) {
  const s = syncStyles[status] ?? syncStyles.Unknown;
  return (
    <Pill glyph={s.glyph} title={s.description}>
      {s.label}
    </Pill>
  );
}

export function HealthBadge({ status }: { status: HealthStatus }) {
  const s = healthStyles[status] ?? healthStyles.Unknown;
  return (
    <Pill glyph={s.glyph} title={s.description}>
      {s.label}
    </Pill>
  );
}

export function PhaseBadge({ phase }: { phase: Phase }) {
  const s = phaseStyles[phase];
  return <Pill glyph={s.glyph}>{s.label}</Pill>;
}

/** The single state an application is grouped by in lists, most urgent first. */
export type AppState = "attention" | "syncing" | "outOfSync" | "deploying" | "healthy" | "unknown";

export const appStates: { id: AppState; label: string; glyph: Glyph }[] = [
  { id: "attention", label: "Needs attention", glyph: "error" },
  { id: "syncing", label: "Syncing", glyph: "running" },
  { id: "outOfSync", label: "Out of sync", glyph: "pending" },
  { id: "deploying", label: "Deploying", glyph: "progress" },
  { id: "healthy", label: "Healthy", glyph: "ok" },
  { id: "unknown", label: "Unknown", glyph: "unknown" },
];

export function appState(a: Application): AppState {
  if (a.operation?.phase === "Running") return "syncing";
  if (
    a.conditions.some((c) => c.type === "Error") ||
    a.health.status === "Degraded" ||
    a.health.status === "Missing" ||
    (a.operation?.phase === "Failed" && a.sync.status === "OutOfSync")
  )
    return "attention";
  if (a.sync.status === "OutOfSync") return "outOfSync";
  if (a.health.status === "Progressing" || a.health.status === "Suspended") return "deploying";
  if (a.sync.status === "Unknown" || a.health.status === "Unknown") return "unknown";
  return "healthy";
}

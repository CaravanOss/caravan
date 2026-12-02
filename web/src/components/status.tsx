// Status badges. Every status pairs a color with an icon and a word, so it
// stays readable for color-blind users.
import {
  AlertTriangle,
  CheckCircle2,
  CircleDashed,
  CircleHelp,
  GitCompareArrows,
  HeartPulse,
  Loader2,
  PauseCircle,
  XCircle,
} from "lucide-react";
import type { ReactNode } from "react";
import type { HealthStatus, Phase, SyncStatus } from "../lib/api";
import { cx } from "./ui";

interface Style {
  label: string;
  className: string;
  icon: ReactNode;
  description: string;
}

const icon = "size-3.5 shrink-0";

export const syncStyles: Record<SyncStatus, Style> = {
  Synced: {
    label: "Synced",
    className: "bg-emerald-50 text-emerald-700 ring-emerald-600/20",
    icon: <CheckCircle2 className={icon} />,
    description: "Nomad matches Git.",
  },
  OutOfSync: {
    label: "Out of sync",
    className: "bg-amber-50 text-amber-800 ring-amber-600/20",
    icon: <GitCompareArrows className={icon} />,
    description: "Nomad differs from Git. A sync will apply the changes.",
  },
  Unknown: {
    label: "Unknown",
    className: "bg-slate-100 text-slate-600 ring-slate-500/20",
    icon: <CircleHelp className={icon} />,
    description: "Ward could not compare Git and Nomad.",
  },
};

export const healthStyles: Record<HealthStatus, Style> = {
  Healthy: {
    label: "Healthy",
    className: "bg-emerald-50 text-emerald-700 ring-emerald-600/20",
    icon: <HeartPulse className={icon} />,
    description: "Everything is running as expected.",
  },
  Progressing: {
    label: "Progressing",
    className: "bg-sky-50 text-sky-700 ring-sky-600/20",
    icon: <Loader2 className={cx(icon, "animate-spin")} />,
    description: "A deployment is in progress.",
  },
  Suspended: {
    label: "Waiting",
    className: "bg-violet-50 text-violet-700 ring-violet-600/20",
    icon: <PauseCircle className={icon} />,
    description: "Waiting for an action, such as promoting canaries.",
  },
  Missing: {
    label: "Missing",
    className: "bg-orange-50 text-orange-700 ring-orange-600/20",
    icon: <CircleDashed className={icon} />,
    description: "The job does not exist or is stopped in Nomad.",
  },
  Degraded: {
    label: "Degraded",
    className: "bg-red-50 text-red-700 ring-red-600/20",
    icon: <AlertTriangle className={icon} />,
    description: "Something is failing.",
  },
  Unknown: {
    label: "Unknown",
    className: "bg-slate-100 text-slate-600 ring-slate-500/20",
    icon: <CircleHelp className={icon} />,
    description: "Ward could not determine the health.",
  },
};

const phaseStyles: Record<Phase, Style> = {
  Running: {
    label: "Running",
    className: "bg-sky-50 text-sky-700 ring-sky-600/20",
    icon: <Loader2 className={cx(icon, "animate-spin")} />,
    description: "",
  },
  Succeeded: {
    label: "Succeeded",
    className: "bg-emerald-50 text-emerald-700 ring-emerald-600/20",
    icon: <CheckCircle2 className={icon} />,
    description: "",
  },
  Failed: {
    label: "Failed",
    className: "bg-red-50 text-red-700 ring-red-600/20",
    icon: <XCircle className={icon} />,
    description: "",
  },
};

function Badge({ style, size = "md" }: { style: Style; size?: "sm" | "md" }) {
  return (
    <span
      title={style.description}
      className={cx(
        "inline-flex items-center gap-1.5 whitespace-nowrap rounded-full font-medium ring-1 ring-inset",
        size === "sm" ? "px-2 py-0.5 text-xs" : "px-2.5 py-1 text-xs",
        style.className,
      )}
    >
      {style.icon}
      {style.label}
    </span>
  );
}

export function SyncBadge({ status, size }: { status: SyncStatus; size?: "sm" | "md" }) {
  return <Badge style={syncStyles[status] ?? syncStyles.Unknown} size={size} />;
}

export function HealthBadge({ status, size }: { status: HealthStatus; size?: "sm" | "md" }) {
  return <Badge style={healthStyles[status] ?? healthStyles.Unknown} size={size} />;
}

export function PhaseBadge({ phase, size }: { phase: Phase; size?: "sm" | "md" }) {
  return <Badge style={phaseStyles[phase]} size={size} />;
}

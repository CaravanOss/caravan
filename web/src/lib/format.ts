// Formatting helpers that turn API values into plain language.

export function shortSha(sha?: string): string {
  return sha ? sha.slice(0, 7) : "";
}

export function timeAgo(iso?: string): string {
  if (!iso) return "never";
  const seconds = Math.round((Date.now() - new Date(iso).getTime()) / 1000);
  if (seconds < 5) return "just now";
  if (seconds < 60) return `${seconds} seconds ago`;
  const minutes = Math.round(seconds / 60);
  if (minutes < 60) return minutes === 1 ? "1 minute ago" : `${minutes} minutes ago`;
  const hours = Math.round(minutes / 60);
  if (hours < 24) return hours === 1 ? "1 hour ago" : `${hours} hours ago`;
  const days = Math.round(hours / 24);
  return days === 1 ? "yesterday" : `${days} days ago`;
}

export function dateTime(iso?: string): string {
  if (!iso) return "";
  return new Date(iso).toLocaleString(undefined, { dateStyle: "medium", timeStyle: "medium" });
}

export function duration(start: string, end?: string): string {
  const ms = (end ? new Date(end).getTime() : Date.now()) - new Date(start).getTime();
  const s = Math.max(0, Math.round(ms / 1000));
  if (s < 60) return `${s}s`;
  return `${Math.floor(s / 60)}m ${s % 60}s`;
}

/**
 * Makes a diff path readable:
 * "TaskGroups[web].Tasks[api].Config.image" -> ["Group web", "Task api", "Config", "image"]
 */
export function readablePath(path: string): string[] {
  const parts: string[] = [];
  const re = /([A-Za-z0-9_]+)(\[([^\]]*)\])?\.?/g;
  let m: RegExpExecArray | null;
  while ((m = re.exec(path)) !== null) {
    if (m[0] === "") break;
    const [, name, , key] = m;
    if (key !== undefined) {
      const label = name === "TaskGroups" ? "Group" : name === "Tasks" ? "Task" : name;
      parts.push(`${label} ${key}`);
    } else {
      parts.push(name);
    }
  }
  return parts.length ? parts : [path];
}

/** Friendly name for the agent/user that started an operation. */
export function initiator(by: string): string {
  switch (by) {
    case "automated":
      return "Auto-sync";
    case "automated (retry)":
      return "Auto-sync (retry)";
    case "self-heal":
      return "Self-heal";
    default:
      return by.replace(/^user/, "You");
  }
}

export function plural(n: number, singular: string, pluralForm = singular + "s"): string {
  return `${n} ${n === 1 ? singular : pluralForm}`;
}

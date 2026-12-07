// User interface preferences, stored in this browser only.
import { useSyncExternalStore } from "react";

export type ThemeChoice = "system" | "light" | "dark" | "midnight";
export type Accent = "indigo" | "blue" | "violet" | "emerald" | "orange" | "rose" | "slate";
export type Density = "comfortable" | "compact";
export type TimeFormat = "relative" | "absolute";

export interface Preferences {
  theme: ThemeChoice;
  accent: Accent;
  density: Density;
  time: TimeFormat;
  sidebarCollapsed: boolean;
}

export const defaults: Preferences = {
  theme: "system",
  accent: "indigo",
  density: "comfortable",
  time: "relative",
  sidebarCollapsed: false,
};

export const themes: { id: ThemeChoice; label: string; description: string }[] = [
  { id: "system", label: "System", description: "Like your device" },
  { id: "light", label: "Light", description: "Bright" },
  { id: "dark", label: "Dark", description: "Dark grey" },
  { id: "midnight", label: "Midnight", description: "Near black" },
];

export const accents: { id: Accent; label: string; swatch: string }[] = [
  { id: "indigo", label: "Indigo", swatch: "var(--color-indigo-500)" },
  { id: "blue", label: "Blue", swatch: "var(--color-blue-500)" },
  { id: "violet", label: "Violet", swatch: "var(--color-violet-500)" },
  { id: "emerald", label: "Emerald", swatch: "var(--color-emerald-500)" },
  { id: "orange", label: "Orange", swatch: "var(--color-orange-500)" },
  { id: "rose", label: "Rose", swatch: "var(--color-rose-500)" },
  { id: "slate", label: "Slate", swatch: "var(--color-slate-500)" },
];

const KEY = "caravan.preferences";
const listeners = new Set<() => void>();
let current: Preferences = load();

function load(): Preferences {
  try {
    const raw = localStorage.getItem(KEY);
    if (raw) return { ...defaults, ...JSON.parse(raw) };
  } catch {
    // Unavailable storage or invalid JSON: use the defaults.
  }
  return { ...defaults };
}

const darkQuery = window.matchMedia("(prefers-color-scheme: dark)");

/** Applies the preferences to <html>. See styles/caravan.css. */
function apply(p: Preferences, animate: boolean) {
  const root = document.documentElement;
  const dark = p.theme === "dark" || p.theme === "midnight" || (p.theme === "system" && darkQuery.matches);
  if (animate) {
    root.classList.add("theme-switching");
    window.setTimeout(() => root.classList.remove("theme-switching"), 250);
  }
  root.classList.toggle("dark", dark);
  if (p.theme === "midnight") root.dataset.theme = "midnight";
  else delete root.dataset.theme;
  root.dataset.accent = p.accent;
  root.dataset.density = p.density;
}

export function initPreferences() {
  apply(current, false);
  darkQuery.addEventListener("change", () => current.theme === "system" && apply(current, true));
  // Keep several tabs in step.
  window.addEventListener("storage", (e) => {
    if (e.key !== KEY) return;
    current = load();
    apply(current, true);
    listeners.forEach((l) => l());
  });
}

export function setPreference<K extends keyof Preferences>(key: K, value: Preferences[K]) {
  if (current[key] === value) return;
  const visual = key === "theme" || key === "accent" || key === "density";
  current = { ...current, [key]: value };
  try {
    localStorage.setItem(KEY, JSON.stringify(current));
  } catch {
    // The preference still applies to this page.
  }
  if (visual) apply(current, key === "theme");
  listeners.forEach((l) => l());
}

export function resetPreferences() {
  (Object.keys(defaults) as (keyof Preferences)[]).forEach((k) => setPreference(k, defaults[k]));
}

export function getPreferences(): Preferences {
  return current;
}

function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

export function usePreferences(): Preferences {
  return useSyncExternalStore(subscribe, getPreferences);
}

/** Next theme in the cycle used by the keyboard shortcut and the sidebar button. */
export function nextTheme(t: ThemeChoice): ThemeChoice {
  const order: ThemeChoice[] = ["light", "dark", "midnight"];
  const i = order.indexOf(t === "system" ? (darkQuery.matches ? "dark" : "light") : t);
  return order[(i + 1) % order.length];
}

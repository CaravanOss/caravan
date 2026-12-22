// Settings dialog. Layout adapted from the BoardUI settings modal (MIT):
// a navigation rail on the left, the selected page on the right.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import {
  RiCheckLine,
  RiCloseLine,
  RiGithubLine,
  RiInformationLine,
  RiKeyboardLine,
  RiPaletteLine,
  RiPlugLine,
} from "@remixicon/react";
import { useState, type FormEvent } from "react";
import { Radio, RadioGroup } from "react-aria-components";
import { SettingsCard, SettingsRow, SettingsSectionLabel } from "@/components/application/settings/settings-rows";
import { Button } from "@/components/base/buttons/button";
import { Kbd } from "@/components/base/kbd/kbd";
import { Modal } from "@/components/base/modal/modal";
import { SegmentedControl, SegmentedControlItem } from "@/components/base/segmented-control/segmented-control";
import { Switch } from "@/components/base/switch/switch";
import { toast } from "@/components/base/toast/toast";
import { api, getToken, setToken } from "@/lib/api";
import {
  accents,
  resetPreferences,
  setPreference,
  themes,
  usePreferences,
  type Accent,
  type Density,
  type ThemeChoice,
  type TimeFormat,
} from "@/lib/preferences";
import { cx } from "@/utils/cx";
import type { SettingsPage } from "./shell-context";
import type { IconType } from "./ui";

const allPages: { id: SettingsPage; label: string; icon: IconType }[] = [
  { id: "appearance", label: "Appearance", icon: RiPaletteLine },
  { id: "connection", label: "Connection", icon: RiPlugLine },
  { id: "shortcuts", label: "Keyboard shortcuts", icon: RiKeyboardLine },
  { id: "about", label: "About Caravan", icon: RiInformationLine },
];

export function SettingsDialog({
  open,
  page,
  onPageChange,
  onClose,
  controlPlane = false,
}: {
  open: boolean;
  page: SettingsPage;
  onPageChange: (p: SettingsPage) => void;
  onClose: () => void;
  /** The control plane has no Nomad connection of its own, only its token. */
  controlPlane?: boolean;
}) {
  const pages = controlPlane ? allPages.map((p) => (p.id === "connection" ? { ...p, label: "Access" } : p)) : allPages;
  const current = pages.find((p) => p.id === page) ?? pages[0];
  return (
    <Modal
      isOpen={open}
      onOpenChange={(o) => !o && onClose()}
      size="xl"
      aria-label="Settings"
      className="h-[600px] max-h-[calc(100dvh-32px)] flex-row gap-0 rounded-2xl py-0"
    >
      <nav
        aria-label="Settings sections"
        className="flex w-14 shrink-0 flex-col gap-1 border-e border-separator-border bg-background-secondary-default p-2.5 sm:w-52"
      >
        <span className="hidden px-2 pb-1.5 pt-1 text-caption-1-medium text-text-tertiary sm:block">Settings</span>
        {pages.map((p) => {
          const selected = p.id === page;
          return (
            <button
              key={p.id}
              type="button"
              title={p.label}
              aria-current={selected ? "page" : undefined}
              onClick={() => onPageChange(p.id)}
              className={cx(
                "flex h-8 w-full cursor-pointer items-center gap-2.5 rounded-lg px-2 text-start outline-none",
                "transition-colors duration-150 focus-visible:ring-2 focus-visible:ring-border-focus-ring",
                selected ? "bg-background-tertiary-default" : "hover:bg-background-secondary-hover",
              )}
            >
              <p.icon className={cx("size-4 shrink-0", selected ? "text-text-primary" : "text-foreground-icon-secondary")} aria-hidden />
              <span className={cx("hidden truncate text-body-2-medium sm:block", selected ? "text-text-primary" : "text-text-secondary")}>
                {p.label}
              </span>
            </button>
          );
        })}
      </nav>

      <div className="flex min-w-0 flex-1 flex-col">
        <div className="flex shrink-0 items-center justify-between px-7 pb-3 pt-6">
          <h2 className="text-title-3-semibold text-text-primary">{current.label}</h2>
          <button
            type="button"
            aria-label="Close the settings"
            onClick={onClose}
            className="grid size-7 cursor-pointer place-items-center rounded-full bg-background-tertiary-default text-foreground-icon-secondary hover:bg-background-tertiary-hover"
          >
            <RiCloseLine className="size-4" aria-hidden />
          </button>
        </div>
        <div className="min-h-0 flex-1 overflow-y-auto px-7 pb-7">
          {page === "appearance" && <AppearancePage />}
          {page === "connection" && <ConnectionPage onClose={onClose} controlPlane={controlPlane} />}
          {page === "shortcuts" && <ShortcutsPage controlPlane={controlPlane} />}
          {page === "about" && <AboutPage />}
        </div>
      </div>
    </Modal>
  );
}

/** A miniature window drawn with the colours of a theme. */
function ThemePreview({ theme }: { theme: ThemeChoice }) {
  const palettes = {
    light: { bg: "#ffffff", side: "#f7f7f7", line: "#e5e5e5", text: "#a3a3a3" },
    dark: { bg: "#121212", side: "#171717", line: "#2e2e2e", text: "#525252" },
    midnight: { bg: "#08090a", side: "#0f1012", line: "#1f2023", text: "#45484e" },
  };
  const half = theme === "system";
  const render = (p: (typeof palettes)["light"], clip?: string) => (
    <svg viewBox="0 0 120 72" className="absolute inset-0 size-full" style={clip ? { clipPath: clip } : undefined} aria-hidden>
      <rect width="120" height="72" fill={p.bg} />
      <rect width="34" height="72" fill={p.side} />
      <rect x="6" y="8" width="8" height="8" rx="2" fill="var(--color-accent-500)" />
      {[24, 32, 40].map((y) => (
        <rect key={y} x="6" y={y} width="20" height="3" rx="1.5" fill={p.text} />
      ))}
      {[10, 22, 34, 46, 58].map((y, i) => (
        <g key={y}>
          <circle cx="44" cy={y + 1.5} r="2.5" fill={i === 1 ? "#f59e0b" : "#10b981"} />
          <rect x="50" y={y} width={i % 2 ? 40 : 54} height="3" rx="1.5" fill={p.text} />
          <rect x="34" y={y + 7} width="86" height="0.6" fill={p.line} />
        </g>
      ))}
    </svg>
  );
  return (
    <span className="relative block aspect-[5/3] w-full overflow-hidden rounded-lg border border-separator-border">
      {half ? (
        <>
          {render(palettes.light)}
          {render(palettes.dark, "polygon(55% 0, 100% 0, 100% 100%, 45% 100%)")}
        </>
      ) : (
        render(palettes[theme])
      )}
    </span>
  );
}

function AppearancePage() {
  const prefs = usePreferences();
  return (
    <div className="flex flex-col gap-6">
      <section className="flex flex-col gap-2">
        <SettingsSectionLabel>Theme</SettingsSectionLabel>
        <RadioGroup
          aria-label="Theme"
          value={prefs.theme}
          onChange={(v) => setPreference("theme", v as ThemeChoice)}
          className="grid grid-cols-2 gap-3 sm:grid-cols-4"
        >
          {themes.map((t) => (
            <Radio
              key={t.id}
              value={t.id}
              className={({ isSelected, isFocusVisible }) =>
                cx(
                  "flex cursor-pointer flex-col gap-2 rounded-xl border p-2 outline-none transition-colors",
                  isSelected ? "border-accent-500 ring-1 ring-accent-500" : "border-separator-border hover:border-separator-border-strong",
                  isFocusVisible && "ring-2 ring-border-focus-ring",
                )
              }
            >
              {({ isSelected }) => (
                <>
                  <ThemePreview theme={t.id} />
                  <span className="flex items-center justify-between gap-1 px-0.5">
                    <span className="min-w-0">
                      <span className="block text-body-2-medium text-text-primary">{t.label}</span>
                      <span className="block truncate text-caption-1-regular text-text-tertiary">{t.description}</span>
                    </span>
                    {isSelected && <RiCheckLine className="size-4 shrink-0 text-accent-500" aria-hidden />}
                  </span>
                </>
              )}
            </Radio>
          ))}
        </RadioGroup>
      </section>

      <section className="flex flex-col gap-2">
        <SettingsSectionLabel>Interface</SettingsSectionLabel>
        <SettingsCard>
          <SettingsRow label="Accent colour" description="Buttons, selection and focus rings.">
            <RadioGroup
              aria-label="Accent colour"
              orientation="horizontal"
              value={prefs.accent}
              onChange={(v) => setPreference("accent", v as Accent)}
              className="flex flex-wrap items-center gap-1.5"
            >
              {accents.map((a) => (
                <Radio
                  key={a.id}
                  value={a.id}
                  aria-label={a.label}
                  className={({ isSelected, isFocusVisible }) =>
                    cx(
                      "grid size-6 cursor-pointer place-items-center rounded-full outline-none ring-offset-2 ring-offset-background-secondary-default transition-shadow",
                      isSelected && "ring-2 ring-text-primary",
                      isFocusVisible && "ring-2 ring-border-focus-ring",
                    )
                  }
                >
                  {({ isSelected }) => (
                    <span title={a.label} className="grid size-5 place-items-center rounded-full" style={{ background: a.swatch }}>
                      {isSelected && <RiCheckLine className="size-3.5 text-white" aria-hidden />}
                    </span>
                  )}
                </Radio>
              ))}
            </RadioGroup>
          </SettingsRow>
          <SettingsRow label="Density" description="Compact fits more applications and jobs on the screen.">
            <SegmentedControl
              aria-label="Density"
              selectedKeys={[prefs.density]}
              onSelectionChange={(keys) => {
                const v = [...keys][0];
                if (v) setPreference("density", v as Density);
              }}
            >
              <SegmentedControlItem id="comfortable">Comfortable</SegmentedControlItem>
              <SegmentedControlItem id="compact">Compact</SegmentedControlItem>
            </SegmentedControl>
          </SettingsRow>
          <SettingsRow label="Dates" description='Show "5 minutes ago" or the exact date and time.'>
            <SegmentedControl
              aria-label="Date format"
              selectedKeys={[prefs.time]}
              onSelectionChange={(keys) => {
                const v = [...keys][0];
                if (v) setPreference("time", v as TimeFormat);
              }}
            >
              <SegmentedControlItem id="relative">Relative</SegmentedControlItem>
              <SegmentedControlItem id="absolute">Exact</SegmentedControlItem>
            </SegmentedControl>
          </SettingsRow>
          <SettingsRow label="Collapse the sidebar" description="Show only the icons. Shortcut: [">
            <Switch isSelected={prefs.sidebarCollapsed} onChange={(v) => setPreference("sidebarCollapsed", v)} aria-label="Collapse the sidebar" />
          </SettingsRow>
        </SettingsCard>
      </section>

      <div>
        <Button variant="secondary" size="small" onClick={resetPreferences}>
          Reset to defaults
        </Button>
        <p className="mt-2 text-caption-1-regular text-text-tertiary">Preferences are saved in this browser only.</p>
      </div>
    </div>
  );
}

function ConnectionPage({ onClose, controlPlane }: { onClose: () => void; controlPlane: boolean }) {
  const qc = useQueryClient();
  const status = useQuery({ queryKey: ["status"], queryFn: api.status, refetchInterval: 10000 });
  const [editing, setEditing] = useState(false);
  const [value, setValue] = useState("");
  const hasToken = getToken() !== "";
  const s = status.data;

  const save = (e: FormEvent) => {
    e.preventDefault();
    setToken(value.trim());
    setValue("");
    setEditing(false);
    qc.resetQueries();
    toast("API token saved", { status: "success" });
  };

  return (
    <div className="flex flex-col gap-6">
      {!controlPlane && (
        <section className="flex flex-col gap-2">
          <SettingsSectionLabel>Nomad</SettingsSectionLabel>
          <SettingsCard>
            <SettingsRow label="Status">
              <span className="flex items-center gap-2 text-body-2-medium text-text-primary">
                <span className={cx("size-2 rounded-full", !s ? "bg-muted" : s.cluster.connected ? "bg-ok" : "bg-error")} />
                {!s ? "Checking…" : s.cluster.connected ? "Connected" : "Unreachable"}
              </span>
            </SettingsRow>
            <SettingsRow label="Address">
              <span className="font-mono text-body-2-regular text-text-secondary">{s?.cluster.address || "—"}</span>
            </SettingsRow>
            <SettingsRow label="Version and region">
              <span className="text-body-2-regular text-text-secondary">
                {s ? `${s.cluster.version || "?"} · ${s.cluster.region || "?"}` : "—"}
              </span>
            </SettingsRow>
          </SettingsCard>
          <p className="px-3 text-caption-1-regular text-text-tertiary">
            The cluster is set in the <code className="font-mono">cluster</code> block of the agent configuration.
          </p>
        </section>
      )}

      <section className="flex flex-col gap-2">
        <SettingsSectionLabel>Access</SettingsSectionLabel>
        <SettingsCard>
          <SettingsRow
            label={controlPlane ? "Administrator token" : "API token"}
            description={
              controlPlane || s?.authRequired
                ? hasToken
                  ? "A token is saved in this browser."
                  : `This ${controlPlane ? "control plane" : "agent"} requires a token.`
                : "This agent does not require a token."
            }
          >
            {!editing && (
              <div className="flex gap-2">
                {hasToken && (
                  <Button
                    variant="secondary"
                    size="small"
                    onClick={() => {
                      setToken("");
                      qc.resetQueries();
                      onClose();
                    }}
                  >
                    Sign out
                  </Button>
                )}
                <Button variant="secondary" size="small" onClick={() => setEditing(true)}>
                  {hasToken ? "Change" : "Set a token"}
                </Button>
              </div>
            )}
          </SettingsRow>
          {editing && (
            <form onSubmit={save} className="flex items-center gap-2 py-2.5 pe-2.5">
              <input
                type="password"
                autoFocus
                required
                aria-label="API token"
                placeholder="Paste the token"
                value={value}
                onChange={(e) => setValue(e.target.value)}
                className="h-8 min-w-0 flex-1 rounded-lg border border-separator-border bg-background-full px-2.5 text-body-2-regular text-text-primary outline-none placeholder:text-text-placeholder focus:border-accent-500 focus:ring-2 focus:ring-accent-500/20"
              />
              <Button size="small" type="submit">
                Save
              </Button>
              <Button size="small" variant="secondary" onClick={() => setEditing(false)}>
                Cancel
              </Button>
            </form>
          )}
        </SettingsCard>
      </section>
    </div>
  );
}

export const shortcuts: { group: string; items: { keys: string[]; label: string }[] }[] = [
  {
    group: "General",
    items: [
      { keys: ["⌘", "K"], label: "Search and run commands" },
      { keys: [","], label: "Appearance and preferences" },
      { keys: ["N"], label: "New application" },
      { keys: ["?"], label: "Show the keyboard shortcuts" },
      { keys: ["["], label: "Collapse or expand the sidebar" },
      { keys: ["⇧", "T"], label: "Switch theme (light, dark, midnight)" },
    ],
  },
  {
    group: "Navigation",
    items: [
      { keys: ["G", "A"], label: "Go to applications" },
      { keys: ["G", "C"], label: "Go to the cluster" },
      { keys: ["G", "S"], label: "Go to the settings" },
      { keys: ["/"], label: "Search the applications list" },
      { keys: ["J", "K"], label: "Move down and up in the applications list" },
      { keys: ["↵"], label: "Open the selected application" },
    ],
  },
  {
    group: "Application",
    items: [
      { keys: ["S"], label: "Sync" },
      { keys: ["R"], label: "Refresh (compare with Git now)" },
      { keys: ["1", "2", "3"], label: "Show changes, jobs or history" },
      { keys: ["Esc"], label: "Back to the applications" },
    ],
  },
];

const controlPlaneShortcuts: typeof shortcuts = [
  { group: "General", items: shortcuts[0].items.filter((s) => s.keys[0] !== "⌘") },
  {
    group: "Navigation",
    items: [
      { keys: ["G", "C"], label: "Go to the clusters" },
      { keys: ["G", "A"], label: "Go to the applications" },
      { keys: ["G", "R"], label: "Go to the repositories" },
    ],
  },
];

function ShortcutsPage({ controlPlane }: { controlPlane: boolean }) {
  return (
    <div className="flex flex-col gap-6">
      {(controlPlane ? controlPlaneShortcuts : shortcuts).map((g) => (
        <section key={g.group} className="flex flex-col gap-2">
          <SettingsSectionLabel>{g.group}</SettingsSectionLabel>
          <SettingsCard>
            {g.items.map((s) => (
              <SettingsRow key={s.label} label={s.label}>
                <span className="flex gap-1">
                  {s.keys.map((k) => (
                    <Kbd key={k} className="min-w-5 px-1.5">
                      {k}
                    </Kbd>
                  ))}
                </span>
              </SettingsRow>
            ))}
          </SettingsCard>
        </section>
      ))}
      {!controlPlane && <p className="px-3 text-caption-1-regular text-text-tertiary">On Windows and Linux, use Ctrl instead of ⌘.</p>}
    </div>
  );
}

function AboutPage() {
  const status = useQuery({ queryKey: ["status"], queryFn: api.status });
  return (
    <div className="flex flex-col gap-6">
      <SettingsCard>
        <SettingsRow label="Version">
          <span className="font-mono text-body-2-regular text-text-secondary">{status.data?.version ?? "—"}</span>
        </SettingsRow>
        <SettingsRow label="Build">
          <span className="font-mono text-body-2-regular text-text-secondary">{status.data?.commit ?? "—"}</span>
        </SettingsRow>
        <SettingsRow label="License">
          <span className="text-body-2-regular text-text-secondary">Apache 2.0</span>
        </SettingsRow>
      </SettingsCard>
      <div className="flex flex-wrap gap-2">
        <a
          href="https://github.com/CaravanOss/caravan"
          target="_blank"
          rel="noreferrer"
          className="inline-flex h-8 items-center gap-1.5 rounded-lg border border-separator-border px-3 text-body-2-medium text-text-primary hover:bg-background-secondary-hover"
        >
          <RiGithubLine className="size-4" aria-hidden /> Source code
        </a>
        <a
          href="https://github.com/CaravanOss/caravan/issues/new/choose"
          target="_blank"
          rel="noreferrer"
          className="inline-flex h-8 items-center gap-1.5 rounded-lg border border-separator-border px-3 text-body-2-medium text-text-primary hover:bg-background-secondary-hover"
        >
          Report a problem
        </a>
      </div>
      <p className="text-caption-1-regular text-text-tertiary">
        Caravan is an independent open-source project, not affiliated with HashiCorp. The interface is built with BoardUI
        components, Remix Icon and the Inter typeface.
      </p>
    </div>
  );
}

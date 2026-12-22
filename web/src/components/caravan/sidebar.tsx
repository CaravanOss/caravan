// The application sidebar. Adapted from the BoardUI dashboard sidebar
// (MIT, see web/THIRD_PARTY_NOTICES.md): collapsible rail with animated labels,
// quick search, counters, theme control and settings.
import { useQuery } from "@tanstack/react-query";
import {
  RiAlertLine,
  RiApps2Line,
  RiBookOpenLine,
  RiCloseLine,
  RiGitPullRequestLine,
  RiLoopRightLine,
  RiMoonClearLine,
  RiMoonLine,
  RiSearchLine,
  RiServerLine,
  RiSettings4Line,
  RiSideBarFill,
  RiSunLine,
} from "@remixicon/react";
import type { ReactNode } from "react";
import { Counter } from "@/components/base/badges/counter";
import { Kbd } from "@/components/base/kbd/kbd";
import { api } from "@/lib/api";
import { setPreference, usePreferences, type ThemeChoice } from "@/lib/preferences";
import { Link, useRouter } from "@/lib/router";
import { cx } from "@/utils/cx";
import { appState } from "./status";
import type { IconType } from "./ui";
import { useShell } from "./shell-context";

export function Logo({ className }: { className?: string }) {
  // The caravan mark: the light variant for light themes, the other one (with a light star) for dark ones.
  return (
    <span className={cx("relative inline-flex h-7 w-10 shrink-0 items-center justify-center", className)} aria-hidden>
      <img src="/logo.png" alt="" draggable={false} className="max-h-full max-w-full object-contain dark:hidden" />
      <img src="/logo-dark.png" alt="" draggable={false} className="hidden max-h-full max-w-full object-contain dark:block" />
    </span>
  );
}

/** Label or badge slot that blurs and shrinks away when the rail collapses (BoardUI). */
export function Collapsible({ collapsed, children, className }: { collapsed: boolean; children: ReactNode; className?: string }) {
  return (
    <span
      className={cx(
        "flex min-w-0 items-center overflow-hidden transition-[max-width,opacity,filter] duration-300 ease-in-out",
        collapsed ? "max-w-0 opacity-0 blur-[3px]" : "max-w-full opacity-100 blur-0",
        className,
      )}
    >
      {children}
    </span>
  );
}

export function NavItem({
  icon: Icon,
  label,
  to,
  badge,
  selected,
  collapsed,
  onClick,
  external,
  shortcut,
}: {
  icon: IconType;
  label: string;
  to?: string;
  badge?: ReactNode;
  selected?: boolean;
  collapsed: boolean;
  onClick?: () => void;
  external?: boolean;
  shortcut?: string;
}) {
  const className = cx(
    "group flex h-8 items-center justify-between overflow-hidden rounded-lg px-2 outline-none",
    "transition-[width,background-color] duration-300 ease-in-out focus-visible:ring-2 focus-visible:ring-border-focus-ring",
    collapsed ? "w-8" : "w-full",
    selected ? "bg-background-tertiary-default" : "hover:bg-background-secondary-hover",
  );
  const content = (
    <>
      <span className="flex min-w-0 items-center gap-2.5">
        <Icon
          className={cx("size-4 shrink-0", selected ? "text-text-primary" : "text-foreground-icon-secondary group-hover:text-foreground-icon-primary")}
          aria-hidden
        />
        <Collapsible collapsed={collapsed}>
          <span className={cx("whitespace-nowrap text-body-2-medium", selected ? "text-text-primary" : "text-text-secondary group-hover:text-text-primary")}>
            {label}
          </span>
        </Collapsible>
      </span>
      {(badge || shortcut) && (
        <Collapsible collapsed={collapsed}>
          {badge ?? <Kbd className="opacity-0 transition-opacity group-hover:opacity-100">{shortcut}</Kbd>}
        </Collapsible>
      )}
    </>
  );
  const title = collapsed ? label : shortcut ? `${label} (${shortcut})` : undefined;
  if (onClick) {
    return (
      <button type="button" onClick={onClick} title={title} aria-label={label} className={cx(className, "cursor-pointer")}>
        {content}
      </button>
    );
  }
  if (external) {
    return (
      <a href={to} target="_blank" rel="noreferrer" title={title} aria-label={label} className={className}>
        {content}
      </a>
    );
  }
  return (
    <Link to={to!} title={title} aria-label={label} aria-current={selected ? "page" : undefined} className={className}>
      {content}
    </Link>
  );
}

const themeOptions: { id: Exclude<ThemeChoice, "system">; label: string; Icon: IconType }[] = [
  { id: "light", label: "Light theme", Icon: RiSunLine },
  { id: "dark", label: "Dark theme", Icon: RiMoonLine },
  { id: "midnight", label: "Midnight theme", Icon: RiMoonClearLine },
];

/** Three-way theme switch, styled like the BoardUI sidebar theme toggle. */
export function ThemeSwitch({ collapsed }: { collapsed: boolean }) {
  const { theme } = usePreferences();
  const resolved = theme === "system" ? (document.documentElement.classList.contains("dark") ? "dark" : "light") : theme;
  if (collapsed) {
    const i = themeOptions.findIndex((o) => o.id === resolved);
    const next = themeOptions[(i + 1) % themeOptions.length];
    const Current = themeOptions[i]?.Icon ?? RiSunLine;
    return (
      <button
        type="button"
        onClick={() => setPreference("theme", next.id)}
        title={`Switch to the ${next.label.toLowerCase()}`}
        aria-label={`Switch to the ${next.label.toLowerCase()}`}
        className="grid size-8 cursor-pointer place-items-center rounded-lg text-foreground-icon-secondary hover:bg-background-secondary-hover hover:text-foreground-icon-primary"
      >
        <Current className="size-4" aria-hidden />
      </button>
    );
  }
  return (
    <div role="group" aria-label="Theme" className="flex w-full items-center gap-0.5 rounded-lg bg-theme-toggle-sidebar-background p-0.5">
      {themeOptions.map(({ id, label, Icon }) => {
        const selected = resolved === id;
        return (
          <button
            key={id}
            type="button"
            aria-label={label}
            aria-pressed={selected}
            title={theme === "system" && selected ? `${label} (following your system)` : label}
            onClick={() => setPreference("theme", id)}
            className={cx(
              "grid h-6 flex-1 cursor-pointer place-items-center rounded-md outline-none transition-colors duration-150",
              "focus-visible:ring-2 focus-visible:ring-border-focus-ring",
              selected
                ? "bg-theme-toggle-sidebar-selected-background text-foreground-icon-primary shadow-xs"
                : "text-foreground-icon-secondary hover:text-foreground-icon-primary",
            )}
          >
            <Icon className="size-3.5" aria-hidden />
          </button>
        );
      })}
    </div>
  );
}

function ConnectionCard({ collapsed }: { collapsed: boolean }) {
  const status = useQuery({ queryKey: ["status"], queryFn: api.status, refetchInterval: 15000 });
  const connected = status.data?.cluster.connected;
  const setup = status.data?.setupNeeded;
  const dot = connected === undefined || setup ? "bg-muted" : connected ? "bg-ok" : "bg-error";
  const text = connected === undefined ? "Checking Nomad…" : setup ? "Nomad not configured" : connected ? "Connected to Nomad" : "Nomad unreachable";
  return (
    <Link
      to={setup ? "/settings/nomad" : "/cluster"}
      title={collapsed ? text : undefined}
      className={cx(
        "flex items-center gap-2.5 rounded-lg border border-separator-border bg-background-full px-2.5 py-2 outline-none",
        "transition-[width] duration-300 hover:border-separator-border-strong focus-visible:ring-2 focus-visible:ring-border-focus-ring",
        collapsed ? "w-8 justify-center px-0" : "w-full",
      )}
    >
      <span className="relative grid size-2 shrink-0 place-items-center">
        {connected && <span className={cx("absolute size-2 animate-ping rounded-full opacity-40", dot)} />}
        <span className={cx("size-2 rounded-full", dot)} />
      </span>
      <Collapsible collapsed={collapsed} className="flex-col items-start">
        <span className="whitespace-nowrap text-caption-1-medium text-text-primary">{text}</span>
        {status.data && (
          <span className="whitespace-nowrap text-caption-2-medium text-text-tertiary">
            {setup ? "Set it up in Settings" : status.data.cluster.address.replace(/^https?:\/\//, "")} · Caravan {status.data.version}
          </span>
        )}
      </Collapsible>
    </Link>
  );
}

export function Sidebar({ mobile = false, onClose }: { mobile?: boolean; onClose?: () => void }) {
  const { path, search } = useRouter();
  const { sidebarCollapsed } = usePreferences();
  const { openPalette } = useShell();
  const collapsed = mobile ? false : sidebarCollapsed;
  const apps = useQuery({ queryKey: ["applications"], queryFn: api.applications, refetchInterval: 5000 });

  const list = apps.data ?? [];
  const attention = list.filter((a) => appState(a) === "attention").length;
  const outOfSync = list.filter((a) => appState(a) === "outOfSync").length;
  const view = new URLSearchParams(search).get("view") ?? "all";
  const onApps = path === "/";
  const close = mobile ? onClose : undefined;

  return (
    <aside
      onClick={(e) => {
        // Close the mobile drawer after following a link.
        if (close && (e.target as HTMLElement).closest("a")) close();
      }}
      className={cx(
        "flex h-full shrink-0 flex-col justify-between gap-3 overflow-hidden bg-background-secondary-default",
        "transition-[width] duration-300 ease-in-out",
        collapsed ? "w-[52px] px-2.5 py-3" : "w-[240px] p-3",
      )}
    >
      <div className="-m-2 flex min-h-0 flex-col gap-3 overflow-y-auto p-2 [scrollbar-width:none]">
        {/* Workspace header and collapse control */}
        <div className={cx("flex", collapsed ? "flex-col-reverse items-start gap-3" : "items-center justify-between")}>
          <Link to="/" className="flex min-w-0 items-center gap-2 rounded-lg outline-none focus-visible:ring-2 focus-visible:ring-border-focus-ring">
            <Logo className={collapsed ? "h-6 w-8" : undefined} />
            <Collapsible collapsed={collapsed} className="flex-col items-start">
              <span className="whitespace-nowrap text-body-semibold leading-tight text-text-primary">Caravan</span>
              <span className="whitespace-nowrap text-caption-2-medium text-text-tertiary">GitOps for Nomad</span>
            </Collapsible>
          </Link>
          {mobile ? (
            <button type="button" aria-label="Close the menu" onClick={onClose} className="cursor-pointer text-foreground-icon-secondary">
              <RiCloseLine className="size-5" aria-hidden />
            </button>
          ) : (
            <button
              type="button"
              aria-label={collapsed ? "Expand the sidebar" : "Collapse the sidebar"}
              title={`${collapsed ? "Expand" : "Collapse"} the sidebar ([)`}
              aria-expanded={!collapsed}
              onClick={() => setPreference("sidebarCollapsed", !collapsed)}
              className={cx(
                "grid size-8 cursor-pointer place-items-center rounded-lg text-foreground-icon-secondary hover:bg-background-secondary-hover hover:text-foreground-icon-primary",
              )}
            >
              <RiSideBarFill className={cx("size-4 transition-transform duration-300", !collapsed && "-scale-x-100")} aria-hidden />
            </button>
          )}
        </div>

        {/* Quick search opens the command menu */}
        <button
          type="button"
          onClick={openPalette}
          aria-label="Search and run commands"
          title={collapsed ? "Search (Ctrl K)" : undefined}
          className={cx(
            "flex h-8 cursor-pointer items-center justify-between gap-2 rounded-lg border border-separator-border bg-background-full px-2 outline-none",
            "transition-[width] duration-300 ease-in-out hover:border-separator-border-strong focus-visible:ring-2 focus-visible:ring-border-focus-ring",
            collapsed ? "w-8" : "w-full",
          )}
        >
          <span className="flex items-center gap-2">
            <RiSearchLine className="size-4 shrink-0 text-foreground-icon-secondary" aria-hidden />
            <Collapsible collapsed={collapsed}>
              <span className="whitespace-nowrap text-body-2-regular text-text-tertiary">Search…</span>
            </Collapsible>
          </span>
          <Collapsible collapsed={collapsed}>
            <Kbd>⌘K</Kbd>
          </Collapsible>
        </button>

        <nav aria-label="Main" className="flex flex-col gap-0.5">
          <NavItem
            icon={RiApps2Line}
            label="Applications"
            to="/"
            selected={onApps && view === "all"}
            collapsed={collapsed}
            badge={list.length > 0 ? <Counter>{list.length}</Counter> : undefined}
          />
          <NavItem
            icon={RiAlertLine}
            label="Needs attention"
            to="/?view=attention"
            selected={onApps && view === "attention"}
            collapsed={collapsed}
            badge={attention > 0 ? <Counter color="primary">{attention}</Counter> : undefined}
          />
          <NavItem
            icon={RiGitPullRequestLine}
            label="Out of sync"
            to="/?view=outOfSync"
            selected={onApps && view === "outOfSync"}
            collapsed={collapsed}
            badge={outOfSync > 0 ? <Counter>{outOfSync}</Counter> : undefined}
          />
          <NavItem
            icon={RiLoopRightLine}
            label="Deploying"
            to="/?view=deploying"
            selected={onApps && view === "deploying"}
            collapsed={collapsed}
          />
        </nav>

        <div className="flex flex-col gap-0.5">
          <Collapsible collapsed={collapsed}>
            <span className="px-2 pb-1 pt-2 text-caption-1-medium text-text-tertiary">Infrastructure</span>
          </Collapsible>
          <NavItem icon={RiServerLine} label="Cluster" to="/cluster" selected={path === "/cluster"} collapsed={collapsed} shortcut="G C" />
        </div>
      </div>

      <div className="flex shrink-0 flex-col gap-2">
        <ThemeSwitch collapsed={collapsed} />
        <nav aria-label="Secondary" className="flex flex-col gap-0.5">
          <NavItem icon={RiSettings4Line} label="Settings" to="/settings/nomad" selected={path.startsWith("/settings")} collapsed={collapsed} shortcut="G S" />
          <NavItem icon={RiBookOpenLine} label="Documentation" to="https://github.com/CaravanOss/caravan#readme" external collapsed={collapsed} />
        </nav>
        <ConnectionCard collapsed={collapsed} />
      </div>
    </aside>
  );
}

// The sidebar of the control plane: clusters, applications and repositories
// of every cluster, instead of the pages of one agent.
import { RiApps2Line, RiBookOpenLine, RiCloseLine, RiGitRepositoryLine, RiServerLine, RiSettings4Line, RiSideBarFill } from "@remixicon/react";
import { useQuery } from "@tanstack/react-query";
import { Counter } from "@/components/base/badges/counter";
import { cp } from "@/lib/controlplane";
import { setPreference, usePreferences } from "@/lib/preferences";
import { Link, useRouter } from "@/lib/router";
import { cx } from "@/utils/cx";
import { useShell } from "./shell-context";
import { Collapsible, Logo, NavItem, ThemeSwitch } from "./sidebar";

export function ControlPlaneSidebar({ mobile = false, onClose }: { mobile?: boolean; onClose?: () => void }) {
  const { path } = useRouter();
  const { sidebarCollapsed } = usePreferences();
  const { openSettings } = useShell();
  const collapsed = mobile ? false : sidebarCollapsed;
  const clusters = useQuery({ queryKey: ["cp", "clusters"], queryFn: cp.clusters, refetchInterval: 10000 });
  const apps = useQuery({ queryKey: ["cp", "applications"], queryFn: () => cp.applications(), refetchInterval: 10000 });

  return (
    <aside
      onClick={(e) => {
        if (mobile && onClose && (e.target as HTMLElement).closest("a")) onClose();
      }}
      className={cx(
        "flex h-full shrink-0 flex-col justify-between gap-3 overflow-hidden bg-background-secondary-default",
        "transition-[width] duration-300 ease-in-out",
        collapsed ? "w-[52px] px-2.5 py-3" : "w-[240px] p-3",
      )}
    >
      <div className="-m-2 flex min-h-0 flex-col gap-3 overflow-y-auto p-2 [scrollbar-width:none]">
        <div className={cx("flex", collapsed ? "flex-col-reverse items-start gap-3" : "items-center justify-between")}>
          <Link to="/" className="flex min-w-0 items-center gap-2 rounded-lg outline-none focus-visible:ring-2 focus-visible:ring-border-focus-ring">
            <Logo className={collapsed ? "h-6 w-8" : undefined} />
            <Collapsible collapsed={collapsed} className="flex-col items-start">
              <span className="whitespace-nowrap text-body-semibold leading-tight text-text-primary">Caravan</span>
              <span className="whitespace-nowrap text-caption-2-medium text-text-tertiary">Control plane</span>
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
              className="grid size-8 cursor-pointer place-items-center rounded-lg text-foreground-icon-secondary hover:bg-background-secondary-hover hover:text-foreground-icon-primary"
            >
              <RiSideBarFill className={cx("size-4 transition-transform duration-300", !collapsed && "-scale-x-100")} aria-hidden />
            </button>
          )}
        </div>

        <nav aria-label="Main" className="flex flex-col gap-0.5">
          <NavItem
            icon={RiServerLine}
            label="Clusters"
            to="/"
            selected={path === "/" || path.startsWith("/clusters/")}
            collapsed={collapsed}
            shortcut="G C"
            badge={clusters.data?.length ? <Counter>{clusters.data.length}</Counter> : undefined}
          />
          <NavItem
            icon={RiApps2Line}
            label="Applications"
            to="/applications"
            selected={path.startsWith("/applications")}
            collapsed={collapsed}
            shortcut="G A"
            badge={apps.data?.length ? <Counter>{apps.data.length}</Counter> : undefined}
          />
          <NavItem icon={RiGitRepositoryLine} label="Repositories" to="/repositories" selected={path === "/repositories"} collapsed={collapsed} shortcut="G R" />
        </nav>
      </div>

      <div className="flex shrink-0 flex-col gap-2">
        <ThemeSwitch collapsed={collapsed} />
        <nav aria-label="Secondary" className="flex flex-col gap-0.5">
          <NavItem icon={RiSettings4Line} label="Preferences" onClick={() => openSettings("appearance")} collapsed={collapsed} />
          <NavItem icon={RiBookOpenLine} label="Documentation" to="https://github.com/CaravanOss/caravan#control-plane-preview" external collapsed={collapsed} />
        </nav>
        <AgentsCard collapsed={collapsed} />
      </div>
    </aside>
  );
}

/** How many clusters have a connected agent. */
function AgentsCard({ collapsed }: { collapsed: boolean }) {
  const clusters = useQuery({ queryKey: ["cp", "clusters"], queryFn: cp.clusters, refetchInterval: 10000 });
  const list = clusters.data;
  const online = list?.filter((c) => c.agents?.some((a) => a.connected)).length ?? 0;
  const total = list?.length ?? 0;
  const dot = !list || total === 0 ? "bg-muted" : online === total ? "bg-ok" : "bg-warn";
  const text = !list ? "Checking agents…" : total === 0 ? "No cluster yet" : `${online} of ${total} cluster${total > 1 ? "s" : ""} connected`;
  return (
    <Link
      to="/"
      title={collapsed ? text : undefined}
      className={cx(
        "flex items-center gap-2.5 rounded-lg border border-separator-border bg-background-full px-2.5 py-2 outline-none",
        "transition-[width] duration-300 hover:border-separator-border-strong focus-visible:ring-2 focus-visible:ring-border-focus-ring",
        collapsed ? "w-8 justify-center px-0" : "w-full",
      )}
    >
      <span className={cx("size-2 shrink-0 rounded-full", dot)} />
      <Collapsible collapsed={collapsed} className="flex-col items-start">
        <span className="whitespace-nowrap text-caption-1-medium text-text-primary">{text}</span>
        <span className="whitespace-nowrap text-caption-2-medium text-text-tertiary">Agents report every 15 s</span>
      </Collapsible>
    </Link>
  );
}

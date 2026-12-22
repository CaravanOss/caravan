// The application frame: sidebar, an inset content panel (as in Linear),
// the command menu, the settings dialog and global keyboard shortcuts.
import { RiMenuLine } from "@remixicon/react";
import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { Toaster } from "@/components/base/toast/toast";
import { dialogOpen, isTyping, useHotkeys } from "@/lib/hotkeys";
import { getPreferences, nextTheme, setPreference } from "@/lib/preferences";
import { useRouter } from "@/lib/router";
import { cx } from "@/utils/cx";
import { CommandMenu } from "./command-menu";
import { SettingsDialog } from "./settings-dialog";
import { ShellContext, type SettingsPage } from "./shell-context";
import { ControlPlaneSidebar } from "./controlplane-sidebar";
import { Logo, Sidebar } from "./sidebar";

export function Layout({ children, controlPlane = false }: { children: ReactNode; controlPlane?: boolean }) {
  const SideNav = controlPlane ? ControlPlaneSidebar : Sidebar;
  const { navigate } = useRouter();
  const [paletteOpen, setPaletteOpen] = useState(false);
  const [settings, setSettings] = useState<{ open: boolean; page: SettingsPage }>({ open: false, page: "appearance" });
  const [drawerOpen, setDrawerOpen] = useState(false);
  const pendingG = useRef(0);

  const shell = useMemo(
    () => ({
      openPalette: () => setPaletteOpen(true),
      openSettings: (page: SettingsPage = "appearance") => setSettings({ open: true, page }),
    }),
    [],
  );

  // ⌘K / Ctrl+K works everywhere, even in a field.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        setPaletteOpen((o) => !o);
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  // Two-key sequences: G then A, G then C.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.metaKey || e.ctrlKey || e.altKey || isTyping(e) || dialogOpen()) return;
      const k = e.key.toLowerCase();
      if (Date.now() - pendingG.current < 1200) {
        pendingG.current = 0;
        if (controlPlane) {
          if (k === "c") navigate("/");
          else if (k === "a") navigate("/applications");
          else if (k === "r") navigate("/repositories");
        } else if (k === "a") navigate("/");
        else if (k === "c") navigate("/cluster");
        else if (k === "s") navigate("/settings/nomad");
        return;
      }
      if (k === "g") pendingG.current = Date.now();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [navigate, controlPlane]);

  useHotkeys({
    ",": () => shell.openSettings("appearance"),
    "?": () => shell.openSettings("shortcuts"),
    "[": () => setPreference("sidebarCollapsed", !getPreferences().sidebarCollapsed),
    n: () => navigate("/applications/new"),
    T: () => setPreference("theme", nextTheme(getPreferences().theme)),
  });

  return (
    <ShellContext.Provider value={shell}>
      <div className="flex h-dvh overflow-hidden bg-background-secondary-default">
        <div className="hidden lg:flex">
          <SideNav />
        </div>

        {/* Mobile drawer */}
        <div className={cx("fixed inset-0 z-50 lg:hidden", drawerOpen ? "visible" : "invisible")} aria-hidden={!drawerOpen}>
          <button
            type="button"
            tabIndex={-1}
            aria-label="Close the menu"
            onClick={() => setDrawerOpen(false)}
            className={cx("absolute inset-0 bg-black/50 transition-opacity", drawerOpen ? "opacity-100" : "opacity-0")}
          />
          <div className={cx("absolute inset-y-0 left-0 shadow-xl transition-transform duration-300", drawerOpen ? "translate-x-0" : "-translate-x-full")}>
            {drawerOpen && <SideNav mobile onClose={() => setDrawerOpen(false)} />}
          </div>
        </div>

        <div className="flex min-w-0 flex-1 flex-col lg:py-2 lg:pe-2">
          <div className="flex h-12 shrink-0 items-center gap-3 border-b border-separator-border bg-background-full px-3 lg:hidden">
            <button
              type="button"
              aria-label="Open the menu"
              onClick={() => setDrawerOpen(true)}
              className="grid size-8 place-items-center rounded-lg text-foreground-icon-secondary hover:bg-background-secondary-hover"
            >
              <RiMenuLine className="size-5" aria-hidden />
            </button>
            <Logo className="h-6 w-9" />
            <span className="text-body-semibold text-text-primary">Caravan</span>
          </div>
          <main
            id="main"
            className="min-h-0 flex-1 overflow-y-auto bg-background-full lg:rounded-xl lg:border lg:border-separator-border lg:shadow-card"
          >
            {children}
          </main>
        </div>
      </div>

      {!controlPlane && <CommandMenu open={paletteOpen} onOpenChange={setPaletteOpen} />}
      <SettingsDialog
        open={settings.open}
        page={settings.page}
        onPageChange={(page) => setSettings({ open: true, page })}
        onClose={() => setSettings((s) => ({ ...s, open: false }))}
        controlPlane={controlPlane}
      />
      <Toaster position="bottom-end" />
    </ShellContext.Provider>
  );
}

/**
 * The bar at the top of a page: breadcrumb on the left, actions on the right,
 * sticky while the page scrolls.
 */
export function TopBar({ children, actions }: { children: ReactNode; actions?: ReactNode }) {
  return (
    <div className="sticky top-0 z-20 flex h-12 shrink-0 items-center justify-between gap-3 border-b border-separator-border bg-background-full/85 px-4 backdrop-blur-md sm:px-5">
      <div className="flex min-w-0 items-center gap-1.5 text-body-2-medium text-text-secondary">{children}</div>
      {actions && <div className="flex shrink-0 items-center gap-2">{actions}</div>}
    </div>
  );
}

/** Content width and padding for a page body. */
export function PageBody({ children, className, wide }: { children: ReactNode; className?: string; wide?: boolean }) {
  return <div className={cx("mx-auto w-full px-4 py-6 sm:px-6", wide ? "max-w-7xl" : "max-w-5xl", className)}>{children}</div>;
}

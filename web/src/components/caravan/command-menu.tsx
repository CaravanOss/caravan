// The ⌘K command menu: jump to any application or page, sync, refresh, and
// change the appearance without leaving the keyboard. Built on the BoardUI
// command palette.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import {
  RiAddLine,
  RiAlertLine,
  RiApps2Line,
  RiBookOpenLine,
  RiComputerLine,
  RiGitPullRequestLine,
  RiGitRepositoryLine,
  RiKeyboardLine,
  RiLayoutColumnLine,
  RiLineHeight,
  RiMoonClearLine,
  RiMoonLine,
  RiNodeTree,
  RiNotification3Line,
  RiPaletteLine,
  RiRefreshLine,
  RiServerLine,
  RiSettings4Line,
  RiShieldKeyholeLine,
  RiSunLine,
  RiUploadCloud2Line,
} from "@remixicon/react";
import type { Key } from "react-aria-components";
import { CommandPalette, CommandPaletteItem, CommandPaletteSection } from "@/components/base/command-palette/command-palette";
import { toast } from "@/components/base/toast/toast";
import { api } from "@/lib/api";
import { getPreferences, setPreference } from "@/lib/preferences";
import { useRouter } from "@/lib/router";
import { appState, StatusGlyph, appStates } from "./status";
import { useShell } from "./shell-context";

export function CommandMenu({ open, onOpenChange }: { open: boolean; onOpenChange: (open: boolean) => void }) {
  const { navigate } = useRouter();
  const { openSettings } = useShell();
  const qc = useQueryClient();
  const apps = useQuery({ queryKey: ["applications"], queryFn: api.applications, refetchInterval: 5000 });

  const status = useQuery({ queryKey: ["status"], queryFn: api.status, staleTime: 30000 });
  const editable = status.data?.mode === "ui" && !status.data.managed;

  const run = (key: Key) => {
    const id = String(key);
    const [kind, arg] = id.split(":", 2) as [string, string | undefined];
    switch (kind) {
      case "go":
        navigate(arg!);
        break;
      case "app":
        navigate(`/applications/${encodeURIComponent(arg!)}`);
        break;
      case "sync":
        navigate(`/applications/${encodeURIComponent(arg!)}?tab=changes&sync=1`);
        break;
      case "refresh":
        api.refresh(arg!).then(
          () => {
            toast(`Comparing ${arg} with Git…`, { status: "information" });
            setTimeout(() => qc.invalidateQueries({ queryKey: ["application", arg] }), 1500);
          },
          (e: Error) => toast(e.message, { status: "error" }),
        );
        break;
      case "theme":
        setPreference("theme", arg as never);
        break;
      case "density":
        setPreference("density", getPreferences().density === "compact" ? "comfortable" : "compact");
        break;
      case "sidebar":
        setPreference("sidebarCollapsed", !getPreferences().sidebarCollapsed);
        break;
      case "settings":
        openSettings(arg as never);
        break;
      case "accent":
        openSettings("appearance");
        break;
      case "docs":
        window.open("https://github.com/CaravanOss/caravan#readme", "_blank", "noopener");
        break;
    }
  };

  const list = apps.data ?? [];
  return (
    <CommandPalette
      isOpen={open}
      onOpenChange={onOpenChange}
      shortcut={false}
      aria-label="Command menu"
      placeholder="Search applications, pages and commands…"
      onAction={run}
      emptyState="Nothing matches your search."
    >
      {list.length > 0 && (
        <CommandPaletteSection title="Applications">
          {list.map((a) => {
            const state = appStates.find((s) => s.id === appState(a))!;
            return (
              <CommandPaletteItem
                key={`app:${a.name}`}
                id={`app:${a.name}`}
                textValue={`${a.name} ${a.destination.namespace} ${a.project}`}
                description={state.label}
              >
                <StatusGlyph glyph={state.glyph} />
                {a.name}
              </CommandPaletteItem>
            );
          })}
        </CommandPaletteSection>
      )}

      {list.length > 0 && (
        <CommandPaletteSection title="Actions">
          {list.map((a) => (
            <CommandPaletteItem key={`sync:${a.name}`} id={`sync:${a.name}`} icon={RiUploadCloud2Line} textValue={`Sync ${a.name}`}>
              Sync {a.name}…
            </CommandPaletteItem>
          ))}
          {list.map((a) => (
            <CommandPaletteItem key={`refresh:${a.name}`} id={`refresh:${a.name}`} icon={RiRefreshLine} textValue={`Refresh ${a.name}`}>
              Refresh {a.name}
            </CommandPaletteItem>
          ))}
        </CommandPaletteSection>
      )}

      <CommandPaletteSection title="Go to">
        <CommandPaletteItem id="go:/" icon={RiApps2Line} shortcut="G A">
          All applications
        </CommandPaletteItem>
        <CommandPaletteItem id="go:/?layout=map" icon={RiNodeTree}>
          Map of the applications
        </CommandPaletteItem>
        <CommandPaletteItem id="go:/?view=attention" icon={RiAlertLine}>
          Applications that need attention
        </CommandPaletteItem>
        <CommandPaletteItem id="go:/?view=outOfSync" icon={RiGitPullRequestLine}>
          Applications out of sync
        </CommandPaletteItem>
        <CommandPaletteItem id="go:/cluster" icon={RiServerLine} shortcut="G C">
          Cluster
        </CommandPaletteItem>
        {editable && (
          <CommandPaletteItem id="go:/applications/new" icon={RiAddLine} shortcut="N">
            New application
          </CommandPaletteItem>
        )}
        <CommandPaletteItem id="go:/settings/nomad" icon={RiServerLine} shortcut="G S" textValue="Settings Nomad cluster connection">
          Settings: Nomad cluster
        </CommandPaletteItem>
        <CommandPaletteItem id="go:/settings/repositories" icon={RiGitRepositoryLine} textValue="Settings repositories credentials">
          Settings: Repositories
        </CommandPaletteItem>
        <CommandPaletteItem id="go:/settings/notifications" icon={RiNotification3Line} textValue="Settings notifications slack discord webhook">
          Settings: Notifications
        </CommandPaletteItem>
        <CommandPaletteItem id="go:/settings/agent" icon={RiShieldKeyholeLine} textValue="Settings agent security API token metrics webhooks">
          Settings: Agent and security
        </CommandPaletteItem>
        <CommandPaletteItem id="settings:appearance" icon={RiSettings4Line} shortcut=",">
          Appearance and preferences
        </CommandPaletteItem>
        <CommandPaletteItem id="settings:shortcuts" icon={RiKeyboardLine} shortcut="?">
          Keyboard shortcuts
        </CommandPaletteItem>
        <CommandPaletteItem id="docs" icon={RiBookOpenLine}>
          Documentation
        </CommandPaletteItem>
      </CommandPaletteSection>

      <CommandPaletteSection title="Appearance">
        <CommandPaletteItem id="theme:light" icon={RiSunLine} textValue="Light theme">
          Use the light theme
        </CommandPaletteItem>
        <CommandPaletteItem id="theme:dark" icon={RiMoonLine} textValue="Dark theme">
          Use the dark theme
        </CommandPaletteItem>
        <CommandPaletteItem id="theme:midnight" icon={RiMoonClearLine} textValue="Midnight theme">
          Use the midnight theme
        </CommandPaletteItem>
        <CommandPaletteItem id="theme:system" icon={RiComputerLine} textValue="System theme">
          Follow the system theme
        </CommandPaletteItem>
        <CommandPaletteItem id="accent" icon={RiPaletteLine} textValue="Accent colour">
          Change the accent colour…
        </CommandPaletteItem>
        <CommandPaletteItem id="density" icon={RiLineHeight} textValue="Compact density comfortable">
          Toggle compact lists
        </CommandPaletteItem>
        <CommandPaletteItem id="sidebar" icon={RiLayoutColumnLine} shortcut="[">
          Toggle the sidebar
        </CommandPaletteItem>
      </CommandPaletteSection>
    </CommandPalette>
  );
}

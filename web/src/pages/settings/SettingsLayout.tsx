import { RiGitRepositoryLine, RiNotification3Line, RiPaletteLine, RiServerLine, RiSettings4Line, RiShieldKeyholeLine } from "@remixicon/react";
import type { ReactNode } from "react";
import { PageBody, TopBar } from "@/components/caravan/layout";
import { useShell } from "@/components/caravan/shell-context";
import { ReadOnlyNotice, useConfig } from "@/components/caravan/form";
import { PageLoading, type IconType } from "@/components/caravan/ui";
import type { ConfigView } from "@/lib/api";
import { Link, useRouter } from "@/lib/router";
import { cx } from "@/utils/cx";
import { ErrorPanel } from "../ErrorPanel";

export type SettingsSection = "nomad" | "repositories" | "notifications" | "agent";

export const settingsSections: { id: SettingsSection; label: string; icon: IconType; description: string }[] = [
  { id: "nomad", label: "Nomad cluster", icon: RiServerLine, description: "Address and token Caravan uses to manage Nomad." },
  { id: "repositories", label: "Repositories", icon: RiGitRepositoryLine, description: "Git credentials and commit statuses." },
  { id: "notifications", label: "Notifications", icon: RiNotification3Line, description: "Slack, Discord and webhooks." },
  { id: "agent", label: "Agent & security", icon: RiShieldKeyholeLine, description: "API token, webhooks, metrics and polling." },
];

/** The settings area: its own navigation, then the page. */
export function SettingsLayout({ section, children }: { section: SettingsSection; children: (view: ConfigView) => ReactNode }) {
  const config = useConfig();
  const { openSettings } = useShell();
  const { path } = useRouter();
  const current = settingsSections.find((s) => s.id === section)!;
  return (
    <>
      <TopBar>
        <RiSettings4Line className="size-4 text-foreground-icon-secondary" aria-hidden />
        <Link to="/settings/nomad" className="hover:text-text-primary">
          Settings
        </Link>
        <span aria-hidden className="text-text-tertiary">
          /
        </span>
        <span className="text-text-primary">{current.label}</span>
      </TopBar>
      <PageBody wide className="grid grid-cols-1 gap-8 lg:grid-cols-[13rem_minmax(0,1fr)]">
        <nav aria-label="Settings" className="lg:sticky lg:top-18 lg:self-start">
          <ul className="flex gap-1 overflow-x-auto pb-1 lg:flex-col lg:overflow-visible lg:pb-0">
            {settingsSections.map((s) => {
              const selected = path === `/settings/${s.id}`;
              return (
                <li key={s.id}>
                  <Link
                    to={`/settings/${s.id}`}
                    aria-current={selected ? "page" : undefined}
                    className={cx(
                      "flex items-center gap-2 whitespace-nowrap rounded-lg px-2.5 py-1.5 text-body-2-medium outline-none transition-colors focus-visible:ring-2 focus-visible:ring-border-focus-ring",
                      selected ? "bg-background-secondary-default text-text-primary" : "text-text-secondary hover:bg-background-secondary-default hover:text-text-primary",
                    )}
                  >
                    <s.icon className="size-4 shrink-0" aria-hidden />
                    {s.label}
                  </Link>
                </li>
              );
            })}
            <li className="lg:mt-3 lg:border-t lg:border-separator-border lg:pt-3">
              <button
                type="button"
                onClick={() => openSettings("appearance")}
                className="flex w-full cursor-pointer items-center gap-2 whitespace-nowrap rounded-lg px-2.5 py-1.5 text-body-2-medium text-text-secondary outline-none transition-colors hover:bg-background-secondary-default hover:text-text-primary focus-visible:ring-2 focus-visible:ring-border-focus-ring"
              >
                <RiPaletteLine className="size-4 shrink-0" aria-hidden />
                Appearance
              </button>
            </li>
          </ul>
        </nav>
        <div className="min-w-0">
          <header className="mb-2">
            <h1 className="text-title-2-semibold text-text-primary">{current.label}</h1>
            <p className="mt-1 text-body-regular text-text-secondary">{current.description}</p>
          </header>
          {config.isLoading && <PageLoading />}
          {config.error && <ErrorPanel error={config.error} />}
          {config.data && (
            <>
              {config.data.mode === "file" && !(config.data.managed && section === "repositories") && <ReadOnlyNotice file={config.data.file} />}
              {children(config.data)}
            </>
          )}
        </div>
      </PageBody>
    </>
  );
}

import { RiArrowRightSLine, RiFileCodeLine, RiFileTextLine, RiLayoutGridLine, RiTerminalBoxLine } from "@remixicon/react";
import { useQuery } from "@tanstack/react-query";
import { lazy, Suspense } from "react";
import { Tab, TabList, TabPanel, Tabs } from "@/components/base/tabs/tabs";
import { TopBar } from "@/components/caravan/layout";
import { HealthBadge, StatusGlyph, SyncBadge, healthStyles } from "@/components/caravan/status";
import { PageLoading } from "@/components/caravan/ui";
import { api } from "@/lib/api";
import { useHotkeys } from "@/lib/hotkeys";
import { Link, useRouter } from "@/lib/router";
import { ErrorPanel } from "./ErrorPanel";
import { DefinitionTab } from "./job/DefinitionTab";
import { LogsTab } from "./job/LogsTab";
import { OverviewTab } from "./job/OverviewTab";

// The terminal (xterm.js) is only loaded when the console is opened.
const ConsoleTab = lazy(() => import("./job/ConsoleTab").then((m) => ({ default: m.ConsoleTab })));

export type JobTab = "overview" | "logs" | "definition" | "console";

/** Where the job page keeps its state: the URL, so views can be shared. */
export function useJobParams() {
  const { path, search, navigate } = useRouter();
  const params = new URLSearchParams(search);
  const tab = (["overview", "logs", "definition", "console"].includes(params.get("tab") ?? "") ? params.get("tab") : "overview") as JobTab;
  const set = (changes: Record<string, string | undefined>) => {
    const next = new URLSearchParams(search);
    for (const [k, v] of Object.entries(changes)) {
      if (v) next.set(k, v);
      else next.delete(k);
    }
    const qs = next.toString();
    navigate(qs ? `${path}?${qs}` : path, { replace: true });
  };
  return { tab, alloc: params.get("alloc") ?? "", task: params.get("task") ?? "", set };
}

export function JobPage({ app, namespace, job }: { app: string; namespace: string; job: string }) {
  const { navigate } = useRouter();
  const { tab, set } = useJobParams();
  const application = useQuery({ queryKey: ["application", app], queryFn: () => api.application(app), refetchInterval: 4000 });
  const status = useQuery({ queryKey: ["status"], queryFn: api.status, staleTime: 30000 });
  const appUrl = `/applications/${encodeURIComponent(app)}`;

  useHotkeys({
    "1": () => set({ tab: "overview" }),
    "2": () => set({ tab: "logs" }),
    "3": () => set({ tab: "definition" }),
    "4": () => set({ tab: "console" }),
    Escape: () => navigate(`${appUrl}?tab=jobs`),
  });

  if (application.isLoading) return <PageLoading />;
  const resource = application.data?.resources.find((r) => r.namespace === namespace && r.name === job);
  const health = resource ? (healthStyles[resource.health.status] ?? healthStyles.Unknown) : undefined;

  return (
    <>
      <TopBar>
        <Link to="/" className="hidden rounded-md px-1 hover:bg-background-secondary-hover hover:text-text-primary sm:inline">
          Applications
        </Link>
        <RiArrowRightSLine className="hidden size-4 shrink-0 text-text-tertiary sm:inline" aria-hidden />
        <Link to={`${appUrl}?tab=jobs`} className="truncate rounded-md px-1 hover:bg-background-secondary-hover hover:text-text-primary">
          {app}
        </Link>
        <RiArrowRightSLine className="size-4 shrink-0 text-text-tertiary" aria-hidden />
        <span className="flex min-w-0 items-center gap-1.5 px-1 text-text-primary">
          {health && <StatusGlyph glyph={health.glyph} />}
          <span className="truncate">{job}</span>
        </span>
      </TopBar>

      {application.error && <ErrorPanel error={application.error} />}
      {application.data && !resource && (
        <ErrorPanel error={new Error(`${job} is not one of the jobs of ${app}. It may have been removed from Git.`)} />
      )}
      {application.data && resource && (
        <div className="mx-auto max-w-6xl px-4 py-6 sm:px-8">
          <header className="flex flex-wrap items-start justify-between gap-3">
            <div className="min-w-0">
              <h1 className="truncate text-title-2-semibold text-text-primary">{job}</h1>
              <p className="mt-1 flex flex-wrap items-center gap-x-2 text-body-2-regular text-text-secondary">
                <span>{resource.type ?? "job"}</span>
                <span aria-hidden>·</span>
                <span>namespace {namespace}</span>
                {resource.exists && (
                  <>
                    <span aria-hidden>·</span>
                    <span>version {resource.version}</span>
                  </>
                )}
                {resource.file && (
                  <>
                    <span aria-hidden>·</span>
                    <span className="font-mono text-caption-1-regular">{resource.file}</span>
                  </>
                )}
              </p>
            </div>
            <div className="flex items-center gap-2">
              {!resource.hook && <SyncBadge status={resource.sync} />}
              <HealthBadge status={resource.health.status} />
            </div>
          </header>

          <Tabs selectedKey={tab} onSelectionChange={(k) => set({ tab: String(k) === "overview" ? undefined : String(k) })} className="mt-6">
            <TabList aria-label="Job details" className="overflow-x-auto">
              <Tab id="overview" icon={RiLayoutGridLine}>
                Overview
              </Tab>
              <Tab id="logs" icon={RiFileTextLine}>
                Logs
              </Tab>
              <Tab id="definition" icon={RiFileCodeLine}>
                Definition
              </Tab>
              <Tab id="console" icon={RiTerminalBoxLine}>
                Console
              </Tab>
            </TabList>
            <TabPanel id="overview">
              <OverviewTab app={app} resource={resource} consoleOn={!!status.data?.console} />
            </TabPanel>
            <TabPanel id="logs">
              <LogsTab app={app} namespace={namespace} job={job} />
            </TabPanel>
            <TabPanel id="definition">
              <DefinitionTab app={app} resource={resource} />
            </TabPanel>
            <TabPanel id="console">
              <Suspense fallback={<div className="h-64 animate-pulse rounded-lg bg-background-secondary-default" />}>
                <ConsoleTab app={app} namespace={namespace} job={job} enabled={!!status.data?.console} mode={status.data?.mode} />
              </Suspense>
            </TabPanel>
          </Tabs>
        </div>
      )}
    </>
  );
}

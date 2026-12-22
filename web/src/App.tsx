import { useQuery, useQueryClient } from "@tanstack/react-query";
import { RiCompass3Line, RiKey2Line } from "@remixicon/react";
import { useEffect, useState, type FormEvent } from "react";
import { Button } from "@/components/base/buttons/button";
import { Layout, PageBody, TopBar } from "@/components/caravan/layout";
import { Logo } from "@/components/caravan/sidebar";
import { Code, EmptyState, PageLoading } from "@/components/caravan/ui";
import { ApiError, setToken } from "@/lib/api";
import { serverInfo } from "@/lib/controlplane";
import { Link, match, useRouter } from "@/lib/router";
import { ApplicationPage } from "@/pages/ApplicationPage";
import { ApplicationsPage } from "@/pages/ApplicationsPage";
import { ClusterPage } from "@/pages/ClusterPage";
import { ApplicationForm } from "@/pages/ApplicationForm";
import { CpApplicationForm } from "@/pages/controlplane/ApplicationForm";
import { CpApplicationsPage } from "@/pages/controlplane/ApplicationsPage";
import { ClusterDetailPage } from "@/pages/controlplane/ClusterDetailPage";
import { ClustersPage } from "@/pages/controlplane/ClustersPage";
import { CpRepositoriesPage } from "@/pages/controlplane/RepositoriesPage";
import { ErrorPanel } from "@/pages/ErrorPanel";
import { JobPage } from "@/pages/JobPage";
import { AgentSettings } from "@/pages/settings/AgentSettings";
import { NomadSettings } from "@/pages/settings/NomadSettings";
import { NotificationsSettings } from "@/pages/settings/NotificationsSettings";
import { RepositoriesSettings } from "@/pages/settings/RepositoriesSettings";

export function App() {
  const qc = useQueryClient();
  const [needsToken, setNeedsToken] = useState(false);
  // The same interface is served by agents and by control planes.
  const server = useQuery({ queryKey: ["server"], queryFn: serverInfo, staleTime: Infinity });
  const controlPlane = !!server.data?.controlPlane;

  // Ask for the API token as soon as any request is rejected.
  useEffect(() => {
    return qc.getQueryCache().subscribe((event) => {
      const err = event.query.state.error;
      if (err instanceof ApiError && err.status === 401) setNeedsToken(true);
    });
  }, [qc]);

  if (needsToken) {
    return (
      <TokenForm
        controlPlane={controlPlane}
        onDone={() => {
          setNeedsToken(false);
          qc.resetQueries();
        }}
      />
    );
  }
  if (!server.data) {
    return (
      <div className="min-h-dvh bg-background-full">
        {server.error ? (
          <div className="mx-auto max-w-lg space-y-4 p-6">
            <ErrorPanel error={server.error} />
            <Button variant="secondary" size="small" onClick={() => server.refetch()}>
              Try again
            </Button>
          </div>
        ) : (
          <PageLoading />
        )}
      </div>
    );
  }
  return <Layout controlPlane={controlPlane}>{controlPlane ? <ControlPlaneRoutes /> : <Routes />}</Layout>;
}

function ControlPlaneRoutes() {
  const { path } = useRouter();
  let params: Record<string, string> | null;
  if (path === "/") return <ClustersPage />;
  if ((params = match("/clusters/:name", path))) return <ClusterDetailPage key={params.name} name={params.name} />;
  if (path === "/applications") return <CpApplicationsPage />;
  if (path === "/applications/new") return <CpApplicationForm key="new" />;
  if ((params = match("/applications/:name/settings", path))) return <CpApplicationForm key={params.name} name={params.name} />;
  if (path === "/repositories") return <CpRepositoriesPage />;
  return <NotFound home="Back to the clusters" />;
}

function Routes() {
  const { path, navigate } = useRouter();
  let params: Record<string, string> | null;
  useEffect(() => {
    if (path === "/settings" || path === "/settings/") navigate("/settings/nomad", { replace: true });
  }, [path, navigate]);
  if (path === "/") return <ApplicationsPage />;
  if (path === "/applications/new") return <ApplicationForm />;
  if ((params = match("/applications/:name/settings", path))) return <ApplicationForm key={params.name} name={params.name} />;
  if ((params = match("/applications/:name/jobs/:namespace/:job", path)))
    return <JobPage key={`${params.name}/${params.namespace}/${params.job}`} app={params.name} namespace={params.namespace} job={params.job} />;
  if ((params = match("/applications/:name", path))) return <ApplicationPage key={params.name} name={params.name} />;
  if (path === "/cluster") return <ClusterPage />;
  if (path === "/settings/nomad") return <NomadSettings />;
  if (path === "/settings/repositories") return <RepositoriesSettings />;
  if (path === "/settings/notifications") return <NotificationsSettings />;
  if (path === "/settings/agent") return <AgentSettings />;
  return <NotFound home="Back to the applications" />;
}

function NotFound({ home }: { home: string }) {
  return (
    <>
      <TopBar>
        <span className="text-text-primary">Not found</span>
      </TopBar>
      <PageBody>
        <EmptyState icon={RiCompass3Line} title="Page not found">
          <Link to="/" className="text-accent-500 hover:underline">
            {home}
          </Link>
        </EmptyState>
      </PageBody>
    </>
  );
}

function TokenForm({ controlPlane, onDone }: { controlPlane: boolean; onDone: () => void }) {
  const [value, setValue] = useState("");
  const submit = (e: FormEvent) => {
    e.preventDefault();
    setToken(value.trim());
    onDone();
  };
  return (
    <div className="flex min-h-dvh items-center justify-center bg-background-secondary-default px-4">
      <form onSubmit={submit} className="w-full max-w-sm rounded-2xl border border-separator-border bg-background-full p-7 shadow-card">
        <Logo className="h-12 w-[4.5rem]" />
        <h1 className="mt-5 text-title-3-semibold text-text-primary">Sign in to Caravan</h1>
        <p className="mt-1 text-body-2-regular text-text-secondary">{controlPlane ? "This control plane requires an administrator token." : "This agent requires its API token."}</p>
        <label className="mt-6 block text-body-2-medium text-text-primary" htmlFor="token">
          {controlPlane ? "Administrator token" : "API token"}
        </label>
        <div className="mt-1.5 flex h-9 items-center gap-2 rounded-lg border border-separator-border px-2.5 focus-within:border-accent-500 focus-within:ring-2 focus-within:ring-accent-500/20">
          <RiKey2Line className="size-4 shrink-0 text-foreground-icon-secondary" aria-hidden />
          <input
            id="token"
            type="password"
            autoFocus
            required
            value={value}
            onChange={(e) => setValue(e.target.value)}
            className="min-w-0 flex-1 bg-transparent text-body-2-regular text-text-primary outline-none"
          />
        </div>
        <p className="mt-2 text-caption-1-regular text-text-tertiary">
          {controlPlane ? (
            <>
              <Code>caravan server</Code> prints it when it starts for the first time, unless <Code>CARAVAN_ADMIN_TOKEN</Code> sets it. Lost it? Run{" "}
              <Code>caravan server token reset</Code> where the server runs.
            </>
          ) : (
            <>
              Caravan prints it in its logs when it starts for the first time (<Code>docker logs caravan</Code>). Lost it? Run <Code>caravan token reset</Code>{" "}
              where the agent runs. With a configuration file, it is its <Code>api_token</Code>.
            </>
          )}{" "}
          The token is kept in this browser only.
        </p>
        <Button type="submit" className="mt-6 w-full">
          Continue
        </Button>
      </form>
    </div>
  );
}

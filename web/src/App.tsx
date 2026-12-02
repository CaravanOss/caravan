import { useQueryClient } from "@tanstack/react-query";
import { KeyRound } from "lucide-react";
import { useEffect, useState, type FormEvent } from "react";
import { Layout, Logo } from "./components/layout";
import { Button, EmptyState } from "./components/ui";
import { ApiError, setToken } from "./lib/api";
import { Link, match, useRouter } from "./lib/router";
import { ApplicationPage } from "./pages/ApplicationPage";
import { ApplicationsPage } from "./pages/ApplicationsPage";
import { ClusterPage } from "./pages/ClusterPage";

export function App() {
  const qc = useQueryClient();
  const [needsToken, setNeedsToken] = useState(false);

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
        onDone={() => {
          setNeedsToken(false);
          qc.resetQueries();
        }}
      />
    );
  }
  return (
    <Layout>
      <Routes />
    </Layout>
  );
}

function Routes() {
  const { path } = useRouter();
  let params: Record<string, string> | null;
  if (path === "/") return <ApplicationsPage />;
  if ((params = match("/applications/:name", path))) return <ApplicationPage key={params.name} name={params.name} />;
  if (path === "/cluster") return <ClusterPage />;
  return (
    <EmptyState icon={<span className="text-lg font-semibold">404</span>} title="Page not found">
      <Link to="/" className="font-medium text-indigo-600 hover:underline">
        Back to applications
      </Link>
    </EmptyState>
  );
}

function TokenForm({ onDone }: { onDone: () => void }) {
  const [value, setValue] = useState("");
  const submit = (e: FormEvent) => {
    e.preventDefault();
    setToken(value.trim());
    onDone();
  };
  return (
    <div className="flex min-h-screen items-center justify-center bg-slate-50 px-4">
      <form onSubmit={submit} className="w-full max-w-sm rounded-2xl border border-slate-200 bg-white p-8 shadow-sm">
        <div className="mb-6 flex items-center gap-3">
          <Logo />
          <div>
            <h1 className="text-lg font-semibold text-slate-900">Sign in to Ward</h1>
            <p className="text-sm text-slate-500">This agent requires an API token.</p>
          </div>
        </div>
        <label className="block text-sm font-medium text-slate-700" htmlFor="token">
          API token
        </label>
        <div className="relative mt-1">
          <KeyRound className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-slate-400" />
          <input
            id="token"
            type="password"
            autoFocus
            required
            value={value}
            onChange={(e) => setValue(e.target.value)}
            className="w-full rounded-lg border border-slate-300 py-2 pl-9 pr-3 text-sm focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-500/20"
          />
        </div>
        <p className="mt-2 text-xs text-slate-500">
          The token is set with <code>api_token</code> in the agent configuration. It is stored in this browser only.
        </p>
        <Button type="submit" variant="primary" className="mt-6 w-full">
          Continue
        </Button>
      </form>
    </div>
  );
}

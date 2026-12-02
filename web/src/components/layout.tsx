import { useQuery } from "@tanstack/react-query";
import { BookOpen, Boxes, Server } from "lucide-react";
import type { ReactNode } from "react";
import { api } from "../lib/api";
import { Link, useRouter } from "../lib/router";
import { cx } from "./ui";

export function Logo() {
  return (
    <svg viewBox="0 0 32 32" className="size-8" aria-hidden>
      <rect width="32" height="32" rx="8" fill="#4f46e5" />
      <path d="M16 6l8 3v6c0 5.5-3.4 9.6-8 11-4.6-1.4-8-5.5-8-11V9l8-3z" fill="none" stroke="#fff" strokeWidth="2.2" strokeLinejoin="round" />
      <path d="M12.5 16l2.5 2.5 4.5-5" fill="none" stroke="#fff" strokeWidth="2.2" strokeLinecap="round" strokeLinejoin="round" />
    </svg>
  );
}

const nav = [
  { to: "/", label: "Applications", icon: Boxes, match: (p: string) => p === "/" || p.startsWith("/applications") },
  { to: "/cluster", label: "Cluster", icon: Server, match: (p: string) => p.startsWith("/cluster") },
];

export function Layout({ children }: { children: ReactNode }) {
  const { path } = useRouter();
  const status = useQuery({ queryKey: ["status"], queryFn: api.status, refetchInterval: 15000 });
  const connected = status.data?.cluster.connected;

  return (
    <div className="min-h-screen bg-slate-50 lg:flex">
      <aside className="border-b border-slate-200 bg-white lg:fixed lg:inset-y-0 lg:flex lg:w-60 lg:flex-col lg:border-b-0 lg:border-r">
        <div className="flex items-center gap-3 px-5 py-4">
          <Logo />
          <div>
            <div className="text-base font-semibold text-slate-900">Ward</div>
            <div className="text-xs text-slate-500">GitOps for Nomad</div>
          </div>
        </div>
        <nav className="flex gap-1 px-3 pb-3 lg:flex-1 lg:flex-col lg:pb-0">
          {nav.map((item) => {
            const active = item.match(path);
            return (
              <Link
                key={item.to}
                to={item.to}
                aria-current={active ? "page" : undefined}
                className={cx(
                  "flex items-center gap-3 rounded-lg px-3 py-2 text-sm font-medium transition-colors",
                  active ? "bg-indigo-50 text-indigo-700" : "text-slate-600 hover:bg-slate-100 hover:text-slate-900",
                )}
              >
                <item.icon className="size-4" />
                {item.label}
              </Link>
            );
          })}
          <a
            href="https://github.com/Ward-Oss/ward#readme"
            target="_blank"
            rel="noreferrer"
            className="flex items-center gap-3 rounded-lg px-3 py-2 text-sm font-medium text-slate-600 hover:bg-slate-100 hover:text-slate-900 lg:mt-auto"
          >
            <BookOpen className="size-4" />
            Documentation
          </a>
        </nav>
        <div className="hidden border-t border-slate-200 px-5 py-4 lg:block">
          <Link to="/cluster" className="flex items-center gap-2 text-xs text-slate-600 hover:text-slate-900">
            <span
              className={cx(
                "size-2 rounded-full",
                connected === undefined ? "bg-slate-300" : connected ? "bg-emerald-500" : "bg-red-500",
              )}
            />
            {connected === undefined ? "Checking Nomad…" : connected ? "Connected to Nomad" : "Nomad unreachable"}
          </Link>
          {status.data && <div className="mt-1 text-xs text-slate-400">Ward {status.data.version}</div>}
        </div>
      </aside>
      <main className="min-w-0 flex-1 lg:pl-60">
        <div className="mx-auto max-w-6xl px-4 py-6 sm:px-6 lg:px-8 lg:py-8">{children}</div>
      </main>
    </div>
  );
}

export function PageHeader({ title, description, actions, children }: { title: ReactNode; description?: ReactNode; actions?: ReactNode; children?: ReactNode }) {
  return (
    <div className="mb-6">
      {children}
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div className="min-w-0">
          <h1 className="text-2xl font-semibold tracking-tight text-slate-900">{title}</h1>
          {description && <div className="mt-1 text-sm text-slate-600">{description}</div>}
        </div>
        {actions && <div className="flex flex-wrap items-center gap-2">{actions}</div>}
      </div>
    </div>
  );
}

import { RiLinkUnlinkM, RiShieldKeyholeLine, RiTerminalBoxLine } from "@remixicon/react";
import { FitAddon } from "@xterm/addon-fit";
import { Terminal } from "@xterm/xterm";
import "@xterm/xterm/css/xterm.css";
import { useEffect, useRef, useState, type FormEvent } from "react";
import { Button } from "@/components/base/buttons/button";
import { Code, EmptyState, Notice } from "@/components/caravan/ui";
import { api } from "@/lib/api";
import { Link } from "@/lib/router";
import { useJobParams } from "../JobPage";
import { AllocationPicker, TaskPicker, pickDefaults, shortId, useAllocations } from "./shared";

type Phase = { kind: "idle" } | { kind: "connecting" } | { kind: "open" } | { kind: "closed"; message: string; error?: boolean };

/** Terminal colours taken from the page, so the console follows the theme. */
function themeOf(el: HTMLElement) {
  const css = getComputedStyle(el);
  const probe = (cls: string, prop: "color" | "backgroundColor") => {
    const s = document.createElement("span");
    s.className = cls;
    el.appendChild(s);
    const v = getComputedStyle(s)[prop];
    s.remove();
    return v;
  };
  return {
    background: css.backgroundColor,
    foreground: css.color,
    cursor: probe("text-accent-500", "color"),
    cursorAccent: css.backgroundColor,
    selectionBackground: probe("bg-accent-500/30", "backgroundColor"),
    red: probe("text-error", "color"),
    green: probe("text-ok", "color"),
    yellow: probe("text-warn", "color"),
    blue: probe("text-info", "color"),
    brightBlack: probe("text-text-tertiary", "color"),
  };
}

export function ConsoleTab({
  app,
  namespace,
  job,
  enabled,
  mode,
}: {
  app: string;
  namespace: string;
  job: string;
  enabled: boolean;
  mode?: "file" | "ui";
}) {
  if (!enabled) {
    return (
      <div className="rounded-lg border border-dashed border-separator-border">
        <EmptyState icon={RiShieldKeyholeLine} title="The console is turned off">
          <p>
            It opens a shell inside the running tasks, like <Code>nomad alloc exec</Code>. Anyone with Caravan's API token could then run commands in your containers,
            so it is off by default.
          </p>
          <p className="mt-2">
            {mode === "ui" ? (
              <>
                Turn it on in{" "}
                <Link to="/settings/agent" className="text-accent-500 hover:underline">
                  Settings › Agent & security
                </Link>
                .
              </>
            ) : (
              <>
                Set <Code>console = true</Code> in the <Code>agent</Code> block of the configuration file.
              </>
            )}{" "}
            Nomad's token also needs the <Code>alloc-exec</Code> capability.
          </p>
        </EmptyState>
      </div>
    );
  }
  return <Console app={app} namespace={namespace} job={job} />;
}

function Console({ app, namespace, job }: { app: string; namespace: string; job: string }) {
  const params = useJobParams();
  const allocs = useAllocations(app, namespace, job);
  const running = allocs.data?.filter((a) => a.status === "running");
  const { alloc, task } = pickDefaults(running, params.alloc, params.task);
  const [command, setCommand] = useState("/bin/sh");
  const [phase, setPhase] = useState<Phase>({ kind: "idle" });
  const host = useRef<HTMLDivElement>(null);
  const term = useRef<Terminal | null>(null);
  const fit = useRef<FitAddon | null>(null);
  const ws = useRef<WebSocket | null>(null);

  // One terminal for the life of the tab; sessions write into it.
  useEffect(() => {
    const el = host.current;
    if (!el) return;
    const t = new Terminal({
      fontFamily: getComputedStyle(el).fontFamily,
      fontSize: 13,
      lineHeight: 1.25,
      cursorBlink: true,
      scrollback: 5000,
      theme: themeOf(el),
    });
    const f = new FitAddon();
    t.loadAddon(f);
    t.open(el);
    f.fit();
    term.current = t;
    fit.current = f;
    t.writeln("\x1b[90mChoose a task and press Connect to open a shell.\x1b[0m");
    t.onData((data) => {
      if (ws.current?.readyState === WebSocket.OPEN) ws.current.send(JSON.stringify({ type: "input", data }));
    });
    t.onResize(({ cols, rows }) => {
      if (ws.current?.readyState === WebSocket.OPEN) ws.current.send(JSON.stringify({ type: "resize", cols, rows }));
    });
    const ro = new ResizeObserver(() => f.fit());
    ro.observe(el);
    // Follow theme changes (the html element's class or data attributes).
    const mo = new MutationObserver(() => (t.options.theme = themeOf(el)));
    mo.observe(document.documentElement, { attributes: true });
    return () => {
      ro.disconnect();
      mo.disconnect();
      ws.current?.close();
      t.dispose();
    };
  }, []);

  const connect = async (e?: FormEvent) => {
    e?.preventDefault();
    const t = term.current;
    if (!t || !alloc || !task) return;
    ws.current?.close();
    setPhase({ kind: "connecting" });
    t.reset();
    t.writeln(`\x1b[90mConnecting to ${task} in allocation ${shortId(alloc.id)} on ${alloc.node}…\x1b[0m`);
    let ticket: string;
    try {
      ticket = await api.consoleTicket(app, namespace, alloc.id, task, command);
    } catch (err) {
      const message = err instanceof Error ? err.message : String(err);
      t.writeln(`\x1b[31m${message}\x1b[0m`);
      setPhase({ kind: "closed", message, error: true });
      return;
    }
    const proto = location.protocol === "https:" ? "wss:" : "ws:";
    const sock = new WebSocket(`${proto}//${location.host}/api/v1/console?ticket=${encodeURIComponent(ticket)}`);
    sock.binaryType = "arraybuffer";
    ws.current = sock;
    let ended = false;
    sock.onopen = () => {
      setPhase({ kind: "open" });
      fit.current?.fit();
      sock.send(JSON.stringify({ type: "resize", cols: t.cols, rows: t.rows }));
      t.focus();
    };
    sock.onmessage = (ev) => {
      if (typeof ev.data !== "string") {
        t.write(new Uint8Array(ev.data as ArrayBuffer));
        return;
      }
      const m = JSON.parse(ev.data) as { type: string; code?: number; message?: string };
      ended = true;
      if (m.type === "exit") {
        t.writeln(`\r\n\x1b[90m[session ended, exit code ${m.code}]\x1b[0m`);
        setPhase({ kind: "closed", message: `Session ended with exit code ${m.code}.`, error: m.code !== 0 });
      } else {
        t.writeln(`\r\n\x1b[31m${m.message}\x1b[0m`);
        setPhase({ kind: "closed", message: m.message ?? "The session failed.", error: true });
      }
    };
    sock.onclose = () => {
      if (ws.current === sock) ws.current = null;
      if (!ended) {
        t.writeln("\r\n\x1b[90m[disconnected]\x1b[0m");
        setPhase({ kind: "closed", message: "Disconnected." });
      }
    };
  };

  const disconnect = () => {
    ws.current?.close();
  };

  const busy = phase.kind === "connecting" || phase.kind === "open";
  return (
    <div className="space-y-3">
      <form onSubmit={connect} className="flex flex-wrap items-center gap-2">
        <AllocationPicker allocs={allocs.data ?? []} runningOnly value={alloc?.id ?? null} onChange={(id) => params.set({ alloc: id })} />
        <TaskPicker alloc={alloc} value={task || null} onChange={(t) => params.set({ task: t })} />
        <label className="flex min-w-40 flex-1 items-center gap-2 rounded-lg border border-separator-border bg-background-full px-2.5 focus-within:border-border-focus-ring">
          <span className="font-mono text-caption-1-regular text-text-tertiary">$</span>
          <input
            value={command}
            onChange={(e) => setCommand(e.target.value)}
            aria-label="Command"
            placeholder="/bin/sh"
            disabled={busy}
            className="h-8 w-full bg-transparent font-mono text-body-2-regular text-text-primary outline-none placeholder:text-text-tertiary"
          />
        </label>
        {phase.kind === "open" ? (
          <Button size="small" variant="secondary" leadingIcon={RiLinkUnlinkM} onClick={disconnect}>
            Disconnect
          </Button>
        ) : (
          <Button type="submit" size="small" leadingIcon={RiTerminalBoxLine} disabled={!alloc || !task || phase.kind === "connecting"}>
            {phase.kind === "connecting" ? "Connecting…" : phase.kind === "closed" ? "Reconnect" : "Connect"}
          </Button>
        )}
      </form>

      {allocs.data && !alloc && <Notice tone="info">No running allocation: the console needs a running task.</Notice>}
      {phase.kind === "closed" && phase.error && <Notice tone="error">{phase.message}</Notice>}

      <div className="overflow-hidden rounded-lg border border-separator-border bg-background-full p-2">
        <div ref={host} className="h-[min(60vh,32rem)] bg-background-full font-mono text-text-primary" />
      </div>
      <p className="text-caption-1-regular text-text-tertiary">
        Commands run inside the task, with its user and environment. Caravan logs every console session (when, which task, which command).
      </p>
    </div>
  );
}

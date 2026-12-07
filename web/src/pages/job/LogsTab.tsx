import { RiDeleteBin6Line, RiDownload2Line, RiPauseLine, RiPlayLine, RiSearchLine, RiTextWrap } from "@remixicon/react";
import { useEffect, useMemo, useRef, useState } from "react";
import { Button } from "@/components/base/buttons/button";
import { SegmentedControl, SegmentedControlItem } from "@/components/base/segmented-control/segmented-control";
import { Notice } from "@/components/caravan/ui";
import { streamLogs } from "@/lib/api";
import { cx } from "@/utils/cx";
import { useJobParams } from "../JobPage";
import { AllocationPicker, TaskPicker, pickDefaults, shortId, stripAnsi, useAllocations } from "./shared";

/** Lines kept in the page; older ones are dropped. */
const MAX_LINES = 5000;

export function LogsTab({ app, namespace, job }: { app: string; namespace: string; job: string }) {
  const params = useJobParams();
  const allocs = useAllocations(app, namespace, job);
  const { alloc, task } = pickDefaults(allocs.data, params.alloc, params.task);
  const [type, setType] = useState<"stdout" | "stderr">("stdout");
  const [follow, setFollow] = useState(true);
  const [wrap, setWrap] = useState(true);
  const [filter, setFilter] = useState("");
  const [lines, setLines] = useState<string[]>([]);
  const [error, setError] = useState<string | null>(null);
  const [streaming, setStreaming] = useState(false);
  const box = useRef<HTMLDivElement>(null);
  const stick = useRef(true);
  const allocId = alloc?.id;
  const running = alloc?.status === "running";

  // (Re)open the stream when the selection changes.
  useEffect(() => {
    if (!allocId || !task) return;
    const ctrl = new AbortController();
    let partial = "";
    setLines([]);
    setError(null);
    setStreaming(true);
    stick.current = true;
    streamLogs(
      app,
      namespace,
      allocId,
      { task, type, follow: follow && running, tail: 256 * 1024 },
      (chunk) => {
        const parts = (partial + stripAnsi(chunk)).split("\n");
        partial = parts.pop() ?? "";
        if (parts.length) setLines((prev) => (prev.length + parts.length > MAX_LINES ? [...prev, ...parts].slice(-MAX_LINES) : [...prev, ...parts]));
      },
      ctrl.signal,
    )
      .then(() => {
        if (partial) setLines((prev) => [...prev, partial]);
      })
      .catch((e: Error) => setError(e.message))
      .finally(() => !ctrl.signal.aborted && setStreaming(false));
    return () => ctrl.abort();
  }, [app, namespace, allocId, task, type, follow, running]);

  // Keep the view at the bottom while new lines arrive, unless scrolled up.
  useEffect(() => {
    const el = box.current;
    if (el && stick.current) el.scrollTop = el.scrollHeight;
  }, [lines]);

  const shown = useMemo(() => {
    const f = filter.trim().toLowerCase();
    return f ? lines.filter((l) => l.toLowerCase().includes(f)) : lines;
  }, [lines, filter]);

  const download = () => {
    const blob = new Blob([lines.join("\n") + "\n"], { type: "text/plain" });
    const a = document.createElement("a");
    a.href = URL.createObjectURL(blob);
    a.download = `${job}-${allocId ? shortId(allocId) : "logs"}-${task}.${type}.log`;
    a.click();
    URL.revokeObjectURL(a.href);
  };

  if (allocs.data && allocs.data.length === 0) {
    return <Notice tone="info">No allocation yet: logs appear once Nomad runs the job.</Notice>;
  }

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center gap-2">
        <AllocationPicker allocs={allocs.data ?? []} value={allocId ?? null} onChange={(id) => params.set({ alloc: id })} />
        <TaskPicker alloc={alloc} value={task || null} onChange={(t) => params.set({ task: t })} />
        <SegmentedControl
          aria-label="Output"
          selectedKeys={[type]}
          onSelectionChange={(keys) => {
            const v = [...keys][0];
            if (v) setType(v as "stdout" | "stderr");
          }}
        >
          <SegmentedControlItem id="stdout">stdout</SegmentedControlItem>
          <SegmentedControlItem id="stderr">stderr</SegmentedControlItem>
        </SegmentedControl>
        <div className="relative min-w-40 flex-1">
          <RiSearchLine className="pointer-events-none absolute start-2.5 top-1/2 size-3.5 -translate-y-1/2 text-foreground-icon-secondary" aria-hidden />
          <input
            value={filter}
            onChange={(e) => setFilter(e.target.value)}
            placeholder="Filter lines"
            aria-label="Filter lines"
            className="h-8 w-full rounded-lg border border-separator-border bg-background-full ps-8 pe-2 text-body-2-regular text-text-primary outline-none placeholder:text-text-tertiary focus:border-border-focus-ring"
          />
        </div>
        <div className="flex gap-1">
          <Button
            size="small"
            variant="secondary"
            iconOnly
            leadingIcon={follow ? RiPauseLine : RiPlayLine}
            aria-label={follow ? "Stop following" : "Follow new lines"}
            title={follow ? "Stop following" : "Follow new lines"}
            disabled={!running}
            onClick={() => setFollow((v) => !v)}
          />
          <Button
            size="small"
            variant="secondary"
            iconOnly
            leadingIcon={RiTextWrap}
            aria-label={wrap ? "Do not wrap lines" : "Wrap lines"}
            aria-pressed={wrap}
            title="Wrap long lines"
            onClick={() => setWrap((v) => !v)}
          />
          <Button size="small" variant="secondary" iconOnly leadingIcon={RiDeleteBin6Line} aria-label="Clear" title="Clear the view" onClick={() => setLines([])} />
          <Button size="small" variant="secondary" iconOnly leadingIcon={RiDownload2Line} aria-label="Download" title="Download these logs" disabled={lines.length === 0} onClick={download} />
        </div>
      </div>

      {error && <Notice tone="error">{error}</Notice>}

      <div className="overflow-hidden rounded-lg border border-separator-border bg-background-full">
        <div className="flex items-center justify-between border-b border-separator-border px-3 py-1.5 text-caption-1-regular text-text-tertiary">
          <span>
            {filter ? `${shown.length} of ${lines.length} lines` : `${lines.length} lines`}
            {lines.length >= MAX_LINES && ` (last ${MAX_LINES})`}
          </span>
          <span className="flex items-center gap-1.5">
            {streaming && follow && running ? (
              <>
                <span className="relative grid size-2 place-items-center">
                  <span className="absolute size-2 animate-ping rounded-full bg-ok opacity-40" />
                  <span className="size-2 rounded-full bg-ok" />
                </span>
                Live
              </>
            ) : running ? (
              "Paused"
            ) : (
              "Allocation stopped"
            )}
          </span>
        </div>
        <div
          ref={box}
          onScroll={(e) => {
            const el = e.currentTarget;
            stick.current = el.scrollHeight - el.scrollTop - el.clientHeight < 40;
          }}
          className="h-[min(65vh,40rem)] overflow-auto py-2 font-mono text-caption-1-regular leading-5"
          role="log"
          aria-live="off"
        >
          {shown.length === 0 ? (
            <p className="px-3 text-text-tertiary">{streaming ? "Waiting for output…" : filter ? "No line matches the filter." : `Nothing on ${type}.`}</p>
          ) : (
            shown.map((l, i) => (
              <div key={i} className={cx("px-3 hover:bg-background-secondary-default", wrap ? "whitespace-pre-wrap break-all" : "whitespace-pre")}>
                {filter ? <Highlight text={l} term={filter.trim()} /> : l || " "}
              </div>
            ))
          )}
        </div>
      </div>
    </div>
  );
}

function Highlight({ text, term }: { text: string; term: string }) {
  if (!term) return <>{text}</>;
  const parts: React.ReactNode[] = [];
  const lower = text.toLowerCase();
  const t = term.toLowerCase();
  let i = 0;
  for (let j = lower.indexOf(t); j >= 0; j = lower.indexOf(t, i)) {
    parts.push(text.slice(i, j), <mark key={j} className="rounded-sm bg-warn/30 text-text-primary">{text.slice(j, j + t.length)}</mark>);
    i = j + t.length;
  }
  parts.push(text.slice(i));
  return <>{parts}</>;
}

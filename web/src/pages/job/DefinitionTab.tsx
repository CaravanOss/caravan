import { RiFileCopyLine } from "@remixicon/react";
import { useQuery } from "@tanstack/react-query";
import { diffLines } from "diff";
import { useMemo, useState, type ReactNode } from "react";
import { Button } from "@/components/base/buttons/button";
import { SegmentedControl, SegmentedControlItem } from "@/components/base/segmented-control/segmented-control";
import { toast } from "@/components/base/toast/toast";
import { Notice } from "@/components/caravan/ui";
import { api, type Resource } from "@/lib/api";
import { plural } from "@/lib/format";
import { cx } from "@/utils/cx";

type View = "diff" | "file" | "desired" | "live";

/** JSON with sorted keys, so the same job always prints the same way. */
function stable(v: unknown): string {
  const sort = (x: unknown): unknown => {
    if (Array.isArray(x)) return x.map(sort);
    if (x && typeof x === "object") {
      return Object.fromEntries(
        Object.keys(x as object)
          .sort()
          .map((k) => [k, sort((x as Record<string, unknown>)[k])]),
      );
    }
    return x;
  };
  return v == null ? "" : JSON.stringify(sort(v), null, 2);
}

const isEmpty = (v: unknown) =>
  v === null ||
  v === undefined ||
  v === "" ||
  (Array.isArray(v) && v.length === 0) ||
  (typeof v === "object" && v !== null && !Array.isArray(v) && Object.keys(v).length === 0);

/**
 * Keeps only the fields set in Git (b), side by side with Nomad's values (a).
 * Fields Git leaves empty are filled in by Nomad itself when it registers the
 * job (identities, defaults…): they are not differences anyone made.
 */
function dropDefaults(a: unknown, b: unknown): [unknown, unknown] {
  const obj = (v: unknown): v is Record<string, unknown> => typeof v === "object" && v !== null && !Array.isArray(v);
  if (obj(a) && obj(b)) {
    const ra: Record<string, unknown> = {};
    const rb: Record<string, unknown> = {};
    for (const k of new Set([...Object.keys(a), ...Object.keys(b)])) {
      const [x, y] = [a[k], b[k]];
      if (isEmpty(y) || (isEmpty(x) && (y === "default" || y === false || y === 0))) continue;
      const [nx, ny] = dropDefaults(x, y);
      if (k in a) ra[k] = nx;
      if (k in b) rb[k] = ny;
    }
    return [ra, rb];
  }
  if (Array.isArray(a) && Array.isArray(b)) {
    const pairs = a.map((x, i) => (i < b.length ? dropDefaults(x, b[i]) : [x, undefined]));
    return [pairs.map((p) => p[0]), [...pairs.slice(0, b.length).map((p) => p[1]), ...b.slice(a.length)]];
  }
  return [a, b];
}

export function DefinitionTab({ app, resource: r }: { app: string; resource: Resource }) {
  const spec = useQuery({
    queryKey: ["spec", app, r.namespace, r.name, r.version, r.sync],
    queryFn: () => api.jobSpec(app, r.namespace, r.name),
  });
  const [view, setView] = useState<View>(r.sync === "OutOfSync" ? "diff" : "file");
  const desired = useMemo(() => stable(spec.data?.desired), [spec.data]);
  const live = useMemo(() => stable(spec.data?.live), [spec.data]);
  const [diffLive, diffDesired] = useMemo(() => {
    if (!spec.data?.live || !spec.data?.desired) return [live, desired];
    const [l, d] = dropDefaults(spec.data.live, spec.data.desired);
    return [stable(l), stable(d)];
  }, [spec.data, live, desired]);

  const text = view === "file" ? (spec.data?.source ?? "") : view === "desired" ? desired : view === "live" ? live : "";
  const copy = () =>
    navigator.clipboard?.writeText(text).then(
      () => toast("Copied", { status: "success" }),
      () => toast("Cannot copy", { status: "error" }),
    );

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center gap-2">
        <SegmentedControl
          aria-label="View"
          selectedKeys={[view]}
          onSelectionChange={(keys) => {
            const v = [...keys][0];
            if (v) setView(v as View);
          }}
        >
          <SegmentedControlItem id="diff">Git vs Nomad</SegmentedControlItem>
          <SegmentedControlItem id="file">Git file</SegmentedControlItem>
          <SegmentedControlItem id="desired">Rendered job</SegmentedControlItem>
          <SegmentedControlItem id="live">In Nomad</SegmentedControlItem>
        </SegmentedControl>
        <p className="text-caption-1-regular text-text-tertiary">
          {view === "diff" && "Every field of the job rendered from Git, compared with the job in Nomad."}
          {view === "file" && (spec.data?.file ?? "")}
          {view === "desired" && "The Git file after Nomad parsed it, with the variables applied."}
          {view === "live" && `Version ${r.version} as registered in Nomad.`}
        </p>
        {view !== "diff" && text && (
          <Button size="xs" variant="secondary" leadingIcon={RiFileCopyLine} onClick={copy} className="ms-auto">
            Copy
          </Button>
        )}
      </div>

      {spec.error && <Notice tone="error">{spec.error.message}</Notice>}
      {spec.isLoading && <div className="h-64 animate-pulse rounded-lg bg-background-secondary-default" />}
      {spec.data &&
        (view === "diff" ? (
          <FullDiff from={diffLive} to={diffDesired} />
        ) : text ? (
          <Code text={text} />
        ) : (
          <Notice tone="info">
            {view === "live" ? "The job does not exist in Nomad yet." : view === "file" && r.orphan ? "The file was removed from Git." : "Nothing to show yet: refresh the application."}
          </Notice>
        ))}
    </div>
  );
}

function Frame({ children }: { children: ReactNode }) {
  return (
    <div className="max-h-[min(70vh,48rem)] overflow-auto rounded-lg border border-separator-border bg-background-full py-2 font-mono text-caption-1-regular leading-5">
      {children}
    </div>
  );
}

function Code({ text }: { text: string }) {
  const lines = text.replace(/\n$/, "").split("\n");
  const width = String(lines.length).length;
  return (
    <Frame>
      <table className="w-full border-collapse">
        <tbody>
          {lines.map((l, i) => (
            <tr key={i} className="hover:bg-background-secondary-default">
              <td className="select-none pe-3 ps-3 text-end align-top text-text-tertiary" style={{ width: `${width + 2}ch` }}>
                {i + 1}
              </td>
              <td className="whitespace-pre-wrap break-all pe-3 text-text-primary">{l || " "}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </Frame>
  );
}

type Row = { kind: "same" | "add" | "del"; text: string; a?: number; b?: number };
type Block = { kind: "rows"; rows: Row[] } | { kind: "fold"; rows: Row[] };

/** Unchanged lines kept around each change. */
const CONTEXT = 3;

function FullDiff({ from, to }: { from: string; to: string }) {
  const [opened, setOpened] = useState<Set<number>>(new Set());
  const { blocks, added, removed } = useMemo(() => {
    const rows: Row[] = [];
    let a = 1;
    let b = 1;
    for (const part of diffLines(from, to)) {
      const ls = part.value.replace(/\n$/, "").split("\n");
      for (const text of ls) {
        if (part.added) rows.push({ kind: "add", text, b: b++ });
        else if (part.removed) rows.push({ kind: "del", text, a: a++ });
        else rows.push({ kind: "same", text, a: a++, b: b++ });
      }
    }
    // Fold long runs of unchanged lines, keeping some context around changes.
    const near = rows.map(() => false);
    rows.forEach((r, i) => {
      if (r.kind !== "same") for (let j = Math.max(0, i - CONTEXT); j <= Math.min(rows.length - 1, i + CONTEXT); j++) near[j] = true;
    });
    const out: Block[] = [];
    let i = 0;
    while (i < rows.length) {
      const keep = near[i];
      let j = i;
      while (j < rows.length && near[j] === keep) j++;
      const chunk = rows.slice(i, j);
      out.push(keep || chunk.length <= 2 ? { kind: "rows", rows: chunk } : { kind: "fold", rows: chunk });
      i = j;
    }
    return { blocks: out, added: rows.filter((r) => r.kind === "add").length, removed: rows.filter((r) => r.kind === "del").length };
  }, [from, to]);

  if (!from && !to) return <Notice tone="info">Nothing to compare yet: refresh the application.</Notice>;
  if (!from) return <Notice tone="info">The job does not exist in Nomad yet: the whole rendered job will be created.</Notice>;
  if (!to) return <Notice tone="info">The job is no longer in Git.</Notice>;
  if (added === 0 && removed === 0) {
    return <Notice tone="success" title="Identical">The job in Nomad matches the job rendered from Git, field by field.</Notice>;
  }

  return (
    <div className="space-y-2">
      <p className="text-caption-1-regular text-text-secondary">
        <span className="text-ok">+{added}</span> <span className="text-error">−{removed}</span> lines · <span className="text-error">−</span> in Nomad,{" "}
        <span className="text-ok">+</span> from Git. Only the fields set in Git are compared: Nomad fills in the others itself.
      </p>
      <Frame>
        {blocks.map((blk, bi) =>
          blk.kind === "fold" && !opened.has(bi) ? (
            <button
              key={bi}
              type="button"
              onClick={() => setOpened((s) => new Set(s).add(bi))}
              className="my-0.5 block w-full cursor-pointer bg-background-secondary-default py-0.5 text-center text-text-tertiary hover:text-text-primary"
            >
              ⋯ {plural(blk.rows.length, "unchanged line")}
            </button>
          ) : (
            blk.rows.map((r, i) => (
              <div
                key={`${bi}-${i}`}
                className={cx(
                  "grid grid-cols-[3.5rem_3.5rem_1.25rem_1fr]",
                  r.kind === "add" && "bg-ok/10",
                  r.kind === "del" && "bg-error/10",
                )}
              >
                <span className="select-none pe-2 text-end text-text-tertiary">{r.a ?? ""}</span>
                <span className="select-none pe-2 text-end text-text-tertiary">{r.b ?? ""}</span>
                <span className={cx("select-none", r.kind === "add" ? "text-ok" : r.kind === "del" ? "text-error" : "text-text-tertiary")}>
                  {r.kind === "add" ? "+" : r.kind === "del" ? "−" : ""}
                </span>
                <span className="whitespace-pre-wrap break-all pe-3 text-text-primary">{r.text || " "}</span>
              </div>
            ))
          ),
        )}
      </Frame>
    </div>
  );
}

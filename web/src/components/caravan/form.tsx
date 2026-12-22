// Form building blocks for the configuration pages, on top of BoardUI.
import { RiAddLine, RiDeleteBinLine, RiFileLockLine, RiLockLine } from "@remixicon/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useId, useState, type ReactNode } from "react";
import { Button } from "@/components/base/buttons/button";
import { Input } from "@/components/base/input/input";
import { Switch } from "@/components/base/switch/switch";
import { Textarea } from "@/components/base/textarea/textarea";
import { toast } from "@/components/base/toast/toast";
import { ApiError, SECRET, configApi, type ConfigView } from "@/lib/api";
import { cx } from "@/utils/cx";
import { Code, Notice } from "./ui";

/** The agent configuration, shared by every settings page. */
export function useConfig() {
  return useQuery({ queryKey: ["config"], queryFn: configApi.get });
}

/**
 * A configuration change. On success the new configuration replaces the
 * cached one and the application list is refreshed.
 */
export function useConfigChange<T>(fn: (v: T) => Promise<ConfigView>, success: string | ((v: T) => string), after?: (v: T) => void) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: fn,
    onSuccess: (view, v) => {
      qc.setQueryData(["config"], view);
      qc.invalidateQueries({ queryKey: ["applications"] });
      qc.invalidateQueries({ queryKey: ["status"] });
      toast(typeof success === "string" ? success : success(v), { status: "success" });
      after?.(v);
    },
  });
}

export function errorMessage(e: unknown): string {
  if (e instanceof ApiError || e instanceof Error) return e.message;
  return String(e);
}

/** Linear-style settings block: title and help on the left, fields on the right. */
export function FormSection({ title, description, children, className }: { title: string; description?: ReactNode; children: ReactNode; className?: string }) {
  return (
    <section className={cx("grid gap-4 border-b border-separator-border py-7 first:pt-2 last:border-b-0 lg:grid-cols-[15rem_1fr] lg:gap-10", className)}>
      <div>
        <h2 className="text-body-medium text-text-primary">{title}</h2>
        {description && <div className="mt-1 text-body-2-regular text-text-secondary">{description}</div>}
      </div>
      <div className="min-w-0 space-y-4">{children}</div>
    </section>
  );
}

/** A switch with a label and a description, as a full-width row. */
export function ToggleRow({
  label,
  description,
  isSelected,
  onChange,
  isDisabled,
}: {
  label: string;
  description?: ReactNode;
  isSelected: boolean;
  onChange: (v: boolean) => void;
  isDisabled?: boolean;
}) {
  const descId = useId();
  // The switch is a <label>: the whole row, text included, toggles it.
  return (
    <Switch
      isSelected={isSelected}
      onChange={onChange}
      isDisabled={isDisabled}
      aria-describedby={description ? descId : undefined}
      className={cx("w-full flex-row-reverse items-start justify-between gap-4", isDisabled && "opacity-60")}
    >
      <span className="block min-w-0 text-start">
        <span className="block text-body-2-medium text-text-primary">{label}</span>
        {description && (
          <span id={descId} className="block text-body-2-regular text-text-secondary">
            {description}
          </span>
        )}
      </span>
    </Switch>
  );
}

/**
 * A secret field. A stored secret is never sent to the browser: the field
 * shows that one is saved, and typing replaces it.
 */
export function SecretInput({
  label,
  hint,
  value,
  onChange,
  multiline,
  placeholder,
  isDisabled,
  isRequired,
}: {
  label: string;
  hint?: ReactNode;
  value: string | undefined;
  onChange: (v: string) => void;
  multiline?: boolean;
  placeholder?: string;
  isDisabled?: boolean;
  isRequired?: boolean;
}) {
  const saved = value === SECRET;
  if (saved) {
    return (
      <div className="flex flex-col gap-1">
        <span className="text-body-2-medium text-text-primary">{label}</span>
        <div className="flex items-center justify-between gap-3 rounded-2lg border border-separator-border bg-background-secondary-default px-3 py-2">
          <span className="flex min-w-0 items-center gap-2 text-body-2-regular text-text-secondary">
            <RiLockLine className="size-4 shrink-0 text-ok" aria-hidden />
            Saved and encrypted. It is never shown again.
          </span>
          {!isDisabled && (
            <span className="flex shrink-0 gap-1">
              <Button size="xs" variant="secondary" onClick={() => onChange("")}>
                Replace
              </Button>
            </span>
          )}
        </div>
        {hint && <p className="text-caption-1-regular text-text-tertiary">{hint}</p>}
      </div>
    );
  }
  if (multiline) {
    return (
      <Textarea
        label={label}
        hint={hint}
        value={value ?? ""}
        onChange={onChange}
        placeholder={placeholder}
        rows={4}
        isDisabled={isDisabled}
        isRequired={isRequired}
        fieldClassName="font-mono text-caption-1-regular"
      />
    );
  }
  return (
    <Input
      label={label}
      hint={hint}
      type="password"
      autoComplete="off"
      value={value ?? ""}
      onChange={onChange}
      placeholder={placeholder}
      isDisabled={isDisabled}
      isRequired={isRequired}
      leadingIcon={RiLockLine}
    />
  );
}

/** One value per line. */
export function ListInput({
  label,
  hint,
  value,
  onChange,
  placeholder,
  isDisabled,
}: {
  label: string;
  hint?: ReactNode;
  value: string[];
  onChange: (v: string[]) => void;
  placeholder?: string;
  isDisabled?: boolean;
}) {
  const [text, setText] = useState(value.join("\n"));
  return (
    <Textarea
      label={label}
      hint={hint}
      value={text}
      onChange={(t) => {
        setText(t);
        onChange(
          t
            .split("\n")
            .map((s) => s.trim())
            .filter(Boolean),
        );
      }}
      placeholder={placeholder}
      rows={2}
      autoResize
      isDisabled={isDisabled}
      fieldClassName="font-mono text-caption-1-regular"
    />
  );
}

/** Editable key = value pairs. */
export function KeyValueInput({
  label,
  hint,
  value,
  onChange,
  isDisabled,
}: {
  label: string;
  hint?: ReactNode;
  value: Record<string, string>;
  onChange: (v: Record<string, string>) => void;
  isDisabled?: boolean;
}) {
  const [rows, setRows] = useState<[string, string][]>(() => Object.entries(value));
  const update = (next: [string, string][]) => {
    setRows(next);
    const out: Record<string, string> = {};
    for (const [k, v] of next) if (k.trim()) out[k.trim()] = v;
    onChange(out);
  };
  return (
    <div className="flex flex-col gap-1.5">
      <span className="text-body-2-medium text-text-primary">{label}</span>
      {rows.length > 0 && (
        <div className="space-y-1.5">
          {rows.map(([k, v], i) => (
            <div key={i} className="flex items-center gap-1.5">
              <Input
                aria-label="Name"
                placeholder="name"
                value={k}
                onChange={(nk) => update(rows.map((r, j) => (j === i ? [nk, r[1]] : r)))}
                className="w-2/5"
                fieldClassName="font-mono"
                isDisabled={isDisabled}
              />
              <span className="text-text-tertiary">=</span>
              <Input
                aria-label={`Value of ${k || "variable"}`}
                placeholder="value"
                value={v}
                onChange={(nv) => update(rows.map((r, j) => (j === i ? [r[0], nv] : r)))}
                className="min-w-0 flex-1"
                fieldClassName="font-mono"
                isDisabled={isDisabled}
              />
              {!isDisabled && (
                <Button size="small" variant="secondary" iconOnly aria-label={`Remove ${k || "variable"}`} leadingIcon={RiDeleteBinLine} onClick={() => update(rows.filter((_, j) => j !== i))} />
              )}
            </div>
          ))}
        </div>
      )}
      {!isDisabled && (
        <div>
          <Button size="small" variant="secondary" leadingIcon={RiAddLine} onClick={() => update([...rows, ["", ""]])}>
            Add a variable
          </Button>
        </div>
      )}
      {hint && <p className="text-caption-1-regular text-text-tertiary">{hint}</p>}
    </div>
  );
}

/** Shown on configuration pages when the agent is configured by a file. */
export function ReadOnlyNotice({ file }: { file?: string }) {
  return (
    <Notice tone="info" title="This agent is configured by a file" className="mb-2">
      <span className="inline-flex flex-wrap items-center gap-1">
        <RiFileLockLine className="size-4 text-foreground-icon-secondary" aria-hidden />
        Settings below come from <Code>{file || "caravan.hcl"}</Code> and are read-only here. Edit the file and restart the agent, or start Caravan
        without <Code>--config</Code> to manage everything in this interface.
      </span>
    </Notice>
  );
}

/** Shown with applications and repositories when a control plane owns them. */
export function ManagedNotice() {
  return (
    <Notice tone="info" title="Managed by the control plane" className="mb-2">
      This agent gets its applications and repositories from its control plane. They are read-only here: change them there.
    </Notice>
  );
}

/** Save and cancel buttons at the bottom of a form, with the last error. */
export function FormFooter({
  error,
  pending,
  label = "Save changes",
  onCancel,
  extra,
  isDisabled,
}: {
  error?: unknown;
  pending?: boolean;
  label?: string;
  onCancel?: () => void;
  extra?: ReactNode;
  isDisabled?: boolean;
}) {
  return (
    <div className="sticky bottom-0 z-10 -mx-4 mt-2 border-t border-separator-border bg-background-full/90 px-4 py-3 backdrop-blur-md sm:-mx-6 sm:px-6">
      {error != null && (
        <Notice tone="error" className="mb-3">
          {errorMessage(error)}
        </Notice>
      )}
      <div className="flex flex-wrap items-center justify-end gap-2">
        {extra && <div className="me-auto flex items-center gap-2">{extra}</div>}
        {onCancel && (
          <Button variant="secondary" size="small" onClick={onCancel}>
            Cancel
          </Button>
        )}
        <Button type="submit" size="small" disabled={pending || isDisabled}>
          {pending ? "Saving…" : label}
        </Button>
      </div>
    </div>
  );
}

/** The result of a "Test" button. */
export function TestResult({ ok, children }: { ok: boolean; children: ReactNode }) {
  return (
    <Notice tone={ok ? "info" : "error"} title={ok ? "It works" : "It does not work yet"}>
      {children}
    </Notice>
  );
}

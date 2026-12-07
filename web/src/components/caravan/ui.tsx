// Small building blocks shared by the Caravan pages, on top of BoardUI.
import { RiAlertLine, RiCheckboxCircleLine, RiCloseCircleLine, RiInformationLine } from "@remixicon/react";
import type { ComponentType, ReactNode } from "react";
import { Skeleton } from "@/components/base/skeleton/skeleton";
import { dateTime, timeAgo } from "@/lib/format";
import { usePreferences } from "@/lib/preferences";
import { cx } from "@/utils/cx";

export type IconType = ComponentType<{ className?: string; "aria-hidden"?: boolean | "true" | "false" }>;

/** A bordered surface with an optional header row. */
export function Panel({
  title,
  icon: Icon,
  action,
  children,
  className,
  bodyClassName,
}: {
  title?: ReactNode;
  icon?: IconType;
  action?: ReactNode;
  children: ReactNode;
  className?: string;
  bodyClassName?: string;
}) {
  return (
    <section className={cx("overflow-hidden rounded-xl border border-separator-border bg-background-full", className)}>
      {(title || action) && (
        <header className="flex min-h-10 items-center justify-between gap-3 border-b border-separator-border px-4 py-2">
          <h3 className="flex min-w-0 items-center gap-2 text-body-2-medium text-text-primary">
            {Icon && <Icon className="size-4 shrink-0 text-foreground-icon-secondary" aria-hidden />}
            {title}
          </h3>
          {action}
        </header>
      )}
      <div className={cx("p-4", bodyClassName)}>{children}</div>
    </section>
  );
}

/** Small uppercase label used above groups, like Linear's section headers. */
export function Eyebrow({ children, className }: { children: ReactNode; className?: string }) {
  return <p className={cx("text-caption-1-medium text-text-tertiary", className)}>{children}</p>;
}

/** A label / value line of a properties list. */
export function Property({ label, children, hint }: { label: string; children: ReactNode; hint?: string }) {
  return (
    <div className="grid grid-cols-[7.5rem_1fr] items-start gap-3 py-1.5" title={hint}>
      <dt className="pt-0.5 text-body-2-regular text-text-secondary">{label}</dt>
      <dd className="min-w-0 break-words text-body-2-regular text-text-primary">{children}</dd>
    </div>
  );
}

export function EmptyState({
  icon: Icon,
  title,
  children,
  action,
  className,
}: {
  icon: IconType;
  title: string;
  children?: ReactNode;
  action?: ReactNode;
  className?: string;
}) {
  return (
    <div className={cx("flex flex-col items-center px-6 py-14 text-center", className)}>
      <span className="mb-4 grid size-11 place-items-center rounded-xl border border-separator-border bg-background-secondary-default">
        <Icon className="size-5 text-foreground-icon-secondary" aria-hidden />
      </span>
      <h3 className="text-headline-medium text-text-primary">{title}</h3>
      {children && <div className="mt-1.5 max-w-md text-body-regular text-text-secondary">{children}</div>}
      {action && <div className="mt-5">{action}</div>}
    </div>
  );
}

export function PageLoading() {
  return (
    <div className="space-y-3 p-6" aria-busy="true" aria-label="Loading">
      <Skeleton className="h-7 w-56 rounded-lg" />
      <Skeleton className="h-4 w-96 max-w-full rounded-md" />
      <div className="space-y-2 pt-4">
        {[0, 1, 2, 3].map((i) => (
          <Skeleton key={i} className="h-11 w-full rounded-lg" />
        ))}
      </div>
    </div>
  );
}

export function Code({ children, className }: { children: ReactNode; className?: string }) {
  return (
    <code className={cx("rounded-md bg-background-tertiary-default px-1.5 py-0.5 font-mono text-[0.8em] text-text-primary", className)}>
      {children}
    </code>
  );
}

/** A date shown as "3 minutes ago" or as a full date, following the user's preference. */
export function Time({ iso, prefix, empty = "never", className }: { iso?: string; prefix?: string; empty?: string; className?: string }) {
  const { time } = usePreferences();
  if (!iso) return <span className={className}>{empty}</span>;
  const relative = timeAgo(iso);
  const absolute = dateTime(iso);
  return (
    <time dateTime={iso} title={time === "relative" ? absolute : relative} className={className}>
      {prefix}
      {time === "relative" ? relative : absolute}
    </time>
  );
}

const noticeStyles = {
  info: { icon: RiInformationLine, box: "border-info/25 bg-info/8", icon_: "text-info" },
  success: { icon: RiCheckboxCircleLine, box: "border-ok/25 bg-ok/8", icon_: "text-ok" },
  warning: { icon: RiAlertLine, box: "border-warn/30 bg-warn/8", icon_: "text-warn" },
  error: { icon: RiCloseCircleLine, box: "border-error/30 bg-error/8", icon_: "text-error" },
};

/** A tinted message box. The text stays in the normal text colour for contrast. */
export function Notice({
  tone,
  title,
  children,
  action,
  className,
}: {
  tone: keyof typeof noticeStyles;
  title?: ReactNode;
  children?: ReactNode;
  action?: ReactNode;
  className?: string;
}) {
  const s = noticeStyles[tone];
  return (
    <div className={cx("flex flex-wrap items-start gap-3 rounded-lg border px-3.5 py-3 sm:flex-nowrap", s.box, className)}>
      <s.icon className={cx("mt-px size-4.5 shrink-0", s.icon_)} aria-hidden />
      <div className="min-w-0 flex-1 text-body-2-regular text-text-primary">
        {title && <p className="text-body-2-medium">{title}</p>}
        {children && <div className={cx(title && "mt-0.5 text-text-secondary", "whitespace-pre-wrap break-words")}>{children}</div>}
      </div>
      {action && <div className="shrink-0 max-sm:w-full max-sm:ps-7.5">{action}</div>}
    </div>
  );
}

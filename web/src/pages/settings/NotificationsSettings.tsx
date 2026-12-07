import { RiAddLine, RiDeleteBinLine, RiNotification3Line, RiPencilLine, RiSendPlaneLine } from "@remixicon/react";
import { useMutation } from "@tanstack/react-query";
import { useState, type FormEvent } from "react";
import { Button } from "@/components/base/buttons/button";
import { Checkbox } from "@/components/base/checkbox/checkbox";
import { Input } from "@/components/base/input/input";
import { Modal, ModalBody, ModalFooter, ModalHeader } from "@/components/base/modal/modal";
import { SegmentedControl, SegmentedControlItem } from "@/components/base/segmented-control/segmented-control";
import { SecretInput, TestResult, ToggleRow, errorMessage, useConfigChange } from "@/components/caravan/form";
import { Code, EmptyState, Notice } from "@/components/caravan/ui";
import { configApi, type ConfigView, type NotificationDoc, type NotificationType } from "@/lib/api";
import { SettingsLayout } from "./SettingsLayout";

export function NotificationsSettings() {
  return <SettingsLayout section="notifications">{(view) => <Notifications view={view} />}</SettingsLayout>;
}

export const eventLabels: Record<string, string> = {
  "sync.started": "A sync starts",
  "sync.succeeded": "A sync succeeds",
  "sync.failed": "A sync fails",
  "health.degraded": "An application becomes degraded",
  "health.recovered": "An application is healthy again",
  "drift.detected": "A job changed in Nomad no longer matches Git",
};

const defaultEvents = ["sync.succeeded", "sync.failed", "health.degraded", "health.recovered"];

const types: Record<NotificationType, { label: string; urlHint: string; placeholder: string }> = {
  slack: {
    label: "Slack",
    placeholder: "https://hooks.slack.com/services/…",
    urlHint: "Create an incoming webhook in your Slack app (api.slack.com/apps › Incoming Webhooks) and paste its URL.",
  },
  discord: {
    label: "Discord",
    placeholder: "https://discord.com/api/webhooks/…",
    urlHint: "In the channel settings › Integrations › Webhooks, create a webhook and copy its URL.",
  },
  webhook: {
    label: "Webhook",
    placeholder: "https://example.com/caravan-events",
    urlHint: "Caravan sends each event as JSON in a POST request.",
  },
};

function Notifications({ view }: { view: ConfigView }) {
  const readOnly = view.mode === "file";
  const [editing, setEditing] = useState<NotificationDoc | "new" | null>(null);
  const [deleting, setDeleting] = useState<string | null>(null);
  const remove = useConfigChange((name: string) => configApi.deleteNotification(name), (n) => `Notification ${n} removed`, () => setDeleting(null));
  const list = view.document.notifications;

  return (
    <div className="mt-6">
      <div className="mb-3 flex flex-wrap items-center justify-between gap-3">
        <p className="text-body-2-regular text-text-secondary">Tell your team when a sync ends, when an application breaks, or when someone changes Nomad by hand.</p>
        {!readOnly && (
          <Button size="small" leadingIcon={RiAddLine} onClick={() => setEditing("new")}>
            Add notification
          </Button>
        )}
      </div>
      {list.length === 0 ? (
        <div className="rounded-xl border border-dashed border-separator-border">
          <EmptyState icon={RiNotification3Line} title="No notification yet">
            Send events to Slack, Discord or any HTTP endpoint.
          </EmptyState>
        </div>
      ) : (
        <ul className="divide-y divide-separator-border overflow-hidden rounded-xl border border-separator-border">
          {list.map((n) => (
            <li key={n.name} className="flex items-center gap-3 px-4 py-3">
              <RiNotification3Line className="size-4.5 shrink-0 text-foreground-icon-secondary" aria-hidden />
              <div className="min-w-0 flex-1">
                <p className="text-body-2-medium text-text-primary">
                  {n.name} <span className="font-normal text-text-tertiary">· {types[n.type]?.label ?? n.type}</span>
                </p>
                <p className="mt-0.5 text-caption-1-regular text-text-secondary">
                  {n.events.length === Object.keys(eventLabels).length ? "Every event" : `${n.events.length} event${n.events.length > 1 ? "s" : ""}`} ·{" "}
                  {n.applications.length === 0 ? "all applications" : n.applications.join(", ")}
                </p>
              </div>
              {!readOnly && (
                <div className="flex shrink-0 gap-1">
                  <Button size="small" variant="secondary" iconOnly aria-label={`Edit ${n.name}`} leadingIcon={RiPencilLine} onClick={() => setEditing(n)} />
                  <Button size="small" variant="secondary" iconOnly aria-label={`Remove ${n.name}`} leadingIcon={RiDeleteBinLine} onClick={() => setDeleting(n.name)} />
                </div>
              )}
            </li>
          ))}
        </ul>
      )}

      {editing && <NotificationDialog view={view} notification={editing === "new" ? undefined : editing} onClose={() => setEditing(null)} />}

      <Modal isOpen={deleting !== null} onOpenChange={(o) => !o && setDeleting(null)} size="sm" aria-label="Remove the notification">
        <ModalHeader icon={RiDeleteBinLine} title={`Remove ${deleting}?`} description="Caravan stops sending events to it." />
        {remove.error && (
          <ModalBody>
            <Notice tone="error">{errorMessage(remove.error)}</Notice>
          </ModalBody>
        )}
        <ModalFooter>
          <Button variant="secondary" size="small" onClick={() => setDeleting(null)}>
            Cancel
          </Button>
          <Button variant="danger" size="small" disabled={remove.isPending} onClick={() => deleting && remove.mutate(deleting)}>
            Remove
          </Button>
        </ModalFooter>
      </Modal>
    </div>
  );
}

function NotificationDialog({ view, notification, onClose }: { view: ConfigView; notification?: NotificationDoc; onClose: () => void }) {
  const [n, setN] = useState<NotificationDoc>(notification ?? { name: "", type: "slack", url: "", secret: "", events: defaultEvents, applications: [] });
  const [allApps, setAllApps] = useState(n.applications.length === 0);
  const set = <K extends keyof NotificationDoc>(k: K, v: NotificationDoc[K]) => setN((p) => ({ ...p, [k]: v }));
  const toggle = (list: string[], v: string, on: boolean) => (on ? [...list.filter((x) => x !== v), v] : list.filter((x) => x !== v));
  const body = (): NotificationDoc => ({ ...n, applications: allApps ? [] : n.applications, secret: n.type === "webhook" ? n.secret : "" });

  const save = useConfigChange((b: NotificationDoc) => configApi.putNotification(notification?.name, b), notification ? "Notification saved" : "Notification added", onClose);
  const test = useMutation({ mutationFn: () => configApi.testNotification(body()) });
  const submit = (e: FormEvent) => {
    e.preventDefault();
    save.mutate(body());
  };
  const t = types[n.type];
  const apps = view.document.applications.map((a) => a.name);
  // Applications deleted since the notification was saved are kept, so the filter keeps its meaning.
  const shownApps = [...new Set([...apps, ...n.applications])];

  return (
    <Modal isOpen onOpenChange={(o) => !o && onClose()} size="lg" aria-label={notification ? `Edit ${notification.name}` : "Add a notification"}>
      <form onSubmit={submit} className="flex min-h-0 flex-1 flex-col">
        <ModalHeader icon={RiNotification3Line} title={notification ? `Edit ${notification.name}` : "Add a notification"} description="Webhook URLs are secrets: they are encrypted and never shown again." />
        <ModalBody>
          <div className="space-y-4 pt-2">
            <div className="grid gap-4 sm:grid-cols-[1fr_auto] sm:items-end">
              <Input label="Name" isRequired value={n.name} onChange={(v) => set("name", v.trim())} placeholder="team-chat" hint="Lowercase letters, digits and dashes." />
              <div className="flex flex-col gap-1.5">
                <span className="text-body-2-medium text-text-primary">Send to</span>
                <SegmentedControl
                  aria-label="Send to"
                  selectedKeys={[n.type]}
                  onSelectionChange={(keys) => {
                    const v = [...keys][0];
                    if (v) set("type", v as NotificationType);
                  }}
                >
                  <SegmentedControlItem id="slack">Slack</SegmentedControlItem>
                  <SegmentedControlItem id="discord">Discord</SegmentedControlItem>
                  <SegmentedControlItem id="webhook">Webhook</SegmentedControlItem>
                </SegmentedControl>
              </div>
            </div>
            <SecretInput label="Webhook URL" isRequired value={n.url} onChange={(v) => set("url", v.trim())} placeholder={t.placeholder} hint={t.urlHint} />
            {n.type === "webhook" && (
              <SecretInput
                label="Signing secret"
                value={n.secret}
                onChange={(v) => set("secret", v)}
                hint={
                  <>
                    Optional. Caravan then sends <Code>X-Caravan-Signature: sha256=…</Code>, the HMAC-SHA256 of the body, so the receiver can check that
                    the event comes from Caravan.
                  </>
                }
              />
            )}

            <fieldset className="grid gap-2 border-t border-separator-border pt-4 sm:grid-cols-2">
              <legend className="mb-2 text-body-2-medium text-text-primary">Send when</legend>
              {view.events.map((e) => (
                <Checkbox key={e} isSelected={n.events.includes(e)} onChange={(on) => set("events", toggle(n.events, e, on))}>
                  <span className="text-body-2-regular text-text-primary">{eventLabels[e] ?? e}</span>
                </Checkbox>
              ))}
            </fieldset>

            <div className="space-y-3 border-t border-separator-border pt-4">
              <ToggleRow label="All applications" description="Including applications created later." isSelected={allApps} onChange={setAllApps} />
              {!allApps && (
                <div className="grid gap-2 sm:grid-cols-2">
                  {shownApps.length === 0 && <p className="text-body-2-regular text-text-secondary">No application yet.</p>}
                  {shownApps.map((a) => (
                    <Checkbox key={a} isSelected={n.applications.includes(a)} onChange={(on) => set("applications", toggle(n.applications, a, on))}>
                      <span className="text-body-2-regular text-text-primary">
                        {a}
                        {!apps.includes(a) && <span className="text-text-tertiary"> (deleted)</span>}
                      </span>
                    </Checkbox>
                  ))}
                </div>
              )}
            </div>

            {test.isSuccess && <TestResult ok>A test message was sent. Check that it arrived.</TestResult>}
            {test.error && <TestResult ok={false}>{errorMessage(test.error)}</TestResult>}
            {save.error && <Notice tone="error">{errorMessage(save.error)}</Notice>}
          </div>
        </ModalBody>
        <ModalFooter>
          <Button variant="secondary" size="small" leadingIcon={RiSendPlaneLine} className="me-auto" disabled={!n.url || test.isPending} onClick={() => test.mutate()}>
            {test.isPending ? "Sending…" : "Send a test"}
          </Button>
          <Button variant="secondary" size="small" onClick={onClose}>
            Cancel
          </Button>
          <Button type="submit" size="small" disabled={save.isPending || !n.name || !n.url || n.events.length === 0}>
            {save.isPending ? "Saving…" : notification ? "Save" : "Add notification"}
          </Button>
        </ModalFooter>
      </form>
    </Modal>
  );
}

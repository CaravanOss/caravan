import { useMutation, useQueryClient } from "@tanstack/react-query";
import { RiAddCircleLine, RiAnchorLine, RiEditCircleLine, RiIndeterminateCircleLine, RiUploadCloud2Line } from "@remixicon/react";
import { useEffect, useState } from "react";
import { Button } from "@/components/base/buttons/button";
import { Checkbox } from "@/components/base/checkbox/checkbox";
import { Modal, ModalBody, ModalFooter, ModalHeader } from "@/components/base/modal/modal";
import { toast } from "@/components/base/toast/toast";
import { Notice, type IconType } from "@/components/caravan/ui";
import { api, type Application } from "@/lib/api";
import { plural } from "@/lib/format";
import { cx } from "@/utils/cx";

/** Confirms a sync and shows, in plain words, what it is going to do. */
export function SyncDialog({ app, open, onClose }: { app: Application; open: boolean; onClose: () => void }) {
  const qc = useQueryClient();
  const orphans = app.resources.filter((r) => r.orphan);
  const toCreate = app.resources.filter((r) => !r.orphan && !r.hook && r.sync === "OutOfSync" && !r.exists);
  const toUpdate = app.resources.filter((r) => !r.orphan && !r.hook && r.sync === "OutOfSync" && r.exists);
  const hooks = app.resources.filter((r) => r.hook === "PreSync" || r.hook === "PostSync");

  const [prune, setPrune] = useState(false);
  const [dryRun, setDryRun] = useState(false);

  useEffect(() => {
    if (open) {
      setPrune(app.policy.prune && orphans.length > 0);
      setDryRun(false);
    }
    // Reset only when the dialog opens.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open]);

  const sync = useMutation({
    mutationFn: () => api.sync(app.name, { prune, dryRun, confirmPrune: prune && orphans.length > 0 }),
    onSuccess: () => {
      toast(dryRun ? "Dry run started" : "Sync started", { status: "success", description: `${app.name} · ${app.source.revision}` });
      qc.invalidateQueries({ queryKey: ["application", app.name] });
      qc.invalidateQueries({ queryKey: ["history", app.name] });
      onClose();
    },
    onError: (e) => toast("The sync could not start", { status: "error", description: e.message }),
  });

  const nothing = toCreate.length + toUpdate.length + orphans.length === 0;
  const destructive = prune && orphans.length > 0 && !dryRun;

  return (
    <Modal isOpen={open} onOpenChange={(o) => !o && onClose()} size="md" aria-label={`Sync ${app.name}`}>
      <ModalHeader
        icon={RiUploadCloud2Line}
        title={`Sync ${app.name}`}
        description={
          <>
            Caravan will apply the latest commit of <strong className="text-text-primary">{app.source.revision}</strong> to the{" "}
            <strong className="text-text-primary">{app.destination.namespace}</strong> namespace
            {app.sync.pinned && app.sync.target ? <>, ending the rollback to {app.sync.target.sha.slice(0, 7)}</> : null}.
          </>
        }
      />
      <ModalBody>
        <div className="space-y-2.5">
          {app.sync.pinned && (
            <p className="rounded-lg bg-background-secondary-default px-3 py-2 text-body-2-regular text-text-secondary">
              The list below compares Nomad with the pinned commit. The sync deploys the latest commit instead
              {app.sync.latest ? ` (${app.sync.latest.sha.slice(0, 7)})` : ""}; preview it with a dry run first if unsure.
            </p>
          )}
          {nothing && !app.sync.pinned && <p className="rounded-lg bg-background-secondary-default px-3 py-2 text-body-2-regular text-text-secondary">Everything already matches Git. Syncing again is harmless.</p>}
          {toCreate.length > 0 && <Line icon={RiAddCircleLine} tone="text-added" text={`Create ${plural(toCreate.length, "job")}`} names={toCreate.map((r) => r.name)} />}
          {toUpdate.length > 0 && <Line icon={RiEditCircleLine} tone="text-warn" text={`Update ${plural(toUpdate.length, "job")}`} names={toUpdate.map((r) => r.name)} />}
          {hooks.length > 0 && !nothing && <Line icon={RiAnchorLine} tone="text-paused" text={`Run ${plural(hooks.length, "hook")}`} names={hooks.map((r) => `${r.name} (${r.hook})`)} />}
          {orphans.length > 0 && (
            <Line
              icon={RiIndeterminateCircleLine}
              tone={prune ? "text-error" : "text-text-tertiary"}
              text={prune ? `Stop ${plural(orphans.length, "job")} removed from Git` : `Keep ${plural(orphans.length, "job")} removed from Git`}
              names={orphans.map((r) => r.name)}
            />
          )}
        </div>

        <div className="mt-5 space-y-3 border-t border-separator-border pt-4">
          {orphans.length > 0 && (
            <Option checked={prune} onChange={setPrune} label="Delete jobs removed from Git" hint="Stops the jobs listed above in Nomad, with their allocations." />
          )}
          <Option checked={dryRun} onChange={setDryRun} label="Preview only (dry run)" hint="Shows what would happen without changing anything in Nomad." />
        </div>

        {destructive && (
          <Notice tone="error" className="mt-4">
            This sync will stop {plural(orphans.length, "job")} in Nomad.
          </Notice>
        )}
      </ModalBody>
      <ModalFooter>
        <Button variant="secondary" size="small" onClick={onClose}>
          Cancel
        </Button>
        <Button variant={destructive ? "danger" : "primary"} size="small" leadingIcon={RiUploadCloud2Line} disabled={sync.isPending} onClick={() => sync.mutate()}>
          {sync.isPending ? "Starting…" : dryRun ? "Preview the sync" : "Sync now"}
        </Button>
      </ModalFooter>
    </Modal>
  );
}

function Line({ icon: Icon, tone, text, names }: { icon: IconType; tone: string; text: string; names: string[] }) {
  return (
    <div className="flex items-start gap-2.5 text-body-2-regular">
      <Icon className={cx("mt-px size-4 shrink-0", tone)} aria-hidden />
      <div className="min-w-0">
        <span className="font-medium text-text-primary">{text}</span>
        <span className="text-text-secondary">: {names.join(", ")}</span>
      </div>
    </div>
  );
}

function Option({ checked, onChange, label, hint }: { checked: boolean; onChange: (v: boolean) => void; label: string; hint: string }) {
  return (
    <Checkbox isSelected={checked} onChange={onChange} className="items-start">
      <span className="flex flex-col">
        <span className="text-body-2-medium text-text-primary">{label}</span>
        <span className="text-body-2-regular text-text-secondary">{hint}</span>
      </span>
    </Checkbox>
  );
}

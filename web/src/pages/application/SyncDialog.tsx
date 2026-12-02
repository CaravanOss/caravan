import { useMutation, useQueryClient } from "@tanstack/react-query";
import { AlertTriangle, MinusCircle, PencilLine, PlusCircle, UploadCloud } from "lucide-react";
import { useEffect, useState } from "react";
import { useToast } from "../../components/toast";
import { Button, Dialog, cx } from "../../components/ui";
import { api, type Application } from "../../lib/api";
import { plural } from "../../lib/format";

/** Confirms a sync and shows, in plain words, what it is going to do. */
export function SyncDialog({ app, open, onClose }: { app: Application; open: boolean; onClose: () => void }) {
  const qc = useQueryClient();
  const toast = useToast();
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
  }, [open]);

  const sync = useMutation({
    mutationFn: () => api.sync(app.name, { prune, dryRun, confirmPrune: prune && orphans.length > 0 }),
    onSuccess: () => {
      toast("success", dryRun ? "Dry run started." : "Sync started.");
      qc.invalidateQueries({ queryKey: ["application", app.name] });
      qc.invalidateQueries({ queryKey: ["history", app.name] });
      onClose();
    },
    onError: (e) => toast("error", e.message),
  });

  const nothing = toCreate.length + toUpdate.length + orphans.length === 0;

  return (
    <Dialog
      open={open}
      onClose={onClose}
      title={`Sync ${app.name}`}
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button
            variant={prune && orphans.length > 0 && !dryRun ? "danger" : "primary"}
            icon={<UploadCloud className="size-4" />}
            loading={sync.isPending}
            onClick={() => sync.mutate()}
          >
            {dryRun ? "Preview the sync" : "Sync now"}
          </Button>
        </>
      }
    >
      <p className="text-sm text-slate-600">
        Ward will apply the latest commit of <strong>{app.source.revision}</strong> to namespace{" "}
        <strong>{app.destination.namespace}</strong>.
      </p>

      <div className="mt-4 space-y-2">
        {nothing && <p className="rounded-lg bg-slate-50 px-3 py-2 text-sm text-slate-600">Everything already matches Git. Syncing again is harmless.</p>}
        {toCreate.length > 0 && (
          <Line icon={<PlusCircle className="size-4 text-emerald-600" />} text={`Create ${plural(toCreate.length, "job")}`} names={toCreate.map((r) => r.name)} />
        )}
        {toUpdate.length > 0 && (
          <Line icon={<PencilLine className="size-4 text-amber-600" />} text={`Update ${plural(toUpdate.length, "job")}`} names={toUpdate.map((r) => r.name)} />
        )}
        {hooks.length > 0 && !nothing && (
          <Line icon={<span className="size-4 text-center text-xs text-violet-600">⚓</span>} text={`Run ${plural(hooks.length, "hook")}`} names={hooks.map((r) => `${r.name} (${r.hook})`)} />
        )}
        {orphans.length > 0 && (
          <Line
            icon={<MinusCircle className={cx("size-4", prune ? "text-red-600" : "text-slate-400")} />}
            text={prune ? `Stop ${plural(orphans.length, "job")} removed from Git` : `Keep ${plural(orphans.length, "job")} removed from Git`}
            names={orphans.map((r) => r.name)}
          />
        )}
      </div>

      <div className="mt-5 space-y-3 border-t border-slate-100 pt-4">
        {orphans.length > 0 && (
          <Checkbox
            checked={prune}
            onChange={setPrune}
            label="Delete jobs removed from Git"
            hint="Stops the jobs listed above in Nomad. Their allocations are stopped."
          />
        )}
        <Checkbox checked={dryRun} onChange={setDryRun} label="Preview only (dry run)" hint="Shows what would happen without changing anything in Nomad." />
      </div>

      {prune && orphans.length > 0 && !dryRun && (
        <div className="mt-4 flex gap-2 rounded-lg bg-red-50 px-3 py-2.5 text-sm text-red-800">
          <AlertTriangle className="mt-0.5 size-4 shrink-0" />
          This sync will stop {plural(orphans.length, "job")} in Nomad.
        </div>
      )}
    </Dialog>
  );
}

function Line({ icon, text, names }: { icon: React.ReactNode; text: string; names: string[] }) {
  return (
    <div className="flex items-start gap-2.5 text-sm">
      <span className="mt-0.5">{icon}</span>
      <div>
        <span className="font-medium text-slate-900">{text}</span>
        <span className="text-slate-500">: {names.join(", ")}</span>
      </div>
    </div>
  );
}

function Checkbox({ checked, onChange, label, hint }: { checked: boolean; onChange: (v: boolean) => void; label: string; hint: string }) {
  return (
    <label className="flex cursor-pointer items-start gap-3">
      <input
        type="checkbox"
        checked={checked}
        onChange={(e) => onChange(e.target.checked)}
        className="mt-0.5 size-4 rounded border-slate-300 text-indigo-600 focus:ring-indigo-500"
      />
      <span className="text-sm">
        <span className="font-medium text-slate-900">{label}</span>
        <span className="block text-slate-500">{hint}</span>
      </span>
    </label>
  );
}

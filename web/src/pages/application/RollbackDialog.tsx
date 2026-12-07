import { RiArrowGoBackLine } from "@remixicon/react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { Button } from "@/components/base/buttons/button";
import { Checkbox } from "@/components/base/checkbox/checkbox";
import { Modal, ModalBody, ModalFooter, ModalHeader } from "@/components/base/modal/modal";
import { toast } from "@/components/base/toast/toast";
import { Code, Notice, Time } from "@/components/caravan/ui";
import { api, type Application, type Commit } from "@/lib/api";
import { shortSha } from "@/lib/format";

/** Confirms a rollback to an older commit, which stays deployed until the next manual sync. */
export function RollbackDialog({ app, commit, onClose }: { app: Application; commit: Commit; onClose: () => void }) {
  const qc = useQueryClient();
  const [dryRun, setDryRun] = useState(false);
  const rollback = useMutation({
    mutationFn: () => api.sync(app.name, { revision: commit.sha, dryRun }),
    onSuccess: () => {
      toast(dryRun ? "Preview started" : "Rollback started", { status: "success", description: `${app.name} · ${shortSha(commit.sha)}` });
      qc.invalidateQueries({ queryKey: ["application", app.name] });
      qc.invalidateQueries({ queryKey: ["history", app.name] });
      onClose();
    },
  });
  return (
    <Modal isOpen onOpenChange={(o) => !o && onClose()} size="md" aria-label={`Roll back ${app.name}`}>
      <ModalHeader
        icon={RiArrowGoBackLine}
        title={`Roll back ${app.name}?`}
        description={
          <>
            Caravan will deploy the jobs of commit <Code>{shortSha(commit.sha)}</Code> to the{" "}
            <strong className="text-text-primary">{app.destination.namespace}</strong> namespace.
          </>
        }
      />
      <ModalBody>
        <div className="rounded-lg border border-separator-border px-3 py-2.5">
          <p className="text-body-2-medium text-text-primary">{commit.message || "No commit message"}</p>
          <p className="mt-0.5 text-caption-1-regular text-text-tertiary">
            <span className="font-mono">{shortSha(commit.sha)}</span>
            {commit.author && <> · {commit.author}</>}
            {commit.time && (
              <>
                {" "}
                · <Time iso={commit.time} />
              </>
            )}
          </p>
        </div>
        <p className="mt-4 text-body-2-regular text-text-secondary">
          The application stays on this commit: new commits are not deployed{app.policy.autoSync ? " automatically" : ""} until you sync the latest
          commit again.{app.policy.selfHeal ? " Self-heal keeps this commit in place." : ""}
        </p>
        <div className="mt-4 border-t border-separator-border pt-4">
          <Checkbox isSelected={dryRun} onChange={setDryRun} className="items-start">
            <span className="flex flex-col">
              <span className="text-body-2-medium text-text-primary">Preview only (dry run)</span>
              <span className="text-body-2-regular text-text-secondary">Shows what the rollback would change without changing Nomad.</span>
            </span>
          </Checkbox>
        </div>
        {rollback.error && (
          <Notice tone="error" className="mt-4">
            {rollback.error.message}
          </Notice>
        )}
      </ModalBody>
      <ModalFooter>
        <Button variant="secondary" size="small" onClick={onClose}>
          Cancel
        </Button>
        <Button size="small" leadingIcon={RiArrowGoBackLine} disabled={rollback.isPending} onClick={() => rollback.mutate()}>
          {rollback.isPending ? "Starting…" : dryRun ? "Preview the rollback" : "Roll back"}
        </Button>
      </ModalFooter>
    </Modal>
  );
}

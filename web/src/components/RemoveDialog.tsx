import { useState } from "react";
import { Loader2, Trash2 } from "lucide-react";
import { api } from "../api/client";
import { Badge } from "./ui/badge";
import { Button } from "./ui/button";
import { Checkbox } from "./ui/checkbox";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "./ui/dialog";
import { ConfirmDestructive } from "./ConfirmDestructive";
import type { MeshStackRow } from "./StacksTable";

export function RemoveDialog({
  open,
  rows,
  onClose,
  onDone,
}: {
  open: boolean;
  rows: MeshStackRow[];
  onClose: () => void;
  onDone: () => void;
}) {
  const [volumes, setVolumes] = useState(false);
  const [confirmVolumes, setConfirmVolumes] = useState(false);
  // Session 107 #3: removing a stack that is still running
  // needs the per-container confirm below (volumes-style).
  const [confirmRunning, setConfirmRunning] = useState(false);
  // Session 430: which destructive-confirm modal is open over this dialog.
  // Volumes confirm opens when its checkbox is ticked ON (cancel reverts
  // the toggle); running confirm opens via its Review chip and must be
  // confirmed before Remove enables.
  const [pending, setPending] = useState<null | "running" | "volumes">(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [failures, setFailures] = useState<string[]>([]);

  const runningRows = rows.filter((r) => r.stack.running_count > 0);
  const runningContainers = runningRows.reduce((n, r) => n + r.stack.running_count, 0);
  const runningNames = runningRows.map((r) => `${r.stack.name} (${r.host})`).join(", ");
  const allNames = rows.map((r) => `${r.stack.name} (${r.host})`).join(", ");

  const canSubmit = !busy && (!volumes || confirmVolumes) && (runningRows.length === 0 || confirmRunning) && pending === null;

  const confirmPending = () => {
    if (pending === "running") setConfirmRunning(true);
    else if (pending === "volumes") { setVolumes(true); setConfirmVolumes(true); }
    setPending(null);
  };
  const cancelPending = () => {
    if (pending === "volumes") { setVolumes(false); setConfirmVolumes(false); }
    setPending(null);
  };

  const submit = async () => {
    setBusy(true);
    setError(null);
    setFailures([]);
    const failed: string[] = [];
    // Sequential: one failure must not silently skip the
    // remaining stacks, and an early error stays visible
    // next to the ones that succeeded.
    for (const r of rows) {
      try {
        await api.removeStack(r.stack.name, volumes, r.peerUrl);
      } catch (err) {
        failed.push(`${r.stack.name}: ${err instanceof Error ? err.message : String(err)}`);
      }
    }
    if (failed.length === rows.length) {
      setError(`Could not remove any stack — ${failed[0]}`);
      setBusy(false);
      return;
    }
    if (failed.length > 0) {
      setFailures(failed);
      setBusy(false);
      return;
    }
    onDone();
    onClose();
  };

  return (
    <Dialog open={open} onOpenChange={(o) => !o && !busy && onClose()}>
      <DialogContent data-testid="remove-dialog" className="max-w-lg">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <Trash2 className="size-5 text-destructive" /> Remove {rows.length} stack{rows.length === 1 ? "" : "s"}
          </DialogTitle>
          <DialogDescription>
            This deletes each stack from the mesh: containers stop, the compose file and its state go away, and the
            delete syncs to the rest of the mesh. This cannot be undone.
          </DialogDescription>
        </DialogHeader>

        <ul data-testid="remove-rows" className="grid gap-1 text-sm">
          {rows.map((r) => (
            <li key={r.key} className="flex items-center gap-2">
              <span className="font-medium">{r.stack.name}</span>
              <span className="text-muted-foreground">{r.host}</span>
              {(r.stack.origin ?? "adopted") === "adopted" && <Badge variant="secondary">external</Badge>}
            </li>
          ))}
        </ul>

        <div className="grid gap-3">
          <label className="flex items-start gap-2.5 text-sm">
            <Checkbox
              checked={volumes}
              onCheckedChange={(v) => {
                if (v === true) setPending("volumes");
                else { setVolumes(false); setConfirmVolumes(false); }
              }}
              data-testid="remove-volumes"
              className="mt-0.5"
            />
            <span>
              <span className="font-medium">Also remove the stack&#39;s volumes</span>
              <span className="block text-xs text-muted-foreground">
                Off = named volumes survive (data kept, stack gone). On = <code className="font-mono">down -v</code> —
                container data deleted.
              </span>
            </span>
          </label>
        </div>

        {/* 430: compact red summary chips replace the inline boxes. Clicking
            Review re-opens the modal; the modal itself carries the
            acknowledgement checkbox + destructive button. */}
        {runningRows.length > 0 && !confirmRunning && pending !== "running" && (
          <div className="flex flex-wrap items-center gap-2 rounded-md border border-destructive/50 bg-destructive/5 p-3" data-testid="remove-running-unconfirmed">
            <p className="flex-1 text-sm text-destructive">
              {runningRows.length} stack{runningRows.length === 1 ? "" : "s"} still running ({runningContainers} container{runningContainers === 1 ? "" : "s"}) — confirm to enable Remove.
            </p>
            <Button size="sm" variant="destructive" onClick={() => setPending("running")} data-testid="remove-running-reopen">Review</Button>
          </div>
        )}
        {runningRows.length > 0 && confirmRunning && (
          <p className="rounded-md border border-destructive/30 bg-destructive/5 p-3 text-sm text-destructive" data-testid="remove-running-confirmed">
            Running containers confirmed — {runningNames} will be stopped and deleted with the stack.
          </p>
        )}
        {volumes && confirmVolumes && (
          <p className="rounded-md border border-destructive/30 bg-destructive/5 p-3 text-sm text-destructive" data-testid="remove-volumes-confirmed">
            Volume deletion confirmed — volume data of {rows.length} stack{rows.length === 1 ? "" : "s"} ({allNames}) will be deleted.
          </p>
        )}

        {error && (
          <p data-testid="remove-error" className="rounded-md border border-destructive/50 p-3 text-sm text-destructive">
            {error}
          </p>
        )}
        {failures.length > 0 && (
          <ul data-testid="remove-failures" className="rounded-md border border-destructive/50 p-3 text-sm text-destructive">
            {failures.map((f) => (
              <li key={f}>{f}</li>
            ))}
          </ul>
        )}

        <DialogFooter>
          <Button variant="outline" onClick={onClose} disabled={busy}>
            Cancel
          </Button>
          <Button variant="destructive" onClick={() => void submit()} disabled={!canSubmit} data-testid="remove-submit">
            {busy ? (
              <>
                <Loader2 className="size-4 animate-spin" /> Removing…
              </>
            ) : (
              <>
                <Trash2 className="size-4" /> Remove
              </>
            )}
          </Button>
        </DialogFooter>
      </DialogContent>

      {/* 430: shared destructive-confirm modals over the remove dialog.
          Legacy remove-*-confirm testids live on the modal roots;
          acknowledge boxes keep remove-confirm-* ids; buttons are *-btn. */}
      <ConfirmDestructive
        open={pending === "running"}
        testId="remove-running-confirm"
        title={`Stop and delete running containers?`}
        consequences={[
          `${runningNames} ${runningRows.length === 1 ? "is" : "are"} still running (${runningContainers} container${runningContainers === 1 ? "" : "s"}).`,
          `Removing ${runningRows.length === 1 ? "it" : "them"} stops and deletes the containers — any data inside them is gone with the stack.`,
          `Stacks removed: ${allNames}.`,
        ]}
        irreversible="This cannot be undone — the data in the running containers cannot be recovered."
        acknowledgeLabel="I understand the running containers will be stopped and deleted"
        acknowledgeTestId="remove-confirm-running"
        confirmLabel="Stop and delete containers"
        confirmTestId="remove-confirm-running-btn"
        onConfirm={confirmPending}
        onCancel={cancelPending}
      />
      <ConfirmDestructive
        open={pending === "volumes"}
        testId="remove-volumes-confirm"
        title={`Also delete the volume data?`}
        consequences={[
          `This deletes the volume data of ${rows.length} stack${rows.length === 1 ? "" : "s"}: ${allNames}.`,
          `Runs down -v for each stack — named volumes are removed along with the containers.`,
        ]}
        irreversible="This cannot be undone — the deleted volume data cannot be recovered."
        acknowledgeLabel="I understand the volume data will be deleted"
        acknowledgeTestId="remove-confirm-volumes"
        confirmLabel="Delete volume data"
        confirmTestId="remove-confirm-volumes-btn"
        onConfirm={confirmPending}
        onCancel={cancelPending}
      />
    </Dialog>
  );
}

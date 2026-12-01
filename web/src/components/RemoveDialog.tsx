import { useState } from "react";
import { Loader2, Trash2 } from "lucide-react";
import { api } from "../api/client";
import { Badge } from "./ui/badge";
import { Button } from "./ui/button";
import { Checkbox } from "./ui/checkbox";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "./ui/dialog";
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
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [failures, setFailures] = useState<string[]>([]);

  const runningRows = rows.filter((r) => r.stack.running_count > 0);
  const runningContainers = runningRows.reduce((n, r) => n + r.stack.running_count, 0);

  const canSubmit = !busy && (!volumes || confirmVolumes) && (runningRows.length === 0 || confirmRunning);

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
                setVolumes(v === true);
                if (v !== true) setConfirmVolumes(false);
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

        {runningRows.length > 0 && (
          <div className="grid gap-2 rounded-md border border-destructive/50 p-3" data-testid="remove-running-confirm">
            <p className="text-sm text-destructive">
              {runningRows.length} of these stack{runningRows.length === 1 ? " is" : "s are"} still running (
              {runningContainers} container{runningContainers === 1 ? "" : "s"}). Removing a running stack stops and
              deletes its containers — the data in them is gone with the stack.
            </p>
            <label className="flex items-start gap-2.5 text-sm">
              <Checkbox
                checked={confirmRunning}
                onCheckedChange={(v) => setConfirmRunning(v === true)}
                data-testid="remove-confirm-running"
                className="mt-0.5"
              />
              <span className="font-medium">I understand the running containers will be stopped and deleted</span>
            </label>
          </div>
        )}

        {volumes && (
          <div className="grid gap-2 rounded-md border border-destructive/50 p-3" data-testid="remove-volumes-confirm">
            <p className="text-sm text-destructive">
              This deletes the <strong>volume data</strong> of {rows.length} stack{rows.length === 1 ? "" : "s"}. The
              deleted data cannot be recovered. This cannot be undone.
            </p>
            <label className="flex items-start gap-2.5 text-sm">
              <Checkbox checked={confirmVolumes} onCheckedChange={(v) => setConfirmVolumes(v === true)} data-testid="remove-confirm-volumes" className="mt-0.5" />
              <span className="font-medium">I understand the volume data will be deleted</span>
            </label>
          </div>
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
    </Dialog>
  );
}

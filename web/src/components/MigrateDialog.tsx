import { useMemo, useState } from "react";
import { ArrowRight, Loader2 } from "lucide-react";
import { api } from "../api/client";
import type { MigrationSettings, PeerMeshStacks } from "../api/types";
import { Badge } from "./ui/badge";
import { Button } from "./ui/button";
import { Checkbox } from "./ui/checkbox";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "./ui/dialog";
import type { MeshStackRow } from "./StacksTable";

export interface MigrateTarget {
  value: string; // "" = self
  label: string;
  reachable: boolean;
}

export function migrateTargets(mesh: PeerMeshStacks): MigrateTarget[] {
  const targets: MigrateTarget[] = [{ value: "", label: "this peer (self)", reachable: true }];
  for (const peer of mesh.peers) {
    const host = peer.hostname && peer.hostname.length > 2 ? peer.hostname : peer.url;
    targets.push({ value: peer.url, label: host, reachable: peer.reachable });
  }
  // Self is excluded only when no remote target exists
  // (ADR 0025): if any remote peer is listed, self stays an
  // option.
  const hasRemote = mesh.peers.length > 0;
  return hasRemote ? targets : targets.slice(1);
}

const DEFAULTS: MigrationSettings = {
  include_volumes: true,
  stop_before_snapshot: true,
  source_action: "move-stop",
  remove_source_only_if_healthy: true,
  start_mode: "preserve",
  pull_images: true,
  verify_render: true,
  backup_source_first: false,
  notify: true,
  overwrite_volumes: false,
};

function Check({
  label,
  hint,
  checked,
  onChange,
  testId,
}: {
  label: string;
  hint?: string;
  checked: boolean;
  onChange: (v: boolean) => void;
  testId: string;
}) {
  return (
    <label className="flex items-start gap-2.5 text-sm">
      <Checkbox checked={checked} onCheckedChange={(v) => onChange(v === true)} data-testid={testId} className="mt-0.5" />
      <span>
        <span className="font-medium">{label}</span>
        {hint && <span className="block text-xs text-muted-foreground">{hint}</span>}
      </span>
    </label>
  );
}

export function MigrateDialog({
  open,
  rows,
  mesh,
  onClose,
  onStarted,
}: {
  open: boolean;
  rows: MeshStackRow[];
  mesh: PeerMeshStacks;
  onClose: () => void;
  onStarted: (id: string) => void;
}) {
  const targets = useMemo(() => migrateTargets(mesh), [mesh]);
  const [target, setTarget] = useState("");
  const [settings, setSettings] = useState<MigrationSettings>(DEFAULTS);
  const [confirmFull, setConfirmFull] = useState(false);
  const [confirmOverwrite, setConfirmOverwrite] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const set = (patch: Partial<MigrationSettings>) => setSettings((s) => ({ ...s, ...patch }));
  const isFull = settings.source_action === "move-full";
  const wantsOverwrite = settings.overwrite_volumes === true;
  const canSubmit =
    !busy &&
    (!isFull || confirmFull) &&
    (!wantsOverwrite || confirmOverwrite) &&
    targets.some((t) => t.value === target && t.reachable);

  const submit = async () => {
    setBusy(true);
    setError(null);
    try {
      const res = await api.startMigration(
        rows.map((r) => ({ stack: r.stack.name, peer: r.peerUrl ?? "", origin: r.stack.origin ?? "adopted" })),
        target,
        settings,
      );
      onStarted(res.id);
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent data-testid="migrate-dialog" className="max-h-[85dvh] max-w-2xl overflow-y-auto">
        <DialogHeader>
          <DialogTitle>Migrate {rows.length} stack{rows.length === 1 ? "" : "s"}</DialogTitle>
          <DialogDescription>
            Runs on this peer, peer-to-peer — closing this tab does not stop it. Progress lands on{" "}
            <strong>Stacks → Migrations</strong>.
          </DialogDescription>
        </DialogHeader>

        <div className="grid gap-4">
          <ul data-testid="migrate-rows" className="grid gap-1 text-sm">
            {rows.map((r) => (
              <li key={r.key} className="flex items-center gap-2">
                <span className="font-medium">{r.stack.name}</span>
                <span className="text-muted-foreground">
                  {r.host} <ArrowRight className="inline size-3.5" /> {targets.find((t) => t.value === target)?.label ?? "…"}
                </span>
                {(r.stack.origin ?? "adopted") === "adopted" && <Badge variant="secondary">external</Badge>}
              </li>
            ))}
          </ul>

          <fieldset className="grid gap-2">
            <legend className="text-sm font-medium">Target host</legend>
            <div className="grid gap-1.5" data-testid="migrate-targets">
              {targets.map((t) => (
                <label key={t.value || "self"} className={`flex items-center gap-2.5 rounded-md border p-2.5 text-sm ${!t.reachable ? "opacity-60" : ""}`}>
                  <input
                    type="radio"
                    name="migrate-target"
                    value={t.value}
                    checked={target === t.value}
                    disabled={!t.reachable}
                    onChange={() => setTarget(t.value)}
                    data-testid={`migrate-target-${t.value || "self"}`}
                  />
                  <span className="font-medium">{t.label}</span>
                  {!t.reachable && <Badge variant="destructive">offline</Badge>}
                </label>
              ))}
            </div>
          </fieldset>

          <div className="grid gap-3">
            <p className="text-sm font-medium">Capture</p>
            <Check
              label="Include volume data"
              hint="Off = compose-only; the target gets fresh empty volumes."
              checked={settings.include_volumes}
              onChange={(v) => set({ include_volumes: v })}
              testId="migrate-include-volumes"
            />
            <Check
              label="Stop source before snapshot"
              hint="Off = live snapshot — databases may be inconsistent."
              checked={settings.stop_before_snapshot}
              onChange={(v) => set({ stop_before_snapshot: v })}
              testId="migrate-stop-before"
            />
          </div>

          <div className="grid gap-3">
            <p className="text-sm font-medium">Source</p>
            <div className="grid gap-1.5" data-testid="migrate-source-actions">
              {(
                [
                  ["copy", "Copy — source untouched, still running"],
                  ["move-stop", "Move (stop) — source stopped, state + volumes kept"],
                  ["move-full", "Move (full) — down -v: source volumes deleted"],
                ] as const
              ).map(([value, label]) => (
                <label key={value} className="flex items-center gap-2.5 text-sm">
                  <input
                    type="radio"
                    name="migrate-source-action"
                    value={value}
                    checked={settings.source_action === value}
                    onChange={() => set({ source_action: value })}
                    data-testid={`migrate-source-${value}`}
                  />
                  <span>{label}</span>
                </label>
              ))}
            </div>
            {isFull && (
              <div className="grid gap-2 rounded-md border border-destructive/50 p-3" data-testid="migrate-full-confirm">
                <p className="text-sm text-destructive">
                  “Move (full)” runs <code className="font-mono">down -v</code> on the source — its volumes are deleted. This cannot be undone.
                </p>
                <Check
                  label="I understand the source volumes will be deleted"
                  checked={confirmFull}
                  onChange={setConfirmFull}
                  testId="migrate-confirm-full"
                />
              </div>
            )}
            <Check
              label="Only remove source if target is healthy"
              hint="A failed health gate leaves the source up."
              checked={settings.remove_source_only_if_healthy}
              onChange={(v) => set({ remove_source_only_if_healthy: v })}
              testId="migrate-only-if-healthy"
            />
          </div>

          <div className="grid gap-3">
            <p className="text-sm font-medium">Target</p>
            <div className="grid gap-1.5" data-testid="migrate-start-modes">
              {(
                [
                  ["preserve", "Preserve source state — running → deploy, stopped → import only"],
                  ["always", "Always start (health-gated deploy)"],
                  ["never", "Never start — import only"],
                ] as const
              ).map(([value, label]) => (
                <label key={value} className="flex items-center gap-2.5 text-sm">
                  <input
                    type="radio"
                    name="migrate-start-mode"
                    value={value}
                    checked={settings.start_mode === value}
                    onChange={() => set({ start_mode: value })}
                    data-testid={`migrate-start-${value}`}
                  />
                  <span>{label}</span>
                </label>
              ))}
            </div>
            <Check
              label="Check the compose file renders on the target"
              hint="Renders only; catches bad YAML / env / extends. Starts nothing."
              checked={settings.verify_render === true}
              onChange={(v) => set({ verify_render: v })}
              testId="migrate-verify-render"
            />
            <Check
              label="Pull images on the target"
              hint="Downloads every image; catches missing/private images. Starts nothing."
              checked={settings.pull_images}
              onChange={(v) => set({ pull_images: v })}
              testId="migrate-pull-images"
            />
            <Check
              label="Overwrite existing volumes on the target"
              hint="Off = refuse (skip the stack) when a volume of the same name already exists on the target. On = delete the target's volume and restore the source's data into it."
              checked={wantsOverwrite}
              onChange={(v) => set({ overwrite_volumes: v })}
              testId="migrate-overwrite-volumes"
            />
            {wantsOverwrite && (
              <div className="grid gap-2 rounded-md border border-destructive/50 p-3" data-testid="migrate-overwrite-confirm">
                <p className="text-sm text-destructive">
                  This <strong>deletes the target's existing volumes</strong> of the same name before restoring the source's data. The
                  deleted data cannot be recovered. This cannot be undone.
                </p>
                <Check
                  label="I understand the target's existing volumes will be deleted and replaced"
                  checked={confirmOverwrite}
                  onChange={setConfirmOverwrite}
                  testId="migrate-confirm-overwrite"
                />
              </div>
            )}
          </div>

          <div className="grid gap-3">
            <p className="text-sm font-medium">Safety &amp; visibility</p>
            <Check
              label="Snapshot backup of source before migrating"
              hint="Kept on this peer under .ferriage/snapshots/ as a rollback net."
              checked={settings.backup_source_first}
              onChange={(v) => set({ backup_source_first: v })}
              testId="migrate-backup-first"
            />
            <Check
              label="Notify on completion"
              checked={settings.notify}
              onChange={(v) => set({ notify: v })}
              testId="migrate-notify"
            />
            <p className="text-xs text-muted-foreground">
              Name conflict on the target refuses that stack and continues with the rest. Adopted stacks migrate via their labelled
              compose + volumes. Host paths in compose files are copied verbatim — fix them on the target if they point at the source host.
            </p>
          </div>

          {error && (
            <p data-testid="migrate-error" className="rounded-md border border-destructive/50 p-3 text-sm text-destructive">
              {error}
            </p>
          )}
        </div>

        <DialogFooter>
          <Button variant="outline" onClick={onClose} disabled={busy}>
            Cancel
          </Button>
          <Button onClick={() => void submit()} disabled={!canSubmit} data-testid="migrate-submit">
            {busy ? (
              <>
                <Loader2 className="size-4 animate-spin" /> Starting…
              </>
            ) : (
              "Start migration"
            )}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

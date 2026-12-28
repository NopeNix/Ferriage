import { useCallback, useEffect, useRef, useState } from "react";
import {
  AlertTriangle,
  Camera,
  Check,
  Database,
  FileCode2,
  HardDrive,
  HardDriveDownload,
  KeyRound,
  Loader2,
  PackageOpen,
  Pause,
  Server,
  ShieldCheck,
  X,
} from "lucide-react";
import { api } from "../api/client";
import type { BackupEstimateResponse, BackupJob, BackupPeerSummary } from "../api/types";
import { fmtBytes } from "../nav/statsfmt";
import { cn } from "../lib/utils";
import { Badge } from "./ui/badge";
import { Button } from "./ui/button";
import { Checkbox } from "./ui/checkbox";
import { Dialog, DialogContent, DialogDescription, DialogTitle } from "./ui/dialog";
import { shortPeerLabel } from "./MigrateDialog";
import type { MeshStackRow } from "./StacksTable";
import { runBackupJobToSettled } from "./backupJob";

/*
 * WP-7 stack-backup UI-1 (§3.2/§3.6): per-stack backup dialog in
 * the MigrateDialog language — one card per selected stack on
 * its OWNING peer, honest estimate lines (§3.1 exact wording),
 * two option chips, sequential per-stack jobs with per-row
 * results. UI-1.5 (adopted-spec §5): adopted rows key off the
 * estimate, not origin — readable (files_bytes>0) rows are
 * runnable like managed rows; unreadable rows stay disabled
 * with the backend §1.4 note verbatim (never re-derived);
 * password-unset rows show the password panel (unreadable
 * adopted rows show their class panel first). There is
 * deliberately NO restore control in this dialog (UI-2 owns it).
 * Selection clearing is the caller's call: onAllSucceeded
 * fires only when every fired row settled done.
 */

/** Adopted-spec §1.4 note forms are plain text rendered verbatim;
 *  this picks the adopted class note out of estimate.notes without
 *  inventing wording — never re-derive clauses client-side (§5). */
export function adoptedEstimateNote(est: BackupEstimateResponse | null | undefined): string | null {
  if (!est) return null;
  const note =
    est.notes.find((n) => n.startsWith("external stack —")) ?? null;
  return note;
}

export function backupNoPasswordCopy(hostLabel: string): string {
  return `No password configured on ${hostLabel} (FERRIAGE_RESTIC_PASSWORD) — backups are off until one is set.`;
}

/** §3.1 exact estimate wording. total is the sum of known parts
 *  only; when volumes are included but unmeasurable the bracket
 *  says so instead of a fabricated number. */
export function backupEstimateLine(est: BackupEstimateResponse): string {
  const files = fmtBytes(est.files_bytes);
  const volUnknown =
    est.include_volumes && est.volumes.length > 0 && !est.complete;
  if (!est.has_snapshots) {
    const bracket = volUnknown
      ? `files ${files} + volumes, size unknown`
      : `files ${files}`;
    const total = est.total_bytes > 0 || !volUnknown ? `about ${fmtBytes(est.total_bytes)} (${bracket})` : `(${bracket})`;
    return `First backup copies everything — ${total}.`;
  }
  const last = est.last_total_bytes > 0 ? fmtBytes(est.last_total_bytes) : "size unknown";
  return `The last backup of this whole stack was ${last}. This backup only stores what's new or changed since then — usually far smaller.`;
}

/** §3.1 after-run wording: snapshot short id + data_added shape.
 *  UI-1.6 (§5): a destination run appends the landed repo host
 *  from the backend Result.destination echo — never derived
 *  client-side; a local run (echo absent) reads exactly as before. */
export function backupDoneLine(job: BackupJob, destLabel?: string): string {
  const res = job.result;
  const snap = res?.snapshot ? ` · backup ${res.snapshot.slice(0, 8)}…` : "";
  const on = res?.destination ? ` on ${destLabel ?? res.destination}` : "";
  if (!res || res.data_added_bytes === undefined) return `Backed up${snap}${on}`;
  const added = res.data_added_bytes;
  return `Backed up: ${added === 0 ? "almost no new data" : `${fmtBytes(added)} new data`} stored${snap}${on}`;
}

/** UI-1.6 destination-picker label discipline (§5): summary
 *  hostname first (shortPeerLabel), else the peer ref itself. */
export function destPeerLabel(p: BackupPeerSummary): string {
  return shortPeerLabel(p.hostname?.trim() ? p.hostname : p.peer);
}

/** §5 chip state for one summary peer: reachable+password_set
 *  selectable; pw-unset disabled "no backup password on <host>";
 *  unreachable disabled "offline". */
export function destChipState(p: BackupPeerSummary): { disabled: boolean; title: string } {
  const label = destPeerLabel(p);
  if (!p.reachable) return { disabled: true, title: `offline — ${label} is unreachable` };
  if (!p.password_set) return { disabled: true, title: `no backup password on ${label}` };
  return { disabled: false, title: `Store backups on ${label}` };
}

/** §5 effective-destination password gate: this-host ("") never
 *  blocks here (the owner estimate decides, 495 verbatim); a
 *  peer destination blocks when that peer's summary row says
 *  password_set false. (Its chip is disabled too — this guards
 *  the stale-summary race between fetch and run.) */
export function destinationPwBlocked(destination: string, peers: BackupPeerSummary[]): boolean {
  if (!destination) return false;
  const p = peers.find((x) => x.peer === destination);
  return !!p && !p.password_set;
}

/** §3 old-owner defence, in the backend's own words: when a
 *  destination was requested but the Result.destination echo is
 *  absent or differs, the owning peer ignored the destination
 *  and backed up locally — surface that, never silently. */
export function destinationEchoWarning(requested: string, job: BackupJob | null): string | null {
  if (!requested || requested === "self") return null;
  const echo = job?.result?.destination?.trim() ?? "";
  if (echo && echo === requested) return null;
  return "the owning peer ignored the destination (update it)";
}

type RowPhase = "idle" | "running" | "done" | "failed" | "cancelled";

interface RowState {
  row: MeshStackRow;
  estimate: BackupEstimateResponse | null;
  estimateError: string | null;
  estimating: boolean;
  phase: RowPhase;
  job: BackupJob | null;
  error: string | null;
  /** Destination this row's job was requested with (UI-1.6);
   *  "" = this-host/local. Frozen at run start for echo checks. */
  requestedDestination: string;
  /** 544 §6.2: explicit per-item selection; null = untouched
   *  (today's body byte-identical). */
  pickFiles: string[] | null;
  pickVolumes: string[] | null;
  pickTouched: boolean;
}

/** 544 §6.2 wire build: untouched ⇒ null (caller sends
 *  include_volumes as today); touched ⇒ backup_parts tokens
 *  INSTEAD of include_volumes (bare per fully-ticked kind,
 *  `file:`/`volume:` tokens partial, kind omitted if none). */
export function backupPartsTokens(
  est: BackupEstimateResponse | null | undefined,
  files: string[] | null,
  volumes: string[] | null,
  touched: boolean,
): string[] | null {
  if (!touched || !est) return null;
  const fItems = (est.files ?? []).filter((f) => f.name);
  const vItems = (est.volumes ?? []).map((v) => v.name || v.full).filter(Boolean) as string[];
  const kind = (k: "files" | "volumes", items: string[], ticked: string[] | null): string[] => {
    if (items.length === 0) return [];
    const sel = new Set(ticked ?? items);
    const hit = items.filter((n) => sel.has(n));
    if (hit.length === 0) return [];
    if (hit.length === items.length) return [k];
    return hit.map((n) => `${k === "files" ? "file" : "volume"}:${n}`);
  };
  return [...kind("files", fItems.map((f) => f.name), files), ...kind("volumes", vItems, volumes)];
}

/** 544 §6.2 empty-selection guard: a touched row with no ticked
 *  item (across the kinds its estimate knows) cannot run. */
export function backupPickEmpty(s: Pick<RowState, "estimate" | "pickFiles" | "pickVolumes" | "pickTouched">): boolean {
  if (!s.pickTouched || !s.estimate) return false;
  const est = s.estimate;
  const fItems = (est.files ?? []).map((f) => f.name).filter(Boolean);
  const vItems = (est.volumes ?? []).map((v) => v.name || v.full).filter(Boolean) as string[];
  if (fItems.length === 0 && vItems.length === 0) return false;
  const fSel = new Set(s.pickFiles ?? fItems);
  const vSel = new Set(s.pickVolumes ?? vItems);
  return fItems.filter((n) => fSel.has(n)).length + vItems.filter((n) => vSel.has(n)).length === 0;
}

/* Compact checkbox chip — same language as MigrateDialog's Chip:
   pill border, ≥40px on coarse pointers, title tooltip. */
function Chip({ label, title, checked, onChange, testId, disabled }: { label: string; title?: string; checked: boolean; onChange: (v: boolean) => void; testId: string; disabled?: boolean }) {
  return (
    <label
      title={title}
      className={cn(
        "inline-flex min-h-6 cursor-pointer items-center gap-1.5 rounded-full border px-2.5 py-1 text-xs leading-none transition-colors max-md:min-h-10 max-md:py-2 [@media(pointer:coarse)]:min-h-10",
        "border-border bg-background text-foreground hover:bg-accent",
        !checked && "text-muted-foreground",
        disabled && "pointer-events-none opacity-50",
      )}
    >
      <Checkbox checked={checked} disabled={disabled} onCheckedChange={(v) => onChange(v === true)} data-testid={testId} className="size-3.5" />
      <span>{label}</span>
    </label>
  );
}

/* UI-1.6 destination chip (§5): one pill per summary peer in a
   radio group with the preselected "This host" chip — selected
   reads solid, disabled carries the §5 reason as its title. */
function DestChip({ label, title, selected, disabled, onSelect, testId }: { label: string; title: string; selected: boolean; disabled?: boolean; onSelect: () => void; testId: string }) {
  return (
    <button
      type="button"
      role="radio"
      aria-checked={selected}
      title={title}
      disabled={disabled}
      data-testid={testId}
      onClick={onSelect}
      className={cn(
        "inline-flex min-h-6 max-w-full items-center gap-1.5 rounded-full border px-2.5 py-1 text-xs leading-none transition-colors max-md:min-h-10 max-md:py-2 [@media(pointer:coarse)]:min-h-10",
        selected
          ? "border-primary bg-primary font-medium text-primary-foreground"
          : "border-border bg-background text-muted-foreground hover:bg-accent hover:text-foreground",
        disabled && "cursor-not-allowed opacity-50 hover:bg-background hover:text-muted-foreground",
      )}
    >
      <Server className="size-3 shrink-0" aria-hidden />
      <span className="min-w-0 truncate">{label}</span>
      {selected && <Check className="size-3 shrink-0" aria-hidden />}
    </button>
  );
}

function RowLine({ icon, label, value, testId }: { icon: React.ReactNode; label: string; value: React.ReactNode; testId?: string }) {
  return (
    <li data-testid={testId} className="flex items-center gap-2 px-2.5 py-1 text-xs text-muted-foreground">
      <span className="shrink-0" aria-hidden>{icon}</span>
      <span className="shrink-0 font-medium text-foreground/80">{label}</span>
      <span className="min-w-0 flex-1 truncate text-right">{value}</span>
    </li>
  );
}

export function BackupDialog({ open, rows, onClose, onAllSucceeded }: { open: boolean; rows: MeshStackRow[]; onClose: () => void; onAllSucceeded?: () => void }) {
  // Frozen snapshot of the rows at open: clearing the parent
  // selection after a clean run must not blank this dialog
  // before its results are read (§3.2: cleared on full success,
  // results stay visible until the operator closes).
  const frozenRowsRef = useRef<MeshStackRow[]>([]);
  if (open && frozenRowsRef.current.length === 0 && rows.length > 0) frozenRowsRef.current = rows;
  if (!open && frozenRowsRef.current.length > 0) frozenRowsRef.current = [];
  const displayRows = frozenRowsRef.current.length > 0 ? frozenRowsRef.current : rows;
  const [includeVolumes, setIncludeVolumes] = useState(true);
  const [pauseStack, setPauseStack] = useState(false);
  // UI-1.6 (§5): per-run destination — "" = this host (each
  // stack's own host, today's behaviour verbatim); otherwise
  // the summary peer ref the run stores onto.
  const [destination, setDestination] = useState("");
  const [destPeers, setDestPeers] = useState<BackupPeerSummary[]>([]);
  const [destSummaryError, setDestSummaryError] = useState<string | null>(null);
  const [states, setStates] = useState<RowState[]>([]);
  const [busy, setBusy] = useState(false);
  const cancelledRef = useRef(false);
  const jobIdRef = useRef<Map<string, string>>(new Map());
  const rowsKey = displayRows.map((r) => r.key).join(";");

  const patch = useCallback((key: string, fn: (s: RowState) => RowState) => {
    setStates((cur) => cur.map((s) => (s.row.key === key ? fn(s) : s)));
  }, []);

  // Fetch-on-open per row (peer-aware): one estimate per owning
  // peer; a failed estimate degrades that row only.
  useEffect(() => {
    if (!open) return;
    cancelledRef.current = false;
    setDestination("");
    setStates(displayRows.map((row) => ({ row, estimate: null, estimateError: null, estimating: true, phase: "idle", job: null, error: null, requestedDestination: "", pickFiles: null, pickVolumes: null, pickTouched: false })));
    let cancelled = false;
    for (const row of displayRows) {
      api
        .backupEstimate(row.stack.name, { include_volumes: includeVolumes }, row.peerUrl)
        .then((est) => { if (!cancelled) patch(row.key, (s) => ({ ...s, estimate: est, estimating: false })); })
        .catch((err) => { if (!cancelled) patch(row.key, (s) => ({ ...s, estimating: false, estimateError: err instanceof Error ? err.message : String(err) })); });
    }
    return () => { cancelled = true; cancelledRef.current = true; };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, rowsKey]);

  // UI-1.6 picker fuel: one mesh backups-summary fetch per open
  // (self row dropped — "This host" covers it; summary is
  // destination-independent, so switching never refetches).
  useEffect(() => {
    if (!open) return;
    let cancelled = false;
    // Guarded call: partial api mocks in other suites (StacksTable
    // renders this dialog) must not crash on the new fn.
    const fetchSummary = typeof api.backupsSummary === "function" ? api.backupsSummary() : Promise.resolve({ peers: [] });
    fetchSummary
      .then((sum) => {
        if (cancelled) return;
        setDestPeers((sum.peers ?? []).slice(1));
        setDestSummaryError(null);
      })
      .catch((err) => { if (!cancelled) setDestSummaryError(err instanceof Error ? err.message : String(err)); });
    return () => { cancelled = true; };
  }, [open]);

  // Re-measure when the volumes chip flips (estimates are
  // include_volumes-shaped); running rows keep their result.
  useEffect(() => {
    if (!open || states.length === 0) return;
    if (states.some((s) => s.phase === "running")) return;
    let cancelled = false;
    for (const s of states) {
      api
        .backupEstimate(s.row.stack.name, { include_volumes: includeVolumes }, s.row.peerUrl)
        .then((est) => { if (!cancelled) patch(s.row.key, (cur) => ({ ...cur, estimate: est, estimateError: null })); })
        .catch((err) => { if (!cancelled) patch(s.row.key, (cur) => ({ ...cur, estimateError: err instanceof Error ? err.message : String(err) })); });
    }
    return () => { cancelled = true; };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [includeVolumes]);

  useEffect(() => () => { cancelledRef.current = true; }, []);

  const isAdopted = (s: RowState) => s.row.stack.origin === "adopted" || s.estimate?.adopted === true;
  // Adopted-spec §5: readable = adopted with measured compose bytes;
  // unreadable = settled estimate with files_bytes==0. The settled-
  // loading guard: an adopted row is never runnable while estimating
  // (or before any estimate) — origin alone must not fire a job.
  const adoptedReadable = (s: RowState) => isAdopted(s) && s.estimate !== null && s.estimate.files_bytes > 0;
  const adoptedUnreadable = (s: RowState) =>
    isAdopted(s) && !s.estimating && s.estimate !== null && s.estimate.files_bytes === 0;
  const noPassword = (s: RowState) => s.estimate !== null && s.estimate.password_set === false;
  // UI-1.6 (§5): a row is pw-blocked only by its EFFECTIVE
  // destination. This-host → the owner's estimate panel verbatim
  // (495). Peer X → X's summary password_set decides; the owner
  // needs no password then (captureForDestination needs none —
  // the dest restic runs dest-side). While the summary is still
  // loading, a cross-host row waits (never fires blind).
  const destPeer = destination ? destPeers.find((p) => p.peer === destination) ?? null : null;
  const destReady = !destination || destPeer !== null;
  const destPwBlocked = destinationPwBlocked(destination, destPeers);
  const pwBlocked = (s: RowState) => (destination === "" ? noPassword(s) : destPwBlocked);
  const runnable = (s: RowState) => {
    if (s.phase === "running" || s.estimating) return false;
    if (backupPickEmpty(s)) return false;
    if (isAdopted(s)) {
      // Adopted rows wait for their estimate to settle; readable rows
      // are runnable, unreadable rows never fire.
      if (s.estimate === null) return false;
      if (!(s.estimate.files_bytes > 0)) return false;
    }
    if (destination !== "" && !destReady) return false;
    return !pwBlocked(s);
  };
  const runningCount = states.filter((s) => s.phase === "running").length;
  const firedRows = states.filter((s) => s.phase !== "idle");
  const allFiredDone = firedRows.length > 0 && firedRows.every((s) => s.phase === "done");
  const anyFailed = firedRows.some((s) => s.phase === "failed" || s.phase === "cancelled");
  const canRun = !busy && states.some(runnable) && !(states.some((s) => s.phase === "done" || s.phase === "failed" || s.phase === "cancelled") && !states.some((s) => s.phase === "idle" && runnable(s)));

  const statusText = busy
    ? runningCount > 0 ? "Backing up…" : "Starting backup…"
    : allFiredDone
      ? "All fired stacks backed up."
      : anyFailed
        ? "Some stacks failed — selection kept. Fix the reason and run again, or close."
        : states.some((s) => !runnable(s) && s.phase === "idle" && !s.estimating)
          ? "Some stacks are skipped — unreadable external stacks need their compose file restored, password-less peers need a password. The rest can run."
          : destination && destPeer
            ? `Ready — one backup per stack, stored on ${destPeerLabel(destPeer)}.`
            : "Ready — one backup per stack, run by the host that owns the stack.";

  const cancelRow = useCallback(async (s: RowState) => {
    const id = jobIdRef.current.get(s.row.key);
    if (!id) return;
    try { await api.cancelBackupJob(s.row.stack.name, id, s.row.peerUrl); } catch { /* poll settles it */ }
  }, []);

  const run = async () => {
    const targets = states.filter((s) => s.phase === "idle" && runnable(s));
    if (targets.length === 0) return;
    setBusy(true);
    let allDone = true;
    for (const s of targets) {
      if (cancelledRef.current) { allDone = false; break; }
      patch(s.row.key, (cur) => ({ ...cur, phase: "running", error: null, job: null, requestedDestination: destination }));
      try {
        const parts = backupPartsTokens(s.estimate, s.pickFiles, s.pickVolumes, s.pickTouched);
        const job = await runBackupJobToSettled(
          s.row.stack.name,
          s.row.peerUrl,
          parts !== null
            ? { kind: "backup", backup_parts: parts, stop_during_backup: pauseStack, ...(destination ? { destination } : {}) }
            : { kind: "backup", include_volumes: includeVolumes, stop_during_backup: pauseStack, ...(destination ? { destination } : {}) },
          (j) => {
            jobIdRef.current.set(s.row.key, j.id);
            patch(s.row.key, (cur) => ({ ...cur, job: j }));
          },
          () => cancelledRef.current,
        );
        if (job.status === "done") {
          patch(s.row.key, (cur) => ({ ...cur, phase: "done", job }));
        } else if (job.status === "cancelled") {
          allDone = false;
          patch(s.row.key, (cur) => ({ ...cur, phase: "cancelled", job, error: job.error || "cancelled" }));
        } else {
          allDone = false;
          patch(s.row.key, (cur) => ({ ...cur, phase: "failed", job, error: job.error || job.result?.detail || "backup failed" }));
        }
      } catch (err) {
        allDone = false;
        patch(s.row.key, (cur) => ({ ...cur, phase: "failed", error: err instanceof Error ? err.message : String(err) }));
      }
    }
    setBusy(false);
    if (allDone && targets.length > 0) onAllSucceeded?.();
  };

  const stackNames = displayRows.map((r) => r.stack.name).join(", ");
  const hostLabel = (s: RowState) => (s.row.self ? "this peer" : shortPeerLabel(s.row.host));


  return (
    <Dialog open={open} onOpenChange={(o) => { if (!o && !busy) onClose(); }}>
      <DialogContent
        data-testid="backup-dialog"
        className="flex h-auto max-h-[94dvh] w-[96vw] max-w-[880px] flex-col gap-0 overflow-hidden rounded-xl p-0 shadow-2xl max-md:h-[100dvh] max-md:max-h-[100dvh] max-md:w-[100dvw] max-md:max-w-[100dvw] max-md:rounded-none [@media(max-height:500px)]:max-h-[96dvh]"
      >
        {/* Header */}
        <div className="shrink-0 border-b px-5 pb-3 pt-4 max-md:px-3">
          <div className="flex flex-wrap items-start gap-x-4 gap-y-1">
            <div className="min-w-0">
              <DialogTitle className="flex items-center gap-2 text-base">
                <HardDriveDownload className="size-4 shrink-0" aria-hidden /> Back up stack{displayRows.length === 1 ? "" : "s"}
              </DialogTitle>
              <p className="mt-0.5 truncate text-sm font-medium text-foreground" data-testid="backup-rows" title={stackNames}>{stackNames}</p>
              <DialogDescription className="text-xs">{destination && destPeer ? <>One backup per stack, stored on {destPeerLabel(destPeer)}. A backup is one saved copy of a stack, with its stack files and data volumes. Later backups only store what changed, so they are usually much smaller. Closing this dialog does not stop a running backup.</> : <>One backup per stack, run by the host that owns it. A backup is one saved copy of a stack, with its stack files and data volumes. Later backups only store what changed, so they are usually much smaller. Closing this dialog does not stop a running backup.</>}</DialogDescription>
            </div>
            <span className="ml-auto hidden shrink-0 items-center gap-1.5 text-xs text-muted-foreground sm:flex" title="Each stack is backed up on the peer that owns it">
              <ShieldCheck className="size-3.5 shrink-0 text-emerald-600 dark:text-emerald-400" aria-hidden /> runs on each stack's own host
            </span>
          </div>
        </div>

        {displayRows.length === 0 ? (
          <p className="px-5 py-4 text-sm text-muted-foreground" data-testid="backup-empty">No stacks selected</p>
        ) : (
          <>
            <div className="min-h-0 flex-1 overflow-y-auto px-5 py-3 max-md:px-3">
              <div className="grid content-start gap-3 xl:grid-cols-2">
                {states.map((s) => {
                  const adopted = isAdopted(s);
                  const readable = adoptedReadable(s);
                  const unreadable = adoptedUnreadable(s);
                  const pwOff = noPassword(s);
                  // UI-1.6 (§5): the password panel follows the
                  // EFFECTIVE destination — this-host shows the
                  // owner panel (495 verbatim); a peer dest shows
                  // that peer's panel instead (owner pw irrelevant).
                  const effPwOff = destination === "" ? pwOff : destPwBlocked;
                  const effPwHost = destination === "" ? hostLabel(s) : destPeer ? destPeerLabel(destPeer) : "";
                  // §5 order: an unreadable adopted row shows its class
                  // panel first, even when the effective dest has no password.
                  const showPwPanel = effPwOff && !unreadable;
                  const echoWarn = s.phase === "done" ? destinationEchoWarning(s.requestedDestination, s.job) : null;
                  const doneDestLabel = s.job?.result?.destination
                    ? destPeers.find((p) => p.peer === s.job!.result!.destination)
                      ? destPeerLabel(destPeers.find((p) => p.peer === s.job!.result!.destination)!)
                      : undefined
                    : undefined;
                  const est = s.estimate;
                  const vols = est?.volumes ?? [];
                  const adoptedNote = adoptedEstimateNote(est);
                  return (
                    <section key={s.row.key} aria-label={`Backup ${s.row.stack.name} on ${hostLabel(s)}`} data-testid={`backup-row-${s.row.key}`} className={cn("overflow-hidden rounded-lg border bg-muted/20", unreadable && "border-amber-500/50")}>
                      <p className="flex min-w-0 items-center gap-1.5 border-b bg-background/60 px-2.5 py-1.5 text-xs font-medium">
                        <PackageOpen className="size-3.5 shrink-0" aria-hidden />
                        <span className="truncate">{s.row.stack.name}</span>
                        {adopted ? <Badge variant="secondary" className="shrink-0">external</Badge> : <Badge variant="outline" className="shrink-0">managed</Badge>}
                        <span className="ml-auto flex min-w-0 shrink items-center gap-1 text-muted-foreground" title={s.row.host}>
                          <Server className="size-3.5 shrink-0" aria-hidden /> <span className="truncate">{hostLabel(s)}</span>
                        </span>
                        {s.phase === "running" && <Badge variant="secondary" className="shrink-0" data-testid={`backup-row-running-${s.row.key}`}><Loader2 className="size-3 animate-spin" /> running{s.job?.phase && s.job.phase !== "running" ? ` · ${s.job.phase}` : ""}</Badge>}
                        {s.phase === "done" && <Badge className="shrink-0 bg-emerald-500/15 text-emerald-700 dark:text-emerald-300" data-testid={`backup-row-done-${s.row.key}`}><Check className="size-3" aria-hidden /> done</Badge>}
                      </p>

                      {unreadable ? (
                        <p data-testid={`backup-adopted-${s.row.key}`} role="alert" className="m-2 flex items-start gap-2 rounded-md border border-amber-500/50 bg-amber-500/10 p-2 text-xs text-amber-900 dark:text-amber-200">
                          <AlertTriangle className="mt-px size-3.5 shrink-0 text-amber-600 dark:text-amber-400" aria-hidden />
                          <span>
                            <span className="block">{adoptedNote ?? "External stack — this peer can't back it up from here."}</span>
                            {effPwOff ? <span className="mt-1 block text-amber-800/80 dark:text-amber-300/80">{backupNoPasswordCopy(effPwHost)}</span> : null}
                          </span>
                        </p>
                      ) : s.estimating ? (
                        <p data-testid={`backup-estimate-${s.row.key}`} className="flex items-center gap-2 px-2.5 py-2 text-xs text-muted-foreground"><Loader2 className="size-3.5 animate-spin" /> Measuring…</p>
                      ) : s.estimateError ? (
                        <p data-testid={`backup-estimate-error-${s.row.key}`} className="m-2 rounded-md border border-destructive/50 bg-destructive/5 p-2 text-xs text-destructive">{s.estimateError}</p>
                      ) : est ? (
                        <ul className="divide-y divide-border/60">
                          <RowLine icon={<FileCode2 className="size-3.5" />} label="Files" value={fmtBytes(est.files_bytes)} testId={`backup-files-${s.row.key}`} />
                          {est.include_volumes && vols.map((v) => (
                            <RowLine key={`${v.full}-${v.name}`} icon={<Database className="size-3.5" />} label={`Volume ${v.name}`} value={<><span className="truncate">{v.full}</span><span className="ml-1.5 shrink-0 text-[10px] text-muted-foreground">{v.bytes > 0 ? fmtBytes(v.bytes) : "size unknown"}</span></>} testId={`backup-volume-${s.row.key}-${v.name}`} />
                          ))}
                          {est.include_volumes && vols.length === 0 && <RowLine icon={<HardDrive className="size-3.5" />} label="Volumes" value="none" testId={`backup-volumes-${s.row.key}`} />}
                          {!est.include_volumes && <RowLine icon={<HardDrive className="size-3.5" />} label="Volumes" value="excluded" testId={`backup-volumes-${s.row.key}`} />}
                          {!showPwPanel && (
                            <li data-testid={`backup-estimate-${s.row.key}`} className="flex items-start gap-2 px-2.5 py-1.5 text-xs leading-snug text-muted-foreground">
                              <Camera className="mt-px size-3.5 shrink-0" aria-hidden />
                              <span>{backupEstimateLine(est)}</span>
                            </li>
                          )}
                          {readable && adoptedNote && (
                            <li data-testid={`backup-adopted-note-${s.row.key}`} className="flex items-start gap-2 px-2.5 py-1.5 text-xs leading-snug text-muted-foreground">
                              <PackageOpen className="mt-px size-3.5 shrink-0" aria-hidden />
                              <span>{adoptedNote}</span>
                            </li>
                          )}
                          {destination !== "" && destPeer && (
                            <li data-testid={`backup-storedon-${s.row.key}`} className="flex items-start gap-2 px-2.5 py-1.5 text-xs leading-snug text-muted-foreground">
                              <HardDrive className="mt-px size-3.5 shrink-0" aria-hidden />
                              <span>Stored on {destPeerLabel(destPeer)}</span>
                            </li>
                          )}
                          {!unreadable && !s.estimating && s.phase === "idle" && (vols.length > 0 || (est.files ?? []).length > 1) && (
                            <li className="px-2.5 py-1.5">
                              <details data-testid={`backup-pick-${s.row.key}`}>
                                <summary className="flex min-h-10 cursor-pointer list-none items-center gap-1.5 text-xs font-medium max-md:min-h-11 [@media(pointer:coarse)]:min-h-11">
                                  <span>Choose files &amp; volumes</span>
                                </summary>
                                <div className="mt-1 flex flex-col gap-2 pb-1">
                                  {(() => {
                                    const fItems = est.files ?? [];
                                    const vItems = vols;
                                    const fSel = new Set(s.pickFiles ?? fItems.map((f) => f.name));
                                    const vSel = new Set(s.pickVolumes ?? vItems.map((v) => v.name || v.full));
                                    const toggleFile = (name: string, v: boolean) => {
                                      const next = new Set(fSel);
                                      if (v) next.add(name); else next.delete(name);
                                      patch(s.row.key, (cur) => ({ ...cur, pickTouched: true, pickFiles: fItems.filter((f) => next.has(f.name)).map((f) => f.name) }));
                                    };
                                    const toggleVol = (name: string, v: boolean) => {
                                      const next = new Set(vSel);
                                      if (v) next.add(name); else next.delete(name);
                                      patch(s.row.key, (cur) => ({ ...cur, pickTouched: true, pickVolumes: vItems.map((x) => x.name || x.full).filter((n) => next.has(n)) }));
                                    };
                                    const master = (kind: "files" | "volumes", on: boolean) => {
                                      patch(s.row.key, (cur) => kind === "files"
                                        ? { ...cur, pickTouched: true, pickFiles: on ? fItems.map((f) => f.name) : [] }
                                        : { ...cur, pickTouched: true, pickVolumes: on ? vItems.map((x) => x.name || x.full) : [] });
                                    };
                                    const allOn = fItems.every((f) => fSel.has(f.name)) && vItems.every((v) => vSel.has(v.name || v.full));
                                    const someOn = fItems.some((f) => fSel.has(f.name)) || vItems.some((v) => vSel.has(v.name || v.full));
                                    return (
                                      <>
                                        <div data-testid={`backup-pick-${s.row.key}-files`}>
                                          <label className="flex min-h-10 cursor-pointer items-center gap-2 text-xs max-md:min-h-11 [@media(pointer:coarse)]:min-h-11">
                                            <Checkbox checked={fItems.length > 0 && fItems.every((f) => fSel.has(f.name)) ? true : fItems.some((f) => fSel.has(f.name)) ? "indeterminate" : false} onCheckedChange={(v) => master("files", v === true)} data-testid={`backup-pick-${s.row.key}-files-master`} className="mt-0.5" />
                                            <span className="font-medium">Files</span>
                                          </label>
                                          <ul className="ml-7 flex flex-col">
                                            {fItems.map((f, idx) => (
                                              <li key={f.name}>
                                                <label className="flex min-h-10 cursor-pointer items-start gap-2 py-1 text-xs max-md:min-h-11 [@media(pointer:coarse)]:min-h-11" data-testid={`backup-pick-${s.row.key}-item-${idx}-label`}>
                                                  <Checkbox checked={fSel.has(f.name)} onCheckedChange={(v) => toggleFile(f.name, v === true)} data-testid={`backup-pick-${s.row.key}-item-${idx}`} data-item-name={f.name} className="mt-0.5" />
                                                  <span className="min-w-0 flex-1">
                                                    <span className="block truncate font-mono">{adopted && fItems.length === 1 ? "Compose file" : f.name}</span>
                                                    <span className="block text-right text-muted-foreground">{fmtBytes(f.bytes || 0)}</span>
                                                  </span>
                                                </label>
                                              </li>
                                            ))}
                                          </ul>
                                        </div>
                                        <div data-testid={`backup-pick-${s.row.key}-volumes`}>
                                          <label className="flex min-h-10 cursor-pointer items-center gap-2 text-xs max-md:min-h-11 [@media(pointer:coarse)]:min-h-11">
                                            <Checkbox checked={vItems.length > 0 && vItems.every((v) => vSel.has(v.name || v.full)) ? true : vItems.some((v) => vSel.has(v.name || v.full)) ? "indeterminate" : false} onCheckedChange={(v) => master("volumes", v === true)} data-testid={`backup-pick-${s.row.key}-volumes-master`} className="mt-0.5" />
                                            <span className="font-medium">Volumes</span>
                                          </label>
                                          <ul className="ml-7 flex flex-col">
                                            {vItems.map((v, vi) => {
                                              const name = v.name || v.full;
                                              const idx = fItems.length + vi;
                                              return (
                                                <li key={`${v.full}-${name}`}>
                                                  <label className="flex min-h-10 cursor-pointer items-start gap-2 py-1 text-xs max-md:min-h-11 [@media(pointer:coarse)]:min-h-11" data-testid={`backup-pick-${s.row.key}-item-${idx}-label`}>
                                                    <Checkbox checked={vSel.has(name)} onCheckedChange={(x) => toggleVol(name, x === true)} data-testid={`backup-pick-${s.row.key}-item-${idx}`} data-item-name={name} className="mt-0.5" />
                                                    <span className="min-w-0 flex-1">
                                                      <span className="block truncate font-mono">{name}</span>
                                                      <span className="block text-right text-muted-foreground">{v.bytes > 0 ? fmtBytes(v.bytes) : "size unknown"}</span>
                                                    </span>
                                                  </label>
                                                </li>
                                              );
                                            })}
                                          </ul>
                                        </div>
                                        <button
                                          type="button"
                                          onClick={() => patch(s.row.key, (cur) => ({ ...cur, pickTouched: false, pickFiles: null, pickVolumes: null }))}
                                          disabled={!someOn || allOn}
                                          data-testid={`backup-pick-${s.row.key}-all`}
                                          className="self-start text-xs text-primary underline-offset-2 hover:underline disabled:no-underline disabled:opacity-50"
                                        >
                                          All files &amp; volumes
                                        </button>
                                        {backupPickEmpty(s) && (
                                          <p data-testid={`backup-pick-${s.row.key}-hint`} className="text-xs font-medium text-destructive">Select at least one file or volume.</p>
                                        )}
                                      </>
                                    );
                                  })()}
                                </div>
                              </details>
                            </li>
                          )}
                        </ul>
                      ) : null}

                      {showPwPanel && (
                        <p data-testid={`backup-nopassword-${s.row.key}`} className="mx-2 mb-2 flex items-start gap-2 rounded-md border border-amber-500/50 bg-amber-500/10 p-2 text-xs text-amber-900 dark:text-amber-200">
                          <KeyRound className="mt-px size-3.5 shrink-0 text-amber-600 dark:text-amber-400" aria-hidden />
                          <span>{backupNoPasswordCopy(effPwHost)} Skipped — no job is fired for this stack.</span>
                        </p>
                      )}

                      {s.phase === "done" && s.job && (
                        <p data-testid={`backup-done-${s.row.key}`} className="mx-2 mb-2 flex items-start gap-2 rounded-md border border-emerald-500/40 bg-emerald-500/10 p-2 text-xs text-emerald-900 dark:text-emerald-200">
                          <Check className="mt-px size-3.5 shrink-0" aria-hidden />
                          <span>
                            {backupDoneLine(s.job, doneDestLabel)}
                            {echoWarn && <span data-testid={`backup-echo-warn-${s.row.key}`} className="mt-0.5 block text-amber-800 dark:text-amber-300">Warning: {echoWarn}</span>}
                          </span>
                        </p>
                      )}
                      {(s.phase === "failed" || s.phase === "cancelled") && (
                        <p data-testid={`backup-failed-${s.row.key}`} className="m-2 rounded-md border border-destructive/50 bg-destructive/5 p-2 text-xs text-destructive">{s.error ?? "backup failed"}</p>
                      )}
                      {s.phase === "running" && (
                        <div className="px-2.5 pb-2">
                          <Button type="button" size="sm" variant="outline" className="h-7 text-xs max-md:h-10 [@media(pointer:coarse)]:h-10" data-testid={`backup-cancel-${s.row.key}`} onClick={() => void cancelRow(s)}>
                            <X className="size-3.5" /> Cancel this backup
                          </Button>
                        </div>
                      )}
                    </section>
                  );
                })}
              </div>
              {states.length === 0 && <p className="text-xs text-muted-foreground" data-testid="backup-loading">Measuring stacks…</p>}
            </div>

            {/* Options strip */}
            <div className="shrink-0 border-t bg-muted/20 px-5 py-2.5 max-md:px-3" data-testid="backup-options">
              {/* UI-1.6 destination picker (§5): per-run global,
                  first chip preselected this-host. */}
              <div className="flex flex-wrap items-center gap-x-2 gap-y-2 pb-2" role="radiogroup" aria-label="Back up to" data-testid="backup-destination">
                <span className="text-[11px] font-medium uppercase tracking-wide text-muted-foreground">Back up to:</span>
                <DestChip
                  label="This host"
                  title="Each stack's own host — where it lives now (the default)"
                  selected={destination === ""}
                  disabled={busy}
                  onSelect={() => setDestination("")}
                  testId="backup-dest-self"
                />
                {destPeers.map((p) => {
                  const st = destChipState(p);
                  return (
                    <DestChip
                      key={p.peer}
                      label={destPeerLabel(p)}
                      title={st.title}
                      selected={destination === p.peer}
                      disabled={st.disabled || busy}
                      onSelect={() => setDestination(p.peer)}
                      testId={`backup-dest-${p.peer}`}
                    />
                  );
                })}
                {destSummaryError && <span className="text-[11px] text-destructive" data-testid="backup-dest-error">{destSummaryError}</span>}
                {!destSummaryError && destPeers.length === 0 && <span className="text-[11px] text-muted-foreground" data-testid="backup-dest-loading">looking up mesh peers…</span>}
              </div>
              <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
                <span className="text-[11px] font-medium uppercase tracking-wide text-muted-foreground">Options</span>
                <Chip
                  label="Include data volumes"
                  title="Back up the stack's Docker volumes along with its files. Volume sizes can't be measured without copying, so they show as unknown above."
                  checked={includeVolumes}
                  onChange={setIncludeVolumes}
                  testId="backup-include-volumes"
                  disabled={busy}
                />
                <Chip
                  label="Pause stack while backing up"
                  title="Recommended for databases — it stops, backs up, then starts again."
                  checked={pauseStack}
                  onChange={setPauseStack}
                  testId="backup-pause-stack"
                  disabled={busy}
                />
                <span className="ml-auto hidden items-center gap-1 text-[11px] text-muted-foreground lg:inline-flex"><Check className="size-3" aria-hidden /> Hover a control for details</span>
              </div>
              <p className="mt-1.5 flex flex-wrap items-center gap-x-4 gap-y-1 text-[11px] leading-snug text-muted-foreground">
                <span className="inline-flex items-center gap-1"><Pause className="size-3" aria-hidden /> Pause is recommended for databases — it stops, backs up, then starts again. Without it the stack keeps running as-is.</span>
                <span className="inline-flex items-center gap-1"><Camera className="size-3" aria-hidden /> Later backups only store what changed — that's why they're usually much smaller than the first.</span>
              </p>
            </div>

            {/* Pinned footer */}
            <div className="flex shrink-0 flex-wrap items-center gap-2 border-t px-5 py-3 max-md:px-3">
              <p className={cn("min-w-0 flex-1 truncate text-xs", anyFailed ? "text-destructive" : "text-muted-foreground")} data-testid="backup-status" title={statusText}>{statusText}</p>
              <button type="button" onClick={onClose} disabled={busy} className="inline-flex h-9 items-center rounded-md px-3 text-sm text-muted-foreground transition-colors hover:bg-accent hover:text-foreground disabled:pointer-events-none disabled:opacity-50 max-md:h-10 [@media(pointer:coarse)]:h-10">
                {busy ? "Running…" : firedRows.length > 0 ? "Close" : "Cancel"}
              </button>
              <Button onClick={() => void run()} disabled={!canRun} data-testid="backup-submit" className="h-9 px-4 max-md:h-10 [@media(pointer:coarse)]:h-10">
                {busy ? (<><Loader2 className="size-4 animate-spin" /> Backing up…</>) : (<><HardDriveDownload className="size-4" /> Back up</>)}
              </Button>
            </div>
          </>
        )}
      </DialogContent>
    </Dialog>
  );
}

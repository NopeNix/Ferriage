import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Check, Download, HardDrive, KeyRound, Loader2, Lock, PackageOpen, RotateCcw, Server, ShieldAlert, Trash2, X } from "lucide-react";
import { api } from "../api/client";
import type { BackupEstimateResponse, BackupJob, BackupLastRun, BackupList, BackupPeerSummary, BackupSettingsRequest, BackupSettingsResponse, BackupSnapshot } from "../api/types";
import { useLiveTopic } from "../hooks/useLiveTopic";
import { fmtBytes } from "../nav/statsfmt";
import { cn } from "../lib/utils";
import { adoptedEstimateNote, backupDoneLine, backupNoPasswordCopy, destChipState, destPeerLabel } from "./BackupDialog";
import { ConfirmDestructive } from "./ConfirmDestructive";
import { runBackupJobToSettled } from "./backupJob";
import { Badge } from "./ui/badge";
import { Button } from "./ui/button";
import { Checkbox } from "./ui/checkbox";
import { shortPeerLabel } from "./MigrateDialog";

/*
 * WP-7 stack-backup UI-2 + REDO (502): the Backups panel
 * for ONE stack, mounted on the owner's StackDetail (narrow
 * third tab; wide second tab full-width — the 500 rail
 * pane-swap is superseded per operator feedback, see
 * StackDetail). Data union
 * (destination-spec §5): the owner-repo list plus, per
 * reachable summary peer, that dest's list filtered
 * client-side to origin_peer == owner id. Sections are
 * grouped by REPO host (the peer serving the list); a row
 * whose origin_peer is foreign to its repo gets a "from
 * <origin>" label. Restore always runs on the OWNER; a
 * foreign-repo row passes snapshot_peer=<repo peer>.
 * Adopted stacks (operator pick (i), D2 shipped): a REAL
 * panel — rows + Restore enabled; unreadable-adopted shows
 * rows with Backup now disabled + the estimate §1.4 note
 * verbatim.
 *
 * Owner-id derivation (pinned by tests, never guessed): the
 * backups-summary self row's `peer` is the serving peer's id
 * (summary.go: selfName = Aggregator.Self.PeerID, and
 * originPeerValue stamps that same PeerID as the origin tag
 * on destination backups). The mesh-stack proxy resolves
 * peers by that id too, so the same refs address dest lists.
 * When the owner is a REMOTE peer (peerUrl set), the summary
 * is fetched through the owner's proxy (stackPath-style
 * /peer/mesh/... is BFF-local for the summary… see below):
 * the summary endpoint is mesh-local to the BFF's peer, so
 * for a remote owner the self row is found by matching the
 * owner's peerUrl against summary rows instead.
 */

export interface StackBackupsProps {
  stackName: string;
  /** Owning peer URL (proxy key); undefined = this peer. */
  peerUrl?: string;
  /** StackDetail host label ("this peer" / hostname / URL). */
  host?: string;
  /** "adopted" for external stacks (row origin). */
  origin?: string;
  /** Fired after a restore settles (StackDetail refresh). */
  onChanged?: () => void;
}

/** One repo section: rows stored on `repoPeer` (summary ref;
 *  ""/undefined = the owner itself), fetched via `viaPeer`
 *  (the proxy key that reaches the repo from the BFF). */
export interface RepoSection {
  repoPeer: string;
  label: string;
  list: BackupList | null;
  error: string | null;
  loading: boolean;
}

type Phase = "idle" | "running" | "done" | "failed" | "cancelled";

interface JobRun {
  phase: Phase;
  job: BackupJob | null;
  error: string | null;
  requestedDestination: string;
}

const idleRun: JobRun = { phase: "idle", job: null, error: null, requestedDestination: "" };

/** §3.6 row size honesty: size 0/absent reads "unknown",
 *  never "0 B" (restic list carries no snapshot size). */
export function snapshotSizeLabel(s: Pick<BackupSnapshot, "size">): string {
  return s.size && s.size > 0 ? fmtBytes(s.size) : "unknown";
}

/** Short id for display: wire short_id when present, else
 *  the first 8 of the full id. */
export function snapshotShortId(s: Pick<BackupSnapshot, "id" | "short_id">): string {
  return s.short_id && s.short_id.length > 0 ? s.short_id : s.id.slice(0, 8);
}

/** "from <origin>" label shown only when a row's origin_peer
 *  is foreign to the repo serving it (§5). Origin refs are
 *  peer ids or sanitized URLs — labellable via shortPeerLabel. */
export function rowOriginLabel(s: BackupSnapshot, repoPeer: string, ownerId: string): string | null {
  const o = s.origin_peer?.trim() ?? "";
  if (!o) return null;
  if (o === repoPeer || o === ownerId) return null;
  return `from ${shortPeerLabel(o)}`;
}

/** §5 union filter: a dest section keeps only rows whose
 *  origin_peer == the owner id (this stack's backups, taken
 *  FROM the owner). Rows with no origin_peer on a foreign
 *  repo are not this stack's dest backups — excluded. */
export function filterDestRows(snaps: BackupSnapshot[], ownerId: string): BackupSnapshot[] {
  if (!ownerId) return [];
  return snaps.filter((s) => (s.origin_peer ?? "") === ownerId);
}

/** WP-7 controls (505): repo host label for delete copy.
 *  Owner section ("Stored on this host") reads as this host;
 *  foreign sections already read "Stored on <host>" — strip
 *  the prefix so copy reads "stored on <host>". */
export function deleteRepoHostLabel(secLabel: string): string {
  const t = secLabel.trim();
  if (t === "Stored on this host") return "this host";
  if (!t || t === "Stored on this host") return "this host";
  const m = t.replace(/^Stored on\s+/i, "");
  return m || "this host";
}

/** True when the snapshot carries a pre-restore safety tag. */
export function isSafetySnapshot(s: BackupSnapshot): boolean {
  return (s.tags ?? []).some((t) => t === "pre-restore" || t.includes("pre-restore"));
}

/** Delete consequence bullets (505 spec copy, verbatim forms). */
export function deleteConsequences(snap: BackupSnapshot, repoLabel: string, stack = ""): string[] {
  const host = deleteRepoHostLabel(repoLabel);
  const short = snapshotShortId(snap);
  const lines: string[] = [
    `Snapshot ${short} (${snapshotWhen(snap)})${stack ? ` of ${stack}` : ""} — stored on ${host}.`,
  ];
  if (isSafetySnapshot(snap)) {
    lines.push("This is a safety copy taken before a restore — deleting it removes that recovery point.");
  }
  return lines;
}

/** Destroy-proof snapshot time for row/confirm copy. */
export function snapshotWhen(s: BackupSnapshot): string {
  const d = new Date(s.time);
  return Number.isNaN(d.getTime()) ? s.time : d.toLocaleString();
}

/* WP-7 schedule S4 (spec §3.4/§4.5/§4.6): the settings form.
 * Client pre-checks mirror the server's validation table so the
 * operator sees the same field-named strings before a round-trip;
 * a server 400 on Save is rendered VERBATIM under its field. */
export interface BackupSettingsForm {
  keep: string;
  enabled: boolean;
  kind: "daily" | "interval";
  time: string;
  intervalHours: string;
  mode: "stack" | "services";
  services: string[];
  includeVolumes: boolean;
  stopDuringBackup: boolean;
  destination: string;
}

export function settingsFormFromResponse(s: BackupSettingsResponse): BackupSettingsForm {
  // Mode "services" is the backend's volumes-only scope; unknown
  // peer echoes read as the whole-stack default.
  const mode = s.scope?.mode === "services" ? "services" : "stack";
  const kind = s.schedule?.kind === "interval" ? "interval" : "daily";
  return {
    // retention_keep 0 = unset (host default) — the input stays
    // empty and the effective_keep echo is the placeholder.
    keep: s.retention_keep && s.retention_keep > 0 ? String(s.retention_keep) : "",
    enabled: !!s.schedule?.enabled,
    kind,
    time: s.schedule?.time ?? "",
    intervalHours: s.schedule?.interval_hours ? String(s.schedule.interval_hours) : "",
    mode,
    services: [...(s.scope?.services ?? [])],
    includeVolumes: mode === "services" ? true : s.scope?.include_volumes !== false,
    stopDuringBackup: !!s.scope?.stop_during_backup,
    destination: s.destination ?? "",
  };
}

export function settingsValidationErrors(f: BackupSettingsForm): Record<string, string> {
  const errs: Record<string, string> = {};
  if (f.keep.trim() !== "") {
    const n = Number(f.keep);
    if (!Number.isInteger(n) || n < 1 || n > 365) errs.keep = "retention_keep must be 0 (unset) or 1-365";
  }
  if (f.kind === "daily") {
    if (f.time.trim() !== "" && !/^([01]\d|2[0-3]):[0-5]\d$/.test(f.time.trim()))
      errs.time = "schedule.time must be strict HH:MM (00-23:00-59) for kind daily";
    else if (f.enabled && f.time.trim() === "")
      errs.time = "schedule.time is required for kind daily (strict HH:MM, 00-23:00-59)";
  }
  if (f.kind === "interval") {
    const n = Number(f.intervalHours);
    if (f.intervalHours.trim() === "" || !Number.isInteger(n) || n < 1 || n > 168)
      errs.interval = "schedule.interval_hours must be 1-168 for kind interval";
  }
  if (f.mode === "services" && f.services.length === 0)
    errs.services = "scope.services must name at least one service for mode services";
  return errs;
}

export function settingsRequestFromForm(f: BackupSettingsForm): BackupSettingsRequest {
  const keep = f.keep.trim() === "" ? 0 : Number(f.keep);
  return {
    retention_keep: Number.isInteger(keep) ? keep : 0,
    schedule: {
      enabled: f.enabled,
      kind: f.kind,
      time: f.kind === "daily" ? f.time.trim() : "",
      interval_hours: f.kind === "interval" ? Number(f.intervalHours) || 0 : 0,
    },
    scope: {
      mode: f.mode,
      services: f.mode === "services" ? [...f.services].sort() : [],
      // §3.2: certain-containers (volumes-only) forces volumes on.
      include_volumes: f.mode === "services" ? true : f.includeVolumes,
      stop_during_backup: f.stopDuringBackup,
    },
    destination: f.destination,
  };
}

/** Field key from a server 400 string (its own field naming). */
export function settingsErrorField(msg: string): string {
  const m = msg ?? "";
  if (m.includes("retention_keep")) return "keep";
  if (m.includes("schedule.time")) return "time";
  if (m.includes("schedule.interval_hours")) return "interval";
  if (m.includes("schedule.kind")) return "kind";
  if (m.includes("scope.services")) return "services";
  if (m.includes("scope.include_volumes")) return "includeVolumes";
  if (m.includes("scope.mode")) return "mode";
  if (m.includes("destination")) return "destination";
  return "form";
}

/** "Last automatic backup …" line (§4.3/§4.5 echoes). Success,
 *  error and pw-unset-skip all carry attempted_at; the error
 *  string is the server's, verbatim. */
export function lastRunLine(last: BackupLastRun | undefined | null): string | null {
  if (!last || !last.attempted_at) return null;
  const when = snapshotWhen({ time: last.attempted_at } as BackupSnapshot);
  if (last.error) return `Last automatic backup attempted ${when} — ${last.error}`;
  if (last.snapshot) {
    const ok = last.succeeded_at ? ` succeeded ${snapshotWhen({ time: last.succeeded_at } as BackupSnapshot)}` : "";
    return `Last automatic backup ${when}${ok} — snapshot ${last.snapshot.slice(0, 8)}…`;
  }
  return `Last automatic backup attempted ${when}`;
}

/** Scoped-snapshot chip ("db only", "db + cache") from the wire
 *  scope_services decode (§3.2 tags); whole-stack rows: null. */
export function scopeChipLabel(s: BackupSnapshot): string | null {
  const svcs = (s.scope_services ?? []).map((x) => x.trim()).filter(Boolean);
  if (svcs.length === 0) return null;
  return svcs.length === 1 ? `${svcs[0]} only` : `${svcs[0]} + ${svcs.length - 1} more`;
}

/* Compact destination chip — UI-1.6 DestChip language, sized
   for a panel row (≥40px on coarse pointers). */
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
        "inline-flex min-h-7 max-w-full items-center gap-1.5 rounded-full border px-2.5 py-1 text-xs leading-none transition-colors max-md:min-h-10 max-md:py-2 [@media(pointer:coarse)]:min-h-10",
        selected
          ? "border-primary bg-primary font-medium text-primary-foreground"
          : "border-border bg-background text-muted-foreground hover:bg-accent hover:text-foreground",
        disabled && "cursor-not-allowed border-dashed opacity-60 hover:bg-background hover:text-muted-foreground",
      )}
    >
      {disabled ? <Lock className="size-3 shrink-0 text-amber-600 dark:text-amber-400" aria-hidden /> : <Server className="size-3 shrink-0" aria-hidden />}
      <span className="min-w-0 truncate">{label}</span>
      {selected && <Check className="size-3 shrink-0" aria-hidden />}
    </button>
  );
}

function SectionShell({ title, testId, children }: { title: string; testId: string; children: React.ReactNode }) {
  return (
    <section data-testid={testId} className="rounded-md border">
      <h3 className="border-b bg-muted/30 px-3 py-2 text-xs font-semibold uppercase tracking-wide text-muted-foreground">{title}</h3>
      {children}
    </section>
  );
}

export function StackBackups({ stackName, peerUrl, host, origin, onChanged }: StackBackupsProps) {
  const adopted = origin === "adopted";
  const [summary, setSummary] = useState<BackupPeerSummary[]>([]);
  const [summaryError, setSummaryError] = useState<string | null>(null);
  const [ownerList, setOwnerList] = useState<BackupList | null>(null);
  const [ownerError, setOwnerError] = useState<string | null>(null);
  const [ownerLoading, setOwnerLoading] = useState(true);
  const [destLists, setDestLists] = useState<Record<string, { list: BackupList | null; error: string | null; loading: boolean }>>({});
  const [estimate, setEstimate] = useState<BackupEstimateResponse | null>(null);
  const [estimateError, setEstimateError] = useState<string | null>(null);
  // WP-7 schedule settings (S4): the saved echo is the form's
  // pristine baseline; the form itself is what Save writes. The
  // manual Backup-now scope/destination start from this echo and
  // may diverge for one run without saving (§3.4).
  const [settings, setSettings] = useState<BackupSettingsResponse | null>(null);
  const [settingsError, setSettingsError] = useState<string | null>(null);
  const [settingsForm, setSettingsForm] = useState<BackupSettingsForm | null>(null);
  const [settingsSaving, setSettingsSaving] = useState(false);
  const [settingsSavedLine, setSettingsSavedLine] = useState<string | null>(null);
  const [settingsServerErrors, setSettingsServerErrors] = useState<Record<string, string>>({});
  const settingsLoadedRef = useRef(false);

  const [destination, setDestination] = useState("");
  const [includeVolumes, setIncludeVolumes] = useState(true);
  const [backupRun, setBackupRun] = useState<JobRun>(idleRun);
  const [restoreRun, setRestoreRun] = useState<JobRun>(idleRun);
  const [restoreTarget, setRestoreTarget] = useState<{ snap: BackupSnapshot; repoPeer: string; repoLabel: string } | null>(null);
  // WP-7 skip-safety (501 backend): default UNCHECKED = the
  // pre-restore safety snapshot runs (today's behaviour).
  const [skipSafety, setSkipSafety] = useState(false);
  // WP-7 controls (505): per-snapshot export/delete.
  const [deleteTarget, setDeleteTarget] = useState<{ snap: BackupSnapshot; repoPeer: string; repoLabel: string } | null>(null);
  const [exportBusyId, setExportBusyId] = useState<string | null>(null);
  const [deleteBusyId, setDeleteBusyId] = useState<string | null>(null);
  const [controlError, setControlError] = useState<string | null>(null);
  const [controlDone, setControlDone] = useState<string | null>(null);
  const cancelledRef = useRef(false);
  const backupJobIdRef = useRef<string | null>(null);
  const restoreJobIdRef = useRef<string | null>(null);

  useEffect(() => () => { cancelledRef.current = true; }, []);

  // Owner id: the summary self row (peers[0]) names the
  // BFF peer; for a remote owner, match its peerUrl row.
  // Summary is fetched from the BFF peer either way — its
  // rows are the mesh refs the proxy understands.
  const ownerSummaryRow = useMemo(() => {
    if (summary.length === 0) return null;
    if (peerUrl) return summary.find((p) => p.peer === peerUrl) ?? null;
    return summary[0];
  }, [summary, peerUrl]);
  const ownerId = ownerSummaryRow?.peer ?? "";

  const destPeers = useMemo(() => summary.filter((p) => p.peer !== ownerId), [summary, ownerId]);

  const load = useCallback(async () => {
    const fetchSummary = typeof api.backupsSummary === "function" ? api.backupsSummary() : Promise.resolve({ peers: [] });
    const [sumRes, ownRes] = await Promise.allSettled([
      fetchSummary,
      api.stackBackups(stackName, peerUrl),
    ]);
    if (sumRes.status === "fulfilled") {
      setSummary(sumRes.value.peers ?? []);
      setSummaryError(null);
    } else {
      setSummaryError(sumRes.reason instanceof Error ? sumRes.reason.message : String(sumRes.reason));
    }
    if (ownRes.status === "fulfilled") {
      setOwnerList(ownRes.value);
      setOwnerError(null);
    } else {
      setOwnerError(ownRes.reason instanceof Error ? ownRes.reason.message : String(ownRes.reason));
    }
    setOwnerLoading(false);
    // Estimate (owner-local): password + adopted-readable +
    // checkout path/volume names for confirm copy. A failed
    // estimate degrades to its panel error only.
    try {
      const est = await api.backupEstimate(stackName, { include_volumes: true }, peerUrl);
      if (!cancelledRef.current) { setEstimate(est); setEstimateError(null); }
    } catch (err) {
      if (!cancelledRef.current) setEstimateError(err instanceof Error ? err.message : String(err));
    }
    // Settings echo (512 backend): first load seeds the form +
    // the manual picker; later loads only refresh the echo facts
    // (last_run, effective_keep) so an editing operator is never
    // clobbered by the SSE refetch. Missing client fn (older
    // mocks/peers) degrades to the honest inline error only.
    try {
      const fn = (api as { backupSettings?: unknown }).backupSettings;
      if (typeof fn !== "function") throw new Error("backup settings unavailable on this peer");
      const s = await (fn as (n: string, p?: string) => Promise<BackupSettingsResponse>)(stackName, peerUrl);
      if (!cancelledRef.current) {
        setSettings(s);
        setSettingsError(null);
        if (!settingsLoadedRef.current) {
          settingsLoadedRef.current = true;
          const form = settingsFormFromResponse(s);
          setSettingsForm(form);
          setDestination(form.destination ?? "");
          setIncludeVolumes(form.includeVolumes);
        }
      }
    } catch (err) {
      if (!cancelledRef.current) setSettingsError(err instanceof Error ? err.message : String(err));
    }
  }, [stackName, peerUrl]);

  // Initial load + per-dest lists once the summary lands.
  useEffect(() => { void load(); }, [load]);

  useEffect(() => {
    if (summary.length === 0) return;
    let cancelled = false;
    for (const p of destPeers) {
      if (!p.reachable || p.peer === ownerId) continue;
      setDestLists((cur) => (cur[p.peer] ? cur : { ...cur, [p.peer]: { list: null, error: null, loading: true } }));
      api.stackBackups(stackName, p.peer)
        .then((list) => { if (!cancelled) setDestLists((cur) => ({ ...cur, [p.peer]: { list, error: null, loading: false } })); })
        .catch((err) => { if (!cancelled) setDestLists((cur) => ({ ...cur, [p.peer]: { list: null, error: err instanceof Error ? err.message : String(err), loading: false } })); });
    }
    return () => { cancelled = true; };
  }, [summary, destPeers, ownerId, stackName]);

  // SSE `backup` topic refetch (BackupStatus precedent) —
  // jobs settling elsewhere refresh the union.
  useLiveTopic("backup", load, { safetyNetMs: false });

  const sections: RepoSection[] = useMemo(() => {
    const out: RepoSection[] = [{
      repoPeer: ownerId,
      label: "Stored on this host",
      list: ownerList,
      error: ownerError,
      loading: ownerLoading,
    }];
    for (const p of destPeers) {
      if (!p.reachable) continue;
      const d = destLists[p.peer];
      // Only show a dest section when it actually holds this
      // stack's snapshots (or is loading/erroring honestly).
      const rows = d?.list && ownerId ? filterDestRows(d.list.snapshots ?? [], ownerId) : [];
      const show = !!d?.loading || !!d?.error || rows.length > 0;
      if (!show) continue;
      out.push({
        repoPeer: p.peer,
        label: `Stored on ${destPeerLabel(p)}`,
        list: d?.list ? { ...d.list, snapshots: rows } : null,
        error: d?.error ?? null,
        loading: !!d?.loading,
      });
    }
    return out;
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [ownerId, ownerList, ownerError, ownerLoading, peerUrl, destPeers, destLists]);

  const totalRows = sections.reduce((n, s) => n + (s.list?.snapshots?.length ?? 0), 0);
  const loadingAny = ownerLoading || sections.some((s) => s.loading);

  // --- Backup-now gates (495/499 + E1 semantics) ---
  const ownerPwUnset = estimate !== null && estimate.password_set === false;
  const adoptedNote = estimate && Array.isArray(estimate.notes) ? adoptedEstimateNote(estimate) : null;
  const adoptedUnreadable = adopted && estimate !== null && estimate.files_bytes === 0;
  const destPeerRow = destination ? summary.find((p) => p.peer === destination) ?? null : null;
  const destPwBlocked = !!destination && !!destPeerRow && !destPeerRow.password_set;
  const destUnreachable = !!destination && !!destPeerRow && !destPeerRow.reachable;
  const backupBlocked =
    backupRun.phase === "running" ||
    estimate === null ||
    adoptedUnreadable ||
    destPwBlocked ||
    destUnreachable ||
    (destination === "" && ownerPwUnset) ||
    // Certain-containers picker with nothing ticked cannot run
    // (§3.2: a service scope needs ≥1 service with volumes).
    (settingsForm?.mode === "services" && settingsForm.services.length === 0);

  const ownerHostLabel = host && host !== "this peer" ? shortPeerLabel(host) : "this peer";

  // --- Settings form state (S4) ---
  const settingsPristine = useMemo(() => {
    if (!settings || !settingsForm) return true;
    return JSON.stringify(settingsRequestFromForm(settingsForm)) === JSON.stringify(settingsRequestFromForm(settingsFormFromResponse(settings)));
  }, [settings, settingsForm]);
  const settingsClientErrors = useMemo(() => (settingsForm ? settingsValidationErrors(settingsForm) : {}), [settingsForm]);
  const settingsFieldError = (key: string): string | null => settingsServerErrors[key] ?? settingsClientErrors[key] ?? null;
  const settingsInvalid = Object.keys(settingsClientErrors).length > 0;
  const scheduleDisabledHost = settings?.schedule_disabled === true;
  const settingsPwUnset = settings !== null && settings.password_set === false;
  const lastRunText = lastRunLine(settings?.last_run);
  // Per-service volume attribution for the picker: the estimate's
  // flat volume list cannot attribute (no service field on the
  // wire), so a service reads "no volumes" only when this stack's
  // estimate resolved NO volumes at all; otherwise the picker
  // names the stack's volumes under each service honestly via the
  // estimate note when the backend scoped it. The backend's own
  // note (verbatim) is shown per service when present.
  const serviceVolumeNote = (svc: string): string | null => {
    const notes = estimate && Array.isArray(estimate.notes) ? estimate.notes : [];
    const hit = notes.find((n) => n.includes(`service ${svc} has no data volumes`) || n.includes(`service(s) ${svc} have no data volumes`) || n.includes(`${svc} has no data volumes`));
    return hit ?? null;
  };
  const patchSettingsForm = (patch: Partial<BackupSettingsForm>) => {
    setSettingsForm((cur) => (cur ? { ...cur, ...patch } : cur));
    setSettingsSavedLine(null);
    setSettingsServerErrors({});
  };
  const doSaveSettings = async () => {
    if (!settingsForm || settingsPristine || settingsInvalid || settingsSaving) return;
    setSettingsSaving(true);
    setSettingsSavedLine(null);
    setSettingsServerErrors({});
    try {
      const fn = (api as { saveBackupSettings?: unknown }).saveBackupSettings;
      if (typeof fn !== "function") throw new Error("backup settings unavailable on this peer");
      const saved = await (fn as (n: string, r: BackupSettingsRequest, p?: string) => Promise<BackupSettingsResponse>)(stackName, settingsRequestFromForm(settingsForm), peerUrl);
      settingsLoadedRef.current = true;
      setSettings(saved);
      setSettingsForm(settingsFormFromResponse(saved));
      setSettingsError(null);
      setSettingsSavedLine("Backup settings saved on this host.");
    } catch (err) {
      const raw = err instanceof Error ? err.message : String(err);
      // The client throws "<path>: <status> <server error>"; the
      // field-named server string is what renders, verbatim.
      const verbatim = raw.replace(/^.*backup-settings: \d+\s*/, "");
      const field = settingsErrorField(verbatim);
      if (verbatim !== raw) setSettingsServerErrors({ [field]: verbatim });
      else setSettingsServerErrors({ form: raw });
    } finally {
      setSettingsSaving(false);
    }
  };

  const doBackupNow = async () => {
    if (backupBlocked) return;
    setBackupRun({ phase: "running", job: null, error: null, requestedDestination: destination });
    try {
      const job = await runBackupJobToSettled(
        stackName,
        peerUrl,
        {
          kind: "backup",
          // Certain containers forces volumes on (§3.2); the
          // manual toggle only applies to whole-stack runs.
          include_volumes: settingsForm?.mode === "services" ? true : includeVolumes,
          ...(settingsForm?.mode === "services" && settingsForm.services.length > 0 ? { services: [...settingsForm.services].sort() } : {}),
          ...(destination ? { destination } : {}),
        },
        (j) => { backupJobIdRef.current = j.id; setBackupRun((cur) => ({ ...cur, job: j })); },
        () => cancelledRef.current,
      );
      if (job.status === "done") {
        setBackupRun((cur) => ({ ...cur, phase: "done", job }));
      } else if (job.status === "cancelled") {
        setBackupRun((cur) => ({ ...cur, phase: "cancelled", job, error: job.error || "cancelled" }));
      } else {
        setBackupRun((cur) => ({ ...cur, phase: "failed", job, error: job.error || job.result?.detail || "backup failed" }));
      }
      void load();
    } catch (err) {
      setBackupRun((cur) => ({ ...cur, phase: "failed", error: err instanceof Error ? err.message : String(err) }));
    }
  };

  const cancelBackup = async () => {
    const id = backupJobIdRef.current;
    if (!id) return;
    try { await api.cancelBackupJob(stackName, id, peerUrl); } catch { /* poll settles it */ }
  };

  // --- Restore ---
  const checkoutPath = useMemo(() => {
    if (!adopted) return null;
    // §1.4 readable note names the label path verbatim:
    // "compose file read from <path> on this host".
    const note = adoptedNote ?? "";
    const m = note.match(/compose file read from (\S+) on this host/);
    if (m) return m[1];
    // Unreadable notes carry "its compose file <path> is …".
    const m2 = note.match(/its compose file (\S+) is/);
    return m2 ? m2[1] : null;
  }, [adopted, adoptedNote]);

  const volumeNames = useMemo(() => (Array.isArray(estimate?.volumes) ? estimate.volumes : []).map((v) => v.name || v.full).filter(Boolean), [estimate]);

  const SAFETY_LINE = "A safety copy of the current state is saved first — you can restore that instead.";
  const SKIP_WARNING = "No safety copy will be taken — the current state is overwritten without recovery.";
  const restoreConsequences = (t: { snap: BackupSnapshot; repoPeer: string; repoLabel: string }, skip = false): string[] => {
    const lines: string[] = [
      `Restore ${stackName} from snapshot ${snapshotShortId(t.snap)} (${snapshotWhen(t.snap)}).`,
      skip ? SKIP_WARNING : SAFETY_LINE,
    ];
    const foreign = t.repoPeer !== ownerId && !!t.repoPeer;
    if (foreign) {
      lines.push(skip ? `This snapshot is stored on ${t.repoLabel}; it is fetched to this host. No safety copy is taken.` : `This snapshot is stored on ${t.repoLabel}; it is fetched to this host and the safety copy is saved here first.`);
    }
    if (adopted) {
      lines.push(
        checkoutPath
          ? `The compose file at its checkout path (${checkoutPath}) is overwritten with the snapshot's copy${volumeNames.length > 0 ? `, and its data volumes (${volumeNames.join(", ")}) are replaced` : ""}.`
          : `The compose file at its external checkout path is overwritten with the snapshot's copy${volumeNames.length > 0 ? `, and its data volumes (${volumeNames.join(", ")}) are replaced` : ""}.`,
      );
      lines.push("if another tool manages this stack (e.g. Portainer), it may overwrite this restore");
    } else {
      lines.push("The stack's files and data volumes in this snapshot replace the current ones; volumes not in this snapshot stay as they are.");
    }
    return lines;
  };

  const doRestore = async () => {
    const t = restoreTarget;
    if (!t || restoreRun.phase === "running") return;
    setRestoreTarget(null);
    const foreign = t.repoPeer !== ownerId && !!t.repoPeer;
    setRestoreRun({ phase: "running", job: null, error: null, requestedDestination: t.repoPeer });
    try {
      const job = await runBackupJobToSettled(
        stackName,
        peerUrl,
        {
          kind: "restore",
          snapshot: t.snap.id,
          overwrite: true,
          include_volumes: true,
          ...(foreign ? { snapshot_peer: t.repoPeer } : {}),
          ...(skipSafety ? { skip_safety: true } : {}),
        },
        (j) => { restoreJobIdRef.current = j.id; setRestoreRun((cur) => ({ ...cur, job: j })); },
        () => cancelledRef.current,
      );
      if (job.status === "done") {
        setRestoreRun((cur) => ({ ...cur, phase: "done", job }));
      } else if (job.status === "cancelled") {
        setRestoreRun((cur) => ({ ...cur, phase: "cancelled", job, error: job.error || "cancelled" }));
      } else {
        setRestoreRun((cur) => ({ ...cur, phase: "failed", job, error: job.error || job.result?.detail || "restore failed" }));
      }
      void load();
      onChanged?.();
    } catch (err) {
      setRestoreRun((cur) => ({ ...cur, phase: "failed", error: err instanceof Error ? err.message : String(err) }));
    }
  };

  const cancelRestore = async () => {
    const id = restoreJobIdRef.current;
    if (!id) return;
    try { await api.cancelBackupJob(stackName, id, peerUrl); } catch { /* poll settles it */ }
  };

  // --- Export / Delete (505) ---
  const repoPeerFor = (sec: RepoSection): string | undefined => {
    const foreign = sec.repoPeer !== ownerId && !!sec.repoPeer;
    // Owner rows: local route via peerUrl (the owner's own
    // proxy key when remote). Foreign-repo rows: the repo peer
    // itself — the proxy addresses /peer/mesh/stacks/... ?peer=<repo>.
    return foreign ? sec.repoPeer : peerUrl;
  };

  const doExport = async (snap: BackupSnapshot, sec: RepoSection) => {
    if (exportBusyId) return;
    setControlError(null);
    setControlDone(null);
    setExportBusyId(snap.id);
    try {
      const peer = repoPeerFor(sec);
      const fn = (api as { exportStackBackup?: unknown }).exportStackBackup;
      if (typeof fn !== "function") throw new Error("export unavailable");
      const { blob, filename } = await (fn as (n: string, id: string, p?: string) => Promise<{ blob: Blob; filename: string }>)(stackName, snap.id, peer);
      const url = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = url;
      a.download = filename;
      document.body.appendChild(a);
      a.click();
      a.remove();
      URL.revokeObjectURL(url);
    } catch (err) {
      setControlError(err instanceof Error ? err.message : String(err));
    } finally {
      setExportBusyId(null);
    }
  };

  const doDelete = async () => {
    const t = deleteTarget;
    if (!t || deleteBusyId) return;
    setControlError(null);
    setControlDone(null);
    setDeleteBusyId(t.snap.id);
    const secLike: RepoSection = { repoPeer: t.repoPeer, label: t.repoLabel, list: null, error: null, loading: false };
    const peer = repoPeerFor(secLike);
    try {
      const res = await api.deleteStackBackup(stackName, t.snap.id, peer);
      setDeleteTarget(null);
      const host = deleteRepoHostLabel(t.repoLabel);
      const short = (res.snapshot ? res.snapshot.slice(0, 8) : snapshotShortId(t.snap));
      // Backend shape {snapshot, stack, detail:"deleted"} — show
      // short + host; never invent counts.
      setControlDone(`Deleted ${short} from ${host}`);
      void load();
    } catch (err) {
      setDeleteTarget(null);
      setControlError(err instanceof Error ? err.message : String(err));
    } finally {
      setDeleteBusyId(null);
    }
  };

  const restoreBusy = restoreRun.phase === "running";

  const renderRow = (snap: BackupSnapshot, sec: RepoSection) => {
    const tags = snap.tags ?? [];
    const preRestore = tags.some((t) => t === "pre-restore" || t.includes("pre-restore"));
    const fromLabel = rowOriginLabel(snap, sec.repoPeer, ownerId);
    return (
      <li
        key={`${sec.repoPeer}:${snap.id}`}
        data-testid={`backup-row-${snapshotShortId(snap)}`}
        className="flex min-h-10 flex-wrap items-center gap-x-3 gap-y-1 px-3 py-2 text-sm max-md:min-h-11"
      >
        <span className="font-mono text-xs" title={snap.id}>{snapshotShortId(snap)}</span>
        <span className="text-muted-foreground">{snapshotWhen(snap)}</span>
        {preRestore && (
          <Badge variant="secondary" data-testid={`backup-tag-prerestore-${snapshotShortId(snap)}`}>pre-restore</Badge>
        )}
        {tags.filter((t) => t !== "pre-restore" && !t.startsWith("stack=") && !t.startsWith("origin=") && !t.startsWith("scope=service:") && t !== "ferriage" && t !== "stack").length > 0 && (
          <span className="text-xs text-muted-foreground">{tags.filter((t) => t !== "pre-restore" && !t.startsWith("stack=") && !t.startsWith("origin=") && !t.startsWith("scope=service:") && t !== "ferriage" && t !== "stack").join(", ")}</span>
        )}
        {scopeChipLabel(snap) && (
          <Badge variant="secondary" data-testid={`backup-scope-${snapshotShortId(snap)}`}>{scopeChipLabel(snap)}</Badge>
        )}
        <span className="text-xs text-muted-foreground">{snapshotSizeLabel(snap)}</span>
        {fromLabel && <span data-testid={`backup-from-${snapshotShortId(snap)}`} className="text-xs text-muted-foreground">{fromLabel}</span>}
        <span className="ml-auto inline-flex items-center gap-1.5">
          <Button
            size="sm"
            variant="outline"
            disabled={backupRun.phase === "running" || restoreBusy || exportBusyId !== null}
            data-testid={`backup-export-${snapshotShortId(snap)}`}
            title={`Export snapshot ${snapshotShortId(snap)}`}
            aria-label={`Export snapshot ${snapshotShortId(snap)}`}
            onClick={() => void doExport(snap, sec)}
            className="min-h-10 px-2.5 [@media(pointer:coarse)]:min-h-10"
          >
            {exportBusyId === snap.id ? <Loader2 className="size-4 animate-spin" aria-hidden /> : <Download className="size-4" aria-hidden />}
            <span className="max-md:sr-only">Export</span>
          </Button>
          <Button
            size="sm"
            variant="outline"
            disabled={backupRun.phase === "running" || restoreBusy || deleteBusyId !== null}
            data-testid={`backup-delete-${snapshotShortId(snap)}`}
            title={`Delete snapshot ${snapshotShortId(snap)}`}
            aria-label={`Delete snapshot ${snapshotShortId(snap)}`}
            onClick={() => { setControlError(null); setControlDone(null); setDeleteTarget({ snap, repoPeer: sec.repoPeer, repoLabel: sec.label }); }}
            className="min-h-10 px-2.5 text-destructive hover:text-destructive [@media(pointer:coarse)]:min-h-10"
          >
            {deleteBusyId === snap.id ? <Loader2 className="size-4 animate-spin" aria-hidden /> : <Trash2 className="size-4" aria-hidden />}
            <span className="max-md:sr-only">Delete</span>
          </Button>
          <Button
            size="sm"
            variant="outline"
            disabled={backupRun.phase === "running" || restoreBusy}
            data-testid={`backup-restore-${snapshotShortId(snap)}`}
            onClick={() => setRestoreTarget({ snap, repoPeer: sec.repoPeer, repoLabel: sec.label })}
          >
            <RotateCcw className="size-4" /> Restore
          </Button>
        </span>
      </li>
    );
  };

  return (
    <div data-testid="stack-backups-panel" className="flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto p-4 max-md:p-2">
      <div className="flex items-center gap-2">
        <HardDrive className="size-4 shrink-0 text-muted-foreground" aria-hidden />
        <h2 className="min-w-0 flex-1 truncate text-sm font-semibold">Backups</h2>
        <span className="hidden text-xs text-muted-foreground sm:block">Snapshots stored for this stack — back up now, or restore one below.</span>
      </div>

      {/* Backup-now row */}
      <div data-testid="backup-now-row" className="rounded-md border p-3">
        <div className="flex flex-wrap items-center gap-x-2 gap-y-2" role="radiogroup" aria-label="Back up to">
          <span className="text-[11px] font-medium uppercase tracking-wide text-muted-foreground">Back up to:</span>
          <DestChip
            label="This host"
            title="This stack's own host — where it lives now (the default)"
            selected={destination === ""}
            disabled={backupRun.phase === "running"}
            onSelect={() => setDestination("")}
            testId="backuptab-dest-self"
          />
          {destPeers.filter((p) => p.peer !== ownerId).map((p) => {
            const st = destChipState(p);
            return (
              <DestChip
                key={p.peer}
                label={destPeerLabel(p)}
                title={st.title}
                selected={destination === p.peer}
                disabled={st.disabled || backupRun.phase === "running"}
                onSelect={() => setDestination(p.peer)}
                testId={`backuptab-dest-${p.peer}`}
              />
            );
          })}
          {summaryError && <span className="text-[11px] text-destructive" data-testid="backuptab-summary-error">{summaryError}</span>}
          {!summaryError && summary.length === 0 && <span className="text-[11px] text-muted-foreground" data-testid="backuptab-summary-loading">looking up mesh peers…</span>}
        </div>

        <div className="mt-2 flex flex-wrap items-center gap-x-3 gap-y-2">
          <label className="inline-flex min-h-10 cursor-pointer items-center gap-1.5 text-xs max-md:min-h-11 [@media(pointer:coarse)]:min-h-11" title="Back up the stack's Docker volumes along with its files.">
            <Checkbox checked={includeVolumes} disabled={backupRun.phase === "running"} onCheckedChange={(v) => setIncludeVolumes(v === true)} data-testid="backuptab-include-volumes" className="size-4" />
            <span>Include data volumes</span>
          </label>
          <Button
            size="sm"
            onClick={() => void doBackupNow()}
            disabled={backupBlocked}
            data-testid="backuptab-backup-now"
            className="ml-auto min-h-10 [@media(pointer:coarse)]:min-h-10"
            title={adoptedUnreadable ? (adoptedNote ?? "") : destination === "" && ownerPwUnset ? backupNoPasswordCopy(ownerHostLabel) : "Back up this stack now"}
          >
            {backupRun.phase === "running" ? <Loader2 className="size-4 animate-spin" /> : <HardDrive className="size-4" />}
            {backupRun.phase === "running" ? "Backing up…" : "Back up now"}
          </Button>
          {backupRun.phase === "running" && (
            <Button size="sm" variant="outline" onClick={() => void cancelBackup()} data-testid="backuptab-backup-cancel" className="min-h-10 [@media(pointer:coarse)]:min-h-10">
              <X className="size-4" /> Cancel
            </Button>
          )}
        </div>

        {destination === "" && ownerPwUnset && (
          <p data-testid="backuptab-nopassword" className="mt-2 flex items-start gap-2 rounded-md border border-amber-500/50 bg-amber-500/10 p-2 text-xs text-amber-900 dark:text-amber-200">
            <KeyRound className="mt-px size-3.5 shrink-0 text-amber-600 dark:text-amber-400" aria-hidden />
            <span>{backupNoPasswordCopy(ownerHostLabel)}</span>
          </p>
        )}
        {adoptedUnreadable && adoptedNote && (
          <p data-testid="backuptab-adopted-note" className="mt-2 flex items-start gap-2 rounded-md border border-amber-500/50 bg-amber-500/10 p-2 text-xs text-amber-900 dark:text-amber-200">
            <PackageOpen className="mt-px size-3.5 shrink-0 text-amber-600 dark:text-amber-400" aria-hidden />
            <span>{adoptedNote}</span>
          </p>
        )}
        {estimateError && (
          <p data-testid="backuptab-estimate-error" className="mt-2 text-xs text-destructive">{estimateError}</p>
        )}

        {backupRun.phase === "running" && (
          <p data-testid="backuptab-backup-running" className="mt-2 flex items-center gap-2 text-xs text-muted-foreground">
            <Loader2 className="size-3.5 animate-spin" aria-hidden />
            <span>Backing up{backupRun.job?.phase ? ` — ${backupRun.job.phase}` : "…"}</span>
          </p>
        )}
        {backupRun.phase === "done" && backupRun.job && (
          <p data-testid="backuptab-backup-done" className="mt-2 flex items-start gap-2 rounded-md border border-emerald-500/40 bg-emerald-500/10 p-2 text-xs text-emerald-900 dark:text-emerald-200">
            <Check className="mt-px size-3.5 shrink-0" aria-hidden />
            <span>{backupDoneLine(backupRun.job, destPeerRow ? destPeerLabel(destPeerRow) : undefined)}</span>
          </p>
        )}
        {(backupRun.phase === "failed" || backupRun.phase === "cancelled") && (
          <p data-testid="backuptab-backup-failed" className="mt-2 rounded-md border border-destructive/50 bg-destructive/5 p-2 text-xs text-destructive">{backupRun.error ?? "backup failed"}</p>
        )}
      </div>

      {/* Backup settings (S4): saved config on THIS host. The
          scope picker here doubles as the manual Backup-now
          picker (its state starts from the saved config; diverge
          freely for one run — Save is the only writer, §3.4). */}
      <SectionShell title="Backup settings (on this host)" testId="backup-settings-section">
        <div className="px-3 py-3">
          {settingsError && !settingsForm && (
            <p data-testid="backupsettings-error" className="rounded-md border border-destructive/50 bg-destructive/5 p-2 text-xs text-destructive">{settingsError}</p>
          )}
          {!settingsForm && !settingsError && (
            <p data-testid="backupsettings-loading" className="flex items-center gap-2 text-xs text-muted-foreground">
              <Loader2 className="size-3.5 animate-spin" aria-hidden /> Loading backup settings…
            </p>
          )}
          {settingsForm && (
            <div className="flex flex-col gap-4">
              {/* Keep last N */}
              <div>
                <label htmlFor="backupsettings-keep" className="text-xs font-medium">Keep last</label>
                <div className="mt-1 flex flex-wrap items-center gap-2">
                  <input
                    id="backupsettings-keep"
                    data-testid="backupsettings-keep"
                    type="number"
                    inputMode="numeric"
                    min={1}
                    max={365}
                    step={1}
                    value={settingsForm.keep}
                    placeholder={settings ? String(settings.effective_keep) : ""}
                    onChange={(e) => patchSettingsForm({ keep: e.target.value })}
                    className="h-10 w-24 rounded-md border bg-background px-2 text-sm [@media(pointer:coarse)]:min-h-10"
                  />
                  <span className="text-xs text-muted-foreground">backups (empty = host default)</span>
                </div>
                {settingsFieldError("keep") && (
                  <p data-testid="backupsettings-keep-error" className="mt-1 text-xs text-destructive">{settingsFieldError("keep")}</p>
                )}
              </div>

              {/* Automatic backups */}
              <div>
                <div className="flex flex-wrap items-center gap-2">
                  <span className="text-xs font-medium">Automatic backups</span>
                  <button
                    type="button"
                    role="switch"
                    aria-checked={settingsForm.enabled}
                    disabled={scheduleDisabledHost || settingsSaving}
                    data-testid="backupsettings-schedule-switch"
                    onClick={() => patchSettingsForm({ enabled: !settingsForm.enabled })}
                    className={cn(
                      "relative inline-flex h-6 w-11 shrink-0 items-center rounded-full transition-colors max-md:h-7 max-md:w-12 [@media(pointer:coarse)]:h-7 [@media(pointer:coarse)]:w-12",
                      settingsForm.enabled ? "bg-primary" : "bg-muted-foreground/30",
                      scheduleDisabledHost && "cursor-not-allowed opacity-50",
                    )}
                  >
                    <span className={cn("inline-block size-5 rounded-full bg-background shadow transition-transform", settingsForm.enabled ? "translate-x-5 max-md:translate-x-5.5" : "translate-x-0.5")} />
                  </button>
                  <span className="text-xs text-muted-foreground" data-testid="backupsettings-schedule-state">
                    {scheduleDisabledHost ? "off on this host" : settingsForm.enabled ? "on" : "off"}
                  </span>
                </div>
                {scheduleDisabledHost && (
                  <p data-testid="backupsettings-schedule-disabled" className="mt-1.5 flex items-start gap-2 rounded-md border border-amber-500/50 bg-amber-500/10 p-2 text-xs text-amber-900 dark:text-amber-200">
                    <ShieldAlert className="mt-px size-3.5 shrink-0 text-amber-600 dark:text-amber-400" aria-hidden />
                    <span>Automatic backups are turned off on this host (FERRIAGE_BACKUP_SCHEDULE_DISABLE=1) — saved schedules will not fire here.</span>
                  </p>
                )}
                {!scheduleDisabledHost && (
                  <div className="mt-2 flex flex-wrap items-center gap-x-2 gap-y-2" role="radiogroup" aria-label="Schedule">
                    <button
                      type="button"
                      role="radio"
                      aria-checked={settingsForm.kind === "daily"}
                      data-testid="backupsettings-kind-daily"
                      disabled={settingsSaving}
                      onClick={() => patchSettingsForm({ kind: "daily" })}
                      className={cn("inline-flex min-h-7 items-center rounded-full border px-2.5 py-1 text-xs leading-none max-md:min-h-10 [@media(pointer:coarse)]:min-h-10", settingsForm.kind === "daily" ? "border-primary bg-primary font-medium text-primary-foreground" : "border-border bg-background text-muted-foreground hover:bg-accent hover:text-foreground")}
                    >
                      Every day at
                    </button>
                    <input
                      aria-label="Daily backup time"
                      data-testid="backupsettings-time"
                      type="time"
                      value={settingsForm.time}
                      disabled={settingsForm.kind !== "daily" || settingsSaving}
                      onChange={(e) => patchSettingsForm({ time: e.target.value })}
                      className="h-10 rounded-md border bg-background px-2 text-sm disabled:opacity-50 [@media(pointer:coarse)]:min-h-10"
                    />
                    <button
                      type="button"
                      role="radio"
                      aria-checked={settingsForm.kind === "interval"}
                      data-testid="backupsettings-kind-interval"
                      disabled={settingsSaving}
                      onClick={() => patchSettingsForm({ kind: "interval" })}
                      className={cn("inline-flex min-h-7 items-center rounded-full border px-2.5 py-1 text-xs leading-none max-md:min-h-10 [@media(pointer:coarse)]:min-h-10", settingsForm.kind === "interval" ? "border-primary bg-primary font-medium text-primary-foreground" : "border-border bg-background text-muted-foreground hover:bg-accent hover:text-foreground")}
                    >
                      Every
                    </button>
                    <input
                      aria-label="Interval hours"
                      data-testid="backupsettings-interval-hours"
                      type="number"
                      inputMode="numeric"
                      min={1}
                      max={168}
                      step={1}
                      value={settingsForm.intervalHours}
                      disabled={settingsForm.kind !== "interval" || settingsSaving}
                      onChange={(e) => patchSettingsForm({ intervalHours: e.target.value })}
                      className="h-10 w-20 rounded-md border bg-background px-2 text-sm disabled:opacity-50 [@media(pointer:coarse)]:min-h-10"
                    />
                    <span className="text-xs text-muted-foreground">hours</span>
                  </div>
                )}
                {settingsFieldError("time") && (
                  <p data-testid="backupsettings-time-error" className="mt-1 text-xs text-destructive">{settingsFieldError("time")}</p>
                )}
                {settingsFieldError("interval") && (
                  <p data-testid="backupsettings-interval-error" className="mt-1 text-xs text-destructive">{settingsFieldError("interval")}</p>
                )}
                {lastRunText && (
                  <p data-testid="backupsettings-last-run" className="mt-2 text-xs text-muted-foreground">{lastRunText}</p>
                )}
              </div>

              {/* What to back up */}
              <div>
                <span className="text-xs font-medium">What to back up</span>
                <div className="mt-1 flex flex-col gap-1" role="radiogroup" aria-label="What to back up">
                  <label className="inline-flex min-h-10 cursor-pointer items-center gap-2 text-sm max-md:min-h-11 [@media(pointer:coarse)]:min-h-11">
                    <input
                      type="radio"
                      name="backupsettings-scope-mode"
                      data-testid="backupsettings-scope-stack"
                      checked={settingsForm.mode === "stack"}
                      disabled={settingsSaving}
                      onChange={() => patchSettingsForm({ mode: "stack" })}
                      className="size-4 shrink-0"
                    />
                    <span>Whole stack</span>
                  </label>
                  <label className="inline-flex min-h-10 cursor-pointer items-center gap-2 text-sm max-md:min-h-11 [@media(pointer:coarse)]:min-h-11">
                    <input
                      type="radio"
                      name="backupsettings-scope-mode"
                      data-testid="backupsettings-scope-services"
                      checked={settingsForm.mode === "services"}
                      disabled={settingsSaving || (settings?.services_known?.length ?? 0) === 0}
                      onChange={() => patchSettingsForm({ mode: "services", includeVolumes: true })}
                      className="size-4 shrink-0"
                    />
                    <span>Certain containers</span>
                  </label>
                </div>
                {settingsForm.mode === "services" && (
                  <div data-testid="backupsettings-services" className="mt-1 flex flex-col">
                    {(settings?.services_known ?? []).map((svc) => {
                      const note = serviceVolumeNote(svc);
                      const checked = settingsForm.services.includes(svc);
                      const volNames = volumeNames;
                      return (
                        <label key={svc} className={cn("inline-flex min-h-10 cursor-pointer items-start gap-2.5 py-1 text-sm max-md:min-h-11 [@media(pointer:coarse)]:min-h-11", note && "cursor-not-allowed opacity-60")} data-testid={`backupsettings-service-${svc}`}>
                          <Checkbox
                            checked={checked}
                            disabled={settingsSaving || !!note}
                            onCheckedChange={(v) => {
                              const next = v === true ? [...settingsForm.services, svc] : settingsForm.services.filter((s) => s !== svc);
                              patchSettingsForm({ services: next });
                            }}
                            data-testid={`backupsettings-service-check-${svc}`}
                            className="mt-0.5"
                          />
                          <span className="min-w-0">
                            <span className="font-medium leading-snug">{svc}</span>
                            {note ? (
                              <span className="block text-xs leading-snug text-muted-foreground">{note}</span>
                            ) : volNames.length > 0 ? (
                              <span className="block text-xs leading-snug text-muted-foreground">{volNames.join(", ")}</span>
                            ) : (
                              <span className="block text-xs leading-snug text-muted-foreground">no data volumes on this host</span>
                            )}
                          </span>
                        </label>
                      );
                    })}
                    {(settings?.services_known ?? []).length === 0 && (
                      <p className="text-xs text-muted-foreground">No containers known for this stack yet.</p>
                    )}
                  </div>
                )}
                {settingsFieldError("services") && (
                  <p data-testid="backupsettings-services-error" className="mt-1 text-xs text-destructive">{settingsFieldError("services")}</p>
                )}
                {settingsForm.mode === "services" && (
                  <p data-testid="backupsettings-scope-volumes-note" className="mt-1 text-xs text-muted-foreground">
                    Certain containers backs up only those containers' data volumes — include-volumes is forced on.
                  </p>
                )}
              </div>

              {/* Destination (scheduled runs use the saved value) */}
              <div>
                <span className="text-xs font-medium">Destination</span>
                <p className="mt-0.5 text-xs text-muted-foreground">Scheduled backups use this destination.</p>
                <div className="mt-1.5 flex flex-wrap items-center gap-2" role="radiogroup" aria-label="Scheduled destination">
                  <DestChip
                    label="This host"
                    title="This stack's own host (the default)"
                    selected={settingsForm.destination === ""}
                    disabled={settingsSaving}
                    onSelect={() => patchSettingsForm({ destination: "" })}
                    testId="backupsettings-dest-self"
                  />
                  {destPeers.filter((p) => p.peer !== ownerId).map((p) => {
                    const st = destChipState(p);
                    return (
                      <DestChip
                        key={p.peer}
                        label={destPeerLabel(p)}
                        title={st.title}
                        selected={settingsForm.destination === p.peer}
                        disabled={st.disabled || settingsSaving}
                        onSelect={() => patchSettingsForm({ destination: p.peer })}
                        testId={`backupsettings-dest-${p.peer}`}
                      />
                    );
                  })}
                </div>
                {settingsFieldError("destination") && (
                  <p data-testid="backupsettings-destination-error" className="mt-1 text-xs text-destructive">{settingsFieldError("destination")}</p>
                )}
              </div>

              {/* Stop during backup (adopted warning when on) */}
              <label className="inline-flex min-h-10 cursor-pointer items-start gap-2.5 text-sm max-md:min-h-11 [@media(pointer:coarse)]:min-h-11" data-testid="backupsettings-stop-label">
                <Checkbox checked={settingsForm.stopDuringBackup} disabled={settingsSaving} onCheckedChange={(v) => patchSettingsForm({ stopDuringBackup: v === true })} data-testid="backupsettings-stop" className="mt-0.5" />
                <span className="min-w-0">
                  <span className="font-medium leading-snug">Stop the stack during backup</span>
                  <span className="block text-xs leading-snug text-muted-foreground">Stops the whole stack before capture and starts it again afterwards.</span>
                </span>
              </label>
              {settingsForm.stopDuringBackup && adopted && (
                <p data-testid="backupsettings-adopted-stop-warning" className="flex items-start gap-2 rounded-md border border-amber-500/50 bg-amber-500/10 p-2 text-xs text-amber-900 dark:text-amber-200">
                  <ShieldAlert className="mt-px size-3.5 shrink-0 text-amber-600 dark:text-amber-400" aria-hidden />
                  <span>This is an external stack — if another tool manages it, scheduled backups will fail when its checkout can't be reached.</span>
                </p>
              )}

              {settingsPwUnset && (
                <p data-testid="backupsettings-nopassword" className="flex items-start gap-2 rounded-md border border-amber-500/50 bg-amber-500/10 p-2 text-xs text-amber-900 dark:text-amber-200">
                  <KeyRound className="mt-px size-3.5 shrink-0 text-amber-600 dark:text-amber-400" aria-hidden />
                  <span>{backupNoPasswordCopy(ownerHostLabel)} Automatic backups to this host are skipped until one is set.</span>
                </p>
              )}

              {settingsFieldError("form") && (
                <p data-testid="backupsettings-form-error" className="rounded-md border border-destructive/50 bg-destructive/5 p-2 text-xs text-destructive">{settingsFieldError("form")}</p>
              )}
              {settingsSavedLine && (
                <p data-testid="backupsettings-saved" className="flex items-center gap-2 rounded-md border border-emerald-500/40 bg-emerald-500/10 p-2 text-xs text-emerald-900 dark:text-emerald-200">
                  <Check className="size-3.5 shrink-0" aria-hidden />
                  <span>{settingsSavedLine}</span>
                </p>
              )}

              <div>
                <Button
                  size="sm"
                  onClick={() => void doSaveSettings()}
                  disabled={settingsPristine || settingsInvalid || settingsSaving}
                  data-testid="backupsettings-save"
                  className="min-h-10 [@media(pointer:coarse)]:min-h-10"
                >
                  {settingsSaving ? <Loader2 className="size-4 animate-spin" /> : null}
                  Save backup settings
                </Button>
              </div>
            </div>
          )}
        </div>
      </SectionShell>

      {/* Restore result */}
      {restoreRun.phase === "running" && (
        <p data-testid="backuptab-restore-running" className="flex items-center gap-2 rounded-md border p-2 text-xs text-muted-foreground">
          <Loader2 className="size-3.5 animate-spin" aria-hidden />
          <span>Restoring{restoreRun.job?.phase ? ` — ${restoreRun.job.phase}` : "…"}</span>
          {restoreRun.job && (
            <Button size="sm" variant="outline" onClick={() => void cancelRestore()} data-testid="backuptab-restore-cancel" className="ml-auto min-h-10">Cancel</Button>
          )}
        </p>
      )}
      {restoreRun.phase === "done" && restoreRun.job && (
        <p data-testid="backuptab-restore-done" className="flex items-start gap-2 rounded-md border border-emerald-500/40 bg-emerald-500/10 p-2 text-xs text-emerald-900 dark:text-emerald-200">
          <Check className="mt-px size-3.5 shrink-0" aria-hidden />
          <RestoreDoneLine job={restoreRun.job} />
        </p>
      )}
      {(restoreRun.phase === "failed" || restoreRun.phase === "cancelled") && (
        <p data-testid="backuptab-restore-failed" className="rounded-md border border-destructive/50 bg-destructive/5 p-2 text-xs text-destructive">
          {restoreRun.job?.phase && restoreRun.job.phase !== "done" ? `${restoreRun.job.phase}: ` : ""}{restoreRun.error ?? "restore failed"}
        </p>
      )}

      {controlDone && (
        <p data-testid="backuptab-control-done" className="flex items-start gap-2 rounded-md border border-emerald-500/40 bg-emerald-500/10 p-2 text-xs text-emerald-900 dark:text-emerald-200">
          <Check className="mt-px size-3.5 shrink-0" aria-hidden />
          <span>{controlDone}</span>
        </p>
      )}
      {controlError && (
        <p data-testid="backuptab-control-error" className="rounded-md border border-destructive/50 bg-destructive/5 p-2 text-xs text-destructive">{controlError}</p>
      )}

      {/* Repo sections */}
      {loadingAny && totalRows === 0 && (
        <p data-testid="backuptab-loading" className="flex items-center gap-2 text-xs text-muted-foreground">
          <Loader2 className="size-3.5 animate-spin" aria-hidden /> Loading backups…
        </p>
      )}
      {!loadingAny && totalRows === 0 && !ownerError && (
        <p data-testid="backuptab-empty" className="rounded-md border border-dashed p-3 text-sm text-muted-foreground">
          No backups yet — use “Back up now” above to take the first one.
        </p>
      )}
      {sections.map((sec) => {
        if (sec.loading && !sec.list) {
          return (
            <SectionShell key={sec.repoPeer || "owner"} title={sec.label} testId={`backuptab-section-${sec.repoPeer || "self"}`}>
              <p data-testid={`backuptab-section-loading-${sec.repoPeer || "self"}`} className="flex items-center gap-2 px-3 py-2 text-xs text-muted-foreground">
                <Loader2 className="size-3.5 animate-spin" aria-hidden /> Loading…
              </p>
            </SectionShell>
          );
        }
        if (sec.error) {
          return (
            <SectionShell key={sec.repoPeer || "owner"} title={sec.label} testId={`backuptab-section-${sec.repoPeer || "self"}`}>
              <p data-testid={`backuptab-section-error-${sec.repoPeer || "self"}`} className="px-3 py-2 text-xs text-destructive">{sec.error}</p>
            </SectionShell>
          );
        }
        const rows = sec.list?.snapshots ?? [];
        if (rows.length === 0) return null;
        return (
          <SectionShell key={sec.repoPeer || "owner"} title={sec.label} testId={`backuptab-section-${sec.repoPeer || "self"}`}>
            <ul className="divide-y">{rows.map((s) => renderRow(s, sec))}</ul>
          </SectionShell>
        );
      })}
      {ownerError && (
        <p data-testid="backuptab-owner-error" className="text-xs text-destructive">{ownerError}</p>
      )}

      {restoreTarget && (
        <ConfirmDestructive
          open={true}
          testId="backup-restore-confirm"
          title={`Restore ${stackName}?`}
          consequences={restoreConsequences(restoreTarget, skipSafety)}
          irreversible={skipSafety ? SKIP_WARNING : SAFETY_LINE}
          extra={(
            <div className="mt-3.5 rounded-md border p-3">
              <label className="flex min-h-10 cursor-pointer items-start gap-2.5 text-sm max-md:min-h-11 [@media(pointer:coarse)]:min-h-11" data-testid="backup-restore-skip-label">
                <Checkbox checked={skipSafety} onCheckedChange={(v) => setSkipSafety(v === true)} data-testid="backup-restore-skip-safety" className="mt-0.5" />
                <span className="min-w-0">
                  <span className="font-medium leading-snug">Skip safety backup</span>
                  <span className="block text-xs leading-snug text-muted-foreground">Restore without first saving a safety copy of the current state. Faster, but there is no snapshot to roll back to.</span>
                </span>
              </label>
              {skipSafety && (
                <p data-testid="backup-restore-skip-warning" className="mt-2 flex items-start gap-2 rounded-md border border-destructive/25 bg-destructive/5 px-3 py-2 text-sm font-medium text-destructive">
                  <ShieldAlert className="mt-0.5 size-4 shrink-0" aria-hidden />
                  <span>No safety copy will be taken — the current state is overwritten without recovery.</span>
                </p>
              )}
            </div>
          )}
          acknowledgeLabel={`I understand — restore ${stackName} from ${snapshotShortId(restoreTarget.snap)}.`}
          acknowledgeTestId="backup-restore-confirm-ack"
          confirmLabel="Restore"
          confirmTestId="backup-restore-confirm-btn"
          cancelTestId="backup-restore-confirm-cancel"
          onConfirm={() => void doRestore()}
          onCancel={() => { setRestoreTarget(null); setSkipSafety(false); }}
        />
      )}

      {deleteTarget && (
        <ConfirmDestructive
          open={true}
          testId="backup-delete-confirm"
          title={`Delete snapshot ${snapshotShortId(deleteTarget.snap)} of ${stackName}?`}
          consequences={deleteConsequences(deleteTarget.snap, deleteTarget.repoLabel, stackName)}
          irreversible={`This snapshot is permanently deleted from ${deleteRepoHostLabel(deleteTarget.repoLabel)}'s backup history. It cannot be restored afterwards.`}
          acknowledgeLabel={`I understand — delete snapshot ${snapshotShortId(deleteTarget.snap)}.`}
          acknowledgeTestId="backup-delete-confirm-ack"
          confirmLabel="Delete"
          confirmTestId="backup-delete-confirm-btn"
          cancelTestId="backup-delete-confirm-cancel"
          onConfirm={() => void doDelete()}
          onCancel={() => setDeleteTarget(null)}
        />
      )}
    </div>
  );
}

function RestoreDoneLine({ job }: { job: BackupJob }) {
  const res = job.result;
  const safety = res?.safety_snapshot || job.safety_snapshot;
  const snap = res?.snapshot ? `Snapshot ${res.snapshot.slice(0, 8)}… restored` : "Restored";
  const healthy = res?.healthy === undefined ? "" : res.healthy ? " — healthy" : " — restored, not healthy";
  // Backend-verbatim when the operator skipped the safety
  // snapshot (501): detail carries "safety backup skipped by
  // operator choice" — surface it exactly, never invent copy.
  const detail = res?.detail ?? "";
  const skippedNote = detail.includes("safety backup skipped by operator choice") ? " safety backup skipped by operator choice." : "";
  const safetyLine = safety ? ` Safety copy ${safety.slice(0, 8)}… saved first.` : "";
  return <span>{snap}{healthy}.{skippedNote || safetyLine ? ` ${skippedNote.trim() || safetyLine.trim()}` : ""}</span>;
}


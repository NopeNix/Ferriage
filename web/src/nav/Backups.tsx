import { useCallback, useMemo, useRef, useState } from "react";
import { AlertTriangle, Check, Download, HardDrive, Loader2, RotateCcw, Search, Trash2 } from "lucide-react";
import { api } from "../api/client";
import type { BackupMeshListResponse, BackupPeerSummary, BackupSnapshot, BackupSummaryResponse } from "../api/types";
import { useLiveTopic } from "../hooks/useLiveTopic";
import { fmtBytes } from "./statsfmt";
import { cn } from "../lib/utils";
import { Badge } from "../components/ui/badge";
import { Button } from "../components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "../components/ui/card";
import { Input } from "../components/ui/input";
import { TableCell, TableRow } from "../components/ui/table";
import { DataTable } from "../components/DataTable";
import { shortPeerLabel } from "../components/MigrateDialog";
import { ConfirmDestructive } from "../components/ConfirmDestructive";
import { deleteConsequences, deleteRepoHostLabel, isSafetySnapshot, rowOriginLabel, snapshotShortId, snapshotWhen } from "../components/StackBackups";
import { runBackupJobToSettled } from "../components/backupJob";

/**
 * WP-7 stack-backup Dash2 (dashboard spec 3.5): the global
 * Backups page as the operator's center of overview — storage
 * header (sum repo_bytes, honest unknown split), activity
 * graphs from the mesh list, then ONE searchable per-stack
 * list with row actions (restore/delete/export on existing
 * endpoints). Supersedes the 503 per-peer table and the 505
 * prune-only page (both built, neither signed off); where
 * WP-7-stack-backup-destination-spec.md section 5 said
 * "Global Backups page: unchanged in v1", the dashboard spec
 * (sections 3.5/7) wins. Prune (505) retained secondary.
 */
export type BackupRow = BackupPeerSummary & { isSelf: boolean };

export const NODE_SCOPE_TITLE = "whole-node backup — manage from a stack";
export const WHOLE_NODE_LABEL = "Whole node";
const SAFETY_LINE = "A safety copy of the current state is saved first — you can restore that instead.";

export interface DashRow {
  key: string;
  snap: BackupSnapshot;
  stack: string;
  repoPeer: string;
  repoIsSelf: boolean;
  repoLabel: string;
  ownerPeer: string;
  snapshotPeer?: string;
}

function peerName(row: BackupRow): string {
  const host = row.hostname?.trim();
  if (row.isSelf && !host) return "this peer";
  return shortPeerLabel(host || row.peer);
}

function slug(s: string): string {
  return s.replace(/[^A-Za-z0-9._-]+/g, "-") || "peer";
}

export function pruneTitle(row: BackupRow): string | null {
  if (!row.reachable) return "offline";
  if (!row.password_set) return `no backup password on ${peerName(row)}`;
  return null;
}

export function pruneTestId(row: BackupRow): string {
  return `backup-prune-${slug(row.hostname?.trim() || row.peer)}`;
}

export function pruneConsequences(row: BackupRow): string[] {
  const label = peerName(row);
  return [
    `Retention applies ${label}'s keep-last setting to all snapshots stored there — including snapshots that arrived from other hosts.`,
    `${row.snapshots} snapshots are stored on ${label} now; those beyond the keep-last limit are permanently deleted.`,
  ];
}

export interface StorageTotals { total: number; known: number; unknown: number; peers: number; }

/** Storage honesty (3.1): repo_bytes ABSENT = unknown, never zero. */
export function storageTotals(peers: BackupRow[]): StorageTotals {
  let total = 0;
  let known = 0;
  for (const p of peers) {
    if (p.reachable && typeof p.repo_bytes === "number") { total += p.repo_bytes; known += 1; }
  }
  return { total, known, unknown: peers.length - known, peers: peers.length };
}

export function storageCopy(t: StorageTotals): string {
  if (t.peers === 0) return "no peers to report storage yet";
  if (t.known === 0) return `stored bytes unknown on all ${t.peers} peer${t.peers === 1 ? "" : "s"}`;
  if (t.unknown === 0) return `stored on ${t.known} of ${t.peers} peers — all known`;
  return `stored on ${t.known} of ${t.peers} peers — ${t.unknown} unknown`;
}

export function sizeLabel(n?: number): string {
  return typeof n === "number" && n > 0 ? fmtBytes(n) : "unknown";
}

export function stackOf(s: BackupSnapshot): string {
  if (s.stack) return s.stack;
  for (const t of s.tags ?? []) {
    if (t.startsWith("stack=")) return t.slice("stack=".length);
  }
  return "";
}

export function stackLabel(r: DashRow): string {
  return r.stack || WHOLE_NODE_LABEL;
}

/** Restore owner (3.5.4 DECIDED): origin_peer when present,
 *  else the repo peer; snapshot_peer only when repo != owner. */
export function resolveRestoreOwner(originPeer: string | undefined, repoPeer: string): { ownerPeer: string; snapshotPeer?: string } {
  const ownerPeer = originPeer?.trim() ? originPeer : repoPeer;
  return ownerPeer !== repoPeer ? { ownerPeer, snapshotPeer: repoPeer } : { ownerPeer };
}

export function flattenMeshList(list: BackupMeshListResponse, selfPeer: string): DashRow[] {
  const out: DashRow[] = [];
  for (const sec of list.peers ?? []) {
    if (!sec.reachable) continue;
    const repoIsSelf = sec.peer === selfPeer;
    const host = sec.hostname?.trim();
    const repoLabel = repoIsSelf ? "this peer" : shortPeerLabel(host || sec.peer);
    for (const snap of sec.snapshots ?? []) {
      const { ownerPeer, snapshotPeer } = resolveRestoreOwner(snap.origin_peer, sec.peer);
      out.push({ key: `${sec.peer}:${snap.id}`, snap, stack: stackOf(snap), repoPeer: sec.peer, repoIsSelf, repoLabel, ownerPeer, snapshotPeer });
    }
  }
  out.sort((a, b) => {
    const byStack = stackLabel(a).localeCompare(stackLabel(b));
    if (byStack !== 0) return byStack;
    return new Date(b.snap.time).getTime() - new Date(a.snap.time).getTime();
  });
  return out;
}

export function rowSearchText(r: DashRow): string {
  const origin = r.snap.origin_peer ?? "";
  return [
    stackLabel(r), r.stack, r.repoLabel, r.repoPeer,
    origin ? shortPeerLabel(origin) : "", origin,
    snapshotShortId(r.snap), r.snap.id, snapshotWhen(r.snap),
  ].join(" ").toLowerCase();
}

export interface DayBucket { key: string; label: string; count: number; }

export function perDayBuckets(times: string[]): DayBucket[] {
  const map = new Map<string, DayBucket>();
  for (const ts of times) {
    const d = new Date(ts);
    if (Number.isNaN(d.getTime())) continue;
    const key = `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
    const cur = map.get(key);
    if (cur) cur.count += 1;
    else map.set(key, { key, label: d.toLocaleDateString(undefined, { weekday: "short", month: "short", day: "numeric" }), count: 1 });
  }
  return [...map.values()].sort((a, b) => a.key.localeCompare(b.key));
}

export interface StackCount { stack: string; count: number; }

export function byStackCounts(rows: DashRow[]): StackCount[] {
  const map = new Map<string, number>();
  for (const r of rows) map.set(stackLabel(r), (map.get(stackLabel(r)) ?? 0) + 1);
  return [...map.entries()].map(([stack, count]) => ({ stack, count })).sort((a, b) => b.count - a.count || a.stack.localeCompare(b.stack));
}

type ActionStatus = { kind: "running"; rowKey: string } | { kind: "done"; text: string } | { kind: "error"; text: string } | null;

export function Backups() {
  const [summary, setSummary] = useState<BackupRow[] | null>(null);
  const [meshList, setMeshList] = useState<BackupMeshListResponse | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [query, setQuery] = useState("");
  const [pruneTarget, setPruneTarget] = useState<BackupRow | null>(null);
  const [pruneBusyPeer, setPruneBusyPeer] = useState<string | null>(null);
  const [pruneError, setPruneError] = useState<string | null>(null);
  const [pruneDone, setPruneDone] = useState<string | null>(null);
  const [restoreTarget, setRestoreTarget] = useState<DashRow | null>(null);
  const [deleteTarget, setDeleteTarget] = useState<DashRow | null>(null);
  const [exportBusyKey, setExportBusyKey] = useState<string | null>(null);
  const [deleteBusyKey, setDeleteBusyKey] = useState<string | null>(null);
  const [status, setStatus] = useState<ActionStatus>(null);
  const cancelledRef = useRef(false);
  const selfPeer = summary?.[0]?.peer ?? meshList?.peers?.[0]?.peer ?? "";

  const load = useCallback(async () => {
    const [sumRes, listRes] = await Promise.allSettled([api.backupsSummary(), api.backupsMeshList()]);
    let ok = false;
    if (sumRes.status === "fulfilled") {
      const res = sumRes.value as BackupSummaryResponse;
      setSummary((res.peers ?? []).map((p, i) => ({ ...p, isSelf: i === 0 })));
      ok = true;
    }
    if (listRes.status === "fulfilled") { setMeshList(listRes.value); ok = true; }
    if (!ok) {
      const reason = sumRes.status === "rejected" ? sumRes.reason : listRes.status === "rejected" ? listRes.reason : null;
      setError(reason instanceof Error ? reason.message : String(reason ?? "load failed"));
    } else setError(null);
  }, []);

  useLiveTopic("backup", load);

  const peers: BackupRow[] = useMemo(() => {
    if (summary) return summary;
    if (!meshList) return [];
    return (meshList.peers ?? []).map((p, i) => ({
      peer: p.peer, hostname: p.hostname, reachable: p.reachable, password_set: p.password_set,
      initialized: p.reachable && p.password_set, snapshots: p.snapshots?.length ?? 0, isSelf: i === 0,
    }));
  }, [summary, meshList]);

  const totals = useMemo(() => storageTotals(peers), [peers]);
  const allRows = useMemo(() => (meshList && selfPeer ? flattenMeshList(meshList, selfPeer) : []), [meshList, selfPeer]);
  const dayBuckets = useMemo(() => perDayBuckets(allRows.map((r) => r.snap.time)), [allRows]);
  const stackCounts = useMemo(() => byStackCounts(allRows), [allRows]);
  const filteredRows = useMemo(() => {
    const q = query.trim().toLowerCase();
    return q ? allRows.filter((r) => rowSearchText(r).includes(q)) : allRows;
  }, [allRows, query]);
  const offlinePeers = useMemo(() => (meshList?.peers ?? []).filter((p) => !p.reachable), [meshList]);
  const pwUnsetPeers = useMemo(() => peers.filter((p) => p.reachable && !p.password_set), [peers]);
  const refetch = useCallback(() => void load(), [load]);

  const doPrune = async () => {
    const t = pruneTarget;
    if (!t || pruneBusyPeer) return;
    setPruneError(null); setPruneDone(null); setPruneBusyPeer(t.peer);
    try {
      const res = t.isSelf ? await api.forgetBackups() : await api.prunePeerBackups(t.peer);
      setPruneTarget(null);
      const n = typeof res.pruned === "number" ? res.pruned : null;
      setPruneDone(n !== null ? `Pruned ${n} from ${peerName(t)}` : `Pruned on ${peerName(t)}`);
      refetch();
    } catch (err) {
      setPruneTarget(null);
      setPruneError(err instanceof Error ? err.message : String(err));
    } finally { setPruneBusyPeer(null); }
  };

  const repoSectionLabel = (r: DashRow): string => (r.repoIsSelf ? "Stored on this host" : `Stored on ${r.repoLabel}`);

  const restoreConsequences = (r: DashRow): string[] => {
    const lines: string[] = [
      `Restore ${r.stack} from snapshot ${snapshotShortId(r.snap)} (${snapshotWhen(r.snap)}).`,
      SAFETY_LINE,
    ];
    if (r.snapshotPeer) lines.push(`This snapshot is stored on ${r.repoLabel}; it is fetched to this host and the safety copy is saved here first.`);
    lines.push("The stack's files and data volumes in this snapshot replace the current ones; volumes not in this snapshot stay as they are.");
    return lines;
  };

  const doRestore = async () => {
    const t = restoreTarget;
    if (!t || status?.kind === "running") return;
    setRestoreTarget(null);
    setStatus({ kind: "running", rowKey: t.key });
    const peerArg = t.ownerPeer === selfPeer ? undefined : t.ownerPeer;
    try {
      const job = await runBackupJobToSettled(
        t.stack,
        peerArg,
        { kind: "restore", snapshot: t.snap.id, overwrite: true, include_volumes: true, ...(t.snapshotPeer ? { snapshot_peer: t.snapshotPeer } : {}) },
        () => undefined,
        () => cancelledRef.current,
      );
      if (job.status === "done") {
        const res = job.result;
        const safety = res?.safety_snapshot || job.safety_snapshot;
        const snap = res?.snapshot ? `Snapshot ${res.snapshot.slice(0, 8)} restored` : "Restored";
        const healthy = res?.healthy === undefined ? "" : res.healthy ? " — healthy" : " — restored, not healthy";
        setStatus({ kind: "done", text: `${snap} (${t.stack})${healthy}.${safety ? ` Safety copy ${safety.slice(0, 8)} saved first.` : ""}` });
      } else if (job.status === "cancelled") {
        setStatus({ kind: "error", text: job.error || "cancelled" });
      } else {
        setStatus({ kind: "error", text: job.error || job.result?.detail || "restore failed" });
      }
    } catch (err) {
      setStatus({ kind: "error", text: err instanceof Error ? err.message : String(err) });
    } finally { refetch(); }
  };

  const doDelete = async () => {
    const t = deleteTarget;
    if (!t || deleteBusyKey) return;
    setStatus(null); setDeleteBusyKey(t.key);
    const peerArg = t.repoIsSelf ? undefined : t.repoPeer;
    try {
      const res = await api.deleteStackBackup(t.stack, t.snap.id, peerArg);
      setDeleteTarget(null);
      const short = res.snapshot ? res.snapshot.slice(0, 8) : snapshotShortId(t.snap);
      setStatus({ kind: "done", text: `Deleted ${short} from ${deleteRepoHostLabel(repoSectionLabel(t))}` });
    } catch (err) {
      setDeleteTarget(null);
      setStatus({ kind: "error", text: err instanceof Error ? err.message : String(err) });
    } finally { setDeleteBusyKey(null); refetch(); }
  };

  const doExport = async (r: DashRow) => {
    if (exportBusyKey) return;
    setStatus(null); setExportBusyKey(r.key);
    const peerArg = r.repoIsSelf ? undefined : r.repoPeer;
    try {
      const { blob, filename } = await api.exportStackBackup(r.stack, r.snap.id, peerArg);
      const url = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = url; a.download = filename;
      document.body.appendChild(a); a.click(); a.remove();
      URL.revokeObjectURL(url);
      setStatus({ kind: "done", text: `Exported ${snapshotShortId(r.snap)} — ${filename} (${fmtBytes(blob.size)})` });
    } catch (err) {
      setStatus({ kind: "error", text: err instanceof Error ? err.message : String(err) });
    } finally { setExportBusyKey(null); }
  };

  const restoreRunning = status?.kind === "running";


  const actionButtons = (r: DashRow) => {
    const nodeScope = !r.stack;
    const short = snapshotShortId(r.snap);
    const cls = "min-h-10 px-2.5 [@media(pointer:coarse)]:min-h-10";
    const dis = nodeScope || restoreRunning || exportBusyKey !== null || deleteBusyKey !== null;
    return (
      <span className="inline-flex flex-wrap items-center gap-1.5">
        <Button size="sm" variant="outline" disabled={dis}
          title={nodeScope ? NODE_SCOPE_TITLE : `Restore snapshot ${short}`}
          aria-label={`Restore snapshot ${short}`} data-testid={`backupdash-restore-${short}`}
          onClick={() => { setStatus(null); setRestoreTarget(r); }} className={cls}>
          {restoreRunning && status.rowKey === r.key ? <Loader2 className="size-4 animate-spin" aria-hidden /> : <RotateCcw className="size-4" aria-hidden />}
          <span className="max-md:sr-only">Restore</span>
        </Button>
        <Button size="sm" variant="outline" disabled={dis}
          title={nodeScope ? NODE_SCOPE_TITLE : `Export snapshot ${short}`}
          aria-label={`Export snapshot ${short}`} data-testid={`backupdash-export-${short}`}
          onClick={() => void doExport(r)} className={cls}>
          {exportBusyKey === r.key ? <Loader2 className="size-4 animate-spin" aria-hidden /> : <Download className="size-4" aria-hidden />}
          <span className="max-md:sr-only">Export</span>
        </Button>
        <Button size="sm" variant="outline" disabled={dis}
          title={nodeScope ? NODE_SCOPE_TITLE : `Delete snapshot ${short}`}
          aria-label={`Delete snapshot ${short}`} data-testid={`backupdash-delete-${short}`}
          onClick={() => { setStatus(null); setDeleteTarget(r); }} className={cn(cls, "text-destructive hover:text-destructive")}>
          {deleteBusyKey === r.key ? <Loader2 className="size-4 animate-spin" aria-hidden /> : <Trash2 className="size-4" aria-hidden />}
          <span className="max-md:sr-only">Delete</span>
        </Button>
      </span>
    );
  };

  if (summary === null && meshList === null && error === null) {
    return (
      <div data-testid="backups" className="flex items-center gap-2 text-sm text-muted-foreground">
        <Loader2 className="size-4 animate-spin" /> Loading backup status…
      </div>
    );
  }
  if (summary === null && meshList === null) {
    return (
      <div data-testid="backups-error" className="flex items-start gap-3 rounded-lg border border-destructive/50 p-4">
        <AlertTriangle className="mt-0.5 size-5 text-destructive" />
        <div>
          <p className="font-medium">Could not load backup status</p>
          <p className="text-sm text-muted-foreground">{error}</p>
          <Button className="mt-3" onClick={() => void load()}>Retry</Button>
        </div>
      </div>
    );
  }

  const maxBytes = Math.max(0, ...peers.map((p) => p.repo_bytes ?? 0));
  const bars = [...peers].sort((a, b) => {
    const ka = a.reachable && typeof a.repo_bytes === "number";
    const kb = b.reachable && typeof b.repo_bytes === "number";
    if (ka && kb) return (b.repo_bytes ?? 0) - (a.repo_bytes ?? 0);
    if (ka) return -1;
    if (kb) return 1;
    return 0;
  });
  const dayMax = Math.max(0, ...dayBuckets.map((b) => b.count));

  return (
    <div data-testid="backups" className="flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto pb-3 max-md:px-3">
      <Card className="shrink-0 max-md:rounded-none max-md:border-x-0 max-md:shadow-none">
        <CardContent className="grid gap-4 pt-4 md:grid-cols-[minmax(240px,340px)_1fr] md:gap-6">
          <div className="min-w-0">
            <p className="text-[11px] font-medium uppercase tracking-wide text-muted-foreground">Backup storage</p>
            <p data-testid="backups-storage-total" className="mt-1 text-3xl font-semibold tabular-nums">{totals.known > 0 ? fmtBytes(totals.total) : "unknown"}</p>
            <p data-testid="backups-storage-copy" className="mt-1 text-sm text-muted-foreground">{storageCopy(totals)}</p>
            <p className="mt-2 text-xs text-muted-foreground">{allRows.length} snapshot{allRows.length === 1 ? "" : "s"} listed across {totals.peers} peer{totals.peers === 1 ? "" : "s"} · totals can lag a just-finished backup by up to 30s</p>
          </div>
          <div className="min-w-0">
            <ul className="flex flex-col gap-1.5" data-testid="backups-storage-bars">
              {bars.map((p) => {
                const label = peerName(p);
                const known = p.reachable && typeof p.repo_bytes === "number";
                const pct = known && maxBytes > 0 ? Math.max(1, ((p.repo_bytes ?? 0) / maxBytes) * 100) : 0;
                return (
                  <li key={p.peer} className="flex items-center gap-2 text-xs" data-testid={known ? `backupdash-bar-${slug(label)}` : `backupdash-bar-unknown-${slug(label)}`}>
                    <span className="w-36 shrink-0 truncate font-medium" title={label}>{label}{p.isSelf && <span className="ml-1.5 text-muted-foreground">(this peer)</span>}</span>
                    <span className="relative h-3 min-w-0 flex-1 rounded-sm bg-muted/60" aria-hidden>
                      {known ? <span className="absolute inset-y-0 left-0 rounded-sm bg-primary" style={{ width: `${pct}%` }} /> : <span className="absolute inset-0 rounded-sm border border-dashed border-muted-foreground/40" />}
                    </span>
                    <span className="w-20 shrink-0 text-right tabular-nums text-muted-foreground">{known ? fmtBytes(p.repo_bytes ?? 0) : "unknown"}</span>
                  </li>
                );
              })}
            </ul>
            <div className="mt-3 flex flex-wrap items-center gap-x-2 gap-y-1.5 border-t pt-3" data-testid="backups-retention">
              <span className="text-[11px] font-medium uppercase tracking-wide text-muted-foreground">Retention</span>
              {peers.map((p) => {
                const blocked = pruneTitle(p);
                const label = peerName(p);
                return (
                  <span key={p.peer} className="inline-flex items-center gap-1.5">
                    <span className="text-xs text-muted-foreground">{label}</span>
                    <Button size="sm" variant="outline" disabled={blocked !== null || pruneBusyPeer !== null}
                      title={blocked ?? `Prune backups on ${label}`} data-testid={pruneTestId(p)}
                      onClick={() => { setPruneError(null); setPruneDone(null); setPruneTarget(p); }}
                      className="min-h-8 px-2.5 text-xs max-md:min-h-10 [@media(pointer:coarse)]:min-h-10">
                      {pruneBusyPeer === p.peer ? <Loader2 className="size-3.5 animate-spin" aria-hidden /> : null}Prune
                    </Button>
                  </span>
                );
              })}
            </div>
          </div>
        </CardContent>
      </Card>

      {pruneDone && (
        <p data-testid="backup-prune-done" className="flex items-start gap-2 rounded-md border border-emerald-500/40 bg-emerald-500/10 p-2 text-xs text-emerald-900 dark:text-emerald-200">
          <Check className="mt-px size-3.5 shrink-0" aria-hidden /><span>{pruneDone}</span>
        </p>
      )}
      {pruneError && <p data-testid="backup-prune-error" className="rounded-md border border-destructive/50 bg-destructive/5 p-2 text-xs text-destructive">{pruneError}</p>}

      <div className="grid shrink-0 gap-3 lg:grid-cols-2">
        <Card className="max-md:rounded-none max-md:border-x-0 max-md:shadow-none">
          <CardHeader className="pb-1">
            <CardTitle className="text-sm">Snapshots per day</CardTitle>
            <p className="text-xs text-muted-foreground">Bucketed by calendar day in your locale.</p>
          </CardHeader>
          <CardContent>
            {dayBuckets.length === 0 ? (
              <p data-testid="backups-perday-empty" className="rounded-md border border-dashed p-4 text-sm text-muted-foreground">No backups yet — snapshots per day will appear here.</p>
            ) : (
              <div data-testid="backups-perday" className="flex h-28 items-end gap-1 overflow-x-auto pb-1" role="img" aria-label={`Snapshots per day: ${dayBuckets.map((b) => `${b.label} ${b.count}`).join(", ")}`}>
                {dayBuckets.map((b) => (
                  <div key={b.key} data-testid={`backupdash-day-${b.key}`} title={`${b.label}: ${b.count}`} className="flex h-full min-w-8 flex-1 flex-col items-center justify-end gap-1">
                    <span className="text-[10px] tabular-nums text-muted-foreground">{b.count}</span>
                    <span className="w-full max-w-10 rounded-t-sm bg-primary" style={{ height: `${dayMax > 0 ? Math.max(4, (b.count / dayMax) * 72) : 4}px` }} />
                    <span className="max-w-full truncate text-[10px] text-muted-foreground">{b.label.replace(/^[A-Za-z]{3} /, "")}</span>
                  </div>
                ))}
              </div>
            )}
          </CardContent>
        </Card>

        <Card className="max-md:rounded-none max-md:border-x-0 max-md:shadow-none">
          <CardHeader className="pb-1">
            <CardTitle className="text-sm">Backups by stack</CardTitle>
            <p className="text-xs text-muted-foreground">Snapshot counts per stack, all peers.</p>
          </CardHeader>
          <CardContent>
            {stackCounts.length === 0 ? (
              <p data-testid="backups-bystack-empty" className="rounded-md border border-dashed p-4 text-sm text-muted-foreground">No backups yet — counts per stack will appear here.</p>
            ) : (
              <ul data-testid="backups-bystack" className="flex flex-col gap-1.5">
                {stackCounts.map((s) => {
                  const max = stackCounts[0]?.count ?? 1;
                  return (
                    <li key={s.stack} data-testid={`backupdash-stackcount-${slug(s.stack)}`} className="flex items-center gap-2 text-xs">
                      <span className="w-36 shrink-0 truncate font-medium" title={s.stack}>{s.stack}</span>
                      <span className="relative h-3 min-w-0 flex-1 rounded-sm bg-muted/60" aria-hidden>
                        <span className="absolute inset-y-0 left-0 rounded-sm bg-primary" style={{ width: `${Math.max(2, (s.count / max) * 100)}%` }} />
                      </span>
                      <span className="w-8 shrink-0 text-right tabular-nums text-muted-foreground">{s.count}</span>
                    </li>
                  );
                })}
              </ul>
            )}
          </CardContent>
        </Card>
      </div>

      {(offlinePeers.length > 0 || pwUnsetPeers.length > 0) && (
        <div data-testid="backups-coverage-notes" className="flex shrink-0 flex-col gap-1">
          {offlinePeers.map((p) => (
            <p key={p.peer} data-testid={`backupdash-offline-${slug(p.hostname?.trim() || p.peer)}`} className="flex items-start gap-2 text-xs text-muted-foreground">
              <AlertTriangle className="mt-px size-3.5 shrink-0" aria-hidden />
              <span>{shortPeerLabel(p.hostname?.trim() || p.peer)} offline — its backups cannot be listed{p.error ? <span className="block"> {p.error}</span> : null}</span>
            </p>
          ))}
          {pwUnsetPeers.length > 0 && (
            <p data-testid="backupdash-pwunset-note" className="text-xs text-muted-foreground">
              Backups off (no backup password) on {pwUnsetPeers.map((p) => peerName(p)).join(", ")} — stored bytes unknown there.
            </p>
          )}
        </div>
      )}

      {status?.kind === "done" && (
        <p data-testid="backupdash-action-done" className="flex shrink-0 items-start gap-2 rounded-md border border-emerald-500/40 bg-emerald-500/10 p-2 text-xs text-emerald-900 dark:text-emerald-200">
          <Check className="mt-px size-3.5 shrink-0" aria-hidden /><span>{status.text}</span>
        </p>
      )}
      {status?.kind === "error" && <p data-testid="backupdash-action-error" className="shrink-0 rounded-md border border-destructive/50 bg-destructive/5 p-2 text-xs text-destructive">{status.text}</p>}
      {status?.kind === "running" && (
        <p data-testid="backupdash-action-running" className="flex shrink-0 items-center gap-2 text-xs text-muted-foreground">
          <Loader2 className="size-3.5 animate-spin" aria-hidden /> Restoring…
        </p>
      )}


      <Card className="flex min-h-[320px] shrink-0 flex-1 flex-col max-md:rounded-none max-md:border-x-0 max-md:shadow-none lg:min-h-0">
        <CardHeader className="shrink-0 pb-2">
          <div className="flex flex-wrap items-center gap-3">
            <CardTitle className="flex items-center gap-2">
              <HardDrive className="size-4 text-muted-foreground" aria-hidden />
              Backups by stack
            </CardTitle>
            <span data-testid="backupdash-count" className="text-xs text-muted-foreground">{filteredRows.length} of {allRows.length} backups</span>
            <div className="relative ml-auto w-full sm:w-72">
              <Search className="pointer-events-none absolute left-2.5 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" aria-hidden />
              <Input value={query} onChange={(e) => setQuery(e.target.value)} placeholder="Search stack, host, origin, id, date…" aria-label="Search backups" data-testid="backupdash-search" className="h-10 pl-9" />
            </div>
          </div>
          <p className="text-xs text-muted-foreground">Every snapshot stored on any peer, grouped by stack. Restore, export or delete right from here — restore always saves a safety copy first.</p>
        </CardHeader>
        <CardContent className="flex min-h-0 flex-1 flex-col max-md:px-0">
          <DataTable<DashRow>
            testId="backups-rows"
            hidePagerBelowMd
            rows={filteredRows}
            rowKey={(r) => r.key}
            emptyLabel={query.trim() ? `No backups match “${query.trim()}”.` : "No backups yet — snapshots will appear here."}
            columns={[
              { id: "stack", header: "Stack", text: (r) => stackLabel(r), className: "w-[13%]" },
              { id: "when", header: "When", text: (r) => snapshotWhen(r.snap), className: "w-[15%]" },
              { id: "stored", header: "Stored on", text: (r) => `${r.repoLabel} ${r.snap.origin_peer ?? ""}`, className: "w-[15%]" },
              { id: "added", header: "Added", text: (r) => sizeLabel(r.snap.data_added_bytes), className: "w-[9%]", hideBelowMd: true },
              { id: "processed", header: "Processed", text: (r) => sizeLabel(r.snap.total_bytes_processed), className: "w-[10%]", hideBelowMd: true },
              { id: "safety", header: "Safety", text: (r) => (isSafetySnapshot(r.snap) ? "pre-restore" : "—"), className: "w-[8%]", hideBelowMd: true },
              { id: "actions", header: "Actions", text: (r) => `${snapshotShortId(r.snap)} ${r.snap.id}`, className: "w-[30%]", sortable: false, noFilter: true },
            ]}
            renderRow={(row) => {
              const idx = filteredRows.indexOf(row);
              const firstOfStack = idx === 0 || stackLabel(filteredRows[idx - 1]) !== stackLabel(row);
              const fromLabel = rowOriginLabel(row.snap, row.repoPeer, row.repoPeer);
              return (
                <TableRow key={row.key} data-testid={`backupdash-row-${snapshotShortId(row.snap)}`} className={cn(firstOfStack && idx > 0 && "border-t-2 border-t-border")}>
                  <TableCell>
                    <span className="block truncate font-medium" title={stackLabel(row)}>{stackLabel(row)}</span>
                    <span className="block font-mono text-[11px] text-muted-foreground" title={row.snap.id}>{snapshotShortId(row.snap)}</span>
                  </TableCell>
                  <TableCell><span className="whitespace-nowrap">{snapshotWhen(row.snap)}</span></TableCell>
                  <TableCell>
                    <span className="block truncate" title={row.repoPeer}>{row.repoLabel}</span>
                    {fromLabel && <span data-testid={`backupdash-from-${snapshotShortId(row.snap)}`} className="block text-[11px] text-muted-foreground">{fromLabel}</span>}
                  </TableCell>
                  <TableCell className="hidden md:table-cell"><span className="tabular-nums">{sizeLabel(row.snap.data_added_bytes)}</span></TableCell>
                  <TableCell className="hidden md:table-cell"><span className="tabular-nums">{sizeLabel(row.snap.total_bytes_processed)}</span></TableCell>
                  <TableCell className="hidden md:table-cell">
                    {isSafetySnapshot(row.snap) ? <Badge variant="secondary" data-testid={`backupdash-safety-${snapshotShortId(row.snap)}`}>pre-restore</Badge> : <span className="text-muted-foreground">—</span>}
                  </TableCell>
                  <TableCell>{actionButtons(row)}</TableCell>
                </TableRow>
              );
            }}
          />
        </CardContent>
      </Card>

      {restoreTarget && (
        <ConfirmDestructive open={true} testId="backupdash-restore-confirm"
          title={`Restore ${restoreTarget.stack}?`}
          consequences={restoreConsequences(restoreTarget)}
          irreversible={SAFETY_LINE}
          acknowledgeLabel={`I understand — restore ${restoreTarget.stack} from ${snapshotShortId(restoreTarget.snap)}.`}
          acknowledgeTestId="backupdash-restore-confirm-ack" confirmLabel="Restore"
          confirmTestId="backupdash-restore-confirm-btn" cancelTestId="backupdash-restore-confirm-cancel"
          onConfirm={() => void doRestore()} onCancel={() => setRestoreTarget(null)} />
      )}
      {deleteTarget && (
        <ConfirmDestructive open={true} testId="backupdash-delete-confirm"
          title={`Delete snapshot ${snapshotShortId(deleteTarget.snap)} of ${deleteTarget.stack}?`}
          consequences={deleteConsequences(deleteTarget.snap, repoSectionLabel(deleteTarget), deleteTarget.stack)}
          irreversible={`This snapshot is permanently deleted from ${deleteRepoHostLabel(repoSectionLabel(deleteTarget))}'s backup history. It cannot be restored afterwards.`}
          acknowledgeLabel={`I understand — delete snapshot ${snapshotShortId(deleteTarget.snap)}.`}
          acknowledgeTestId="backupdash-delete-confirm-ack" confirmLabel="Delete"
          confirmTestId="backupdash-delete-confirm-btn" cancelTestId="backupdash-delete-confirm-cancel"
          onConfirm={() => void doDelete()} onCancel={() => setDeleteTarget(null)} />
      )}
      {pruneTarget && (
        <ConfirmDestructive open={true} testId="backup-prune-confirm"
          title={`Prune backups on ${peerName(pruneTarget)}?`}
          consequences={pruneConsequences(pruneTarget)}
          irreversible={`Pruned snapshots on ${peerName(pruneTarget)} cannot be restored afterwards.`}
          acknowledgeLabel={`I understand — prune backups on ${peerName(pruneTarget)}.`}
          acknowledgeTestId="backup-prune-confirm-ack" confirmLabel="Prune"
          confirmTestId="backup-prune-confirm-btn" cancelTestId="backup-prune-confirm-cancel"
          onConfirm={() => void doPrune()} onCancel={() => setPruneTarget(null)} />
      )}
    </div>
  );
}


import { Fragment, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { AlertTriangle, Check, Download, HardDrive, Loader2, RotateCcw, Scissors, Search, ShieldAlert, Trash2 } from "lucide-react";
import { api } from "../api/client";
import type { BackupDefaults, BackupDefaultsRequest, BackupEstimateResponse, BackupMeshListResponse, BackupPeerSummary, BackupSnapshot, BackupSummaryResponse, RepoBytesPoint } from "../api/types";
import { useLiveTopic } from "../hooks/useLiveTopic";
import { useMedia } from "../hooks/useMedia";
import { fmtBytes } from "./statsfmt";
import { cn } from "../lib/utils";
import { Badge } from "../components/ui/badge";
import { Button } from "../components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "../components/ui/card";
import { Checkbox } from "../components/ui/checkbox";
import { Input } from "../components/ui/input";
import { TableCell, TableRow } from "../components/ui/table";
import { DataTable } from "../components/DataTable";
import { shortPeerLabel } from "../components/MigrateDialog";
import { ConfirmDestructive } from "../components/ConfirmDestructive";
import { checkoutPathFromNotes, deleteConsequences, deleteRepoHostLabel, isSafetySnapshot, RestorePartsPicker, restoreDefaultItems, restorePartAvailability, restorePartsTokens, restoreTickedCount, rowOriginLabel, snapshotShortId, snapshotWhen } from "../components/StackBackups";
import { runBackupJobToSettled } from "../components/backupJob";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "../components/ui/tabs";
import { CartesianGrid, Line, LineChart, ReferenceArea, ReferenceLine, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts";
import { clickSelection, isAllVisible } from "./selection";
import { destChipState, destPeerLabel } from "../components/BackupDialog";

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

export const NODE_SCOPE_TITLE = "Whole-node backup — managed from a stack";
export const WHOLE_NODE_LABEL = "Whole node";
const SAFETY_LINE = "Safety backup: a copy of the current state is saved automatically before restoring — you can restore that instead if anything goes wrong.";
const SKIP_WARNING = "No safety backup will be taken — the current state is overwritten and cannot be brought back.";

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
    `This host keeps only the newest backups (its keep-last setting) — applied to every backup stored here, including backups that arrived from other hosts.`,
    `${row.snapshots} backups are stored on ${label} now; those beyond the newest-N limit are permanently deleted.`,
  ];
}

export function forgetTestId(row: BackupRow): string {
  return `backup-forgetall-${slug(row.hostname?.trim() || row.peer)}`;
}

export function forgetConsequences(row: BackupRow): string[] {
  const label = peerName(row);
  return [
    `Deletes all ${row.snapshots} backups stored on ${label} — every stack, including backups that arrived from other hosts.`,
    `Stored size on ${label}: ${row.reachable && typeof row.repo_bytes === "number" ? fmtBytes(row.repo_bytes) : "unknown"}.`,
    `Backups stored on other hosts are not affected.`,
  ];
}

export interface DefaultsForm { keep: string; dest: string; inc: "unset" | "yes" | "no"; }

export function defaultsFormFrom(d: BackupDefaults): DefaultsForm {
  return {
    keep: d.retention_keep > 0 ? String(d.retention_keep) : "",
    dest: d.destination ?? "",
    inc: d.include_volumes === undefined ? "unset" : d.include_volumes ? "yes" : "no",
  };
}

export function defaultsRequestFrom(f: DefaultsForm): BackupDefaultsRequest {
  const raw = f.keep.trim();
  const n = raw === "" ? 0 : Number(raw);
  const req: BackupDefaultsRequest = {
    retention_keep: Number.isFinite(n) ? n : 0,
    destination: f.dest,
  };
  if (f.inc === "yes") req.include_volumes = true;
  else if (f.inc === "no") req.include_volumes = false;
  return req;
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

export function dayKeyLocal(d: Date): string {
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
}

export function perDayBuckets(times: string[]): DayBucket[] {
  const map = new Map<string, DayBucket>();
  for (const ts of times) {
    const d = new Date(ts);
    if (Number.isNaN(d.getTime())) continue;
    const key = dayKeyLocal(d);
    const cur = map.get(key);
    if (cur) cur.count += 1;
    else map.set(key, { key, label: d.toLocaleDateString(undefined, { weekday: "short", month: "short", day: "numeric" }), count: 1 });
  }
  return [...map.values()].sort((a, b) => a.key.localeCompare(b.key));
}

// 529b: peers HOST_COLORS palette (CombinedHostsGraph.tsx:103-106) so the
// forecast lines carry the same colours as the Peers graphs.
export const FORECAST_COLORS = ["#6366f1", "#0ea5e9", "#10b981", "#f59e0b", "#ec4899", "#8b5cf6", "#14b8a6", "#f97316", "#84cc16", "#e11d48", "#06b6d4", "#78716c"];

/** 529b (operator: "use same graphs as performance and peers"): peers
 *  HostTooltip furniture for the forecast chart — compact popover,
 *  dot + name: value rows, name-first. Title adds the axis offset
 *  (now / -60d / +90d) to the calendar date. Rows for hidden
 *  (legend-toggled-off) series are filtered by the parent via
 *  `hiddenKeys` since recharts still emits their payload. */
export function ForecastTooltip({ active, payload, label, hiddenKeys }: {
  active?: boolean;
  payload?: Array<{ dataKey?: string | number; name?: string; value?: number | string; color?: string; stroke?: string }>;
  label?: string | number;
  hiddenKeys?: ReadonlySet<string>;
}) {
  if (!active || !payload || payload.length === 0) return null;
  const rows = payload
    .filter((e) => !hiddenKeys || !hiddenKeys.has(String(e.dataKey ?? "")))
    .filter((e) => e.value !== undefined && e.value !== null && e.value !== "")
    .map((e) => ({
      name: String(e.name ?? ""),
      value: fmtBytes(Number(e.value ?? 0)),
      color: e.stroke ?? e.color ?? "var(--muted-foreground)",
    }));
  if (rows.length === 0) return null;
  const off = Number(label ?? 0);
  const d = new Date();
  d.setDate(d.getDate() + off);
  const offTxt = off === 0 ? "now" : off < 0 ? `${off}d` : `+${off}d`;
  return (
    <div data-testid="backup-forecast-tooltip" className="rounded-md border bg-popover px-2.5 py-2 text-xs shadow">
      <p className="mb-1 font-medium">{d.toLocaleDateString(undefined, { month: "short", day: "numeric", year: "numeric" })} <span className="font-normal text-muted-foreground">({offTxt})</span></p>
      {rows.map((r, i) => (
        <p key={i} className="flex items-center gap-1.5 whitespace-nowrap">
          <span aria-hidden="true" className="size-2 shrink-0 rounded-full" style={{ background: r.color }} />
          <span>{r.name}: {r.value}</span>
        </p>
      ))}
    </div>
  );
}

export interface ForecastHost {
  peer: string; label: string; isSelf: boolean;
  repoBytes: number | null;
  snapshotsTotal: number;
  knownCount: number;
  knownTotalBytes: number;
  firstDay: string | null;
  lastDay: string | null;
  spanDays: number;
  ratePerDay: number | null;
  hasLine: boolean;
  noLineReason: string | null;
}

export function forecastAt(repoBytes: number, ratePerDay: number, days: number): number {
  return repoBytes + ratePerDay * days;
}

function forecastNoLineReason(row: BackupRow, f: Omit<ForecastHost, "hasLine" | "noLineReason">): string {
  if (!row.reachable) return "offline — no data right now";
  if (!row.password_set) return "backups off (no backup password) — stored size unknown";
  if (f.repoBytes === null) return "stored size unknown";
  if (f.snapshotsTotal === 0) return "no backups yet";
  if (f.knownCount === 0) return `0 of ${f.snapshotsTotal} backups say how much new data they added yet`;
  if (f.knownCount < 5) return `only ${f.knownCount} of ${f.snapshotsTotal} backups say how much new data they added — at least 5 needed`;
  if (f.knownTotalBytes === 0) return "the backups' added sizes add up to 0 — nothing to project from";
  if (f.repoBytes === 0) return "stored size is 0 — nothing to project from";
  return "stored size unknown";
}

export function forecastForHost(row: BackupRow, snaps: BackupSnapshot[]): ForecastHost {
  const repoBytes = row.reachable && typeof row.repo_bytes === "number" && Number.isFinite(row.repo_bytes) ? row.repo_bytes : null;
  let knownCount = 0;
  let knownTotalBytes = 0;
  let firstDay: string | null = null;
  let lastDay: string | null = null;
  for (const snap of snaps ?? []) {
    const v = snap.data_added_bytes;
    if (typeof v !== "number" || !Number.isFinite(v) || v < 0) continue;
    const d = new Date(snap.time);
    if (Number.isNaN(d.getTime())) continue;
    const key = dayKeyLocal(d);
    knownCount += 1;
    knownTotalBytes += v;
    if (firstDay === null || key < firstDay) firstDay = key;
    if (lastDay === null || key > lastDay) lastDay = key;
  }
  const spanDays = firstDay && lastDay ? spanDaysInclusive(firstDay, lastDay) : 0;
  const ratePerDay = spanDays > 0 ? knownTotalBytes / spanDays : null;
  const hasLine = repoBytes !== null && repoBytes > 0 && snaps.length > 0 && knownCount >= 5 && knownTotalBytes > 0 && ratePerDay !== null;
  const base = { peer: row.peer, label: peerName(row), isSelf: row.isSelf, repoBytes, snapshotsTotal: snaps.length, knownCount, knownTotalBytes, firstDay, lastDay, spanDays, ratePerDay };
  return { ...base, hasLine, noLineReason: hasLine ? null : forecastNoLineReason(row, base) };
}

export function forecastHosts(peers: BackupRow[], list: BackupMeshListResponse | null): ForecastHost[] {
  const byPeer = new Map<string, BackupSnapshot[]>();
  if (list) {
    for (const sec of list.peers ?? []) {
      if (!sec.reachable) continue;
      byPeer.set(sec.peer, sec.snapshots ?? []);
    }
  }
  return peers.map((p) => forecastForHost(p, byPeer.get(p.peer) ?? []));
}

export function forecastBasis(f: ForecastHost): string {
  if (!f.hasLine) return f.noLineReason ?? "";
  const thin = f.spanDays < 3 ? " · short history — treat with care" : "";
  return `average new data per day over ${f.spanDays} days (${f.firstDay} to ${f.lastDay}) · ${f.knownCount} of ${f.snapshotsTotal} backups record their added size${thin}`;
}

export function parseDayKey(key: string): number | null {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(key);
  if (!m) return null;
  const t = new Date(Number(m[1]), Number(m[2]) - 1, Number(m[3])).getTime();
  return Number.isNaN(t) ? null : t;
}

export function spanDaysInclusive(first: string, last: string): number {
  const a = parseDayKey(first); const b = parseDayKey(last);
  if (a === null || b === null) return 0;
  return Math.round((b - a) / 86400000) + 1;
}

export function daysBetweenKeys(a: string, b: string): number | null {
  const ta = parseDayKey(a); const tb = parseDayKey(b);
  if (ta === null || tb === null) return null;
  return Math.round((tb - ta) / 86400000);
}

export interface ForecastLane {
  lane: string;
  snapshotsTotal: number;
  knownCount: number;
  knownTotalBytes: number;
  spanDays: number;
  ratePerDay: number | null;
  modelled: boolean;
  reason: string | null;
}

export function laneReason(knownCount: number, snapshotsTotal: number): string | null {
  if (knownCount >= 5) return null;
  if (knownCount === 0) return "no added sizes recorded yet";
  return `only ${knownCount} of ${snapshotsTotal} backups record their added size — at least 5 needed`;
}

export function forecastLanesForHost(snaps: BackupSnapshot[]): ForecastLane[] {
  const byLane = new Map<string, { snapshotsTotal: number; knownCount: number; knownTotalBytes: number; firstDay: string | null; lastDay: string | null }>();
  for (const snap of snaps ?? []) {
    const lane = (typeof snap.stack === "string" && snap.stack) ? snap.stack : (stackOf(snap) || "node");
    let acc = byLane.get(lane);
    if (!acc) { acc = { snapshotsTotal: 0, knownCount: 0, knownTotalBytes: 0, firstDay: null, lastDay: null }; byLane.set(lane, acc); }
    acc.snapshotsTotal += 1;
    const v = snap.data_added_bytes;
    if (typeof v !== "number" || !Number.isFinite(v) || v < 0) continue;
    const d = new Date(snap.time);
    if (Number.isNaN(d.getTime())) continue;
    const key = dayKeyLocal(d);
    acc.knownCount += 1;
    acc.knownTotalBytes += v;
    if (acc.firstDay === null || key < acc.firstDay) acc.firstDay = key;
    if (acc.lastDay === null || key > acc.lastDay) acc.lastDay = key;
  }
  return [...byLane.entries()].map(([lane, acc]) => {
    const spanDays = acc.firstDay && acc.lastDay ? spanDaysInclusive(acc.firstDay, acc.lastDay) : 0;
    const modelled = acc.knownCount >= 5;
    return {
      lane, snapshotsTotal: acc.snapshotsTotal, knownCount: acc.knownCount, knownTotalBytes: acc.knownTotalBytes,
      spanDays, ratePerDay: spanDays > 0 ? acc.knownTotalBytes / spanDays : null, modelled,
      reason: modelled ? null : laneReason(acc.knownCount, acc.snapshotsTotal),
    };
  });
}

export function forecastLanes(peers: BackupRow[], list: BackupMeshListResponse | null): Map<string, ForecastLane[]> {
  const byPeer = new Map<string, BackupSnapshot[]>();
  if (list) for (const sec of list.peers ?? []) { if (!sec.reachable) continue; byPeer.set(sec.peer, sec.snapshots ?? []); }
  const out = new Map<string, ForecastLane[]>();
  for (const p of peers) out.set(p.peer, forecastLanesForHost(byPeer.get(p.peer) ?? []));
  return out;
}

export function sortForecastLanes(lanes: ForecastLane[]): ForecastLane[] {
  return [...lanes].sort((a, b) => b.knownTotalBytes - a.knownTotalBytes || b.snapshotsTotal - a.snapshotsTotal || (a.lane < b.lane ? -1 : a.lane > b.lane ? 1 : 0));
}

// --- v3 per-lane simulation (WP-7 v3 spec §§1-2.3, supersedes 525 plateau) ---
// Lane identity matches §1.1: group by snap.stack (empty -> "node").
// spanDays is ALL-rows inclusive local days; rows with unparseable
// times still count toward n but not toward the span (span 0 when a
// lane has no parseable times at all -> f=0 -> unmodelled).
export interface SimLane {
  lane: string;
  n: number;
  knownCount: number;
  knownTotal: number;
  a: number | null;
  aEstimated: boolean;
  spanDays: number;
  f: number;
  K: number | null;
  stamped: boolean;
}

export function simLanesForHost(snaps: BackupSnapshot[], fallbackK: number | null): SimLane[] {
  const byLane = new Map<string, { n: number; knownCount: number; knownTotal: number; firstDay: string | null; lastDay: string | null; stampedK: number | null }>();
  let hostKnownCount = 0;
  let hostKnownTotal = 0;
  for (const snap of snaps ?? []) {
    const lane = (typeof snap.stack === "string" && snap.stack) ? snap.stack : (stackOf(snap) || "node");
    let acc = byLane.get(lane);
    if (!acc) { acc = { n: 0, knownCount: 0, knownTotal: 0, firstDay: null, lastDay: null, stampedK: null }; byLane.set(lane, acc); }
    acc.n += 1;
    const ek = snap.effective_keep;
    if (acc.stampedK === null && typeof ek === "number" && Number.isFinite(ek) && ek >= 1) acc.stampedK = Math.floor(ek);
    const d = new Date(snap.time);
    if (!Number.isNaN(d.getTime())) {
      const key = dayKeyLocal(d);
      if (acc.firstDay === null || key < acc.firstDay) acc.firstDay = key;
      if (acc.lastDay === null || key > acc.lastDay) acc.lastDay = key;
    }
    const v = snap.data_added_bytes;
    if (typeof v !== "number" || !Number.isFinite(v) || v < 0) continue;
    acc.knownCount += 1;
    acc.knownTotal += v;
    hostKnownCount += 1;
    hostKnownTotal += v;
  }
  const aHost = hostKnownCount > 0 ? hostKnownTotal / hostKnownCount : null;
  return [...byLane.entries()].map(([lane, acc]) => {
    const spanDays = acc.firstDay && acc.lastDay ? spanDaysInclusive(acc.firstDay, acc.lastDay) : 0;
    let a: number | null = acc.knownCount > 0 ? acc.knownTotal / acc.knownCount : null;
    let aEstimated = false;
    if (a === null && aHost !== null) { a = aHost; aEstimated = true; }
    const K = acc.stampedK !== null ? acc.stampedK : (fallbackK !== null && Number.isFinite(fallbackK) && fallbackK >= 1 ? Math.floor(fallbackK) : null);
    return { lane, n: acc.n, knownCount: acc.knownCount, knownTotal: acc.knownTotal, a, aEstimated, spanDays, f: spanDays > 0 ? acc.n / spanDays : 0, K, stamped: acc.stampedK !== null };
  });
}

export interface Simulation {
  incAt: (day: number) => number;
  plateauBytes: number | null;
  estimatedLanes: number;
  unmodelledLanes: number;
  overCapLanes: number;
  keepSource: "per-lane" | "peer-default" | null;
  fallbackK: number | null;
  laneCount: number;
  kinks: number[];
}

// §1.2 analytic per-lane dynamics; alpha=1 in production (pure param
// for the §1.5 fixture). A lane is modelled only when it has a K, a
// usable a (own or host-estimated) and f>0; span0 lanes contribute 0
// and count unmodelled. keepSource is "per-lane" when every lane's K
// came from stamped rows, "peer-default" when at least one lane (or
// the whole host) needed the §2.3 fallback. Any modelled lane missing
// K (no stamp + no fallback) => null => NO simulation for the host.
export function simulationForHost(f: ForecastHost, lanes: SimLane[], fallbackK: number | null, alpha = 1): Simulation | null {
  if (!f.hasLine || f.repoBytes === null || f.repoBytes <= 0) return null;
  const fb = fallbackK !== null && Number.isFinite(fallbackK) && fallbackK >= 1 ? Math.floor(fallbackK) : null;
  let estimatedLanes = 0; let unmodelledLanes = 0; let overCapLanes = 0;
  let usedFallback = false;
  const terms: { a: number; f: number; fillBytes: number; tCap: number }[] = [];
  for (const l of lanes) {
    if (!l.stamped) usedFallback = true;
    if (l.K === null) {
      if (fb === null) return null;
      usedFallback = true;
    }
    const K = l.K !== null ? l.K : fb!;
    if (l.aEstimated) estimatedLanes += 1;
    if (l.n > K) overCapLanes += 1;
    if (l.a === null || !(l.f > 0) || !(l.a >= 0)) { unmodelledLanes += 1; continue; }
    const fillBytes = Math.max(0, K - l.n) * l.a;
    const tCap = l.n < K && l.f > 0 ? (K - l.n) / l.f : 0;
    terms.push({ a: l.a, f: l.f, fillBytes, tCap });
  }
  const keepSource: Simulation["keepSource"] = usedFallback ? "peer-default" : (lanes.length > 0 ? "per-lane" : null);
  const repoNow = f.repoBytes;
  const incAt = (day: number): number => {
    let sum = 0;
    for (const t of terms) {
      sum += day <= t.tCap ? t.f * t.a * day : t.fillBytes + t.f * t.a * (1 - alpha) * (day - t.tCap);
    }
    return sum;
  };
  const plateauInc = terms.reduce((s, t) => s + t.fillBytes, 0);
  const kinks = [...new Set(terms.filter((t) => t.tCap > 0 && t.tCap < 365).map((t) => Math.ceil(t.tCap)))];
  return { incAt, plateauBytes: repoNow + plateauInc, estimatedLanes, unmodelledLanes, overCapLanes, keepSource, fallbackK: fb, laneCount: lanes.length, kinks };
}

// §6 gross basis: 524b base clause, then conditional clauses in spec
// order. With per-lane stamped Ks the basis ends "· keep-last per
// stack"; the §2.3 fallback names its K; mixed hosts name both.
// No simulation (keep unknown) => "keep-last unknown — expected
// size not estimated", never a silent 7.
export function forecastBasisWithSim(f: ForecastHost, sim: Simulation | null): string {
  const base = forecastBasis(f);
  if (!f.hasLine) return base;
  if (!sim || sim.keepSource === null || sim.plateauBytes === null) return `${base} · how many backups are kept is unknown — expected size not estimated`;
  let s = base;
  if (sim.keepSource === "peer-default" && sim.fallbackK !== null) s += ` · assumes the newest ${sim.fallbackK} backups are kept on every stack`;
  if (sim.estimatedLanes > 0) s += ` · ${sim.estimatedLanes} stack(s) estimated at the host average`;
  if (sim.unmodelledLanes > 0) s += ` · ${sim.unmodelledLanes} stack(s) unmodelled`;
  if (sim.overCapLanes > 0) s += ` · ${sim.overCapLanes} stack(s) keeping more than the newest-N limit`;
  if (sim.keepSource === "per-lane") s += " · newest-N limit applies per stack";
  return s;
}

export function fmtFillDays(days: number): string {
  if (!Number.isFinite(days) || days < 0) return "—";
  if (days < 548) return `≈${Math.round(days)}d`;
  const y = days / 365;
  const s = y.toFixed(1).replace(/\.0$/, "");
  return `≈${s}y`;
}

export interface DiskInfo { freeBytes: number; totalBytes: number; }

export function diskForRow(row: BackupRow): DiskInfo | null {
  const used = row.disk_used_bytes; const total = row.disk_total_bytes;
  if (typeof total !== "number" || !Number.isFinite(total) || total <= 0) return null;
  if (typeof used !== "number" || !Number.isFinite(used) || used < 0) return null;
  return { freeBytes: Math.max(0, total - used), totalBytes: total };
}

export function diskPctText(ratePerDay: number | null, totalBytes: number): string | null {
  if (ratePerDay === null || !Number.isFinite(ratePerDay) || !(ratePerDay > 0) || !(totalBytes > 0)) return null;
  const pct = (ratePerDay * 365) / totalBytes * 100;
  return pct < 1 ? pct.toFixed(2) : pct.toFixed(1);
}

export interface TrendHost {
  peer: string; label: string; isSelf: boolean;
  slope: number; lastDay: string; lastBytes: number;
  firstWindowDay: string; windowDays: number; pointCount: number;
}

// Cleaned, deduped (last wins), sorted history — shared by the trend
// model and the graph's measured series. Graph-only consumers plot ALL
// points; the slope window stays trailing-30d inside trendForRow.
export function cleanedHistory(row: BackupRow): RepoBytesPoint[] {
  const hist = row.repo_bytes_history;
  if (!hist || hist.length === 0) return [];
  const byDay = new Map<string, number>();
  for (const pt of hist as RepoBytesPoint[]) {
    if (!pt || typeof pt.day !== "string" || parseDayKey(pt.day) === null) continue;
    const b = pt.bytes;
    if (typeof b !== "number" || !Number.isFinite(b) || b < 0) continue;
    byDay.set(pt.day, b);
  }
  return [...byDay.entries()]
    .sort((a, b) => (a[0] < b[0] ? -1 : a[0] > b[0] ? 1 : 0))
    .map(([day, bytes]) => ({ day, bytes }));
}

export interface MeasuredPoint { x: number; y: number; day: string }

// All of a host's measured points at graph offsets (day - todayLocal).days.
export function measuredPointsForRow(row: BackupRow, todayKey: string): MeasuredPoint[] {
  const out: MeasuredPoint[] = [];
  for (const pt of cleanedHistory(row)) {
    const x = daysBetweenKeys(todayKey, pt.day);
    if (x !== null) out.push({ x, y: pt.bytes, day: pt.day });
  }
  return out;
}

export interface ForecastWindow { minX: number; maxX: number; ticks: number[] }

// 527d past-window rule (graph only; forecast math unchanged): when any
// host carries history points in the past, widen to the earliest such
// offset (clamped >= -365); gross-only charts keep [0,365] exactly.
export function forecastWindow(rows: BackupRow[], todayKey: string): ForecastWindow {
  let earliest: number | null = null;
  for (const row of rows) {
    for (const pt of measuredPointsForRow(row, todayKey)) {
      if (pt.x < 0 && (earliest === null || pt.x < earliest)) earliest = pt.x;
    }
  }
  if (earliest === null) return { minX: 0, maxX: 365, ticks: [0, 30, 90, 180, 365] };
  const minX = Math.max(-365, earliest);
  const candidates = [-90, -60, -30, 0, 30, 90, 180, 365].filter((v) => v >= minX && v <= 365);
  const ticks = [...new Set([...candidates, minX])].sort((a, b) => a - b);
  return { minX, maxX: 365, ticks };
}

export function trendForRow(row: BackupRow): TrendHost | null {
  const pts = cleanedHistory(row).map((pt) => [pt.day, pt.bytes] as [string, number]);
  if (pts.length === 0) return null;
  const lastDay = pts[pts.length - 1][0];
  const window = pts.filter(([day]) => { const diff = daysBetweenKeys(day, lastDay); return diff !== null && diff >= 0 && diff < 30; });
  if (window.length < 7) return null;
  const firstDay = window[0][0];
  const xs = window.map(([day]) => daysBetweenKeys(firstDay, day) ?? 0);
  const ys = window.map(([, b]) => b);
  const n = xs.length;
  const mx = xs.reduce((a, b) => a + b, 0) / n;
  const my = ys.reduce((a, b) => a + b, 0) / n;
  let num = 0; let den = 0;
  for (let i = 0; i < n; i += 1) { num += (xs[i] - mx) * (ys[i] - my); den += (xs[i] - mx) * (xs[i] - mx); }
  if (den === 0 || !Number.isFinite(den)) return null;
  const slope = num / den;
  const span = daysBetweenKeys(firstDay, lastDay) ?? 0;
  return { peer: row.peer, label: peerName(row), isSelf: row.isSelf, slope, lastDay, lastBytes: window[window.length - 1][1], firstWindowDay: firstDay, windowDays: span + 1, pointCount: window.length };
}

export function trendProj(t: TrendHost, daysAhead: number): number {
  if (t.slope < 0) return t.lastBytes;
  return t.lastBytes + t.slope * daysAhead;
}

// §4.2 capped trend projection: min(trendLinear(x), max(simCap(x),
// trendAnchorBytes)) for x beyond the anchor. simAt(x) is repoNow +
// simInc(x) with x = graph offset from today (the cap anchors at
// repoNow, the trend at lastBytes/lastDay). When no simulation is
// available (keep unknown) the cap cannot be built and the plain
// trend stands — basis then simply never claims a cap.
export function cappedTrendProj(t: TrendHost, x: number, off0: number, simAt: ((x: number) => number) | null, repoNow: number | null): number {
  const trend = trendProj(t, x - off0);
  if (simAt === null || repoNow === null) return trend;
  const cap = Math.max(simAt(x), t.lastBytes);
  return Math.min(trend, cap);
}

// 527e chart-data builder (graph only; forecast math unchanged): the
// anchor point shared by the solid measured series and the dashed
// trend projection. The dashed series must begin EXACTLY at the last
// measured point (same x, same y) so recharts draws them touching at
// "now" — the 527d bug emitted the anchor as a lone M...Z moveto at
// x=0 (zero-length subpath ⇒ invisible dash), leaving an empty gap
// between x=0 and the first visible dash at x=30. When history ends
// before today (off0 < 0) the anchor still sits at the last measured
// point and the projection then runs from there through x=0 onward.
export function trendSeriesPoints(t: TrendHost, off0: number, simAt: ((x: number) => number) | null = null, repoNow: number | null = null): { x: number; y: number }[] {
  const pts: { x: number; y: number }[] = [{ x: off0, y: t.lastBytes }];
  for (const day of [0, 30, 90, 180, 365]) {
    if (day <= off0) continue;
    pts.push({ x: day, y: cappedTrendProj(t, day, off0, simAt, repoNow) });
  }
  return pts;
}

// 527e: same shared-anchor rule for the gross pair — the solid
// simulation line and the dotted upper-bound line both start at
// (0, repoBytes); the measured series for the host ends at its last
// history point, which on a host with a today-point IS (0, repoBytes).
// Gross values unchanged from 524b (v3 restyles the line only).
export function grossSeriesPoints(f: ForecastHost): { x: number; y: number }[] | null {
  if (f.repoBytes === null || f.ratePerDay === null) return null;
  return [0, 30, 90, 180, 365].map((day) => ({ x: day, y: forecastAt(f.repoBytes!, f.ratePerDay!, day) }));
}

export function trendBasis(t: TrendHost, cap365: number | null = null): string {
  const base = `trend over ${t.windowDays}d measured ${t.firstWindowDay}..${t.lastDay} · ${t.pointCount} daily repo sizes`;
  if (cap365 !== null) return `${base} · stops growing at ${fmtBytes(cap365)} (the newest-N limit starts deleting old backups)`;
  return `${base}${t.slope < 0 ? " · shrinking" : ""}`;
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
  // 536d: current-state sizes for the restore before/after block.
  // Loaded on confirm-open via the existing estimate fn (owner peer);
  // any failure just renders sizes as unknown — the confirm still works.
  const [restoreEstimate, setRestoreEstimate] = useState<BackupEstimateResponse | null>(null);
  const [restoreFiles, setRestoreFiles] = useState(true);
  const [restoreVolumes, setRestoreVolumes] = useState(true);
  const [restoreFileItems, setRestoreFileItems] = useState<string[] | null>(null);
  const [restoreVolumeItems, setRestoreVolumeItems] = useState<string[] | null>(null);
  const [skipSafety, setSkipSafety] = useState(false);
  const restoreTargetRef = useRef<DashRow | null>(null);
  const [deleteTarget, setDeleteTarget] = useState<DashRow | null>(null);
  const [exportBusyKey, setExportBusyKey] = useState<string | null>(null);
  const [deleteBusyKey, setDeleteBusyKey] = useState<string | null>(null);
  const [status, setStatus] = useState<ActionStatus>(null);
  // WP-7 tab restructure (519): wide (>=1536px) pins the
  // stats rail left and tabs the right side; narrow gets all
  // four surfaces as tabs (Stats first/default).
  const wide = useMedia("(min-width: 1536px)");
  const [wideTab, setWideTab] = useState<"backups" | "pruning" | "defaults">("backups");
  const [narrowTab, setNarrowTab] = useState<"stats" | "backups" | "pruning" | "defaults">("stats");
  const [forgetTarget, setForgetTarget] = useState<BackupRow | null>(null);
  const [forgetBusyPeer, setForgetBusyPeer] = useState<string | null>(null);
  const [forgetDone, setForgetDone] = useState<string | null>(null);
  const [forgetError, setForgetError] = useState<string | null>(null);
  const [defaultsByPeer, setDefaultsByPeer] = useState<Record<string, BackupDefaults>>({});
  const [defaultsLoadError, setDefaultsLoadError] = useState<Record<string, string>>({});
  const [defForms, setDefForms] = useState<Record<string, DefaultsForm>>({});
  const [defBusyPeer, setDefBusyPeer] = useState<string | null>(null);
  const [defDone, setDefDone] = useState<Record<string, string>>({});
  const [defError, setDefError] = useState<Record<string, string>>({});
  const defaultsLoadedForRef = useRef<Set<string>>(new Set());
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
  // 529b: forecast legend hover-isolate (peers CombinedHostsGraph parity).
  const [forecastHoverPeer, setForecastHoverPeer] = useState<string | null>(null);
  const [forecastHiddenPeers, setForecastHiddenPeers] = useState<ReadonlySet<string>>(new Set());
  const forecast = useMemo(() => forecastHosts(peers, meshList), [peers, meshList]);
  const forecastLaneMap = useMemo(() => forecastLanes(peers, meshList), [peers, meshList]);
  // v3 sim lanes need the raw per-peer rows (effective_keep stamps);
  // grouping mirrors forecastHosts' reachable-section join.
  const snapsByPeer = useMemo(() => {
    const m = new Map<string, BackupSnapshot[]>();
    if (meshList) for (const sec of meshList.peers ?? []) { if (!sec.reachable) continue; m.set(sec.peer, sec.snapshots ?? []); }
    return m;
  }, [meshList]);
  const trendsByPeer = useMemo(() => {
    const m = new Map<string, TrendHost>();
    for (const p of peers) { const t = trendForRow(p); if (t) m.set(p.peer, t); }
    return m;
  }, [peers]);
  const offlinePeers = useMemo(() => (meshList?.peers ?? []).filter((p) => !p.reachable), [meshList]);
  const pwUnsetPeers = useMemo(() => peers.filter((p) => p.reachable && !p.password_set), [peers]);
  const refetch = useCallback(() => void load(), [load]);

  // WP-7 per-peer defaults (518): load each peer's echo once
  // (self rides the owner route, named peers the reporting
  // route — 505 self-leg precedent). SSE refetches of summary
  // must not clobber in-progress edits, hence the loaded-set.
  useEffect(() => {
    for (const p of peers) {
      if (defaultsLoadedForRef.current.has(p.peer)) continue;
      defaultsLoadedForRef.current.add(p.peer);
      const peerArg = p.isSelf ? undefined : p.peer;
      api.getBackupDefaults(peerArg)
        .then((d) => {
          setDefaultsByPeer((prev) => ({ ...prev, [p.peer]: d }));
          setDefForms((prev) => (prev[p.peer] ? prev : { ...prev, [p.peer]: defaultsFormFrom(d) }));
        })
        .catch((err) => {
          setDefaultsLoadError((prev) => ({ ...prev, [p.peer]: err instanceof Error ? err.message : String(err) }));
        });
    }
  }, [peers]);

  const doPrune = async () => {
    const t = pruneTarget;
    if (!t || pruneBusyPeer) return;
    setPruneError(null); setPruneDone(null); setPruneBusyPeer(t.peer);
    try {
      const res = t.isSelf ? await api.forgetBackups() : await api.prunePeerBackups(t.peer);
      setPruneTarget(null);
      const n = typeof res.pruned === "number" ? res.pruned : null;
      const detail = res.detail?.trim() ? res.detail.trim() : null;
      setPruneDone(detail ? `${detail} — ${peerName(t)}` : n !== null ? `Pruned ${n} backups from ${peerName(t)}` : `Pruned backups on ${peerName(t)}`);
      refetch();
    } catch (err) {
      setPruneTarget(null);
      setPruneError(err instanceof Error ? err.message : String(err));
    } finally { setPruneBusyPeer(null); }
  };

  const doForgetAll = async () => {
    const t = forgetTarget;
    if (!t || forgetBusyPeer) return;
    setForgetError(null); setForgetDone(null); setForgetBusyPeer(t.peer);
    try {
      const res = t.isSelf ? await api.forgetAllBackups() : await api.forgetAllPeerBackups(t.peer);
      setForgetTarget(null);
      const detail = res.detail?.trim() ? res.detail.trim() : null;
      const n = typeof res.pruned === "number" ? res.pruned : null;
      setForgetDone(detail ? `${detail} — ${peerName(t)}` : n !== null ? `Deleted all backups (${n} before) — ${peerName(t)}` : `Deleted every backup on ${peerName(t)}`);
      refetch();
    } catch (err) {
      setForgetTarget(null);
      setForgetError(err instanceof Error ? err.message : String(err));
    } finally { setForgetBusyPeer(null); }
  };

  const saveDefaultsFor = async (row: BackupRow, reset = false) => {
    if (defBusyPeer) return;
    const label = peerName(row);
    let req: BackupDefaultsRequest;
    if (reset) {
      req = { retention_keep: 0, destination: "" };
    } else {
      const form = defForms[row.peer];
      if (!form) return;
      const raw = form.keep.trim();
      if (raw !== "" && !Number.isFinite(Number(raw))) {
        setDefError((prev) => ({ ...prev, [row.peer]: `retention_keep must be an integer (0 or 1-365), got ${raw}` }));
        setDefDone((prev) => ({ ...prev, [row.peer]: "" }));
        return;
      }
      req = defaultsRequestFrom(form);
    }
    setDefError((prev) => ({ ...prev, [row.peer]: "" }));
    setDefDone((prev) => ({ ...prev, [row.peer]: "" }));
    setDefBusyPeer(row.peer);
    try {
      const res = await api.saveBackupDefaults(req, row.isSelf ? undefined : row.peer);
      setDefaultsByPeer((prev) => ({ ...prev, [row.peer]: res }));
      setDefForms((prev) => ({ ...prev, [row.peer]: defaultsFormFrom(res) }));
      setDefaultsLoadError((prev) => { const next = { ...prev }; delete next[row.peer]; return next; });
      setDefDone((prev) => ({
        ...prev,
        [row.peer]: reset
          ? `Defaults cleared on ${label} (unset — the host's own setting applies again).`
          : `Saved on ${label} — keeping the newest ${res.effective_keep} backups.`,
      }));
    } catch (err) {
      setDefError((prev) => ({ ...prev, [row.peer]: err instanceof Error ? err.message : String(err) }));
    } finally { setDefBusyPeer(null); }
  };

  const repoSectionLabel = (r: DashRow): string => (r.repoIsSelf ? "Stored on this host" : `Stored on ${r.repoLabel}`);

  const restoreConsequences = (r: DashRow): string[] => {
    // 536d order (mirrors the stack tab): restore-from line ->
    // cross-host fetch -> before/after block; the safety line
    // renders once in the highlighted irreversible box.
    const lines: string[] = [
      `Restore ${r.stack} from backup ${snapshotShortId(r.snap)} (${snapshotWhen(r.snap)}).`,
    ];
    if (r.snapshotPeer) lines.push(skipSafety ? `This backup is stored on ${r.repoLabel}; it will be fetched to this host.` : `This backup is stored on ${r.repoLabel}; it will be fetched to this host, and a safety backup is saved here first.`);
    const est = restoreEstimate && restoreTarget && restoreEstimate.stack === r.stack ? restoreEstimate : null;
    if (est?.adopted === true) lines.push("If another tool (e.g. Portainer) manages this stack, it may overwrite this restore later.");
    return lines;
  };

  const openRestoreConfirm = async (r: DashRow) => {
    setRestoreEstimate(null);
    const peerArg = r.ownerPeer === selfPeer ? undefined : r.ownerPeer;
    try {
      const res = await api.backupEstimate(r.stack, { include_volumes: true }, peerArg);
      // Only the estimate for the still-open confirm may land.
      setRestoreEstimate((cur) => (restoreTargetRef.current === null || restoreTargetRef.current.key === r.key ? res : cur));
    } catch {
      setRestoreEstimate(null);
    }
  };

  const doRestore = async () => {
    const t = restoreTarget;
    if (!t || status?.kind === "running") return;
    restoreTargetRef.current = null;
    setRestoreEstimate(null);
    setRestoreTarget(null);
    setSkipSafety(false);
    setStatus({ kind: "running", rowKey: t.key });
    const peerArg = t.ownerPeer === selfPeer ? undefined : t.ownerPeer;
    try {
      const job = await runBackupJobToSettled(
        t.stack,
        peerArg,
        { kind: "restore", snapshot: t.snap.id, overwrite: true, restore_parts: restorePartsTokens(t.snap, restoreFileItems, restoreVolumeItems, restoreFiles, restoreVolumes), ...(t.snapshotPeer ? { snapshot_peer: t.snapshotPeer } : {}), ...(skipSafety ? { skip_safety: true } : {}) },
        () => undefined,
        () => cancelledRef.current,
      );
      if (job.status === "done") {
        const res = job.result;
        const safety = res?.safety_snapshot || job.safety_snapshot;
        const snap = `Backup from ${snapshotWhen(t.snap)} restored`;
        const healthy = res?.healthy === undefined ? "" : res.healthy ? " — healthy" : " — restored, not healthy";
        setStatus({ kind: "done", text: `${snap} (${t.stack})${healthy}.${safety ? ` Safety backup ${safety.slice(0, 8)} saved first.` : ""}` });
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
      setStatus({ kind: "done", text: `Exported backup ${snapshotShortId(r.snap)} — ${filename} (${fmtBytes(blob.size)})` });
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
          title={nodeScope ? NODE_SCOPE_TITLE : `Restore backup ${short}`}
          aria-label={`Restore backup ${short}`} data-testid={`backupdash-restore-${short}`}
          onClick={() => { setStatus(null); restoreTargetRef.current = r; const a = restorePartAvailability(r.snap); const d = restoreDefaultItems(r.snap); setRestoreFiles(a.filesDefault); setRestoreVolumes(a.volumesDefault); setRestoreFileItems(d.files); setRestoreVolumeItems(d.volumes); setRestoreTarget(r); void openRestoreConfirm(r); }} className={cls}>
          {restoreRunning && status.rowKey === r.key ? <Loader2 className="size-4 animate-spin" aria-hidden /> : <RotateCcw className="size-4" aria-hidden />}
          <span className="max-md:sr-only">Restore</span>
        </Button>
        <Button size="sm" variant="outline" disabled={dis}
          title={nodeScope ? NODE_SCOPE_TITLE : `Export backup ${short}`}
          aria-label={`Export backup ${short}`} data-testid={`backupdash-export-${short}`}
          onClick={() => void doExport(r)} className={cls}>
          {exportBusyKey === r.key ? <Loader2 className="size-4 animate-spin" aria-hidden /> : <Download className="size-4" aria-hidden />}
          <span className="max-md:sr-only">Export</span>
        </Button>
        <Button size="sm" variant="outline" disabled={dis}
          title={nodeScope ? NODE_SCOPE_TITLE : `Delete backup ${short}`}
          aria-label={`Delete backup ${short}`} data-testid={`backupdash-delete-${short}`}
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

  const triggerCls = "min-h-10 px-3.5 data-[state=active]:bg-primary data-[state=active]:text-primary-foreground [@media(pointer:coarse)]:min-h-11 md:min-h-9";

  const keepForPeer = (peer: string): number | null => {
    const d = defaultsByPeer[peer];
    return d && typeof d.effective_keep === "number" && Number.isFinite(d.effective_keep) ? d.effective_keep : null;
  };
  const simByPeer = new Map<string, Simulation | null>();
  for (const f of forecast) {
    const hasTrend = trendsByPeer.has(f.peer);
    const eligible = hasTrend ? (f.repoBytes !== null && f.repoBytes > 0) : f.hasLine;
    if (!eligible) { simByPeer.set(f.peer, null); continue; }
    const lanes = simLanesForHost(snapsByPeer.get(f.peer) ?? [], keepForPeer(f.peer));
    simByPeer.set(f.peer, simulationForHost(f, lanes, keepForPeer(f.peer)));
  }
  const simAtFor = (peer: string): ((x: number) => number) | null => {
    const sim = simByPeer.get(peer);
    const f = forecast.find((h) => h.peer === peer);
    if (!sim || !f || f.repoBytes === null) return null;
    const repoNow = f.repoBytes;
    return (x: number) => repoNow + sim.incAt(x);
  };
  const grossLineHosts = forecast.filter((f) => f.hasLine && !trendsByPeer.has(f.peer));
  const hasTrend = trendsByPeer.size > 0;
  const anyLine = grossLineHosts.length > 0 || hasTrend;
  const todayKey = dayKeyLocal(new Date());
  // 527d past window: full measured history plotted for every host with
  // points (trend: all points; gross: >=2 points under `<peer>#meas`).
  // Slope/projection math is untouched (trailing-30d window in E1).
  const win = forecastWindow(peers, todayKey);
  const measuredByPeer = new Map<string, MeasuredPoint[]>();
  for (const r of peers) measuredByPeer.set(r.peer, measuredPointsForRow(r, todayKey));
  const grossMeasuredHosts = grossLineHosts.filter((f) => (measuredByPeer.get(f.peer) ?? []).length >= 2);
  const trendOffsetFor = (t: TrendHost): number => {
    const d = daysBetweenKeys(todayKey, t.lastDay);
    return d === null ? 0 : d;
  };
  const forecastDaySet = new Set<number>([0, 30, 90, 180, 365]);
  for (const sim of simByPeer.values()) {
    if (sim) for (const kink of sim.kinks) forecastDaySet.add(kink);
  }
  for (const pts of measuredByPeer.values()) {
    for (const pt of pts) {
      if (pt.x >= win.minX && pt.x <= 0) forecastDaySet.add(pt.x);
    }
  }
  // 527e: anchor x's (last measured point per trend host) join the chart
  // x union so the dashed row exists at the shared anchor; the per-row
  // emission below fills every chart x >= anchor (see there).
  for (const t of trendsByPeer.values()) {
    const off0 = trendOffsetFor(t);
    if (off0 >= win.minX && off0 <= 365) forecastDaySet.add(off0);
  }
  const forecastDays = [...forecastDaySet].sort((a, b) => a - b);
  const forecastData = forecastDays.map((day) => {
    const rowPt: Record<string, number | string> = { day };
    for (const f of grossLineHosts) {
      // Solid = simulation (v3 primary); dotted `#upper` = gross ceiling.
      // Both exist only at x >= 0 (anchored at repoBytes now). Hosts with
      // no simulation (keep unknown) draw no solid line (§2.3).
      const sim = simByPeer.get(f.peer);
      if (day >= 0 && sim && f.repoBytes !== null) rowPt[f.peer] = f.repoBytes + sim.incAt(day);
      if (day >= 0 && f.repoBytes !== null && f.ratePerDay !== null) rowPt[`${f.peer}#upper`] = forecastAt(f.repoBytes, f.ratePerDay, day);
    }
    for (const f of grossMeasuredHosts) {
      for (const pt of measuredByPeer.get(f.peer) ?? []) {
        if (pt.x === day) rowPt[`${f.peer}#meas`] = pt.y;
      }
    }
    for (const t of trendsByPeer.values()) {
      // Measured (solid): ALL history points, exact-day matches only.
      for (const pt of measuredByPeer.get(t.peer) ?? []) {
        if (pt.x === day) rowPt[`${t.peer}#hist`] = pt.y;
      }
      // Dashed projection: emitted at EVERY chart x >= anchor (the
      // projection is linear/flat, so intermediate x's lie on the same
      // segment). Emitting only anchor+horizons left nulls at the
      // plateau-kink rows between x=0 and x=30, and connectNulls=false
      // then broke the dashed line at the first null — the visible
      // 527d/527e gap (lone `M…Z` anchor, first ink at +30d). The
      // anchor value equals the last measured point by construction
      // (trendProj(t, 0) === t.lastBytes; see trendSeriesPoints).
      // v3: the projection is capped by the simulation (§4.2); the cap
      // itself is intentionally not drawn (§4.3).
      const off0 = trendOffsetFor(t);
      if (day >= off0 && day <= 365) {
        const fh = forecast.find((h) => h.peer === t.peer);
        rowPt[`${t.peer}#proj`] = cappedTrendProj(t, day, off0, simAtFor(t.peer), fh ? fh.repoBytes : null);
      }
    }
    return rowPt;
  });
  const forecastAriaParts: string[] = [];
  for (const f of grossLineHosts) {
    const sim = simByPeer.get(f.peer);
    const simTxt = sim && f.repoBytes !== null ? fmtBytes(f.repoBytes + sim.incAt(365)) : "unknown";
    const grossTxt = f.repoBytes !== null && f.ratePerDay !== null ? fmtBytes(forecastAt(f.repoBytes, f.ratePerDay, 365)) : "unknown";
    const upTxt = `, upper bound ${grossTxt} if nothing is ever deleted`;
    const mPts = measuredByPeer.get(f.peer) ?? [];
    const measTxt = mPts.length >= 2 ? `, measured ${mPts[0].day}..${mPts[mPts.length - 1].day}` : "";
    forecastAriaParts.push(`${f.label} expected ${simTxt} in 365 days if the newest backups are kept and older ones deleted${upTxt}${measTxt}`);
  }
  for (const t of trendsByPeer.values()) {
    const signed = `${t.slope < 0 ? "−" : ""}${fmtBytes(Math.abs(t.slope))}`;
    const fh = forecast.find((h) => h.peer === t.peer);
    const off0 = trendOffsetFor(t);
    const capped365 = cappedTrendProj(t, 365, off0, simAtFor(t.peer), fh ? fh.repoBytes : null);
    const capTxt = simAtFor(t.peer) !== null && capped365 < trendProj(t, 365 - off0) - 0.5 ? `, limited to ${fmtBytes(capped365)} by the newest-N limit` : "";
    forecastAriaParts.push(`${t.label} measured ${fmtBytes(t.lastBytes)} on ${t.lastDay}, trend ${signed}/day → ${fmtBytes(capped365)} in 365 days${capTxt}`);
  }
  const forecastAria = forecastAriaParts.length ? `Storage forecast: ${forecastAriaParts.join(", ")}` : "Storage forecast: no host has enough history for a line yet";
  const colorIndexForPeer = (peer: string): number => {
    const idx = forecast.findIndex((f) => f.peer === peer);
    return idx >= 0 ? idx : 0;
  };

  // 529b legend model (peers CombinedHostsGraph parity, collapsed to a
  // chip row under the plot — the rail has no room for a right aside):
  // one entry per plottable host; hover isolates, click solos.
  const forecastLegendHosts = [...grossLineHosts, ...[...trendsByPeer.values()].filter((t) => !grossLineHosts.some((f) => f.peer === t.peer))];
  const forecastAllPeerIds = forecastLegendHosts.map((f) => f.peer);
  const forecastVisiblePeers = new Set(forecastAllPeerIds.filter((id) => !forecastHiddenPeers.has(id)));
  const forecastHiddenKeys = new Set<string>();
  for (const f of grossLineHosts) { forecastHiddenKeys.add(f.peer); forecastHiddenKeys.add(`${f.peer}#meas`); forecastHiddenKeys.add(`${f.peer}#upper`); }
  for (const t of trendsByPeer.values()) { forecastHiddenKeys.add(`${t.peer}#hist`); forecastHiddenKeys.add(`${t.peer}#proj`); }
  const forecastTooltipHiddenKeys = new Set([...forecastHiddenKeys].filter((k) => {
    const peerId = k.split("#")[0];
    return forecastVisiblePeers.size > 0 && !forecastVisiblePeers.has(peerId);
  }));
  const forecastOpacityFor = (peer: string): number => {
    if (!forecastVisiblePeers.has(peer)) return 0;
    return forecastHoverPeer === null || forecastHoverPeer === peer ? 1 : 0.15;
  };

  const forecastCard = (
    <Card className="shrink-0 max-md:rounded-none max-md:border-x-0 max-md:shadow-none" data-testid="backup-forecast">
      <CardHeader className="pb-2 pt-4">
        <CardTitle className="text-sm">Storage forecast</CardTitle>
        <p className="text-xs leading-relaxed text-muted-foreground" data-testid="backup-forecast-caveat">
          <span className="font-medium text-foreground">Expected size if backups keep being taken at the current rate, with older backups deleted to keep only the newest ones.</span> Dotted lines show the size if nothing were ever deleted. Dashed lines follow the measured size each day and stop growing once the keep-newest limit kicks in. Deleting old backups frees about as much as a new backup adds, so hosts whose stacks share a lot of data can grow past the solid line.
        </p>
      </CardHeader>
      <CardContent className="flex flex-col gap-3 pb-4">
        {anyLine ? (
          <>
          <div data-testid="backup-forecast-graph" className="h-64 w-full min-w-0" role="img" aria-label={forecastAria}>
            <ResponsiveContainer width="100%" height="100%">
              <LineChart data={forecastData} margin={{ top: 8, right: 12, bottom: 0, left: 4 }}>
                <CartesianGrid stroke="var(--border)" strokeDasharray="3 3" vertical={false} />
                <XAxis dataKey="day" type="number" domain={[win.minX, win.maxX]} ticks={win.ticks} tickFormatter={(v: number) => (v < 0 ? `${v}d` : v === 0 ? "now" : `+${v}d`)} tick={{ fontSize: 10, fill: "var(--muted-foreground)" }} />
                <YAxis domain={[0, "dataMax"]} tickFormatter={(v: number) => fmtBytes(Number(v)).replace(" ", "")} tick={{ fontSize: 10, fill: "var(--muted-foreground)" }} width={52} />
                <Tooltip content={<ForecastTooltip hiddenKeys={forecastTooltipHiddenKeys} />} cursor={{ stroke: "var(--border)", strokeWidth: 1 }} wrapperStyle={{ maxWidth: "min(320px, 90%)", overflow: "hidden" }} allowEscapeViewBox={{ x: false, y: true }} isAnimationActive={false} />
                {/* 527e NOW separator: full-height vertical line at x=0,
                    always rendered (also at the left edge on gross-only
                    [0,365] charts). Subtle past tint left of it. */}
                {win.minX < 0 ? <ReferenceArea x1={win.minX} x2={0} fill="var(--muted-foreground)" fillOpacity={0.04} stroke="none" /> : null}
                <ReferenceLine x={0} stroke="var(--muted-foreground)" strokeWidth={1.5} strokeOpacity={0.6} ifOverflow="extendDomain" label={{ value: "now", position: "insideTopLeft", dx: 4, dy: 4, fill: "var(--foreground)", fontSize: 10, fontWeight: 600 }} />
                {grossLineHosts.map((f) => {
                  const col = FORECAST_COLORS[colorIndexForPeer(f.peer) % FORECAST_COLORS.length];
                  const sim = simByPeer.get(f.peer);
                  const mPts = measuredByPeer.get(f.peer) ?? [];
                  return (
                    <Fragment key={f.peer}>
                      {sim ? <Line key={f.peer} type="linear" dataKey={f.peer} name={f.label} stroke={col} strokeWidth={2} strokeOpacity={forecastOpacityFor(f.peer)} dot={false} isAnimationActive={false} connectNulls={false} /> : null}
                      {mPts.length >= 2 ? <Line key={`${f.peer}#meas`} type="linear" dataKey={`${f.peer}#meas`} name={`${f.label} · measured`} stroke={col} strokeWidth={2} strokeOpacity={forecastOpacityFor(f.peer)} dot={false} isAnimationActive={false} connectNulls={false} /> : null}
                      <Line key={`${f.peer}#upper`} type="linear" dataKey={`${f.peer}#upper`} name={`${f.label} · upper bound`} stroke="var(--muted-foreground)" strokeWidth={1} strokeDasharray="2 3" strokeOpacity={forecastOpacityFor(f.peer)} dot={false} isAnimationActive={false} connectNulls={false} />
                    </Fragment>
                  );
                })}
                {[...trendsByPeer.values()].map((t) => {
                  const col = FORECAST_COLORS[colorIndexForPeer(t.peer) % FORECAST_COLORS.length];
                  return (
                    <Fragment key={t.peer}>
                      <Line key={`${t.peer}#hist`} type="linear" dataKey={`${t.peer}#hist`} name={t.label} stroke={col} strokeWidth={2} strokeOpacity={forecastOpacityFor(t.peer)} dot={false} isAnimationActive={false} connectNulls={false} />
                      <Line key={`${t.peer}#proj`} type="linear" dataKey={`${t.peer}#proj`} name={`${t.label} · trend`} stroke={col} strokeWidth={2} strokeDasharray="6 4" strokeOpacity={forecastOpacityFor(t.peer)} dot={false} isAnimationActive={false} connectNulls={false} />
                    </Fragment>
                  );
                })}
              </LineChart>
            </ResponsiveContainer>
          </div>
          <div data-testid="backup-forecast-legend" aria-label="Hosts in forecast graph" className="flex flex-wrap items-center gap-x-1 gap-y-1">
            {forecastLegendHosts.map((f) => {
              const col = FORECAST_COLORS[colorIndexForPeer(f.peer) % FORECAST_COLORS.length];
              const isOff = !forecastVisiblePeers.has(f.peer);
              const isSolo = forecastVisiblePeers.size === 1 && forecastVisiblePeers.has(f.peer);
              return (
                <button
                  key={f.peer}
                  type="button"
                  data-testid="backup-forecast-legend-host"
                  data-host-id={f.peer}
                  aria-pressed={forecastVisiblePeers.has(f.peer)}
                  aria-label={`${f.label}${isSolo ? ", solo" : ""}${isOff ? ", not shown" : ""}`}
                  className={`flex items-center gap-1.5 rounded px-1 py-0.5 text-xs hover:bg-accent focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring${isOff ? " opacity-40" : ""}${forecastHoverPeer === f.peer ? " bg-accent" : ""}`}
                  onMouseEnter={() => setForecastHoverPeer(f.peer)}
                  onMouseOver={() => setForecastHoverPeer(f.peer)}
                  onMouseLeave={() => setForecastHoverPeer(null)}
                  onFocus={() => setForecastHoverPeer(f.peer)}
                  onBlur={() => setForecastHoverPeer(null)}
                  onClick={(e) => {
                    const nextVisible = clickSelection(forecastVisiblePeers.size ? forecastVisiblePeers : new Set(forecastAllPeerIds), forecastAllPeerIds, f.peer, e.shiftKey);
                    setForecastHiddenPeers(new Set(forecastAllPeerIds.filter((id) => !nextVisible.has(id))));
                  }}
                >
                  <span data-testid="backup-forecast-legend-chip" aria-hidden="true" className="size-2.5 shrink-0 rounded-full" style={{ background: col }} />
                  <span className={isOff ? "line-through" : undefined}>{f.label}</span>
                </button>
              );
            })}
            {!isAllVisible(forecastVisiblePeers.size ? forecastVisiblePeers : new Set(forecastAllPeerIds), forecastAllPeerIds) && (
              <button type="button" data-testid="backup-forecast-legend-show-all" className="rounded px-1 py-0.5 text-xs text-muted-foreground hover:bg-accent" onClick={() => setForecastHiddenPeers(new Set())}>
                Show all
              </button>
            )}
            <span className="text-[11px] text-muted-foreground">Tap or click to solo · Shift+click to add/remove</span>
          </div>
          </>
        ) : (
          <p data-testid="backup-forecast-empty" className="rounded-md border border-dashed p-4 text-sm text-muted-foreground">
            Not enough history yet — a line appears for a host once at least 5 backups record how much new data they added. Newer backups record this; older ones don&apos;t.
          </p>
        )}
        <div className="overflow-x-auto" data-testid="backup-forecast-table">
          <table className="w-full min-w-[720px] text-xs tabular-nums">
            <thead>
              <tr className="border-b text-left text-muted-foreground">
                <th className="py-1 pr-3 font-medium">Host</th>
                <th className="px-2 py-1 text-right font-medium">Avg/day</th>
                <th className="px-2 py-1 text-right font-medium">Now</th>
                <th className="px-2 py-1 text-right font-medium">+30d</th>
                <th className="px-2 py-1 text-right font-medium">+90d</th>
                <th className="px-2 py-1 text-right font-medium">+1y</th>
                <th className="px-2 py-1 text-right font-medium">Stops growing at</th>
                <th className="px-2 py-1 text-right font-medium">Free disk</th>
                <th className="px-2 py-1 text-right font-medium">Backups alone would fill the free space in (if nothing is deleted)</th>
              </tr>
            </thead>
            <tbody>
              {forecast.map((f) => {
                const trend = trendsByPeer.get(f.peer) ?? null;
                const sim = simByPeer.get(f.peer) ?? null;
                const simAt = simAtFor(f.peer);
                // Trend cap-binding is judged at +365d (525 §E2 semantics:
                // table/graph offset 365 from the anchor's lastDay).
                // The cap is evaluated at graph offset 365 (repoNow anchor).
                const trendCapped365 = trend && simAt !== null && f.repoBytes !== null && trend.slope >= 0 ? cappedTrendProj(trend, 365, 0, simAt, f.repoBytes) : null;
                const capBinds = trendCapped365 !== null && trend !== null && trendCapped365 < trendProj(trend, 365) - 0.5;
                const basis = trend ? trendBasis(trend, capBinds ? trendCapped365 : null) : forecastBasisWithSim(f, sim);
                const rowPeer = peers.find((r) => r.peer === f.peer);
                const disk = rowPeer ? diskForRow(rowPeer) : null;
                const effRate = trend ? (trend.slope > 0 ? trend.slope : null) : (f.hasLine ? f.ratePerDay : null);
                const fillTxt = disk && effRate !== null && effRate > 0 ? fmtFillDays(disk.freeBytes / effRate) : "—";
                const pctTxt = disk ? diskPctText(effRate, disk.totalBytes) : null;
                const numGross = (days: number) => (sim && f.repoBytes !== null ? fmtBytes(f.repoBytes + sim.incAt(days)) : "—");
                const numTrend = (days: number) => (trend ? fmtBytes(cappedTrendProj(trend, days, 0, simAt, f.repoBytes)) : "—");
                return (
                  <tr key={f.peer} data-testid={`backup-forecast-row-${slug(f.label)}`} className="border-b align-top transition-colors last:border-b-0 hover:bg-muted/50">
                    <td className="min-w-44 max-w-64 py-1 pr-3 font-medium" title={f.label}>
                      <span className="block truncate">{f.label}{f.isSelf && <span className="ml-1.5 font-normal text-muted-foreground">(this peer)</span>}</span>
                      <span className="mt-0.5 block break-words text-[11px] font-normal leading-snug text-muted-foreground" data-testid={`backup-forecast-basis-${slug(f.label)}`} title={basis}>{basis}</span>
                    </td>
                    <td className="whitespace-nowrap px-2 py-1 text-right">{trend ? `${trend.slope < 0 ? "−" : ""}${fmtBytes(Math.abs(trend.slope))}/day` : f.hasLine && f.ratePerDay !== null ? `${fmtBytes(f.ratePerDay)}/day` : "—"}</td>
                    <td className="whitespace-nowrap px-2 py-1 text-right">{trend ? fmtBytes(trend.lastBytes) : f.repoBytes !== null ? fmtBytes(f.repoBytes) : "—"}</td>
                    <td className="whitespace-nowrap px-2 py-1 text-right">{trend ? numTrend(30) : numGross(30)}</td>
                    <td className="whitespace-nowrap px-2 py-1 text-right">{trend ? numTrend(90) : numGross(90)}</td>
                    <td className="whitespace-nowrap px-2 py-1 text-right">{trend ? numTrend(365) : numGross(365)}</td>
                    <td className="whitespace-nowrap px-2 py-1 text-right" data-testid={`backup-forecast-plateau-${slug(f.label)}`}>{!trend && sim && sim.plateauBytes !== null ? fmtBytes(sim.plateauBytes) : "—"}</td>
                    <td className="whitespace-nowrap px-2 py-1 text-right" data-testid={`backup-forecast-disk-${slug(f.label)}`}>
                      {disk ? (<><span>{fmtBytes(disk.freeBytes)} free</span>{pctTxt !== null ? <span className="block text-muted-foreground">+365d growth = {pctTxt}% of disk</span> : null}</>) : "disk unknown"}
                    </td>
                    <td className="whitespace-nowrap px-2 py-1 text-right" data-testid={`backup-forecast-fill-${slug(f.label)}`}>{fillTxt}</td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
        <p className="text-xs text-muted-foreground" data-testid="backup-forecast-disk-note">Disk is the host filesystem each peer reports for itself; test containers share the host disk, so their rows describe the host, not a container quota.</p>
        <section data-testid="backup-forecast-by-stack" className="flex flex-col gap-2 border-t pt-3">
          <div>
            <p className="text-sm font-medium">By stack</p>
            <p className="text-xs text-muted-foreground">Added size = how much new data each stack&apos;s backup stored when it ran. Data shared between stacks is counted once, not split.</p>
          </div>
          {forecast.filter((f) => (forecastLaneMap.get(f.peer) ?? []).length > 0 && ((forecastLaneMap.get(f.peer) ?? []).reduce((a, l) => a + l.snapshotsTotal, 0) > 0)).map((f) => {
            const lanes = forecastLaneMap.get(f.peer) ?? [];
            const sorted = sortForecastLanes(lanes);
            const top5 = sorted.slice(0, 5);
            const top5Set = new Set(top5.map((l) => l.lane));
            const nodeLane = sorted.find((l) => l.lane === "node" && !top5Set.has(l.lane)) ?? null;
            const renderedLanes = new Set([...top5.map((l) => l.lane), ...(nodeLane ? [nodeLane.lane] : [])]);
            const rest = sorted.filter((l) => !renderedLanes.has(l.lane));
            const otherSnaps = rest.reduce((a, l) => a + l.snapshotsTotal, 0);
            const otherKnown = rest.reduce((a, l) => a + l.knownCount, 0);
            const otherRecorded = rest.reduce((a, l) => a + l.knownTotalBytes, 0);
            const otherSuffix = `${rest.length} more stacks (${otherKnown} backups with a recorded added size in total) — each has fewer than 5, so no per-stack average yet`;
            const hSlug = slug(f.label);
            return (
              <div key={f.peer} className="flex flex-col gap-1.5">
                <p className="text-xs font-medium" data-testid={`backup-forecast-stack-host-${hSlug}`}>{f.label} — by stack</p>
                <div className="overflow-x-auto">
                  <table className="w-full min-w-[560px] text-xs tabular-nums" data-testid={`backup-forecast-stack-table-${hSlug}`}>
                    <thead>
                      <tr className="border-b text-left text-muted-foreground">
                        <th className="py-1.5 pr-3 font-medium">Stack</th>
                        <th className="px-2 py-1.5 text-right font-medium">Snaps</th>
                        <th className="px-2 py-1.5 text-right font-medium">Known</th>
                        <th className="px-2 py-1.5 text-right font-medium">Avg/day</th>
                        <th className="px-2 py-1.5 text-right font-medium">Recorded</th>
                        <th className="px-2 py-1.5 text-right font-medium">Growth +365d</th>
                      </tr>
                    </thead>
                    <tbody>
                      {top5.map((lane) => {
                        const rsn = lane.reason;
                        const title = rsn ?? undefined;
                        return (
                          <tr key={lane.lane} data-testid={`backup-forecast-stack-${hSlug}-${slug(lane.lane)}`} className="border-b last:border-b-0">
                            <td className="min-w-40 max-w-72 break-words py-1.5 pr-3 font-medium" title={title ?? lane.lane}>{lane.lane}{rsn ? <span className="ml-1.5 font-normal text-muted-foreground">{rsn}</span> : null}</td>
                            <td className="px-2 py-1.5 text-right">{lane.snapshotsTotal}</td>
                            <td className="px-2 py-1.5 text-right">{lane.knownCount}</td>
                            <td className="whitespace-nowrap px-2 py-1.5 text-right">{lane.modelled && lane.ratePerDay !== null ? `${fmtBytes(lane.ratePerDay)}/day` : "—"}</td>
                            <td className="whitespace-nowrap px-2 py-1.5 text-right">{fmtBytes(lane.knownTotalBytes)}</td>
                            <td className="whitespace-nowrap px-2 py-1.5 text-right">{lane.modelled && lane.ratePerDay !== null ? fmtBytes(lane.ratePerDay * 365) : "—"}</td>
                          </tr>
                        );
                      })}
                      {nodeLane ? (
                        <tr data-testid={`backup-forecast-stack-${hSlug}-node`} className="border-b last:border-b-0">
                          <td className="min-w-40 max-w-72 break-words py-1.5 pr-3 font-medium" title={nodeLane.reason ?? nodeLane.lane}>{nodeLane.lane}{nodeLane.reason ? <span className="ml-1.5 font-normal text-muted-foreground">{nodeLane.reason}</span> : null}</td>
                          <td className="px-2 py-1.5 text-right">{nodeLane.snapshotsTotal}</td>
                          <td className="px-2 py-1.5 text-right">{nodeLane.knownCount}</td>
                          <td className="whitespace-nowrap px-2 py-1.5 text-right">{nodeLane.modelled && nodeLane.ratePerDay !== null ? `${fmtBytes(nodeLane.ratePerDay)}/day` : "—"}</td>
                          <td className="whitespace-nowrap px-2 py-1.5 text-right">{fmtBytes(nodeLane.knownTotalBytes)}</td>
                          <td className="whitespace-nowrap px-2 py-1.5 text-right">{nodeLane.modelled && nodeLane.ratePerDay !== null ? fmtBytes(nodeLane.ratePerDay * 365) : "—"}</td>
                        </tr>
                      ) : null}
                      {rest.length > 0 ? (
                        <tr data-testid={`backup-forecast-stack-${hSlug}-other`} className="border-b last:border-b-0">
                          <td className="min-w-40 max-w-72 break-words py-1.5 pr-3 font-medium" title={otherSuffix}>+{rest.length} more stacks (<span className="ml-1.5 font-normal text-muted-foreground">, {otherKnown} backups with a recorded added size in total) — each has fewer than 5, so no per-stack average yet</span></td>
                          <td className="px-2 py-1.5 text-right">{otherSnaps}</td>
                          <td className="px-2 py-1.5 text-right">{otherKnown}</td>
                          <td className="whitespace-nowrap px-2 py-1.5 text-right">—</td>
                          <td className="whitespace-nowrap px-2 py-1.5 text-right">{fmtBytes(otherRecorded)}</td>
                          <td className="whitespace-nowrap px-2 py-1.5 text-right">—</td>
                        </tr>
                      ) : null}
                    </tbody>
                  </table>
                </div>
              </div>
            );
          })}
        </section>
      </CardContent>
    </Card>
  );

  // 516 rail content, shared by the wide rail and the narrow
  // Stats tab (one tree per mode — the two modes never mount
  // together). Prune controls moved to the Pruning tab in 519.
  const statsPanel = (
    <div data-testid="backup-stats-box" className="flex min-w-0 flex-col gap-3">
      <Card className="shrink-0 max-md:rounded-none max-md:border-x-0 max-md:shadow-none">
        <CardContent className="grid gap-4 pt-4">
          <div className="min-w-0">
            <p className="text-[11px] font-medium uppercase tracking-wide text-muted-foreground">Backup storage</p>
            <p data-testid="backups-storage-total" className="mt-1 text-3xl font-semibold tabular-nums">{totals.known > 0 ? fmtBytes(totals.total) : "unknown"}</p>
            <p data-testid="backups-storage-copy" className="mt-1 text-sm text-muted-foreground">{storageCopy(totals)}</p>
            <p className="mt-2 text-xs text-muted-foreground">{allRows.length} backup{allRows.length === 1 ? "" : "s"} listed across {totals.peers} peer{totals.peers === 1 ? "" : "s"} · totals can lag a just-finished backup by up to 30s</p>
          </div>
          <div className="min-w-0">
            <ul className="flex flex-col gap-1.5" data-testid="backups-storage-bars">
              {bars.map((p) => {
                const label = peerName(p);
                const known = p.reachable && typeof p.repo_bytes === "number";
                const pct = known && maxBytes > 0 ? Math.max(1, ((p.repo_bytes ?? 0) / maxBytes) * 100) : 0;
                return (
                  <li key={p.peer} className="flex items-center gap-2 text-xs" data-testid={known ? `backupdash-bar-${slug(label)}` : `backupdash-bar-unknown-${slug(label)}`}>
                    <span className="w-28 min-w-0 shrink truncate font-medium 2xl:w-36" title={label}>{label}{p.isSelf && <span className="ml-1.5 text-muted-foreground">(this peer)</span>}</span>
                    <span className="relative h-3 min-w-0 flex-1 rounded-sm bg-muted/60" aria-hidden>
                      {known ? <span className="absolute inset-y-0 left-0 rounded-sm bg-primary" style={{ width: `${pct}%` }} /> : <span className="absolute inset-0 rounded-sm border border-dashed border-muted-foreground/40" />}
                    </span>
                    <span className="w-20 shrink-0 text-right tabular-nums text-muted-foreground">{known ? fmtBytes(p.repo_bytes ?? 0) : "unknown"}</span>
                  </li>
                );
              })}
            </ul>
            <div className="mt-3 border-t pt-3" data-testid="backups-retention">
              <p className="text-[11px] font-medium uppercase tracking-wide text-muted-foreground">Retention</p>
              <p className="mt-1 text-xs text-muted-foreground">Pruning lives in the <span className="font-medium text-foreground">Pruning</span> tab — keep the newest backups per host, or delete every backup on a host.</p>
            </div>
          </div>
        </CardContent>
      </Card>
      <div className="grid gap-3 lg:grid-cols-2 2xl:grid-cols-1">
        <Card className="shrink-0 max-md:rounded-none max-md:border-x-0 max-md:shadow-none">
          <CardHeader className="pb-1 pt-4">
            <CardTitle className="text-sm">Backups per day</CardTitle>
            <p className="text-xs text-muted-foreground">Bucketed by calendar day in your locale.</p>
          </CardHeader>
          <CardContent>
            {dayBuckets.length === 0 ? (
              <p data-testid="backups-perday-empty" className="rounded-md border border-dashed p-4 text-sm text-muted-foreground">No backups yet — backups per day will appear here.</p>
            ) : (
              <div data-testid="backups-perday" className="flex h-28 items-end gap-1 overflow-x-auto pb-1" role="img" aria-label={`Backups per day: ${dayBuckets.map((b) => `${b.label} ${b.count}`).join(", ")}`}>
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
        <Card className="shrink-0 max-md:rounded-none max-md:border-x-0 max-md:shadow-none">
          <CardHeader className="pb-1 pt-4">
            <CardTitle className="text-sm">Backups by stack</CardTitle>
            <p className="text-xs text-muted-foreground">Backup counts per stack, all peers.</p>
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
                      <span className="w-28 min-w-0 shrink truncate font-medium 2xl:w-36" title={s.stack}>{s.stack}</span>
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
      {forecastCard}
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
              Backups are off (no backup password) on {pwUnsetPeers.map((p) => peerName(p)).join(", ")} — stored size unknown there.
            </p>
          )}
        </div>
      )}
    </div>
  );

  const backupsPanel = (
    <div data-testid="backup-list-box" className="flex min-h-[320px] min-w-0 flex-col gap-3 2xl:min-h-0 2xl:flex-1">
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
      <Card className="flex min-h-[320px] min-w-0 flex-1 flex-col max-md:rounded-none max-md:border-x-0 max-md:shadow-none 2xl:min-h-0">
        <CardHeader className="shrink-0 pb-2">
          <div className="flex flex-wrap items-center gap-3">
            <CardTitle className="flex items-center gap-2">
              <HardDrive className="size-4 text-muted-foreground" aria-hidden />
              Backups by stack
            </CardTitle>
            <span data-testid="backupdash-count" className="text-xs text-muted-foreground">{filteredRows.length} of {allRows.length} backups</span>
            <div className="relative ml-auto w-full sm:w-72 2xl:w-96">
              <Search className="pointer-events-none absolute left-2.5 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" aria-hidden />
              <Input value={query} onChange={(e) => setQuery(e.target.value)} placeholder="Search stack, host, origin, id, date…" aria-label="Search backups" data-testid="backupdash-search" className="h-10 pl-9" />
            </div>
          </div>
          <p className="text-xs text-muted-foreground">Every backup stored on any host, grouped by stack. Restore, export or delete a backup right from here. A backup is one saved copy of a stack, holding its stack files and data volumes — restoring can pick which parts to put back. Restoring always saves a safety backup first — a copy of the current state, kept so you can go back.</p>
        </CardHeader>
        <CardContent className="flex min-h-0 flex-1 flex-col max-md:px-0">
          <DataTable<DashRow>
            testId="backups-rows"
            hidePagerBelowMd
            rows={filteredRows}
            rowKey={(r) => r.key}
            emptyLabel={query.trim() ? `No backups match “${query.trim()}”.` : "No backups yet — backups will appear here."}
            columns={[
              { id: "stack", header: "Stack", text: (r) => stackLabel(r), className: "w-[12%]" },
              { id: "when", header: "When", text: (r) => snapshotWhen(r.snap), className: "w-[18%]" },
              { id: "stored", header: "Stored on", text: (r) => `${r.repoLabel} ${r.snap.origin_peer ?? ""}`, className: "w-[15%]" },
              { id: "added", header: <span title="Data this backup added (shared data counts once)">New data</span>, text: (r) => sizeLabel(r.snap.data_added_bytes), className: "w-[9%]", hideBelowMd: true },
              { id: "processed", header: <span title="Total data examined to make this backup">Looked at</span>, text: (r) => sizeLabel(r.snap.total_bytes_processed ?? r.snap.size), className: "w-[10%]", hideBelowMd: true },
              { id: "safety", header: <span className="block max-w-full truncate" title="Safety backup">Safety</span>, headClassName: "overflow-hidden", text: (r) => (isSafetySnapshot(r.snap) ? "Safety backup" : "—"), className: "w-[9%]", hideBelowMd: true },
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
                  <TableCell><span className="block truncate" title={snapshotWhen(row.snap)}>{snapshotWhen(row.snap)}</span></TableCell>
                  <TableCell>
                    <span className="block truncate" title={row.repoPeer}>{row.repoLabel}</span>
                    {fromLabel && <span data-testid={`backupdash-from-${snapshotShortId(row.snap)}`} className="block text-[11px] text-muted-foreground">{fromLabel}</span>}
                  </TableCell>
                  <TableCell className="hidden md:table-cell"><span className="tabular-nums">{sizeLabel(row.snap.data_added_bytes)}</span></TableCell>
                  <TableCell className="hidden md:table-cell"><span className="tabular-nums">{sizeLabel(row.snap.total_bytes_processed ?? row.snap.size)}</span></TableCell>
                  <TableCell className="hidden md:table-cell">
                    {isSafetySnapshot(row.snap) ? <Badge variant="secondary" data-testid={`backupdash-safety-${snapshotShortId(row.snap)}`}>Safety backup</Badge> : <span className="text-muted-foreground">—</span>}
                  </TableCell>
                  <TableCell>{actionButtons(row)}</TableCell>
                </TableRow>
              );
            }}
          />
        </CardContent>
      </Card>
    </div>
  );

  const lastBackupShort = (p: BackupRow): string =>
    p.last_backup_at ? new Date(p.last_backup_at).toLocaleString(undefined, { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" }) : "never";
  const lastBackupLabel = (p: BackupRow): string => (p.last_backup_at ? new Date(p.last_backup_at).toLocaleString() : "never");
  const storedLabel = (p: BackupRow): string =>
    p.reachable && typeof p.repo_bytes === "number" ? fmtBytes(p.repo_bytes) : "unknown";

  const pruningPanel = (
    <div data-testid="backup-pruning" className="flex min-w-0 flex-col gap-3">
      <div className="rounded-md border p-3 text-xs leading-relaxed text-muted-foreground" data-testid="backup-pruning-explainer">
        <p className="font-medium text-foreground">How pruning works</p>
        <ul className="mt-1.5 list-disc space-y-1 pl-4">
          <li><span className="text-foreground">Prune now</span> applies this host&apos;s keep-the-newest setting separately for each stack: the newest backups stay, older ones are deleted. Safety backups (saved automatically before a restore) count toward the limit like any other backup. Backups stored on a host are pruned by <span className="text-foreground">that host&apos;s</span> setting — including backups that arrived from other hosts. Backups stored elsewhere keep their own host&apos;s setting.</li>
          <li><span className="text-foreground">Delete every backup on this host</span> is the real wipe: every backup stored on that host is deleted, then the empty space is reclaimed. There is no undo.</li>
        </ul>
      </div>
      {pruneDone && (
        <p data-testid="backup-prune-done" className="flex items-start gap-2 rounded-md border border-emerald-500/40 bg-emerald-500/10 p-2 text-xs text-emerald-900 dark:text-emerald-200">
          <Check className="mt-px size-3.5 shrink-0" aria-hidden /><span>{pruneDone}</span>
        </p>
      )}
      {pruneError && <p data-testid="backup-prune-error" className="rounded-md border border-destructive/50 bg-destructive/5 p-2 text-xs text-destructive">{pruneError}</p>}
      {forgetDone && (
        <p data-testid="backup-forgetall-done" className="flex items-start gap-2 rounded-md border border-emerald-500/40 bg-emerald-500/10 p-2 text-xs text-emerald-900 dark:text-emerald-200">
          <Check className="mt-px size-3.5 shrink-0" aria-hidden /><span>{forgetDone}</span>
        </p>
      )}
      {forgetError && <p data-testid="backup-forgetall-error" className="rounded-md border border-destructive/50 bg-destructive/5 p-2 text-xs text-destructive">{forgetError}</p>}
      <div className="min-w-0 rounded-md border">
        <div className="hidden grid-cols-[minmax(0,1fr)_5rem_6rem_9.5rem_7rem_auto] items-center gap-x-3 border-b px-3 py-2 text-[11px] font-medium uppercase tracking-wide text-muted-foreground lg:grid" aria-hidden>
          <span>Host</span><span className="text-right">Backups</span><span className="text-right">Stored</span><span className="text-right">Last backup</span><span>State</span><span />
        </div>
        {peers.map((p) => {
          const label = peerName(p);
          const pslug = slug(p.hostname?.trim() || p.peer);
          const blocked = pruneTitle(p);
          const meta = `${p.snapshots} backup${p.snapshots === 1 ? "" : "s"} · ${storedLabel(p)} · last ${p.last_backup_at ? lastBackupShort(p) : "never"}`;
          const busyDisabled = blocked !== null || pruneBusyPeer !== null || forgetBusyPeer !== null;
          const pruneBtn = (
            <Button size="sm" variant="outline" disabled={busyDisabled}
              title={blocked ?? `Prune backups on ${label} (keep the newest only)`}
              aria-label={blocked ?? `Prune backups on ${label} (keep the newest only)`}
              data-testid={pruneTestId(p)}
              onClick={() => { setPruneError(null); setPruneDone(null); setPruneTarget(p); }}
              className="min-h-10 shrink-0 px-2 text-xs [@media(pointer:coarse)]:min-h-11 sm:px-3">
              {pruneBusyPeer === p.peer ? <Loader2 className="size-3.5 shrink-0 animate-spin" aria-hidden /> : <Scissors className="size-3.5 shrink-0" aria-hidden />}
              <span className="hidden sm:inline">Prune now</span><span className="sm:hidden">Prune</span>
            </Button>
          );
          const forgetBtn = (
            <Button size="sm" variant="destructive" disabled={busyDisabled}
              title={blocked ?? `Delete every backup stored on ${label}`}
              aria-label={blocked ?? `Delete every backup stored on ${label}`}
              data-testid={forgetTestId(p)}
              onClick={() => { setForgetError(null); setForgetDone(null); setForgetTarget(p); }}
              className="min-h-10 shrink-0 px-2 text-xs [@media(pointer:coarse)]:min-h-11 sm:px-3">
              {forgetBusyPeer === p.peer ? <Loader2 className="size-3.5 shrink-0 animate-spin" aria-hidden /> : <Trash2 className="size-3.5 shrink-0" aria-hidden />}
              <span className="hidden sm:inline">Delete all backups</span><span className="sm:hidden">Delete all</span>
            </Button>
          );
          return (
            <div key={p.peer} data-testid={`backup-pruning-row-${pslug}`} className="border-b px-3 py-2.5 last:border-b-0">
              <div className="grid items-center gap-x-3 gap-y-1 grid-cols-[minmax(0,1fr)_auto] lg:grid-cols-[minmax(0,1fr)_5rem_6rem_9.5rem_7rem_auto]">
                <div className="min-w-0 lg:contents">
                  <div className="flex min-w-0 items-center gap-2 lg:contents">
                    <span className="min-w-0 truncate text-sm font-medium" title={`${label}${p.isSelf ? " (this peer)" : ""}`}>{label}{p.isSelf && <span className="ml-1.5 text-xs font-normal text-muted-foreground">(this peer)</span>}</span>
                    <span className="lg:col-start-5 lg:row-start-1"><Badge variant={p.reachable ? "secondary" : "outline"} className="shrink-0 whitespace-nowrap" data-testid={`backup-pruning-state-${pslug}`}>{p.reachable ? (p.password_set ? "backups on" : "no password") : "offline"}</Badge></span>
                  </div>
                  <p className="mt-0.5 truncate text-xs text-muted-foreground lg:hidden" title={meta}>{meta}</p>
                </div>
                <span className="hidden whitespace-nowrap text-right text-sm tabular-nums lg:col-start-2 lg:row-start-1 lg:block">{p.snapshots}</span>
                <span className="hidden whitespace-nowrap text-right text-sm tabular-nums lg:col-start-3 lg:row-start-1 lg:block">{storedLabel(p)}</span>
                <span className="hidden whitespace-nowrap text-right text-sm tabular-nums lg:col-start-4 lg:row-start-1 lg:block" title={lastBackupLabel(p)}>{lastBackupShort(p)}</span>
                <span className="flex shrink-0 flex-nowrap items-center gap-2 lg:col-start-6 lg:row-start-1">{pruneBtn}{forgetBtn}</span>
              </div>
              {p.error && <p className="mt-1.5 text-[11px] text-destructive">{p.error}</p>}
            </div>
          );
        })}
      </div>
    </div>
  );

  const incOptions: { id: DefaultsForm["inc"]; label: string; title: string }[] = [
    { id: "unset", label: "Host default", title: "Don't set a default here — the host's own setting applies." },
    { id: "yes", label: "Yes", title: "New backups include data volumes unless a run says otherwise." },
    { id: "no", label: "No", title: "New backups are files-only (no data volumes) unless a run says otherwise." },
  ];

  const defaultsPanel = (
    <div data-testid="backup-defaults" className="flex min-w-0 flex-col gap-3">
      <p className="text-xs leading-relaxed text-muted-foreground" data-testid="backup-defaults-intro">
        Defaults for new backups saved on this host: how many backups to keep, where they are stored, and whether data volumes are included. A stack&apos;s own settings override these. Defaults never move backups already stored on another host.
      </p>
      {peers.map((p) => {
        const label = peerName(p);
        const pslug = slug(p.hostname?.trim() || p.peer);
        const echo = defaultsByPeer[p.peer];
        const form = defForms[p.peer] ?? { keep: "", dest: "", inc: "unset" as const };
        const loadErr = defaultsLoadError[p.peer];
        const busy = defBusyPeer === p.peer;
        const setForm = (patch: Partial<DefaultsForm>) => setDefForms((prev) => ({ ...prev, [p.peer]: { ...form, ...patch } }));
        return (
          <Card key={p.peer} className="shrink-0 max-md:rounded-none max-md:border-x-0 max-md:shadow-none" data-testid={`backup-defaults-card-${pslug}`}>
            <CardHeader className="pb-1 pt-4">
              <div className="flex flex-wrap items-center gap-2">
                <CardTitle className="text-sm">{label}{p.isSelf && <span className="ml-1.5 text-xs font-normal text-muted-foreground">(this peer)</span>}</CardTitle>
                <Badge variant="secondary" data-testid={`backup-defaults-state-${pslug}`}>{p.reachable ? (p.password_set ? "backups on" : "backups off") : "offline"}</Badge>
              </div>
              {p.reachable && !p.password_set && (
                <p className="text-xs text-muted-foreground" data-testid={`backup-defaults-pwoff-${pslug}`}>
                  Backups are off on this host until a password is set — defaults apply once set.
                </p>
              )}
              {!p.reachable && (
                <p className="text-xs text-muted-foreground" data-testid={`backup-defaults-offline-${pslug}`}>
                  This host is offline — its defaults cannot be read or changed right now.
                </p>
              )}
            </CardHeader>
            <CardContent className="flex flex-col gap-3 pb-4">
              {loadErr ? (
                <p className="rounded-md border border-destructive/50 bg-destructive/5 p-2 text-xs text-destructive" data-testid={`backup-defaults-loaderror-${pslug}`}>{loadErr}</p>
              ) : !echo ? (
                <p className="flex items-center gap-2 text-xs text-muted-foreground" data-testid={`backup-defaults-loading-${pslug}`}><Loader2 className="size-3.5 animate-spin" aria-hidden /> Loading defaults…</p>
              ) : (
                <>
                  <div className="grid gap-3 sm:grid-cols-2">
                    <label className="flex min-w-0 flex-col gap-1 text-xs font-medium" data-testid={`backup-defaults-keepwrap-${pslug}`}>
                      <span>Keep the newest</span>
                      <Input type="number" min={1} max={365} inputMode="numeric" value={form.keep}
                        disabled={busy || !p.reachable}
                        placeholder={echo.effective_keep > 0 ? String(echo.effective_keep) : undefined}
                        aria-label={`Number of newest backups to keep on ${label}`} data-testid={`backup-defaults-keep-${pslug}`}
                        onChange={(e) => setForm({ keep: e.target.value })}
                        className="h-10 [@media(pointer:coarse)]:h-11" />
                      <span className="text-[11px] font-normal text-muted-foreground tabular-nums" data-testid={`backup-defaults-keepnote-${pslug}`}>
                        {form.keep.trim() === "" ? `unset — keeping the newest ${echo.effective_keep} (host setting ${echo.env_keep})` : `keeping the newest ${form.keep.trim()} when saved`}
                      </span>
                    </label>
                    <label className="flex min-w-0 flex-col gap-1 text-xs font-medium" data-testid={`backup-defaults-destwrap-${pslug}`}>
                      <span>Destination</span>
                      <select value={form.dest} disabled={busy || !p.reachable}
                        aria-label={`Destination for ${label}`} data-testid={`backup-defaults-dest-${pslug}`}
                        onChange={(e) => setForm({ dest: e.target.value })}
                        className="h-10 rounded-md border border-input bg-background px-2 text-sm [@media(pointer:coarse)]:h-11">
                        <option value="">This host</option>
                        {peers.filter((x) => x.peer !== p.peer).map((x) => {
                          const st = destChipState(x);
                          const xl = destPeerLabel(x);
                          return (
                            <option key={x.peer} value={x.peer} disabled={!p.reachable || st.disabled} title={st.title}>
                              {xl}{!p.reachable || !st.disabled ? "" : " — unavailable"}
                            </option>
                          );
                        })}
                      </select>
                      <span className="text-[11px] font-normal text-muted-foreground">Where new backups from this host are stored.</span>
                    </label>
                  </div>
                  <div className="flex flex-wrap items-center gap-2" data-testid={`backup-defaults-incwrap-${pslug}`}>
                    <span className="text-xs font-medium">Include data volumes</span>
                    {incOptions.map((o) => (
                      <Button key={o.id} size="sm" variant={form.inc === o.id ? "default" : "outline"} disabled={busy || !p.reachable}
                        title={o.title} aria-pressed={form.inc === o.id}
                        data-testid={`backup-defaults-inc-${pslug}-${o.id}`}
                        onClick={() => setForm({ inc: o.id })}
                        className="min-h-10 px-3 text-xs [@media(pointer:coarse)]:min-h-11">
                        {o.label}
                      </Button>
                    ))}
                  </div>
                  <p className="text-[11px] text-muted-foreground tabular-nums" data-testid={`backup-defaults-echo-${pslug}`}>
                    Now: keep {echo.retention_keep > 0 ? echo.retention_keep : "unset"} · effective {echo.effective_keep} (host env {echo.env_keep})
                    {" · "}destination {echo.destination ? destPeerLabel(peers.find((x) => x.peer === echo.destination) ?? ({ peer: echo.destination, hostname: echo.destination } as BackupPeerSummary)) : "this host"}
                    {" · "}volumes {echo.include_volumes === undefined ? "host default" : echo.include_volumes ? "yes" : "no"}
                  </p>
                  <div className="flex flex-wrap items-center gap-2">
                    <Button size="sm" disabled={busy || !p.reachable} data-testid={`backup-defaults-save-${pslug}`}
                      onClick={() => void saveDefaultsFor(p)}
                      className="min-h-10 px-3 text-xs [@media(pointer:coarse)]:min-h-11">
                      {busy ? <Loader2 className="size-3.5 animate-spin" aria-hidden /> : null}Save defaults
                    </Button>
                    <Button size="sm" variant="outline" disabled={busy || !p.reachable} data-testid={`backup-defaults-reset-${pslug}`}
                      onClick={() => void saveDefaultsFor(p, true)}
                      className="min-h-10 px-3 text-xs [@media(pointer:coarse)]:min-h-11">
                      Reset to host defaults
                    </Button>
                    <span className="text-[11px] text-muted-foreground">Reset clears every field here; the host's own setting applies again.</span>
                  </div>
                  {defDone[p.peer] && <p className="flex items-start gap-2 rounded-md border border-emerald-500/40 bg-emerald-500/10 p-2 text-xs text-emerald-900 dark:text-emerald-200" data-testid={`backup-defaults-done-${pslug}`}><Check className="mt-px size-3.5 shrink-0" aria-hidden /><span>{defDone[p.peer]}</span></p>}
                  {defError[p.peer] && <p className="rounded-md border border-destructive/50 bg-destructive/5 p-2 text-xs text-destructive" data-testid={`backup-defaults-error-${pslug}`}>{defError[p.peer]}</p>}
                </>
              )}
            </CardContent>
          </Card>
        );
      })}
    </div>
  );

  return (
    <div data-testid="backups" className="flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto pb-3 max-md:px-3 2xl:overflow-hidden">
      {wide ? (
        <div data-testid="backup-wide-layout" className="grid gap-3 2xl:min-h-0 2xl:flex-1 2xl:grid-cols-[minmax(0,1fr)_minmax(0,2fr)] 2xl:overflow-hidden">
          <div className="min-w-0 2xl:min-h-0 2xl:overflow-y-auto 2xl:pb-1 2xl:pr-1">{statsPanel}</div>
          <div data-testid="backup-list-boxwrap" className="flex min-w-0 flex-col 2xl:min-h-0 2xl:overflow-hidden">
            <Tabs value={wideTab} onValueChange={(v) => setWideTab(v as typeof wideTab)} data-testid="backup-wide-tabs" className="flex min-h-0 flex-1 flex-col">
              <TabsList className="h-auto shrink-0 flex-wrap justify-start gap-1 p-1" aria-label="Backup pages">
                <TabsTrigger value="backups" data-testid="backup-tab-backups" className={triggerCls}>Backups</TabsTrigger>
                <TabsTrigger value="pruning" data-testid="backup-tab-pruning" className={triggerCls}>Pruning</TabsTrigger>
                <TabsTrigger value="defaults" data-testid="backup-tab-defaults" className={triggerCls}>Defaults</TabsTrigger>
              </TabsList>
              <TabsContent value="backups" forceMount className="mt-3 flex min-h-0 flex-1 flex-col data-[state=inactive]:hidden">{backupsPanel}</TabsContent>
              <TabsContent value="pruning" forceMount className="mt-3 min-h-0 flex-1 overflow-y-auto data-[state=inactive]:hidden">{pruningPanel}</TabsContent>
              <TabsContent value="defaults" forceMount className="mt-3 min-h-0 flex-1 overflow-y-auto data-[state=inactive]:hidden">{defaultsPanel}</TabsContent>
            </Tabs>
          </div>
        </div>
      ) : (
        <Tabs value={narrowTab} onValueChange={(v) => setNarrowTab(v as typeof narrowTab)} data-testid="backup-narrow-tabs" className="flex min-h-0 flex-1 flex-col">
          <TabsList className="sticky top-0 z-10 h-auto shrink-0 flex-wrap justify-start gap-1 p-1" aria-label="Backup pages">
            <TabsTrigger value="stats" data-testid="backup-tab-stats" className={triggerCls}>Stats</TabsTrigger>
            <TabsTrigger value="backups" data-testid="backup-tab-backups" className={triggerCls}>Backups</TabsTrigger>
            <TabsTrigger value="pruning" data-testid="backup-tab-pruning" className={triggerCls}>Pruning</TabsTrigger>
            <TabsTrigger value="defaults" data-testid="backup-tab-defaults" className={triggerCls}>Defaults</TabsTrigger>
          </TabsList>
          <TabsContent value="stats" forceMount className="mt-3 data-[state=inactive]:hidden">{statsPanel}</TabsContent>
          <TabsContent value="backups" forceMount className="mt-3 flex min-h-0 flex-col data-[state=inactive]:hidden">{backupsPanel}</TabsContent>
          <TabsContent value="pruning" forceMount className="mt-3 data-[state=inactive]:hidden">{pruningPanel}</TabsContent>
          <TabsContent value="defaults" forceMount className="mt-3 data-[state=inactive]:hidden">{defaultsPanel}</TabsContent>
        </Tabs>
      )}

      {restoreTarget && (
        <ConfirmDestructive open={true} testId="backupdash-restore-confirm"
          title={`Restore backup from ${snapshotWhen(restoreTarget.snap)}?`}
          consequences={restoreConsequences(restoreTarget)}
          irreversible=""
          confirmDisabled={restoreTickedCount(restoreTarget.snap, restoreFiles, restoreVolumes, restoreFileItems, restoreVolumeItems) === 0}
          extra={(
            <div>
              <RestorePartsPicker snap={restoreTarget.snap} adopted={restoreEstimate?.adopted === true} checkoutPath={restoreEstimate ? checkoutPathFromNotes(restoreEstimate.notes) : null} volumeNames={restoreEstimate ? (Array.isArray(restoreEstimate.volumes) ? restoreEstimate.volumes : []).map((v) => v.name || v.full).filter(Boolean) : []} currentFilesBytes={restoreEstimate?.files_bytes ?? null} currentFiles={restoreEstimate?.files ?? null} currentVolumes={restoreEstimate?.volumes ?? null} skipSafety={skipSafety} filesSelected={restoreFiles} volumesSelected={restoreVolumes} fileItems={restoreFileItems} volumeItems={restoreVolumeItems} onFiles={setRestoreFiles} onVolumes={setRestoreVolumes} onFileItems={setRestoreFileItems} onVolumeItems={setRestoreVolumeItems} testIdPrefix="backupdash-restore-parts" />
              <p className="mt-3.5 rounded-md border border-destructive/25 bg-destructive/5 px-3 py-2 text-sm font-medium text-destructive" data-testid="backupdash-restore-confirm-safety">{skipSafety ? SKIP_WARNING : SAFETY_LINE}</p>
            <div className="mt-3.5 rounded-md border p-3">
              <label className="flex min-h-10 cursor-pointer items-start gap-2.5 text-sm max-md:min-h-11 [@media(pointer:coarse)]:min-h-11" data-testid="backupdash-restore-skip-label">
                <Checkbox checked={skipSafety} onCheckedChange={(v) => setSkipSafety(v === true)} data-testid="backupdash-restore-skip-safety" className="mt-0.5" />
                <span className="min-w-0">
                  <span className="font-medium leading-snug">Skip the safety backup</span>
                  <span className="block text-xs leading-snug text-muted-foreground">Restore without first saving a safety backup of the current state. Faster, but there will be no backup to roll back to.</span>
                </span>
              </label>
              {skipSafety && (
                <p data-testid="backupdash-restore-skip-warning" className="mt-2 flex items-start gap-2 rounded-md border border-destructive/25 bg-destructive/5 px-3 py-2 text-sm font-medium text-destructive">
                  <ShieldAlert className="mt-0.5 size-4 shrink-0" aria-hidden />
                  <span>No safety backup will be taken — the current state is overwritten and cannot be brought back.</span>
                </p>
              )}
            </div>
            </div>
          )}
          acknowledgeLabel={`I understand — restore the backup from ${snapshotWhen(restoreTarget.snap)} (${snapshotShortId(restoreTarget.snap)}).`}
          acknowledgeTestId="backupdash-restore-confirm-ack" confirmLabel="Restore"
          confirmTestId="backupdash-restore-confirm-btn" cancelTestId="backupdash-restore-confirm-cancel"
          onConfirm={() => void doRestore()} onCancel={() => { restoreTargetRef.current = null; setRestoreEstimate(null); setRestoreTarget(null); setSkipSafety(false); setRestoreFiles(true); setRestoreVolumes(true); setRestoreFileItems(null); setRestoreVolumeItems(null); }} />
      )}
      {deleteTarget && (
        <ConfirmDestructive open={true} testId="backupdash-delete-confirm"
          title={`Delete the backup from ${snapshotWhen(deleteTarget.snap)}?`}
          consequences={deleteConsequences(deleteTarget.snap, repoSectionLabel(deleteTarget), deleteTarget.stack)}
          irreversible={`This backup is permanently deleted from ${deleteRepoHostLabel(repoSectionLabel(deleteTarget))}. It cannot be restored afterwards.`}
          acknowledgeLabel={`I understand — delete the backup from ${snapshotWhen(deleteTarget.snap)}.`}
          acknowledgeTestId="backupdash-delete-confirm-ack" confirmLabel="Delete"
          confirmTestId="backupdash-delete-confirm-btn" cancelTestId="backupdash-delete-confirm-cancel"
          onConfirm={() => void doDelete()} onCancel={() => setDeleteTarget(null)} />
      )}
      {pruneTarget && (
        <ConfirmDestructive open={true} testId="backup-prune-confirm"
          title={`Prune backups on ${peerName(pruneTarget)}?`}
          consequences={pruneConsequences(pruneTarget)}
          irreversible={`Deleted backups on ${peerName(pruneTarget)} cannot be restored afterwards.`}
          acknowledgeLabel={`I understand — prune backups on ${peerName(pruneTarget)}.`}
          acknowledgeTestId="backup-prune-confirm-ack" confirmLabel="Prune now"
          confirmTestId="backup-prune-confirm-btn" cancelTestId="backup-prune-confirm-cancel"
          onConfirm={() => void doPrune()} onCancel={() => setPruneTarget(null)} />
      )}
      {forgetTarget && (
        <ConfirmDestructive open={true} testId="backup-forgetall-confirm"
          title={`Delete every backup on ${peerName(forgetTarget)}?`}
          consequences={forgetConsequences(forgetTarget)}
          irreversible="Every backup stored here is permanently deleted and cannot be restored afterwards — this cannot be undone."
          acknowledgeLabel={`I understand — delete every backup stored on ${peerName(forgetTarget)}.`}
          acknowledgeTestId="backup-forgetall-confirm-ack" confirmLabel="Delete every backup"
          confirmTestId="backup-forgetall-confirm-btn" cancelTestId="backup-forgetall-confirm-cancel"
          onConfirm={() => void doForgetAll()} onCancel={() => setForgetTarget(null)} />
      )}
    </div>
  );
}

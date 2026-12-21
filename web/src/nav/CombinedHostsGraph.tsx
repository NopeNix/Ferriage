import { useMemo, useState } from "react";
import { Loader2 } from "lucide-react";
import { CartesianGrid, Line, LineChart, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts";
import type { PeerStatsSample } from "../api/types";
import { fmtPct } from "./statsfmt";
import { clickSelection, filterByQuery, isAllVisible } from "./selection";
import { RANGE_PRESETS } from "./statsCharts";
import { Input } from "../components/ui/input";
import { Button } from "../components/ui/button";

/** Session 359 operator round-8 (supersedes 357 small multiples;
 *  restores the 349/355 combined overlay): ONE graph block above
 *  the Peers table, 4 metric panels (CPU % / MEM % / IO B/s /
 *  NET B/s), ONE LINE PER HOST per panel, ONE shared legend on
 *  the RIGHT. Pure prep from series ALREADY fetched by the page
 *  mesh query (PeerMeshPeer.stats_history) + self history — no
 *  new endpoints, no per-peer fetches.
 *
 *  Why the overlay failed live (measured 350/356): mesh history
 *  windows differ wildly (self spans the full axis; peers end in
 *  12–60 samples at the right edge) and union buckets left nulls
 *  wherever a host had no sample in a bucket, so most lines broke
 *  into a tick and hover listed only self. Fixes (all here):
 *   - Alignment: union timestamp grid; each host's LATEST sample
 *     is carried forward ONLY WITHIN its own data window
 *     (first..last sample, inclusive) — nearest-previous within
 *     window. Never before first / after last, never invented
 *     beyond the window, so short-window hosts are continuous
 *     across exactly their window and tooltips list every
 *     in-window host. Decimation to <=160/host/metric happens
 *     FIRST (rates on the host's own full series), then align.
 *   - Lines: stroke-only (fill none, dot false), strokeWidth 2,
 *     strokeOpacity 1, this-peer drawn FIRST (bottom layer),
 *     other hosts in listed order on top (355 order kept).
 *   - Legend rescue: right-legend entries are buttons — hover
 *     isolates that host (others dimmed to 0.15), leave restores;
 *     click toggles that host on/off (hidden hosts leave graph
 *     and tooltip). This is how any single host is inspected in
 *     the overlay.
 *  Hosts with no history are omitted from lines and legend.
 *  Colour: stable palette by listed order (self first as passed
 *  in); same host colour in all panels. Small-multiples code from
 *  357 (buildPerHostMinis/MiniSparkline) removed with the revert.
 *
 *  Session 361 round-9 (tester-360 V2 FAIL): window alignment.
 *  Self history arrives via PeerList peerStatsRange() unbounded
 *  (10000 samples / 22d live) while mesh peers carry only the
 *  latest 12-60 samples, so the union axis spanned 22d and peers
 *  collapsed into the last buckets. Fix, prep-local: chart window
 *  starts at the earliest first-sample among NON-SELF hosts; the
 *  self series only is filtered to >= that start BEFORE rates/
 *  decimation (<=160 within window retained). Others unchanged,
 *  carry-forward retained, never extended beyond own first/last
 *  (self entirely before the window is omitted like empty hosts).
 *  Fallback: no non-self history -> self window as before.
 *
 *  Session 363 round-10 (tester-362 W1/W2/W3): INTERSECTION window
 *  supersedes the round-9 min-first bound. Window = [max(first-ts
 *  over hosts with history incl. self), max(last-ts)] — the span
 *  where every included host has data. ALL hosts filtered to it
 *  (rates on own full series first, then filter points, decimate).
 *  Short hosts (snake-b/c/d, 12 samples) now span the axis instead
 *  of hugging the right edge; mid-window tooltip lists ALL hosts.
 *  Empty intersection (disjoint windows): fallback = window of the
 *  host with the latest last-ts (most-recent window); others filter
 *  out if disjoint. Single host -> its own window (same formula).
 *  Self freshness is PeerList-side (bounded peerStatsRange poll).
 *
 *  Session 375 retry13 (operator direction): SYNCHRONIZED CROSSHAIR.
 *  Session 377 retry14 (operator round-11, supersedes 365/373): LOAD
 *  follows the MAIN selected range and joins the sync group. All 5
 *  panels (CPU/MEM/IO/NET/LOAD) share one Recharts syncId +
 *  syncMethod="value" over the SAME buildPerHostGraph rows array
 *  (load1 already carried as hN__load from each host's range-series
 *  history — range samples carry load1, verified live session 377;
 *  range-failed hosts fall back to mesh stats_history in PeerList,
 *  same prep path, in-window only). Hovering one panel draws the
 *  tooltip + cursor at the SAME timestamp in the other four.
 *  "value" (not the "index" default): every panel plots the SAME
 *  rows array (identical category sequence by construction — XAxis
 *  dataKey="ts"), so syncing on the hovered category VALUE lands on
 *  the same instant even where a panel's filled rows were filtered.
 *  The 365/373 trailing-window LOAD design (1m/5m/10m buttons,
 *  buildLoadPanelGraph mesh-source trailing domain, loadPanel prop)
 *  is REMOVED — dead code deleted session 377. */

export const COMBINED_MAX_POINTS = 160;

/** Session 365 round-9: panels 20% taller (was h-28 = 112px). */
export const COMBINED_PANEL_HEIGHT_PX = 112 * 1.2;

/** Session 375 retry13 / 377 retry14: shared Recharts sync group for
 *  ALL 5 panels (CPU/MEM/IO/NET/LOAD) — see the file-header note.
 *  "value" syncs on the XAxis category (`ts`): every panel receives
 *  the identical `rows` array from buildPerHostGraph, so the hovered
 *  timestamp exists verbatim in each receiving chart. */
export const COMBINED_SYNC_ID = "combined-hosts-graph";
export const COMBINED_SYNC_METHOD: "value" = "value";


/** 1000-based SI rate, thresholds at 1000^n, 1 decimal trimmed. */
export function formatRate(bytesPerSec: number): string {
  const units = ["B/s", "KB/s", "MB/s", "GB/s"];
  if (!Number.isFinite(bytesPerSec) || bytesPerSec <= 0) return "0 B/s";
  let v = bytesPerSec;
  let u = 0;
  while (v >= 1000 && u < units.length - 1) { v /= 1000; u++; }
  const r = Math.round(v * 10) / 10;
  const s = Number.isInteger(r) ? String(r) : r.toFixed(1);
  return `${s} ${units[u]}`;
}

export function formatGiB(bytes: number): string {
  return `${(bytes / 1024 ** 3).toFixed(1)} GiB`;
}

export const HOST_COLORS = [
  "#6366f1", "#0ea5e9", "#10b981", "#f59e0b", "#ec4899", "#8b5cf6",
  "#14b8a6", "#f97316", "#84cc16", "#e11d48", "#06b6d4", "#78716c",
];

export type PerHostSeries = { key: string; label?: string; isSelf?: boolean; history: PeerStatsSample[]; fallback?: boolean };

/** Session 369 (WP-7 graph time-range, spec 3.4): the selected
 *  window is the axis frame. Every host's series is clipped to
 *  it (carry-in anchor + in-window carry-forward retained);
 *  hosts with no in-frame point drop. Absent frame = today's
 *  intersection behaviour, byte-identical for existing callers. */
export type GraphFrame = { startISO: string; endISO: string; label?: string };

/** Session 369 (spec 3.3): combined step math — server thinning
 *  to ~160 points/host, NOT the detail view's <=600 steps.
 *  step = max(5, ceil(spanSec/160)): 15m=6, 1h=23, 6h=135,
 *  24h=540, 7d=3780; custom spans use the same formula. */
export function combinedStep(spanSec: number): number {
  return Math.max(5, Math.ceil(spanSec / 160));
}

/** Session 369 (spec 3.2/3.4): combined presets = first five
 *  RANGE_PRESETS spans (imported read-only from statsCharts,
 *  no copied table) + an ephemeral 24h default on mount. */
export const COMBINED_RANGE_PRESETS = RANGE_PRESETS.slice(0, 5);
export const COMBINED_DEFAULT_PRESET = "24h";
export const COMBINED_MAX_SPAN_MS = 7 * 24 * 3600_000;

export type CombinedRangeSelection =
  | { kind: "preset"; id: string }
  | { kind: "custom"; startISO: string; endISO: string };

/** Resolve a selection to exact fetch params at instant `now`
 *  (spec 3.3/3.4). Trailing presets: until = now. Custom: ends
 *  in the future clamp to now (honest effective window). */
export function combinedRangeArgs(sel: CombinedRangeSelection, now: Date): { since: string; until: string; step: number; spanSec: number } {
  if (sel.kind === "preset") {
    const p = COMBINED_RANGE_PRESETS.find((x) => x.id === sel.id) ?? COMBINED_RANGE_PRESETS[3]!;
    const until = now.toISOString();
    return { since: new Date(now.getTime() - p.spanSec * 1000).toISOString(), until, step: combinedStep(p.spanSec), spanSec: p.spanSec };
  }
  let end = Date.parse(sel.endISO);
  if (!Number.isFinite(end) || end > now.getTime()) end = now.getTime();
  const start = Date.parse(sel.startISO);
  const spanSec = Math.max(0, Math.round((end - start) / 1000));
  return { since: new Date(start).toISOString(), until: new Date(end).toISOString(), step: combinedStep(spanSec), spanSec };
}

/** Session 369 (spec 3.4 custom validation): both datetimes must
 *  parse, start < end, span <= 7d. Returns the honest inline
 *  error text, or null when valid. Never triggers a fetch. */
export function validateCombinedCustom(startLocal: string, endLocal: string): string | null {
  const start = new Date(startLocal).getTime();
  const end = new Date(endLocal).getTime();
  if (!Number.isFinite(start) || !Number.isFinite(end)) return "Enter both a start and an end date/time.";
  if (start >= end) return "Start must be before end.";
  if (end - start > COMBINED_MAX_SPAN_MS) return "Custom windows can span at most 7 days";
  return null;
}

/** datetime-local value (local time) for an instant — custom
 *  form defaults (preset end - 6h .. preset end). */
export function toLocalInputValue(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

export type HostMeta = { id: string; key: string; label: string; isSelf: boolean; color: string; fallback?: boolean };

export type PerHostRow = {
  ts: string;
  [k: string]: string | number | undefined;
};

export type PerHostGraph = { hosts: HostMeta[]; rows: PerHostRow[]; bucketCount: number; windowStart?: string; windowEnd?: string; windowSpanMs?: number };

/** Even decimation preserving first+last; step = ceil(n/max). */
export function decimateSeries<T>(arr: readonly T[], max: number): T[] {
  if (max <= 0 || arr.length <= max) return [...arr];
  const step = arr.length / max;
  const out: T[] = [];
  for (let i = 0; i < max; i++) out.push(arr[Math.floor(i * step)]);
  if (out[out.length - 1] !== arr[arr.length - 1]) out[out.length - 1] = arr[arr.length - 1];
  return out;
}

function ratesFor(h: PeerStatsSample[]) {
  return h.map((s, i, arr) => {
    if (i === 0) return { net: undefined as number | undefined, io: undefined as number | undefined };
    const prev = arr[i - 1];
    const dt = (Date.parse(s.ts) - Date.parse(prev.ts)) / 1000;
    if (!(dt > 0)) return { net: undefined, io: undefined };
    return {
      net: Math.max(0, (s.net_rx_bytes - prev.net_rx_bytes + (s.net_tx_bytes - prev.net_tx_bytes)) / dt),
      io: Math.max(0, (s.disk_read_bytes - prev.disk_read_bytes + (s.disk_write_bytes - prev.disk_write_bytes)) / dt),
    };
  });
}

type Pt = { t: number; cpu: number; mem: number | undefined; memBytes: number | undefined; load: number | undefined; io: number | undefined; net: number | undefined };

/** Union-grid prep with in-window carry-forward (nearest-previous
 *  within the host's [first,last] window). Decimation (≤160
 *  points/host, rates on own full series first) happens before
 *  alignment. A bucket row carries a host's field iff the bucket
 *  time lies inside that host's decimated window; the value is
 *  the host's latest decimated sample at or before the bucket.
 *  Before-first / after-last stays undefined (absent, not null) —
 *  lines only exist across their own window. Empty rows dropped. */
export function buildPerHostGraph(peers: PerHostSeries[], maxPoints = COMBINED_MAX_POINTS, frame?: GraphFrame): PerHostGraph {
  // Per-host [first,last] over finite timestamps (history already sorted live).
  type Span = { p: PerHostSeries; first: number; last: number };
  const spans: Span[] = [];
  for (const p of peers) {
    let first = Infinity, last = -Infinity;
    for (const smp of p.history) { const t = Date.parse(smp.ts); if (Number.isFinite(t)) { if (t < first) first = t; if (t > last) last = t; } }
    if (Number.isFinite(first)) spans.push({ p, first, last });
  }
  if (spans.length === 0) return { hosts: [], rows: [], bucketCount: 0 };
  // Session 369 frame mode (spec 3.4): the SELECTED window is the
  // axis — a fallback host carrying only minutes must not
  // re-collapse it (the 362 failure mode). Intersection below is
  // kept ONLY for the no-frame path (existing tests byte-equal).
  const frameStart = frame ? Date.parse(frame.startISO) : NaN;
  const frameEnd = frame ? Date.parse(frame.endISO) : NaN;
  const hasFrame = Number.isFinite(frameStart) && Number.isFinite(frameEnd) && frameEnd > frameStart;
  // Intersection window [maxFirst, maxLast]; empty -> most-recent host's window.
  let winStart = Math.max(...spans.map((x) => x.first));
  let winEnd = Math.max(...spans.map((x) => x.last));
  if (winStart > winEnd) {
    const recent = spans.reduce((a, b) => (b.last > a.last ? b : a));
    winStart = recent.first; winEnd = recent.last;
  }
  if (hasFrame) { winStart = frameStart; winEnd = frameEnd; }
  // Filter ALL hosts to intersection (rates computed on own full series
  // below, then points filtered). Hosts with no in-window sample drop.
  const bounded: Array<{ p: PerHostSeries; pts: Pt[] }> = [];
  for (const { p } of spans) {
    const r = ratesFor(p.history);
    const all = p.history
      .map((smp, idx) => ({ t: Date.parse(smp.ts), cpu: smp.cpu_percent, mem: fmtPct(smp.mem_used_bytes, smp.mem_total_bytes) ?? undefined, memBytes: smp.mem_used_bytes, load: smp.load1, io: r[idx].io, net: r[idx].net }))
      .filter((pt) => Number.isFinite(pt.t));
    const ptsIn = all.filter((pt) => pt.t >= winStart && pt.t <= winEnd);
    if (ptsIn.length === 0) continue;
    // Carry-in anchor (359 semantics): latest pre-window sample so a
    // host whose own window covers winStart shows its value from the
    // first bucket (never invented: it is the host's real latest sample,
    // and its own window extends past winStart by construction here).
    const anchor = [...all].reverse().find((pt) => pt.t < winStart);
    bounded.push({ p, pts: anchor ? [anchor, ...ptsIn] : ptsIn });
  }
  if (bounded.length === 0) return { hosts: [], rows: [], bucketCount: 0 };
  const min = winStart, max = winEnd;
  const hosts: HostMeta[] = bounded.map(({ p }, i) => ({
    id: `h${i}`, key: p.key, label: p.label || p.key,
    isSelf: p.isSelf ?? p.key === "self", color: HOST_COLORS[i % HOST_COLORS.length],
    fallback: p.fallback ?? undefined,
  }));
  const width = max > min ? Math.max(1000, (max - min) / Math.max(1, maxPoints - 1)) : 1000;
  const nBuckets = max > min ? Math.min(maxPoints, Math.ceil((max - min) / width) + 1) : 1;
  const rows: PerHostRow[] = Array.from({ length: nBuckets }, (_, i) => ({ ts: new Date(min + i * width).toISOString() }));
  bounded.forEach(({ pts }, hi) => {
    const host = hosts[hi]!;
    const dec = decimateSeries(pts, maxPoints);
    if (dec.length === 0) return;
    const fb = (t: number) => Math.min(nBuckets - 1, Math.max(0, Math.floor((t - min) / width)));
    const firstB = fb(dec[0]!.t);
    const lastB = fb(dec[dec.length - 1]!.t);
    let ptr = -1;
    for (let b = firstB; b <= lastB; b++) {
      while (ptr + 1 < dec.length && fb(dec[ptr + 1]!.t) <= b) ptr++;
      if (ptr < 0) continue;
      const pt = dec[ptr]!;
      const row = rows[b];
      row[`${host.id}__cpu`] = pt.cpu;
      if (pt.mem !== undefined) row[`${host.id}__mem`] = pt.mem;
      if (pt.memBytes !== undefined) row[`${host.id}__memBytes`] = pt.memBytes;
      if (pt.load !== undefined) row[`${host.id}__load`] = pt.load;
      if (pt.io !== undefined) row[`${host.id}__io`] = pt.io;
      if (pt.net !== undefined) row[`${host.id}__net`] = pt.net;
    }
  });
  const filled = rows.filter((row) => Object.keys(row).length > 1);
  return {
    hosts, rows: filled, bucketCount: filled.length,
    windowStart: new Date(min).toISOString(), windowEnd: new Date(max).toISOString(), windowSpanMs: max - min,
  };
}

const fmtAbs = (ts: string) => {
  const d = new Date(ts);
  return Number.isNaN(d.getTime()) ? ts : d.toISOString().replace("T", " ").slice(0, 19) + "Z";
};

const fmtTime = (ts: string) => {
  const d = new Date(ts);
  return Number.isNaN(d.getTime()) ? ts : d.toLocaleTimeString();
};

const METRICS: Array<{ key: "cpu" | "mem" | "io" | "net"; name: string; testId: string }> = [
  { key: "cpu", name: "CPU %", testId: "combined-graph-cpu" },
  { key: "mem", name: "MEM %", testId: "combined-graph-mem" },
  { key: "io", name: "IO B/s", testId: "combined-graph-io" },
  { key: "net", name: "NET B/s", testId: "combined-graph-net" },
];

/** Tooltip lists every visible host present at that x (aligned
 *  in-window data), name-first (host label, not the `hN__metric`
 *  dataKey). Hidden (legend-toggled-off) hosts are excluded by
 *  not rendering their Lines. */
export function HostTooltip({ active, payload, label, hostsByKey }: {
  active?: boolean;
  payload?: Array<{ dataKey?: string | number; name?: string; value?: number | string; color?: string; stroke?: string; memBytes?: number; payload?: Record<string, number | string | undefined> }>;
  label?: string | number;
  hostsByKey: Map<string, HostMeta>;
}) {
  if (!active || !payload || payload.length === 0) return null;
  const rows = payload
    .map((e) => {
      const key = String(e.dataKey ?? "");
      const [hostId, metric] = key.split("__");
      const host = hostsByKey.get(hostId ?? "");
      const memBytes = e.memBytes ?? (e.payload?.[`${hostId}__memBytes`] as number | undefined);
      let display: string | number | undefined = e.value;
      if (typeof e.value === "number") {
        if (metric === "io" || metric === "net") display = formatRate(e.value);
        else if (metric === "mem") display = `${Math.round(e.value * 10) / 10}%${memBytes !== undefined ? ` (${formatGiB(memBytes)})` : ""}`;
        else display = Math.round(e.value * 10) / 10;
      }
      return { host, name: host ? `${host.label}${host.isSelf ? " · this peer" : ""}` : String(e.name ?? key), value: display, color: host?.color ?? e.stroke ?? e.color };
    })
    .filter((r) => r.value !== undefined && r.value !== null && r.value !== "");
  if (rows.length === 0) return null;
  return (
    <div data-testid="combined-graph-tooltip" className="rounded-md border bg-popover px-2.5 py-2 text-xs shadow">
      <p className="mb-1 font-medium">{fmtTime(String(label ?? ""))}</p>
      {rows.map((r, i) => (
        <p key={i} className="flex items-center gap-1.5">
          <span aria-hidden="true" className="size-2 shrink-0 rounded-full" style={{ background: r.color ?? "var(--muted-foreground)" }} />
          <span>{r.name}: {typeof r.value === "number" ? Math.round(r.value * 10) / 10 : r.value}</span>
        </p>
      ))}
    </div>
  );
}

/** Per-host combined chart (round-8): 4 panels, one stroke-only
 *  Line per host per panel, same host colour across panels, ONE
 *  shared legend on the right. Legend hover isolates a host
 *  (others strokeOpacity 0.15), click toggles it off/on.
 *  Draw order: this-peer first (bottom), then listed order. */
/** Human span from computed bounds (never hardcoded): seconds/minutes/hours/days. */
function fmtSpan(spanMs: number): string {
  if (!Number.isFinite(spanMs) || spanMs <= 0) return "single sample";
  const secs = spanMs / 1000;
  if (secs < 90) return `last ${Math.round(secs)}s`;
  if (secs < 90 * 60) return `last ${Math.round(secs / 60)} min`;
  if (secs < 36 * 3600) return `last ${(secs / 3600).toFixed(1)}h`;
  return `last ${(secs / 86400).toFixed(1)}d`;
}

export type CombinedRangeHandlers = {
  selection: CombinedRangeSelection;
  onPreset: (id: string) => void;
  onCustom: (startISO: string, endISO: string) => void;
  loading?: boolean;
  error?: string | null;
  fetchedAt?: string | null;
  frame?: GraphFrame;
  fallbackLabels?: string[];
};

/** Session 369 selector row (spec 3.1): detail-preset group
 *  styling verbatim, custom form below. Controlled props —
 *  state/fetches live in PeerList (spec 1.5/3.4); this file
 *  renders + validates custom input, never fetches. */
function CombinedRangeSelector({ handlers }: { handlers: CombinedRangeHandlers }) {
  const activeId = handlers.selection.kind === "preset" ? handlers.selection.id : null;
  const [customOpen, setCustomOpen] = useState(handlers.selection.kind === "custom");
  const [startLocal, setStartLocal] = useState("");
  const [endLocal, setEndLocal] = useState("");
  const [customError, setCustomError] = useState<string | null>(null);
  const openCustom = () => {
    const now = new Date();
    setEndLocal(toLocalInputValue(now.toISOString()));
    setStartLocal(toLocalInputValue(new Date(now.getTime() - 6 * 3600_000).toISOString()));
    setCustomError(null);
    setCustomOpen(true);
  };
  const applyCustom = () => {
    const err = validateCombinedCustom(startLocal, endLocal);
    if (err) { setCustomError(err); return; }
    handlers.onCustom(new Date(startLocal).toISOString(), new Date(endLocal).toISOString());
    setCustomOpen(false);
  };
  return (
    <div className="mb-2">
      <div className="flex flex-wrap items-center gap-2">
        <div className="inline-flex h-9 items-center gap-1 rounded-lg bg-muted p-1" role="group" aria-label="Graph time range" data-testid="combined-range-presets">
          {COMBINED_RANGE_PRESETS.map((p) => (
            <button
              key={p.id}
              type="button"
              data-testid={`combined-range-preset-${p.id}`}
              aria-pressed={activeId === p.id}
              onClick={() => handlers.onPreset(p.id)}
              className={`inline-flex h-7 items-center rounded-md px-2.5 text-xs font-medium transition-colors ${
                activeId === p.id ? "bg-background text-foreground shadow" : "text-muted-foreground hover:text-foreground"
              }`}
            >
              {p.label}
            </button>
          ))}
          <button
            type="button"
            data-testid="combined-range-preset-custom"
            aria-pressed={handlers.selection.kind === "custom"}
            onClick={openCustom}
            className={`inline-flex h-7 items-center rounded-md px-2.5 text-xs font-medium transition-colors ${
              handlers.selection.kind === "custom" ? "bg-background text-foreground shadow" : "text-muted-foreground hover:text-foreground"
            }`}
          >
            Custom
          </button>
        </div>
        {handlers.loading && (
          <span className="flex items-center gap-1 text-xs text-muted-foreground" data-testid="combined-range-loading">
            <Loader2 className="size-3 animate-spin" /> loading…
          </span>
        )}
      </div>
      {customOpen && handlers.selection.kind !== "custom" && (
        <div className="mt-2 flex flex-wrap items-center gap-2" data-testid="combined-range-custom-form">
          <label className="text-xs text-muted-foreground" htmlFor="combined-range-start">Start</label>
          <Input id="combined-range-start" data-testid="combined-range-start" type="datetime-local" className="h-8 w-auto" value={startLocal} onChange={(e) => setStartLocal(e.target.value)} />
          <label className="text-xs text-muted-foreground" htmlFor="combined-range-end">End</label>
          <Input id="combined-range-end" data-testid="combined-range-end" type="datetime-local" className="h-8 w-auto" value={endLocal} onChange={(e) => setEndLocal(e.target.value)} />
          <Button type="button" size="sm" data-testid="combined-range-apply" onClick={applyCustom}>Apply</Button>
          <Button type="button" size="sm" variant="outline" data-testid="combined-range-cancel" onClick={() => setCustomOpen(false)}>Cancel</Button>
        </div>
      )}
      {customError && (
        <p className="mt-1 text-xs text-destructive" data-testid="combined-range-custom-error" role="alert">{customError}</p>
      )}
      {handlers.error && (
        <p className="mt-1 text-xs text-destructive" data-testid="combined-range-error" role="alert">{handlers.error}</p>
      )}
    </div>
  );
}

export function CombinedHostsGraph({ peers, range }: { peers: PerHostSeries[]; range?: CombinedRangeHandlers }) {
  const { hosts, rows, bucketCount, windowSpanMs, windowStart, windowEnd } = useMemo(
    () => buildPerHostGraph(peers, COMBINED_MAX_POINTS, range?.frame),
    [peers, range?.frame],
  );
  const hostsByKey = useMemo(() => new Map(hosts.map((h) => [h.id, h])), [hosts]);
  // Session 381 (spec 2.5): selection state replaces the old
  // hidden-set toggle — visible starts at all; null = all.
  const [visible, setVisible] = useState<ReadonlySet<string> | null>(null);
  const [query, setQuery] = useState("");
  const [hovered, setHovered] = useState<string | null>(null);
  const allIds = useMemo(() => hosts.map((h) => h.id), [hosts]);
  const effectiveVisible = useMemo(
    () => visible ?? new Set(allIds),
    [visible, allIds],
  );
  // Legend lists every search-matching host (off-selection
  // entries stay dimmed so Shift+click can re-add them);
  // the graph draws visible ∩ query.
  const legendHosts = useMemo(
    () => filterByQuery(hosts, new Set(allIds), query),
    [hosts, allIds, query],
  );
  const showAllHosts = useMemo(
    () => [...hosts.filter((h) => h.isSelf), ...hosts.filter((h) => !h.isSelf)],
    [hosts],
  );
  const drawHosts = useMemo(
    () => filterByQuery(showAllHosts, effectiveVisible, query),
    [showAllHosts, effectiveVisible, query],
  );
  // Session 369: in frame mode a wide frame legitimately holds
  // few filled buckets (10 recent samples in a 24h frame = 2);
  // the rows<2 collecting guard applies to the intersection
  // path only. No in-frame hosts still shows collecting.
  if (hosts.length === 0 || (!range?.frame && rows.length < 2)) {
    return (
      <div data-testid="combined-hosts-graph" className="rounded-md border border-dashed p-4 text-sm text-muted-foreground">
        <p className="mb-1 font-medium text-foreground">All hosts</p>
        {range && <CombinedRangeSelector handlers={range} />}
        <p data-testid="combined-graph-empty">Collecting — need at least two samples across peers.</p>
        {METRICS.map((s) => (
          <span key={s.key} data-testid={s.testId} className="mr-3 text-xs">{s.name}</span>
        ))}
      </div>
    );
  }
  const onLegendClick = (id: string, shiftKey: boolean) =>
    setVisible((prev) => clickSelection(prev ?? new Set(allIds), allIds, id, shiftKey));
  const showAll = !isAllVisible(effectiveVisible, allIds);
  return (
    <div data-testid="combined-hosts-graph">
      <p className="mb-2 text-sm font-medium">
        All hosts{" "}
        <span className="text-xs font-normal text-muted-foreground">
          (one line per host, ≤160 pts/host/metric, latest sample carry-forward within each host&apos;s own window, {windowSpanMs !== undefined ? `${fmtSpan(windowSpanMs)} · ${bucketCount} buckets` : "collecting window"})
        </span>
      </p>
      {range && <CombinedRangeSelector handlers={range} />}
      {range && (
        <p className="mb-2 text-xs text-muted-foreground" data-testid="combined-range-label">
          {range.frame && windowStart && windowEnd
            ? `window ${range.frame.label ?? ""}: ${fmtAbs(windowStart)} – ${fmtAbs(windowEnd)} (actual span ${fmtSpan(windowSpanMs ?? 0)})`
            : `actual span ${windowSpanMs !== undefined ? fmtSpan(windowSpanMs) : "collecting"}`}
          {range.fetchedAt ? ` · fetched ${fmtAbs(range.fetchedAt)}` : ""}
          {range.fallbackLabels && range.fallbackLabels.length > 0
            ? ` · ${range.fallbackLabels.map((l) => `${l}: short history only`).join("; ")}`
            : ""}
        </p>
      )}
      <div className="flex flex-col gap-3 lg:flex-row">
        <div className="grid flex-1 gap-3 sm:grid-cols-2">
          {METRICS.map((m) => (
            <div key={m.key} data-testid={m.testId} className="rounded-md border p-3">
              <p className="mb-2 text-xs font-medium text-muted-foreground">{m.name}</p>
              <div data-testid="combined-panel-chart" className="w-full" style={{ height: COMBINED_PANEL_HEIGHT_PX }}>
                <ResponsiveContainer width="100%" height="100%">
                  <LineChart data={rows} syncId={COMBINED_SYNC_ID} syncMethod={COMBINED_SYNC_METHOD} margin={{ top: 4, right: 6, bottom: 0, left: 0 }}>
                    <CartesianGrid stroke="var(--border)" strokeDasharray="3 3" vertical={false} />
                    <XAxis dataKey="ts" tickFormatter={fmtTime} tick={{ fontSize: 10, fill: "var(--muted-foreground)" }} minTickGap={40} />
                    <YAxis tick={{ fontSize: 10, fill: "var(--muted-foreground)" }} width={44} tickFormatter={(m.key === "io" || m.key === "net") ? (v: number) => formatRate(Number(v)) : undefined} />
                    <Tooltip content={<HostTooltip hostsByKey={hostsByKey} />} labelFormatter={(v) => fmtTime(String(v))} />
                    {drawHosts.map((h) => (
                      <Line
                        key={h.id} type="monotone" dataKey={`${h.id}__${m.key}`} name={h.label}
                        stroke={h.color} fill="none" strokeWidth={2} dot={false} isAnimationActive={false}
                        strokeOpacity={hovered === null || hovered === h.id ? 1 : 0.15}
                        connectNulls={false}
                      />
                    ))}
                  </LineChart>
                </ResponsiveContainer>
              </div>
            </div>
          ))}
          <div data-testid="combined-graph-load" className="col-span-full w-full rounded-md border p-3 sm:col-span-2">
            <p className="mb-2 text-xs font-medium text-muted-foreground">LOAD (load1{range?.frame ? `, ${range.frame.label ?? ""} · actual span ${fmtSpan(windowSpanMs ?? 0)}` : windowSpanMs !== undefined ? `, actual span ${fmtSpan(windowSpanMs)}` : ""})</p>
            <div data-testid="combined-panel-chart" className="w-full" style={{ height: COMBINED_PANEL_HEIGHT_PX }}>
              <ResponsiveContainer width="100%" height="100%">
                <LineChart data={rows} syncId={COMBINED_SYNC_ID} syncMethod={COMBINED_SYNC_METHOD} margin={{ top: 4, right: 6, bottom: 0, left: 0 }}>
                  <CartesianGrid stroke="var(--border)" strokeDasharray="3 3" vertical={false} />
                  <XAxis dataKey="ts" tickFormatter={fmtTime} tick={{ fontSize: 10, fill: "var(--muted-foreground)" }} minTickGap={40} />
                  <YAxis tick={{ fontSize: 10, fill: "var(--muted-foreground)" }} width={44} />
                  <Tooltip content={<HostTooltip hostsByKey={hostsByKey} />} labelFormatter={(v) => fmtTime(String(v))} />
                  {drawHosts.map((h) => (
                    <Line key={h.id} type="monotone" dataKey={`${h.id}__load`} name={h.label} stroke={h.color} fill="none" strokeWidth={2} dot={false} isAnimationActive={false} strokeOpacity={hovered === null || hovered === h.id ? 1 : 0.15} connectNulls={false} />
                  ))}
                </LineChart>
              </ResponsiveContainer>
            </div>
          </div>
        </div>
        <aside data-testid="combined-graph-legend" aria-label="Hosts in graph" className="w-full shrink-0 rounded-md border p-3 lg:w-48">
          <p className="mb-2 text-xs font-medium text-muted-foreground">Hosts ({hosts.length})</p>
          <Input
            data-testid="combined-legend-search"
            type="search"
            aria-label="Filter hosts by name"
            placeholder="Filter hosts…"
            className="mb-2 h-8"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
          />
          {showAll && (
            <Button
              type="button"
              size="sm"
              variant="outline"
              data-testid="combined-legend-show-all"
              className="mb-2 w-full"
              onClick={() => setVisible(new Set(allIds))}
            >
              Show all
            </Button>
          )}
          {legendHosts.length === 0 ? (
            <p data-testid="combined-legend-empty" className="text-xs text-muted-foreground">
              No hosts match ‘{query.trim()}’
            </p>
          ) : (
            <ul className="space-y-1.5">
              {legendHosts.map((h) => {
                const isSolo = effectiveVisible.size === 1 && effectiveVisible.has(h.id);
                const isOff = !effectiveVisible.has(h.id);
                return (
                  <li key={h.id}>
                    <button
                      type="button"
                      data-testid="combined-legend-host"
                      data-host-id={h.id}
                      aria-pressed={effectiveVisible.has(h.id)}
                      aria-label={`${h.label}${h.isSelf ? ", this peer" : ""}${h.fallback ? ", short history" : ""}${isSolo ? ", solo" : ""}${isOff ? ", not shown" : ""}`}
                      className={`flex w-full items-center gap-2 rounded px-1 py-0.5 text-left text-sm hover:bg-accent focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring${isOff ? " opacity-40" : ""}${hovered === h.id ? " bg-accent" : ""}`}
                      onMouseEnter={() => setHovered(h.id)}
                      onMouseOver={() => setHovered(h.id)}
                      onMouseLeave={() => setHovered(null)}
                      onFocus={() => setHovered(h.id)}
                      onBlur={() => setHovered(null)}
                      onClick={(e) => onLegendClick(h.id, e.shiftKey)}
                    >
                      <span data-testid="combined-legend-chip" aria-hidden="true" className="size-2.5 shrink-0 rounded-full" style={{ background: h.color }} />
                      <span className={`truncate${isOff ? " line-through" : ""}`}>{h.label}{h.isSelf ? " · this peer" : ""}{h.fallback ? " · short history" : ""}{isSolo ? " · solo" : ""}</span>
                    </button>
                  </li>
                );
              })}
            </ul>
          )}
          <p className="mt-2 text-[11px] text-muted-foreground">Hover to isolate · click to solo · Shift+click to add/remove</p>
        </aside>
      </div>
      <span className="sr-only">{bucketCount} buckets</span>
    </div>
  );
}

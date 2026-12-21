import { useMemo } from "react";
import type { PeerStatsSample } from "../api/types";
import { fmtPct } from "./statsfmt";

/** Session 357 operator round-7 (supersedes the 349/355 overlay):
 *  SMALL MULTIPLES above the Peers table — one block per host WITH
 *  history, each block 4 labelled minis (CPU % / MEM % / IO B/s /
 *  NET B/s) plotting ONLY that host's own series on its own time
 *  window. Pure prep from series ALREADY fetched by the page mesh
 *  query (PeerMeshPeer.stats_history) + self history (existing
 *  peerStatsRange poll) — no new endpoints, no per-peer fetches.
 *
 *  Why (measured, tester-356): mesh history windows differ wildly
 *  (self spans the full axis; peers end in 12–60 samples at the
 *  right edge) and idle values overlap, so overlaid lines leave
 *  most hosts invisible. Per-host blocks make every host visible
 *  regardless of window/overlap. Each series is decimated to
 *  <=160 points (rates on its own full series first); gaps stay
 *  gaps (null points break the mini polyline — no carry-forward,
 *  no shared-axis stretching). Hosts without history are omitted
 *  and counted in the header. Colour: stable palette by listed
 *  order over hosts with history (self first as passed in); same
 *  host colour in all 4 of its minis. Minis are pure SVG polylines
 *  (like ./Sparkline, but host-coloured with gap breaks) — 40
 *  lightweight sparkline instances, no chart-library mount cost.
 *
 *  buildPerHostGraph (349 union buckets) is retained below for its
 *  existing pure-helper tests; the component no longer renders it. */

export const COMBINED_MAX_POINTS = 160;

export const HOST_COLORS = [
  "#6366f1", "#0ea5e9", "#10b981", "#f59e0b", "#ec4899", "#8b5cf6",
  "#14b8a6", "#f97316", "#84cc16", "#e11d48", "#06b6d4", "#78716c",
];

export type PerHostSeries = { key: string; label?: string; isSelf?: boolean; history: PeerStatsSample[] };

export type HostMeta = { id: string; key: string; label: string; isSelf: boolean; color: string };

export type PerHostRow = {
  ts: string;
  [k: string]: string | number | undefined;
};

export type PerHostGraph = { hosts: HostMeta[]; rows: PerHostRow[]; bucketCount: number };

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

export function buildPerHostGraph(peers: PerHostSeries[], maxPoints = COMBINED_MAX_POINTS): PerHostGraph {
  const nonEmpty = peers.filter((p) => p.history.length > 0);
  if (nonEmpty.length === 0) return { hosts: [], rows: [], bucketCount: 0 };
  let min = Infinity, max = -Infinity;
  for (const p of nonEmpty) for (const s of p.history) {
    const t = Date.parse(s.ts); if (Number.isFinite(t)) { if (t < min) min = t; if (t > max) max = t; }
  }
  if (!Number.isFinite(min)) return { hosts: [], rows: [], bucketCount: 0 };
  const hosts: HostMeta[] = nonEmpty.map((p, i) => ({
    id: `h${i}`,
    key: p.key,
    label: p.label || p.key,
    isSelf: p.isSelf ?? p.key === "self",
    color: HOST_COLORS[i % HOST_COLORS.length],
  }));
  const width = max > min ? Math.max(1000, (max - min) / Math.max(1, maxPoints - 1)) : 1000;
  const nBuckets = max > min ? Math.min(maxPoints, Math.ceil((max - min) / width) + 1) : 1;
  const rows: PerHostRow[] = Array.from({ length: nBuckets }, (_, i) => ({ ts: new Date(min + i * width).toISOString() }));
  nonEmpty.forEach((p, hi) => {
    const host = hosts[hi];
    const r = ratesFor(p.history);
    const points = p.history
      .map((s, idx) => ({ t: Date.parse(s.ts), cpu: s.cpu_percent, mem: fmtPct(s.mem_used_bytes, s.mem_total_bytes) ?? undefined, io: r[idx].io, net: r[idx].net }))
      .filter((pt) => Number.isFinite(pt.t));
    for (const pt of decimateSeries(points, maxPoints)) {
      const b = Math.min(nBuckets - 1, Math.max(0, Math.floor((pt.t - min) / width)));
      const row = rows[b];
      row[`${host.id}__cpu`] = pt.cpu;
      if (pt.mem !== undefined) row[`${host.id}__mem`] = pt.mem;
      if (pt.io !== undefined) row[`${host.id}__io`] = pt.io;
      if (pt.net !== undefined) row[`${host.id}__net`] = pt.net;
    }
  });
  const filled = rows.filter((row) => Object.keys(row).length > 1);
  return { hosts, rows: filled, bucketCount: filled.length };
}

export type MetricKey = "cpu" | "mem" | "io" | "net";

export type MiniSeries = { points: Array<number | null>; min: number; max: number };

export type MiniHost = HostMeta & {
  cpu: MiniSeries; mem: MiniSeries; io: MiniSeries; net: MiniSeries;
  latestCpu: number | undefined; latestMem: number | undefined;
};

export type PerHostMinis = { hosts: MiniHost[]; omittedCount: number; totalPeers: number };

function lastValue(points: Array<number | null>): number | undefined {
  for (let i = points.length - 1; i >= 0; i--) if (points[i] != null) return points[i]!;
  return undefined;
}

/** Round-7 prep: per-host series on OWN timestamps (no union
 *  buckets, no cross-host mixing). Rates computed on each host's
 *  own full series first (first sample rates are gaps/null), then
 *  each metric decimated to <=maxPoints preserving first+last —
 *  so a short-window host keeps exactly its own points. Hosts with
 *  no history are omitted and counted. Latest CPU/MEM = last
 *  non-null decimated point (the series' latest value). */
export function buildPerHostMinis(peers: PerHostSeries[], maxPoints = COMBINED_MAX_POINTS): PerHostMinis {
  const hosts: MiniHost[] = [];
  let omittedCount = 0;
  for (const p of peers) {
    if (p.history.length === 0) { omittedCount++; continue; }
    const r = ratesFor(p.history);
    const raw: Record<MetricKey, Array<number | null>> = {
      cpu: p.history.map((s) => s.cpu_percent),
      mem: p.history.map((s) => fmtPct(s.mem_used_bytes, s.mem_total_bytes)),
      io: r.map((x) => x.io ?? null),
      net: r.map((x) => x.net ?? null),
    };
    const series = {} as Record<MetricKey, MiniSeries>;
    for (const k of ["cpu", "mem", "io", "net"] as MetricKey[]) {
      const points = decimateSeries(raw[k], maxPoints);
      const vals = points.filter((v): v is number => v != null && Number.isFinite(v));
      series[k] = { points, min: vals.length ? Math.min(...vals) : 0, max: vals.length ? Math.max(...vals) : 0 };
    }
    const i = hosts.length;
    hosts.push({
      id: `h${i}`, key: p.key, label: p.label || p.key,
      isSelf: p.isSelf ?? p.key === "self",
      color: HOST_COLORS[i % HOST_COLORS.length],
      ...series,
      latestCpu: lastValue(series.cpu.points),
      latestMem: lastValue(series.mem.points),
    });
  }
  return { hosts, omittedCount, totalPeers: peers.length };
}

const METRICS: Array<{ key: MetricKey; name: string }> = [
  { key: "cpu", name: "CPU %" },
  { key: "mem", name: "MEM %" },
  { key: "io", name: "IO B/s" },
  { key: "net", name: "NET B/s" },
];

const MINI_W = 120, MINI_H = 36;

/** One host-only mini: pure SVG polyline segments in host colour
 *  (stroke-only), split at gaps (null points break the line).
 *  cpu/mem use the fixed 0–100 scale of the detail sparklines;
 *  io/net scale to this host's own min–max (padded). No axes —
 *  x is the host's own time order, as in ./Sparkline. */
function MiniSparkline({ series, metric, color }: { series: MiniSeries; metric: MetricKey; color: string }) {
  const vals = series.points.filter((v): v is number => v != null && Number.isFinite(v));
  const first = vals.length ? series.points.find((v) => v != null) : null;
  const last = vals.length ? [...series.points].reverse().find((v) => v != null) : null;
  const box = `${first ?? "—"},${last ?? "—"}`;
  if (vals.length < 2) {
    return (
      <div data-testid={`host-mini-${metric}`} data-points={series.points.length} data-values={box} className="flex h-9 items-center justify-center text-xs text-muted-foreground" aria-label={`${metric}: insufficient samples`}>
        —
      </div>
    );
  }
  const fixed = metric === "cpu" || metric === "mem";
  const lo = fixed ? 0 : series.min;
  const hi0 = fixed ? 100 : series.max;
  const pad = fixed ? 0 : Math.max((hi0 - lo) * 0.1, 1);
  const loP = fixed ? 0 : lo - pad, hi = fixed ? 100 : hi0 + pad;
  const span = hi - loP || 1;
  const n = series.points.length;
  const xy = (v: number, i: number) => `${n > 1 ? +((i / (n - 1)) * MINI_W).toFixed(1) : MINI_W / 2},${+((1 - (Math.min(Math.max(v, loP), hi) - loP) / span) * (MINI_H - 2) + 1).toFixed(1)}`;
  const segments: string[] = [];
  let cur: string[] = [];
  const flush = () => { if (cur.length >= 2) segments.push(cur.join(" ")); cur = []; };
  series.points.forEach((v, i) => {
    if (v == null || !Number.isFinite(v)) { flush(); return; }
    cur.push(xy(v, i));
  });
  flush();
  return (
    <svg data-testid={`host-mini-${metric}`} data-points={n} data-values={box} viewBox={`0 0 ${MINI_W} ${MINI_H}`} preserveAspectRatio="none" className="h-9 w-full" aria-hidden="true">
      {segments.map((pts, i) => (
        <polyline key={i} points={pts} fill="none" stroke={color} strokeWidth="1.5" strokeLinejoin="round" strokeLinecap="round" />
      ))}
    </svg>
  );
}

const fmtLatest = (v: number | undefined) => (v === undefined ? "—" : `${Math.round(v)}%`);

/** Small multiples (round-7): one block per host with history —
 *  colour chip + name-first label (label arrives as the row title:
 *  name||hostname||short-id, self marked) + latest CPU/MEM text —
 *  each block holding 4 host-only labelled minis. Grid: 2 blocks
 *  per row at >=1100px container-ish widths, 1 per row below;
 *  inside a block the 4 minis sit in a row (2×2 on narrow).
 *  Hosts without history are omitted; the header states the count. */
export function CombinedHostsGraph({ peers }: { peers: PerHostSeries[] }) {
  const { hosts, omittedCount } = useMemo(() => buildPerHostMinis(peers), [peers]);
  if (hosts.length === 0) {
    return (
      <div data-testid="combined-hosts-graph" className="rounded-md border border-dashed p-4 text-sm text-muted-foreground">
        <p className="mb-1 font-medium text-foreground">All hosts</p>
        <p data-testid="combined-graph-empty">Collecting — need at least two samples across peers.</p>
        {METRICS.map((s) => (
          <span key={s.key} className="mr-3 text-xs">{s.name}</span>
        ))}
      </div>
    );
  }
  return (
    <div data-testid="combined-hosts-graph">
      <p className="mb-2 text-sm font-medium">
        All hosts{" "}
        <span className="text-xs font-normal text-muted-foreground">
          (one mini-graph set per host, ≤160 pts/host/metric, gaps skipped)
          {omittedCount > 0 ? ` — ${omittedCount} host(s) without history omitted` : ""}
        </span>
      </p>
      <div className="grid gap-3 min-[1100px]:grid-cols-2">
        {hosts.map((h) => (
          <section key={h.key} data-testid="combined-host-block" data-host-label={h.label} className="rounded-md border p-3">
            <div className="mb-2 flex flex-wrap items-center gap-2">
              <span data-testid="combined-host-chip" aria-hidden="true" className="size-2.5 shrink-0 rounded-full" style={{ background: h.color }} />
              <span className="truncate text-sm font-medium">{h.label}{h.isSelf ? " · this peer" : ""}</span>
              <span data-testid="combined-host-latest" className="ml-auto text-xs tabular-nums text-muted-foreground">
                CPU {fmtLatest(h.latestCpu)} · MEM {fmtLatest(h.latestMem)}
              </span>
            </div>
            <div className="grid grid-cols-2 gap-x-3 gap-y-2 sm:grid-cols-4">
              {METRICS.map((m) => (
                <div key={m.key}>
                  <p className="mb-1 text-[11px] font-medium text-muted-foreground">{m.name}</p>
                  <MiniSparkline series={h[m.key]} metric={m.key} color={h.color} />
                </div>
              ))}
            </div>
          </section>
        ))}
      </div>
    </div>
  );
}

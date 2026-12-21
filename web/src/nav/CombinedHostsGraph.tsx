import { useMemo, useState } from "react";
import { CartesianGrid, Line, LineChart, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts";
import type { PeerStatsSample } from "../api/types";
import { fmtPct } from "./statsfmt";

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
 *  Fallback: no non-self history -> self window as before. */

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

type Pt = { t: number; cpu: number; mem: number | undefined; io: number | undefined; net: number | undefined };

/** Union-grid prep with in-window carry-forward (nearest-previous
 *  within the host's [first,last] window). Decimation (≤160
 *  points/host, rates on own full series first) happens before
 *  alignment. A bucket row carries a host's field iff the bucket
 *  time lies inside that host's decimated window; the value is
 *  the host's latest decimated sample at or before the bucket.
 *  Before-first / after-last stays undefined (absent, not null) —
 *  lines only exist across their own window. Empty rows dropped. */
export function buildPerHostGraph(peers: PerHostSeries[], maxPoints = COMBINED_MAX_POINTS): PerHostGraph {
  const isSelfPeer = (p: PerHostSeries) => p.isSelf ?? p.key === "self";
  // Round-9 window bound: window start = earliest first-sample among
  // NON-SELF hosts with history (fallback: none -> unbounded/self window).
  // Only the self series is filtered to >= windowStart; hosts left empty
  // by the filter are omitted (never extended beyond their own span).
  let windowStartMs: number | undefined;
  for (const p of peers) {
    if (isSelfPeer(p) || p.history.length === 0) continue;
    for (const s of p.history) {
      const t = Date.parse(s.ts);
      if (Number.isFinite(t) && (windowStartMs === undefined || t < windowStartMs)) windowStartMs = t;
    }
  }
  const bounded = peers
    .map((p) =>
      windowStartMs !== undefined && isSelfPeer(p)
        ? { ...p, history: p.history.filter((s) => { const t = Date.parse(s.ts); return Number.isFinite(t) && t >= windowStartMs!; }) }
        : p,
    )
    .filter((p) => p.history.length > 0);
  const nonEmpty = bounded;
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
    const points: Pt[] = p.history
      .map((s, idx) => ({ t: Date.parse(s.ts), cpu: s.cpu_percent, mem: fmtPct(s.mem_used_bytes, s.mem_total_bytes) ?? undefined, io: r[idx].io, net: r[idx].net }))
      .filter((pt) => Number.isFinite(pt.t));
    const dec = decimateSeries(points, maxPoints);
    if (dec.length === 0) return;
    // Floor-bucket window: a sample lands in bucket floor((t-min)/width)
    // (original placement); carry fills buckets from floor(first) to
    // floor(last) inclusive with the latest sample in/before that
    // bucket — continuous across the window, absent outside it.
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
function HostTooltip({ active, payload, label, hostsByKey }: {
  active?: boolean;
  payload?: Array<{ dataKey?: string | number; name?: string; value?: number | string; color?: string; stroke?: string }>;
  label?: string | number;
  hostsByKey: Map<string, HostMeta>;
}) {
  if (!active || !payload || payload.length === 0) return null;
  const rows = payload
    .map((e) => {
      const key = String(e.dataKey ?? "");
      const hostId = key.split("__")[0] ?? "";
      const host = hostsByKey.get(hostId);
      return { host, name: host ? `${host.label}${host.isSelf ? " · this peer" : ""}` : String(e.name ?? key), value: e.value, color: host?.color ?? e.stroke ?? e.color };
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

export function CombinedHostsGraph({ peers }: { peers: PerHostSeries[] }) {
  const { hosts, rows, bucketCount, windowSpanMs } = useMemo(() => buildPerHostGraph(peers), [peers]);
  const hostsByKey = useMemo(() => new Map(hosts.map((h) => [h.id, h])), [hosts]);
  const [hidden, setHidden] = useState<ReadonlySet<string>>(new Set());
  const [hovered, setHovered] = useState<string | null>(null);
  const drawHosts = useMemo(
    () => [...hosts.filter((h) => h.isSelf), ...hosts.filter((h) => !h.isSelf)].filter((h) => !hidden.has(h.id)),
    [hosts, hidden],
  );
  if (hosts.length === 0 || rows.length < 2) {
    return (
      <div data-testid="combined-hosts-graph" className="rounded-md border border-dashed p-4 text-sm text-muted-foreground">
        <p className="mb-1 font-medium text-foreground">All hosts</p>
        <p data-testid="combined-graph-empty">Collecting — need at least two samples across peers.</p>
        {METRICS.map((s) => (
          <span key={s.key} data-testid={s.testId} className="mr-3 text-xs">{s.name}</span>
        ))}
      </div>
    );
  }
  const toggle = (id: string) =>
    setHidden((prev) => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id); else next.add(id);
      return next;
    });
  return (
    <div data-testid="combined-hosts-graph">
      <p className="mb-2 text-sm font-medium">
        All hosts{" "}
        <span className="text-xs font-normal text-muted-foreground">
          (one line per host, ≤160 pts/host/metric, latest sample carry-forward within each host&apos;s own window, {windowSpanMs !== undefined ? `${fmtSpan(windowSpanMs)} · ${bucketCount} buckets` : "collecting window"})
        </span>
      </p>
      <div className="flex flex-col gap-3 lg:flex-row">
        <div className="grid flex-1 gap-3 sm:grid-cols-2">
          {METRICS.map((m) => (
            <div key={m.key} data-testid={m.testId} className="rounded-md border p-3">
              <p className="mb-2 text-xs font-medium text-muted-foreground">{m.name}</p>
              <div className="h-28 w-full">
                <ResponsiveContainer width="100%" height="100%">
                  <LineChart data={rows} margin={{ top: 4, right: 6, bottom: 0, left: 0 }}>
                    <CartesianGrid stroke="var(--border)" strokeDasharray="3 3" vertical={false} />
                    <XAxis dataKey="ts" tickFormatter={fmtTime} tick={{ fontSize: 10, fill: "var(--muted-foreground)" }} minTickGap={40} />
                    <YAxis tick={{ fontSize: 10, fill: "var(--muted-foreground)" }} width={44} />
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
        </div>
        <aside data-testid="combined-graph-legend" aria-label="Hosts in graph" className="w-full shrink-0 rounded-md border p-3 lg:w-48">
          <p className="mb-2 text-xs font-medium text-muted-foreground">Hosts ({hosts.length})</p>
          <ul className="space-y-1.5">
            {hosts.map((h) => {
              const isHidden = hidden.has(h.id);
              return (
                <li key={h.id}>
                  <button
                    type="button"
                    data-testid="combined-legend-host"
                    data-host-id={h.id}
                    aria-pressed={!isHidden}
                    aria-label={`${h.label}${h.isSelf ? ", this peer" : ""}${isHidden ? ", hidden" : ""}`}
                    className={`flex w-full items-center gap-2 rounded px-1 py-0.5 text-left text-sm hover:bg-accent focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring${isHidden ? " opacity-40" : ""}${hovered === h.id ? " bg-accent" : ""}`}
                    onMouseEnter={() => setHovered(h.id)}
                    onMouseOver={() => setHovered(h.id)}
                    onMouseLeave={() => setHovered(null)}
                    onFocus={() => setHovered(h.id)}
                    onBlur={() => setHovered(null)}
                    onClick={() => toggle(h.id)}
                  >
                    <span data-testid="combined-legend-chip" aria-hidden="true" className="size-2.5 shrink-0 rounded-full" style={{ background: h.color }} />
                    <span className={`truncate${isHidden ? " line-through" : ""}`}>{h.label}{h.isSelf ? " · this peer" : ""}</span>
                  </button>
                </li>
              );
            })}
          </ul>
          <p className="mt-2 text-[11px] text-muted-foreground">Hover to isolate · click to show/hide</p>
        </aside>
      </div>
      <span className="sr-only">{bucketCount} buckets</span>
    </div>
  );
}

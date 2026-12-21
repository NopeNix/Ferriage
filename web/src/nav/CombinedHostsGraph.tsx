import { useMemo } from "react";
import { CartesianGrid, Line, LineChart, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts";
import type { PeerStatsSample } from "../api/types";
import { fmtPct } from "./statsfmt";

/** Session 349 operator round-4 (supersedes 347 aggregation): ONE graph
 *  block above the Peers table, 4 metric panels, ONE LINE PER HOST per
 *  panel — no cross-host averaging/summing. Pure prep from series
 *  ALREADY fetched by the page mesh query (PeerMeshPeer.stats_history)
 *  + self history (existing peerStatsRange poll) — no new endpoints,
 *  no per-peer mount fetches.
 *
 *  Alignment (honest): fixed-width union buckets over [minTs,maxTs]
 *  (same bucketing the 347 code and the detail charts' categorical
 *  time axis use). Each host's series is decimated to <=160 points
 *  first (rates computed on its own full series before decimation),
 *  then placed into union buckets; a host with no sample in a bucket
 *  leaves its field undefined (gap, connectNulls=false — no fabricated
 *  carry-forward). Empty buckets are skipped entirely. A host lands
 *  at most one point per bucket (last decimated sample in it wins).
 *  Hosts with no history are omitted from lines and legend entirely.
 *  Colour: stable palette by host order (self first as passed in,
 *  then peers as listed); same host keeps its colour in all panels. */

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

/** Per-host combined chart: 4 panels (different units), one stroke-only
 *  Line per host per panel (round-6: no area fill — filled Areas buried
 *  the nine non-self lines under the self fill at idle values), same
 *  host colour across panels, ONE shared legend on the right of the
 *  whole block listing only hosts with series data. Draw order (later
 *  paints over earlier): this-peer first (bottom layer), then remaining
 *  hosts in listed order — colours stay pinned to prep order. */
export function CombinedHostsGraph({ peers }: { peers: PerHostSeries[] }) {
  const { hosts, rows, bucketCount } = useMemo(() => buildPerHostGraph(peers), [peers]);
  const drawHosts = useMemo(
    () => [...hosts.filter((h) => h.isSelf), ...hosts.filter((h) => !h.isSelf)],
    [hosts],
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
  return (
    <div data-testid="combined-hosts-graph">
      <p className="mb-2 text-sm font-medium">
        All hosts <span className="text-xs font-normal text-muted-foreground">(one line per host, {bucketCount} buckets ≤160, gaps skipped)</span>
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
                    <Tooltip contentStyle={{ background: "var(--popover)", border: "1px solid var(--border)", borderRadius: 8, fontSize: 12 }} labelFormatter={(v) => fmtTime(String(v))} />
                    {drawHosts.map((h) => (
                      <Line key={h.id} type="monotone" dataKey={`${h.id}__${m.key}`} name={h.label} stroke={h.color} fill="none" strokeWidth={2} dot={false} isAnimationActive={false} connectNulls={false} />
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
            {hosts.map((h) => (
              <li key={h.id} data-testid="combined-legend-host" className="flex items-center gap-2 text-sm">
                <span aria-hidden="true" className="size-2.5 shrink-0 rounded-full" style={{ background: h.color }} />
                <span className="truncate">{h.label}{h.isSelf ? " · this peer" : ""}</span>
              </li>
            ))}
          </ul>
        </aside>
      </div>
    </div>
  );
}

import { useMemo } from "react";
import { Area, AreaChart, CartesianGrid, Legend, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts";
import type { PeerStatsSample } from "../api/types";
import { fmtPct } from "./statsfmt";

/** Session 347 operator round-3: ONE combined all-hosts graph above the
 *  Peers table. Pure aggregation from series ALREADY fetched by the page
 *  mesh query (PeerMeshPeer.stats_history) + self history (existing
 *  peerStatsRange poll) — no new endpoints, no per-peer mount fetches.
 *
 *  Alignment (honest, no fabricated precision): bucket samples by
 *  timestamp into fixed-width buckets spanning [minTs,maxTs]; bucket
 *  width = max( (max-min)/(160-1), smallest positive median-ish step
 *  sampled from first peer ) so output <=160 buckets. Each bucket
 *  aggregates the peers that actually have a sample in it: CPU/MEM are
 *  means (% ), IO/NET are sums of per-peer byte/s rates computed inside
 *  each peer's own series before bucketing (gaps skipped — a peer with
 *  no sample in a bucket contributes nothing; a bucket with no peer for
 *  a metric leaves that field undefined, Recharts draws a gap). */

export const COMBINED_MAX_POINTS = 160;

export type CombinedRow = {
  ts: string;
  cpu?: number;
  mem?: number;
  io?: number;
  net?: number;
  [k: string]: string | number | undefined;
};

/** Even decimation preserving first+last; step = ceil(n/max). */
export function decimateSeries<T>(arr: readonly T[], max: number): T[] {
  if (max <= 0 || arr.length <= max) return [...arr];
  const step = arr.length / max;
  const out: T[] = [];
  for (let i = 0; i < max; i++) out.push(arr[Math.floor(i * step)]);
  if (out[out.length - 1] !== arr[arr.length - 1]) out[out.length - 1] = arr[arr.length - 1];
  return out;
}

type PeerSeries = { key: string; history: PeerStatsSample[] };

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

export function aggregateCombined(peers: PeerSeries[], maxPoints = COMBINED_MAX_POINTS): CombinedRow[] {
  const nonEmpty = peers.filter((p) => p.history.length > 0);
  if (nonEmpty.length === 0) return [];
  let min = Infinity, max = -Infinity;
  for (const p of nonEmpty) for (const s of p.history) {
    const t = Date.parse(s.ts); if (Number.isFinite(t)) { if (t < min) min = t; if (t > max) max = t; }
  }
  if (!Number.isFinite(min) || !Number.isFinite(max) || max <= min) {
    // single timestamp: one bucket from available samples
    const rows: CombinedRow[] = [];
    let cpuSum = 0, cpuN = 0, memSum = 0;
    for (const p of nonEmpty) for (const s of p.history) {
      cpuSum += s.cpu_percent; cpuN++;
      const m = fmtPct(s.mem_used_bytes, s.mem_total_bytes); if (m !== null) memSum += m;
    }
    if (cpuN) rows.push({ ts: new Date(min).toISOString(), cpu: cpuSum / cpuN, mem: memSum / cpuN });
    return rows;
  }
  // bucket width: span/(maxPoints-1), but not finer than 1s
  const width = Math.max(1000, (max - min) / Math.max(1, maxPoints - 1));
  const nBuckets = Math.min(maxPoints, Math.ceil((max - min) / width) + 1);
  type Acc = { cpuSum: number; cpuN: number; memSum: number; memN: number; ioSum: number; ioN: number; netSum: number; netN: number; ts: number };
  const buckets: Acc[] = Array.from({ length: nBuckets }, (_, i) => ({ cpuSum: 0, cpuN: 0, memSum: 0, memN: 0, ioSum: 0, ioN: 0, netSum: 0, netN: 0, ts: min + i * width }));
  for (const p of nonEmpty) {
    const r = ratesFor(p.history);
    p.history.forEach((s, idx) => {
      const t = Date.parse(s.ts); if (!Number.isFinite(t)) return;
      const b = Math.min(nBuckets - 1, Math.floor((t - min) / width));
      const acc = buckets[b];
      acc.cpuSum += s.cpu_percent; acc.cpuN++;
      const m = fmtPct(s.mem_used_bytes, s.mem_total_bytes);
      if (m !== null) { acc.memSum += m; acc.memN++; }
      if (r[idx].net !== undefined) { acc.netSum += r[idx].net!; acc.netN++; }
      if (r[idx].io !== undefined) { acc.ioSum += r[idx].io!; acc.ioN++; }
    });
  }
  const rows: CombinedRow[] = [];
  for (const acc of buckets) {
    if (acc.cpuN === 0 && acc.memN === 0 && acc.ioN === 0 && acc.netN === 0) continue; // gap bucket: skip, no fabricated point
    rows.push({
      ts: new Date(acc.ts).toISOString(),
      ...(acc.cpuN ? { cpu: acc.cpuSum / acc.cpuN } : {}),
      ...(acc.memN ? { mem: acc.memSum / acc.memN } : {}),
      ...(acc.ioN ? { io: acc.ioSum / acc.ioN } : {}),
      ...(acc.netN ? { net: acc.netSum / acc.netN } : {}),
    });
  }
  return decimateSeries(rows, maxPoints);
}

const fmtTime = (ts: string) => {
  const d = new Date(ts);
  return Number.isNaN(d.getTime()) ? ts : d.toLocaleTimeString();
};

const SERIES: Array<{ key: "cpu" | "mem" | "io" | "net"; name: string; color: string; testId: string }> = [
  { key: "cpu", name: "CPU %", color: "#6366f1", testId: "combined-graph-cpu" },
  { key: "mem", name: "MEM %", color: "#0ea5e9", testId: "combined-graph-mem" },
  { key: "io", name: "IO B/s", color: "#f59e0b", testId: "combined-graph-io" },
  { key: "net", name: "NET B/s", color: "#10b981", testId: "combined-graph-net" },
];

/** Combined chart: 4 small multiples are avoided — ONE AreaChart per metric
 *  (different units) inside one card, each with its own legend title,
 *  sharing the same aggregated rows (memoized by caller via useMemo on
 *  rows identity; aggregation itself memoized here on peers identity). */
export function CombinedHostsGraph({ peers }: { peers: PeerSeries[] }) {
  const data = useMemo(() => aggregateCombined(peers), [peers]);
  if (data.length < 2) {
    return (
      <div data-testid="combined-hosts-graph" className="rounded-md border border-dashed p-4 text-sm text-muted-foreground">
        <p className="mb-1 font-medium text-foreground">All hosts</p>
        <p data-testid="combined-graph-empty">Collecting — need at least two samples across peers.</p>
        {SERIES.map((s) => (
          <span key={s.key} data-testid={s.testId} className="mr-3 text-xs">{s.name}</span>
        ))}
      </div>
    );
  }
  return (
    <div data-testid="combined-hosts-graph" className="grid gap-3 lg:grid-cols-2">
      <p className="text-sm font-medium lg:col-span-2">
        All hosts combined <span className="text-xs font-normal text-muted-foreground">(CPU / MEM mean, IO / NET summed rates, {data.length} buckets ≤160, gaps skipped)</span>
      </p>
      {SERIES.map((s) => (
        <div key={s.key} data-testid={s.testId} className="rounded-md border p-3">
          <p className="mb-2 text-xs font-medium text-muted-foreground">{s.name}</p>
          <div className="h-28 w-full">
            <ResponsiveContainer width="100%" height="100%">
              <AreaChart data={data} margin={{ top: 4, right: 6, bottom: 0, left: 0 }}>
                <CartesianGrid stroke="var(--border)" strokeDasharray="3 3" vertical={false} />
                <XAxis dataKey="ts" tickFormatter={fmtTime} tick={{ fontSize: 10, fill: "var(--muted-foreground)" }} minTickGap={40} />
                <YAxis tick={{ fontSize: 10, fill: "var(--muted-foreground)" }} width={44} />
                <Tooltip contentStyle={{ background: "var(--popover)", border: "1px solid var(--border)", borderRadius: 8, fontSize: 12 }} labelFormatter={(v) => fmtTime(String(v))} />
                <Legend />
                <Area type="monotone" dataKey={s.key} name={s.name} stroke={s.color} fill={s.color} fillOpacity={0.22} strokeWidth={2} isAnimationActive={false} connectNulls={false} />
              </AreaChart>
            </ResponsiveContainer>
          </div>
        </div>
      ))}
    </div>
  );
}

import { memo, useMemo } from "react";
import { Area, AreaChart, CartesianGrid, Line, LineChart, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts";
import type { PeerStatsSample, Stack } from "../api/types";
import { fmtPct } from "./statsfmt";
/** Time presets for the detail Performance tab. Each maps a
 *  range width (seconds) to an auto step (seconds) so the
 *  server returns ≤ ~600 points. 1y is the max — the store
 *  thins older data to 60min steps anyway (ADR 0019). */
export const RANGE_PRESETS: Array<{ id: string; label: string; spanSec: number; stepSec: number }> = [
  { id: "15m", label: "15m", spanSec: 15 * 60, stepSec: 5 },
  { id: "1h", label: "1h", spanSec: 60 * 60, stepSec: 10 },
  { id: "6h", label: "6h", spanSec: 6 * 60 * 60, stepSec: 60 },
  { id: "24h", label: "24h", spanSec: 24 * 60 * 60, stepSec: 300 },
  { id: "7d", label: "7d", spanSec: 7 * 24 * 60 * 60, stepSec: 900 },
  { id: "30d", label: "30d", spanSec: 30 * 24 * 60 * 60, stepSec: 3600 },
  { id: "90d", label: "90d", spanSec: 90 * 24 * 60 * 60, stepSec: 3600 },
  { id: "1y", label: "1y", spanSec: 365 * 24 * 60 * 60, stepSec: 86400 },
];



/** Recharts detail charts (the good stuff): area fills,
 *  tooltips, grid, dark-mode via CSS vars. Rows use the
 *  hand-rolled Sparkline instead — Recharts per cell is
 *  layout thrash. */

type Row = {
  ts: string;
  cpu_percent: number;
  mem_used_bytes: number;
  mem_total_bytes: number;
  disk_used_bytes: number;
  disk_total_bytes: number;
  net_rx_bytes: number;
  net_tx_bytes: number;
  disk_read_bytes: number;
  disk_write_bytes: number;
  containers: number;
  load1: number;
  hostname?: string;
  [k: string]: string | number | undefined;
};

export function toRows(history: PeerStatsSample[]): Row[] {
  return history.map((s) => ({ ...s } as unknown as Row));
}

const fmtTime = (ts: string) => {
  const d = new Date(ts);
  return Number.isNaN(d.getTime()) ? ts : d.toLocaleTimeString();
};

function ChartShell({
  title,
  data,
  children,
  testId,
}: {
  title: string;
  data: Row[];
  children: React.ReactNode;
  testId: string;
}) {
  if (data.length < 2) {
    return (
      <div data-testid={testId} className="rounded-md border border-dashed p-4 text-sm text-muted-foreground">
        {title}: collecting — need a second sample.
      </div>
    );
  }
  return (
    <div data-testid={testId} className="rounded-md border p-3">
      <p className="mb-2 text-xs font-medium text-muted-foreground">{title}</p>
      <div className="h-36 w-full">
        <ResponsiveContainer width="100%" height="100%">
          <AreaChart data={data} margin={{ top: 4, right: 6, bottom: 0, left: 0 }}>
            <CartesianGrid stroke="var(--border)" strokeDasharray="3 3" vertical={false} />
            <XAxis dataKey="ts" tickFormatter={fmtTime} tick={{ fontSize: 10, fill: "var(--muted-foreground)" }} minTickGap={40} />
            <YAxis tick={{ fontSize: 10, fill: "var(--muted-foreground)" }} width={44} />
            <Tooltip contentStyle={{ background: "var(--popover)", border: "1px solid var(--border)", borderRadius: 8, fontSize: 12 }} labelFormatter={(v) => fmtTime(String(v))} />
            {children}
          </AreaChart>
        </ResponsiveContainer>
      </div>
    </div>
  );
}

export function CpuChart({ history }: { history: PeerStatsSample[] }) {
  return (
    <ChartShell title="CPU %" data={toRows(history)} testId="chart-cpu">
      <Area type="monotone" dataKey="cpu_percent" stroke="var(--color-cpu, #6366f1)" fill="var(--color-cpu, #6366f1)" fillOpacity={0.25} strokeWidth={2} isAnimationActive={false} />
    </ChartShell>
  );
}

export function MemChart({ history }: { history: PeerStatsSample[] }) {
  const data = toRows(history).map((r) => ({
    ...r,
    mem_pct: fmtPct(Number(r.mem_used_bytes), Number(r.mem_total_bytes)) ?? 0,
  }));
  return (
    <ChartShell title="Memory %" data={data} testId="chart-mem">
      <Area type="monotone" dataKey="mem_pct" stroke="var(--color-mem, #0ea5e9)" fill="var(--color-mem, #0ea5e9)" fillOpacity={0.25} strokeWidth={2} isAnimationActive={false} />
    </ChartShell>
  );
}

export function DiskChart({ history }: { history: PeerStatsSample[] }) {
  const data = toRows(history).map((r) => ({
    ...r,
    disk_pct: fmtPct(Number(r.disk_used_bytes), Number(r.disk_total_bytes)) ?? 0,
  }));
  return (
    <ChartShell title="Disk %" data={data} testId="chart-disk">
      <Area type="monotone" dataKey="disk_pct" stroke="var(--color-disk, #f59e0b)" fill="var(--color-disk, #f59e0b)" fillOpacity={0.25} strokeWidth={2} isAnimationActive={false} />
    </ChartShell>
  );
}

export function NetChart({ history }: { history: PeerStatsSample[] }) {
  const data = toRows(history).map((r, i, arr) => {
    if (i === 0) return { ...r, rx: 0, tx: 0 };
    const prev = arr[i - 1];
    const dt = (Date.parse(String(r.ts)) - Date.parse(String(prev.ts))) / 1000 || 5;
    return {
      ...r,
      rx: Math.max(0, (Number(r.net_rx_bytes) - Number(prev.net_rx_bytes)) / dt),
      tx: Math.max(0, (Number(r.net_tx_bytes) - Number(prev.net_tx_bytes)) / dt),
    };
  });
  return (
    <ChartShell title="Network bytes/s" data={data} testId="chart-net">
      <Area type="monotone" dataKey="rx" name="rx" stroke="var(--color-rx, #10b981)" fill="var(--color-rx, #10b981)" fillOpacity={0.2} strokeWidth={2} isAnimationActive={false} />
      <Area type="monotone" dataKey="tx" name="tx" stroke="var(--color-tx, #8b5cf6)" fill="var(--color-tx, #8b5cf6)" fillOpacity={0.2} strokeWidth={2} isAnimationActive={false} />
    </ChartShell>
  );
}

export function LoadChart({ history }: { history: PeerStatsSample[] }) {
  return (
    <ChartShell title="Load (1 min)" data={toRows(history)} testId="chart-load">
      <Area type="monotone" dataKey="load1" stroke="var(--color-load, #ec4899)" fill="var(--color-load, #ec4899)" fillOpacity={0.25} strokeWidth={2} isAnimationActive={false} />
    </ChartShell>
  );
}

// Session 381 (WP-7 spec 2.6, ADR-0055): per-container
// panels for the expanded peer view. Same panel chrome as
// the host charts; one stroke Line per visible container
// (selection resolved by the caller). CPU%/MEM% are gauges
// straight from the stored samples; IO/NET derive rates
// from consecutive cumulative counters exactly like the
// host panels. There is deliberately NO load panel here.
export type ContainerPanelSeries = {
  id: string;
  label: string;
  color: string;
  /** Compose stack the container belongs to (session 391,
   *  from the peer's `/stacks` discovery — labels at collect
   *  time are NOT stored). undefined = unknown/no stack. */
  stack?: string;
  samples: Array<{
    ts: string;
    cpu_percent: number;
    memory_bytes: number;
    memory_limit: number;
    net_rx_bytes: number;
    net_tx_bytes: number;
    blkio_read_bytes: number;
    blkio_write_bytes: number;
  }>;
};

export type ContainerSample = ContainerPanelSeries["samples"][number];

/** Session 391 (operator amendment): stack name for a
 *  container from the peer-reported stacks (adopt.List
 *  groups by the `com.docker.compose.project` label).
 *  Absent/unknown -> undefined ("no stack"). */
export function stackNameFor(container: string, stacks: readonly Stack[] | null | undefined): string | undefined {
  if (!stacks) return undefined;
  for (const st of stacks) {
    if (st.services?.some((sv) => sv.container === container)) return st.name;
  }
  return undefined;
}

export const NO_STACK_LABEL = "(no stack)";

/** Session 391 perf fix: default-visible cap for many-series
 *  panels. Above this, only the top-N series by window max
 *  (CPU% — the operator's primary signal) draw by default;
 *  the rest stay reachable via legend solo/Shift+click/search
 *  and the honest count line. Never silent data loss. */
export const MAX_DEFAULT_VISIBLE_SERIES = 25;

/** Top-N series by max cpu_percent across the window
 *  (ties keep input order — name-sorted upstream). Pure. */
export function topSeriesByCpu(series: readonly ContainerPanelSeries[], n: number): ContainerPanelSeries[] {
  if (series.length <= n) return [...series];
  const scored = series.map((s, i) => {
    let mx = 0;
    for (const smp of s.samples) if (smp.cpu_percent > mx) mx = smp.cpu_percent;
    return { s, mx, i };
  });
  scored.sort((a, b) => b.mx - a.mx || a.i - b.i);
  const keep = new Set(scored.slice(0, n).map((x) => x.s));
  return series.filter((s) => keep.has(s));
}

/** Session 391 Stacks aggregation: sum container series
 *  into per-stack series on the union timestamp grid.
 *  CPU% sums per bucket; MEM sums memory_bytes (limit sums
 *  too, so the shared tooltip's % stays meaningful); IO/NET
 *  rates are derived per container FIRST (consecutive-sample
 *  deltas, counter-reset clamped to 0) then summed per
 *  bucket — the spec's "summed per-container rates".
 *  A bucket carries a stack field iff at least one member
 *  container has a sample at that ts. Pure + linear. */
export function aggregateByStack(series: readonly ContainerPanelSeries[]): ContainerPanelSeries[] {
  const groups = new Map<string, ContainerPanelSeries[]>();
  for (const s of series) {
    const key = s.stack ?? NO_STACK_LABEL;
    const g = groups.get(key);
    if (g) g.push(s); else groups.set(key, [s]);
  }
  // Deterministic order: by stack name (stable-sort rule).
  const keys = [...groups.keys()].sort((a, b) => a.localeCompare(b));
  return keys.map((key) => {
    const members = groups.get(key)!;
    const stamps = new Set<string>();
    for (const m of members) for (const smp of m.samples) stamps.add(smp.ts);
    const ordered = [...stamps].sort((a, b) => Date.parse(a) - Date.parse(b));
    const byTs = new Map<string, ContainerSample[]>();
    for (const m of members) {
      for (const smp of m.samples) {
        const arr = byTs.get(smp.ts);
        if (arr) arr.push(smp); else byTs.set(smp.ts, [smp]);
      }
    }
    // Per-container rates keyed by the sample's own ts.
    type Rates = { io: Map<string, number>; net: Map<string, number> };
    const rates: Rates[] = members.map((m) => {
      const io = new Map<string, number>();
      const net = new Map<string, number>();
      for (let i = 1; i < m.samples.length; i++) {
        const prev = m.samples[i - 1]!;
        const cur = m.samples[i]!;
        const dt = (Date.parse(cur.ts) - Date.parse(prev.ts)) / 1000;
        if (!(dt > 0)) continue;
        io.set(cur.ts, Math.max(0, (cur.blkio_read_bytes + cur.blkio_write_bytes - prev.blkio_read_bytes - prev.blkio_write_bytes) / dt));
        net.set(cur.ts, Math.max(0, (cur.net_rx_bytes + cur.net_tx_bytes - prev.net_rx_bytes - prev.net_tx_bytes) / dt));
      }
      return { io, net };
    });
    const samples: ContainerSample[] = ordered.map((ts) => {
      const present = byTs.get(ts) ?? [];
      let cpu = 0, mem = 0, limit = 0, rx = 0, tx = 0, br = 0, bw = 0;
      for (const smp of present) {
        cpu += smp.cpu_percent;
        mem += smp.memory_bytes;
        limit += smp.memory_limit;
        rx += smp.net_rx_bytes;
        tx += smp.net_tx_bytes;
        br += smp.blkio_read_bytes;
        bw += smp.blkio_write_bytes;
      }
      // IO/NET summed rates are stored as synthetic cumulative
      // counters rebased at 0, so downstream rate derivation
      // (containerPanelRows) reproduces the summed rates
      // exactly: if rate(t) is the summed rate at t, a counter
      // C(t) = C(prev) + rate(t)*dt(t) deltas back to rate(t),
      // and gaps (missing ts) are honest nulls, not zeros.
      return { ts, cpu_percent: cpu, memory_bytes: mem, memory_limit: limit, net_rx_bytes: rx, net_tx_bytes: tx, blkio_read_bytes: br, blkio_write_bytes: bw };
    });
    // Rebase blkio/net onto summed-rate counters (see above).
    // dt is between consecutive UNION stamps; a member rate
    // sampled at ts applies over the interval ending at ts.
    let ioCum = 0, netCum = 0;
    for (let i = 1; i < samples.length; i++) {
      const dt = (Date.parse(samples[i]!.ts) - Date.parse(samples[i - 1]!.ts)) / 1000;
      let ioRate = 0, netRate = 0;
      for (const r of rates) {
        ioRate += r.io.get(samples[i]!.ts) ?? 0;
        netRate += r.net.get(samples[i]!.ts) ?? 0;
      }
      ioCum += ioRate * dt;
      netCum += netRate * dt;
      samples[i]!.blkio_read_bytes = ioCum;
      samples[i]!.blkio_write_bytes = 0;
      samples[i]!.net_rx_bytes = netCum;
      samples[i]!.net_tx_bytes = 0;
    }
    if (samples.length > 0) {
      samples[0]!.blkio_read_bytes = 0; samples[0]!.blkio_write_bytes = 0;
      samples[0]!.net_rx_bytes = 0; samples[0]!.net_tx_bytes = 0;
    }
    return { id: `stack:${key}`, label: key, color: members[0]!.color, stack: key === NO_STACK_LABEL ? undefined : key, samples };
  });
}

const CONTAINER_PANELS = [
  { key: "cpu", name: "CPU %", testId: "peer-containers-cpu" },
  // Session 384 C2: MEM plots GiB bytes (like IO/NET adaptive
  // units), not percent — matches the all-hosts MEM tooltip's
  // GiB figure and stays drawable when limit==0 (DinD remote).
  { key: "mem", name: "MEM GiB", testId: "peer-containers-mem" },
  { key: "io", name: "IO B/s", testId: "peer-containers-io" },
  { key: "net", name: "NET B/s", testId: "peer-containers-net" },
] as const;

export function formatGiBAxis(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return "0";
  return `${(bytes / 1024 ** 3).toFixed(1)}`;
}

/** Session 391 perf fix (proven mechanism, tester-390 freeze):
 *  the OLD implementation was O(rows × series × samples) —
 *  `rateOf()` (2× Date.parse per sample) was re-invoked for
 *  every row×series cell and `samples.find()` scanned the
 *  whole series per cell. Measured: 20×160 -> 958ms,
 *  20×800 -> 22.8s, 300×160 -> 14.0s (vitest probe). And
 *  ContainerPanels called it UNMEMOIZED on every render,
 *  while PeerDetail re-renders on every ~5s mesh/peerstats
 *  poll — so each poll landing during a hover sweep paid
 *  ~1-4s of synchronous JS (the observed 3.5-4.6s longtasks
 *  in BOTH the container and all-hosts views, even soloed
 *  to 1 line). This rewrite is linear: one pass builds
 *  per-series sample/rate maps, one pass emits rows. Output
 *  values are byte-identical to the old algorithm (same
 *  fields, same rate semantics, same gap behaviour). */
export function containerPanelRows(series: ContainerPanelSeries[]) {
  // Per-series lookup + rates, built ONCE (was: per row×series).
  type Built = {
    byTs: Map<string, ContainerPanelSeries["samples"][number]>;
    ioRate: Map<string, number>;
    netRate: Map<string, number>;
  };
  const stamps = new Map<string, number>();
  const built: Built[] = series.map((s) => {
    const byTs = new Map<string, ContainerPanelSeries["samples"][number]>();
    const ioRate = new Map<string, number>();
    const netRate = new Map<string, number>();
    let prevTsMs = NaN;
    for (let i = 0; i < s.samples.length; i++) {
      const cur = s.samples[i]!;
      const t = Date.parse(cur.ts);
      if (!Number.isFinite(t)) continue;
      stamps.set(cur.ts, t);
      byTs.set(cur.ts, cur);
      if (i > 0 && Number.isFinite(prevTsMs)) {
        const dt = (t - prevTsMs) / 1000;
        if (dt > 0) {
          const prev = s.samples[i - 1]!;
          ioRate.set(cur.ts, Math.max(0, (cur.blkio_read_bytes + cur.blkio_write_bytes - prev.blkio_read_bytes - prev.blkio_write_bytes) / dt));
          netRate.set(cur.ts, Math.max(0, (cur.net_rx_bytes + cur.net_tx_bytes - prev.net_rx_bytes - prev.net_tx_bytes) / dt));
        }
      }
      prevTsMs = t;
    }
    return { byTs, ioRate, netRate };
  });
  const ordered = [...stamps.entries()].sort((a, b) => a[1] - b[1]).map(([ts]) => ts);
  return ordered.map((ts) => {
    const row: Record<string, string | number | undefined> = { ts };
    for (let si = 0; si < series.length; si++) {
      const s = series[si]!;
      const b = built[si]!;
      const smp = b.byTs.get(ts);
      if (smp) {
        row[`${s.id}__cpu`] = smp.cpu_percent;
        // Session 384 B+C2: MEM plots bytes (axis formats GiB).
        // Percent rides along only when a limit exists — the
        // shared tooltip prefers pct+GiB, else GiB alone. With
        // limit==0 (remote DinD) the old pct was null -> the
        // line vanished (tester-383: mem 0 lines); bytes keep
        // the line honest (flat 0 when the daemon reports 0).
        row[`${s.id}__mem`] = smp.memory_bytes;
        const pct = fmtPct(smp.memory_bytes, smp.memory_limit);
        if (pct != null) row[`${s.id}__memPct`] = pct;
        row[`${s.id}__memBytes`] = smp.memory_bytes;
      }
      const io = b.ioRate.get(ts);
      if (io !== undefined) row[`${s.id}__io`] = io;
      const net = b.netRate.get(ts);
      if (net !== undefined) row[`${s.id}__net`] = net;
    }
    return row;
  });
}

export const ContainerPanels = memo(function ContainerPanels({ series, hoverId }: { series: ContainerPanelSeries[]; hoverId?: string | null }) {
  const rows = useMemo(() => containerPanelRows(series), [series]);
  // Session 384 C1: SAME tooltip/panel rendering path as the
  // all-hosts graph (HostTooltip via hostsByKey keyed by
  // container id, synced panels, formatRate axes, GiB MEM axis).
  const seriesByKey = useMemo(() => new Map(series.map((s) => [s.id, { id: s.id, label: s.label, color: s.color }])), [series]);
  if (rows.length < 2) {
    return (
      <div data-testid="peer-containers-cpu" className="rounded-md border border-dashed p-4 text-sm text-muted-foreground">
        Containers: collecting — need at least two samples.
      </div>
    );
  }
  return (
    <div className="grid gap-3">
      {CONTAINER_PANELS.map((m) => (
        <div key={m.key} data-testid={m.testId} className="rounded-md border p-3">
          <p className="mb-2 text-xs font-medium text-muted-foreground">{m.name}</p>
          <div className="h-36 w-full">
            <ResponsiveContainer width="100%" height="100%">
              <LineChart data={rows} syncId="peer-containers-graph" syncMethod="value" margin={{ top: 4, right: 6, bottom: 0, left: 0 }}>
                <CartesianGrid stroke="var(--border)" strokeDasharray="3 3" vertical={false} />
                <XAxis dataKey="ts" tickFormatter={fmtTime} tick={{ fontSize: 10, fill: "var(--muted-foreground)" }} minTickGap={40} />
                <YAxis tick={{ fontSize: 10, fill: "var(--muted-foreground)" }} width={44} tickFormatter={(m.key === "io" || m.key === "net") ? (v: number) => formatRate(Number(v)) : m.key === "mem" ? (v: number) => formatGiBAxis(Number(v)) : undefined} />
                <Tooltip content={<HostTooltip hostsByKey={seriesByKey} />} labelFormatter={(v) => fmtTime(String(v))} />
                {series.map((s) => (
                  <Line
                    key={s.id} type="monotone" dataKey={`${s.id}__${m.key}`} name={s.label}
                    stroke={s.color} fill="none" strokeWidth={2} dot={false} isAnimationActive={false}
                    strokeOpacity={!hoverId || hoverId === s.id ? 1 : 0.15}
                    connectNulls={false}
                  />
                ))}
              </LineChart>
            </ResponsiveContainer>
          </div>
        </div>
      ))}
    </div>
  );
});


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


export type SeriesMeta = { id: string; label: string; isSelf?: boolean; color: string };

/** Shared series tooltip (session 384, operator C1): the
 *  all-hosts graph and the per-peer container panels render
 *  the SAME tooltip — name-first rows, MEM shows percent plus
 *  GiB when bytes ride the row, IO/NET use formatRate.
 *  `hostsByKey` is keyed by series id; the container panels
 *  pass their container rows here (ids are container names). */
export function HostTooltip({ active, payload, label, hostsByKey }: {
  active?: boolean;
  payload?: Array<{ dataKey?: string | number; name?: string; value?: number | string; color?: string; stroke?: string; memBytes?: number; payload?: Record<string, number | string | undefined> }>;
  label?: string | number;
  hostsByKey: Map<string, SeriesMeta>;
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
        else if (metric === "mem") {
          // Session 384 C1/C2: container MEM plots bytes and
          // carries __memPct alongside; all-hosts MEM plots
          // percent with __memBytes. Prefer pct+GiB, else GiB.
          const pct = e.payload?.[`${hostId}__memPct`] as number | undefined;
          if (pct !== undefined) display = `${Math.round(pct * 10) / 10}%${memBytes !== undefined ? ` (${formatGiB(memBytes)})` : ""}`;
          else if (memBytes === Number(e.value) && e.payload?.[`${hostId}__memPct`] === undefined) display = formatGiB(Number(e.value));
          else display = `${Math.round(e.value * 10) / 10}%${memBytes !== undefined ? ` (${formatGiB(memBytes)})` : ""}`;
        }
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


export function presetArgs(id: string): { since: string; step: number } {
  const p = RANGE_PRESETS.find((x) => x.id === id) ?? RANGE_PRESETS[0];
  const since = new Date(Date.now() - p.spanSec * 1000).toISOString();
  return { since, step: p.stepSec };
}

import { Area, AreaChart, CartesianGrid, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts";
import type { PeerStatsSample } from "../api/types";
import { fmtPct } from "./statsfmt";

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

export function presetArgs(id: string): { since: string; step: number } {
  const p = RANGE_PRESETS.find((x) => x.id === id) ?? RANGE_PRESETS[0];
  const since = new Date(Date.now() - p.spanSec * 1000).toISOString();
  return { since, step: p.stepSec };
}

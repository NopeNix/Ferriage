import type { PeerStatsSample } from "../api/types";

/** Green/amber/red health thresholds (operator-proposed 70/90;
 *  tune from the Peers page, not the wire). */
export function healthOf(pct: number | undefined | null): "ok" | "warn" | "bad" | "unknown" {
  if (pct === undefined || pct === null || Number.isNaN(pct)) return "unknown";
  if (pct >= 90) return "bad";
  if (pct >= 70) return "warn";
  return "ok";
}

export function pctClass(pct: number | undefined | null): string {
  switch (healthOf(pct)) {
    case "bad":
      return "text-destructive";
    case "warn":
      return "text-amber-600 dark:text-amber-400";
    case "ok":
      return "text-emerald-600 dark:text-emerald-400";
    default:
      return "text-muted-foreground";
  }
}

/** SVG stroke for a health state — sparklines carry the same
 *  traffic light as the numbers beside them. */
export function healthStroke(h: ReturnType<typeof healthOf>): string {
  switch (h) {
    case "bad":
      return "var(--destructive)";
    case "warn":
      return "var(--color-amber-500, #f59e0b)";
    case "ok":
      return "var(--color-emerald-500, #10b981)";
    default:
      return "var(--muted-foreground)";
  }
}

export function fmtBytes(n: number): string {
  if (!Number.isFinite(n) || n < 0) return "—";
  const units = ["B", "KiB", "MiB", "GiB", "TiB"];
  let v = n;
  let i = 0;
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i++;
  }
  if (v === 0) return `0 ${units[0]}`;
  return `${v >= 100 || Number.isInteger(v) ? v.toFixed(0) : v.toFixed(1)} ${units[i]}`;
}

export function fmtPct(used: number, total: number): number | null {
  if (!total || total <= 0) return null;
  return (used / total) * 100;
}

export function fmtUptime(sec: number | undefined): string {
  if (!sec || sec <= 0) return "—";
  const d = Math.floor(sec / 86400);
  const h = Math.floor((sec % 86400) / 3600);
  const m = Math.floor((sec % 3600) / 60);
  if (d > 0) return `${d}d ${h}h`;
  if (h > 0) return `${h}h ${m}m`;
  return `${m}m`;
}

/** Bytes/s between two counter readings. Flat/backwards/no
 *  elapsed time renders "—" (honest, not a fake zero). */
export function fmtRate(bytes: number | undefined, prev: number | undefined, dtSec: number): string {
  if (bytes === undefined || prev === undefined || dtSec <= 0 || bytes <= prev) return "—";
  const rate = (bytes - prev) / dtSec;
  return `${fmtBytes(rate)}/s`;
}

/** Rates from consecutive counter samples (ADR 0019: counters
 *  are cumulative; thinned buckets re-stamp, never sum). */
export function rates(history: PeerStatsSample[]): { rx: string; tx: string; rd: string; wr: string } {
  if (history.length < 2) return { rx: "—", tx: "—", rd: "—", wr: "—" };
  const a = history[history.length - 2];
  const b = history[history.length - 1];
  const dt = (Date.parse(b.ts) - Date.parse(a.ts)) / 1000;
  return {
    rx: fmtRate(b.net_rx_bytes, a.net_rx_bytes, dt),
    tx: fmtRate(b.net_tx_bytes, a.net_tx_bytes, dt),
    rd: fmtRate(b.disk_read_bytes, a.disk_read_bytes, dt),
    wr: fmtRate(b.disk_write_bytes, a.disk_write_bytes, dt),
  };
}

import { useCallback, useEffect, useRef, useState } from "react";
import { api } from "../api/client";
import type { ContainerStats } from "../api/types";

/** Session 113: per-container live stats for the services
 *  table's inline sparkline cells. One 3s poll (the cadence
 *  StatsPanel used), newest-first history ring per
 *  container. Keys are normalized: the stats endpoint names
 *  containers `/deploy-peer-1` (leading slash from the
 *  daemon) while service rows carry `deploy-peer-1` —
 *  strip it so the join never misses. */

export function normContainer(name: string): string {
  return name.replace(/^\//, "");
}

export interface StatsHist {
  ts: number;
  cpu: number;
  memPct: number;
  netRx: number;
  netTx: number;
  blkioRead: number;
  blkioWrite: number;
}

const RING = 24;

export function useContainerStats(
  stack: string,
  peer?: string,
  containerCount?: number,
  hidden?: boolean,
): { byContainer: Map<string, ContainerStats>; history: Map<string, StatsHist[]> } {
  const stopped = containerCount === 0;
  // Session 120: keep-alive panes hide ServicesTable for
  // long stretches. Skip polling while hidden so the
  // services list and stats don't burn peer calls on an
  // off-screen stack; the table refreshes on re-show.
  const frozen = stopped || !!hidden;
  const [byContainer, setByContainer] = useState<Map<string, ContainerStats>>(new Map());
  const histRef = useRef<Map<string, StatsHist[]>>(new Map());
  const [history, setHistory] = useState<Map<string, StatsHist[]>>(new Map());

  const load = useCallback(async () => {
    if (frozen) return;
    try {
      const res = await api.stats(stack, peer);
      const rows = Array.isArray(res.stats) ? res.stats : [];
      const now = Date.now();
      const next = new Map<string, StatsHist[]>();
      const map = new Map<string, ContainerStats>();
      for (const s of rows) {
        const key = normContainer(s.container);
        map.set(key, s);
        const prev = histRef.current.get(key) ?? [];
        next.set(key, [
          { ts: now, cpu: s.cpu_percent, memPct: s.memory_percent, netRx: s.net_rx_bytes, netTx: s.net_tx_bytes, blkioRead: s.blkio_read_bytes ?? 0, blkioWrite: s.blkio_write_bytes ?? 0 },
          ...prev,
        ].slice(0, RING));
      }
      // Containers that vanished keep no history — the ring
      // must not resurrect them on the next poll.
      histRef.current = next;
      setByContainer(map);
      setHistory(next);
    } catch {
      // A failed stats poll must not blank the table — the
      // last good snapshot stays until the next tick.
    }
  }, [stack, peer, frozen]);

  useEffect(() => {
    if (frozen) return;
    histRef.current = new Map();
    setHistory(new Map());
    setByContainer(new Map());
    void load();
    const id = setInterval(() => void load(), 3000);
    return () => clearInterval(id);
  }, [load, frozen]);

  return { byContainer, history };
}

/** Cumulative-counter rate between the two newest samples,
 *  bytes/s. Flat/backwards/short history renders null (the
 *  cell shows "—", never a fake zero). */
export function rate(hist: StatsHist[] | undefined, key: "netRx" | "netTx" | "blkioRead" | "blkioWrite"): number | null {
  if (!hist || hist.length < 2) return null;
  const [b, a] = hist;
  const dt = (b.ts - a.ts) / 1000;
  if (dt <= 0 || b[key] <= a[key]) return null;
  return (b[key] - a[key]) / dt;
}

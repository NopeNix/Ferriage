import { useCallback, useEffect, useRef, useState } from "react";
import { subscribeEvents, subscribeStreamStatus, type Topic } from "../api/events";

/** 60s full-refetch safety net per page (WP 5.1): correctness
 *  never depends on SSE delivery. */
const SAFETY_NET_MS = 60_000;

export interface LiveTopicOptions {
  /** Safety-net poll interval in ms; false disables it. Default 60s. */
  safetyNetMs?: number | false;
  /**
   * When false, the hook is inert: no mount refetch, no SSE
   * subscription, no timer. A manual refetch is still possible
   * via the returned `refetch`. Flipping back to true re-runs
   * the mount refetch. Default true.
   */
  enabled?: boolean;
}

/**
 * Live-refetch hook (WP 5.1): runs `refetch` on mount, whenever
 * the given SSE topic publishes, on stream reconnect (every
 * topic resyncs — the bus is signals-only, so a reconnect may
 * have missed events), and on the safety-net interval.
 *
 * `refetch` should be a stable useCallback (it is re-registered
 * when its identity changes). Refetches are serialized and
 * never overlap; rapid events coalesce into one pending run.
 *
 * Returns the timestamp of the last completed refetch (for
 * "updated Xs ago" displays) via onRefetch if provided.
 */
export function useLiveTopic(topic: Topic, refetch: () => Promise<unknown> | unknown, opts?: LiveTopicOptions) {
  const refetchRef = useRef(refetch);
  refetchRef.current = refetch;
  const [lastAt, setLastAt] = useState<number | null>(null);
  const busy = useRef(false);
  const pending = useRef(false);

  const run = useCallback(async () => {
    if (busy.current) {
      pending.current = true;
      return;
    }
    busy.current = true;
    try {
      await refetchRef.current();
      setLastAt(Date.now());
    } catch {
      // Refetch errors surface in the consumer's own error state;
      // the live layer just tries again on the next signal.
    } finally {
      busy.current = false;
      if (pending.current) {
        pending.current = false;
        void run();
      }
    }
  }, []);

  const enabled = opts?.enabled ?? true;
  const safetyNetMs = opts?.safetyNetMs === false ? null : (opts?.safetyNetMs ?? SAFETY_NET_MS);

  // The safety net is unconditional: filters, folds, and
  // dialog state must never pause the source reload. A
  // delete that lands while a filter is applied must still
  // show up — the table's `rows` prop is the source of
  // truth, and it reloads on every trigger regardless of
  // what the operator is looking at.
  useEffect(() => {
    if (!enabled) {
      if (safetyNetMs === null) return;
      const id = setInterval(() => void run(), safetyNetMs);
      return () => clearInterval(id);
    }
    void run();
    const unsub = subscribeEvents(topic, () => void run());
    // Reconnect resync: the singleton replays nothing, so an
    // offline→online transition means events may have been
    // missed — refetch on every reconnect.
    let wasOnline: boolean | null = null;
    const unsubStatus = subscribeStreamStatus((isOnline) => {
      if (wasOnline === false && isOnline) void run();
      wasOnline = isOnline;
    });
    const id = safetyNetMs === null ? null : setInterval(() => void run(), safetyNetMs);
    return () => {
      unsub();
      unsubStatus();
      if (id !== null) clearInterval(id);
    };
  }, [topic, run, enabled, safetyNetMs]);

  return { lastAt, refetch: run };
}

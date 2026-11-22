import { useCallback, useEffect, useRef, useState } from "react";
import { subscribeEvents, subscribeStreamStatus, type Topic } from "../api/events";

/** 60s full-refetch safety net per page (WP 5.1): correctness
 *  never depends on SSE delivery. */
const SAFETY_NET_MS = 60_000;

/**
 * Live-refetch hook (WP 5.1): runs `refetch` on mount, whenever
 * the given SSE topic publishes, on stream reconnect (every
 * topic resyncs — the bus is signals-only, so a reconnect may
 * have missed events), and on the 60s safety net.
 *
 * `refetch` should be a stable useCallback (it is re-registered
 * when its identity changes). Refetches are serialized and
 * never overlap; rapid events coalesce into one pending run.
 *
 * Returns the timestamp of the last completed refetch (for
 * "updated Xs ago" displays) via onRefetch if provided.
 */
export function useLiveTopic(topic: Topic, refetch: () => Promise<unknown> | unknown, opts?: { safetyNet?: boolean }) {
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

  useEffect(() => {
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
    const id = opts?.safetyNet === false ? null : setInterval(() => void run(), SAFETY_NET_MS);
    return () => {
      unsub();
      unsubStatus();
      if (id !== null) clearInterval(id);
    };
  }, [topic, run, opts?.safetyNet]);

  return { lastAt, refetch: run };
}

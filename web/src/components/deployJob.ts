import { useCallback, useEffect, useRef, useState } from "react";
import { api } from "../api/client";
import type { DeployJob } from "../api/types";

/**
 * Session 127 (ADR 0044): drives one async deploy job
 * for a stack — start → poll → settle. The poll is the
 * progress transport (1s while running); correctness
 * never depends on SSE. Success auto-dismisses after 5s
 * (the status bar handles that); the hook just reports
 * the settled job. Cancel kills the peer-side context at
 * any stage.
 */

export interface DeployJobState {
  job: DeployJob | null;
  error: string | null;
  running: boolean;
}

const POLL_MS = 1000;

export function useDeployJob(stack: string, peer: string | undefined) {
  const [job, setJob] = useState<DeployJob | null>(null);
  const [error, setError] = useState<string | null>(null);
  const pollRef = useRef<number | null>(null);
  const jobIdRef = useRef<string | null>(null);
  const cancelledRef = useRef(false);

  const stopPoll = useCallback(() => {
    if (pollRef.current !== null) {
      window.clearInterval(pollRef.current);
      pollRef.current = null;
    }
  }, []);

  const poll = useCallback(async () => {
    const id = jobIdRef.current;
    if (!id || cancelledRef.current) return;
    try {
      const next = await api.deployJob(stack, id, peer);
      if (cancelledRef.current) return;
      setJob(next);
      if (next.status !== "running") stopPoll();
    } catch (err) {
      if (cancelledRef.current) return;
      setError(err instanceof Error ? err.message : String(err));
      stopPoll();
    }
  }, [stack, peer, stopPoll]);

  const start = useCallback(
    async (services: string[] | undefined) => {
      cancelledRef.current = false;
      setError(null);
      setJob(null);
      stopPoll();
      try {
        const accepted = await api.startDeployJob(stack, services, peer);
        jobIdRef.current = accepted.id;
        // Immediate first poll so the bar paints before
        // the first interval tick.
        void poll();
        pollRef.current = window.setInterval(() => void poll(), POLL_MS);
      } catch (err) {
        setError(err instanceof Error ? err.message : String(err));
      }
    },
    [stack, peer, poll, stopPoll],
  );

  const cancel = useCallback(async () => {
    const id = jobIdRef.current;
    if (!id) return;
    try {
      await api.cancelDeployJob(stack, id, peer);
      // One last poll picks up the settled snapshot.
      await poll();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  }, [stack, peer, poll]);

  const dismiss = useCallback(() => {
    setJob(null);
    setError(null);
    jobIdRef.current = null;
    stopPoll();
  }, [stopPoll]);

  useEffect(
    () => () => {
      cancelledRef.current = true;
      stopPoll();
    },
    [stopPoll],
  );

  return {
    job,
    error,
    running: job !== null && job.status === "running",
    start,
    cancel,
    dismiss,
  } satisfies DeployJobState & {
    start: (services: string[] | undefined) => Promise<void>;
    cancel: () => Promise<void>;
    dismiss: () => void;
  };
}

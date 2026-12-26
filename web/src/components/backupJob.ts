import { useCallback, useEffect, useRef, useState } from "react";
import { api } from "../api/client";
import type { BackupJob, BackupJobStartRequest } from "../api/types";

/**
 * WP-7 stack-backup (§3.4): drives one async backup job for a
 * stack — start → poll → settle. Mirrors useDeployJob
 * semantics exactly (1s poll while running, cancel kills the
 * peer-side context); deployJob.ts semantics are not forked
 * or changed. `runBackupJobToSettled` is the same loop as a
 * promise so BackupDialog can run its per-stack jobs
 * sequentially (one run per stack on its owning peer, §3.2)
 * without mounting one hook per row.
 */

export interface BackupJobState {
  job: BackupJob | null;
  error: string | null;
  running: boolean;
}

export const BACKUP_POLL_MS = 1000;

const isSettled = (j: BackupJob) => j.status !== "running";

export async function runBackupJobToSettled(
  name: string,
  peer: string | undefined,
  req: BackupJobStartRequest,
  onUpdate?: (job: BackupJob) => void,
  isCancelled?: () => boolean,
): Promise<BackupJob> {
  const accepted = await api.startBackupJob(name, req, peer);
  let job: BackupJob | null = null;
  while (!isCancelled?.()) {
    job = await api.backupJob(name, accepted.id, peer);
    onUpdate?.(job);
    if (isSettled(job)) return job;
    await new Promise((r) => setTimeout(r, BACKUP_POLL_MS));
  }
  if (!job) throw new Error("backup job cancelled before it started");
  return job;
}

export function useBackupJob(stack: string, peer: string | undefined) {
  const [job, setJob] = useState<BackupJob | null>(null);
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
      const next = await api.backupJob(stack, id, peer);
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
    async (req: BackupJobStartRequest) => {
      cancelledRef.current = false;
      setError(null);
      setJob(null);
      stopPoll();
      try {
        const accepted = await api.startBackupJob(stack, req, peer);
        jobIdRef.current = accepted.id;
        void poll();
        pollRef.current = window.setInterval(() => void poll(), BACKUP_POLL_MS);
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
      await api.cancelBackupJob(stack, id, peer);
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
  } satisfies BackupJobState & {
    start: (req: BackupJobStartRequest) => Promise<void>;
    cancel: () => Promise<void>;
    dismiss: () => void;
  };
}

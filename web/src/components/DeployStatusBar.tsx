import { useEffect } from "react";
import { CheckCircle2, Loader2, X, XCircle } from "lucide-react";
import type { DeployJob } from "../api/types";
import { fmtBytes } from "../nav/statsfmt";
import { Badge } from "./ui/badge";
import { Button } from "./ui/button";
import { Progress } from "./ui/progress";

/**
 * Session 127 (ADR 0044): the deploy status bar that
 * replaces the stat cells while an update runs. Shows
 * the phase, a determinate progress bar during pull
 * (aggregate current/total across images), per-image
 * layer detail (layer i/n, downloaded, speed, ETA), and
 * a working Cancel at every stage. On settle: success
 * auto-dismisses after 5s; errors/cancel stick until the
 * operator dismisses them (✕).
 */

const PHASE_LABEL: Record<string, string> = {
  pulling: "Pulling images",
  recreating: "Recreating containers",
  "health-checking": "Health-checking",
  done: "Done",
};

function fmtEta(sec: number | undefined): string {
  if (!sec || sec <= 0) return "";
  if (sec < 60) return `${Math.ceil(sec)}s left`;
  const m = Math.floor(sec / 60);
  const s = Math.ceil(sec % 60);
  return `${m}m ${s}s left`;
}

function pullAggregate(job: DeployJob): { current: number; total: number; done: boolean } {
  let current = 0;
  let total = 0;
  let done = true;
  for (const p of job.pull ?? []) {
    current += p.current_bytes ?? 0;
    total += p.total_bytes ?? 0;
    if (p.status !== "complete") done = false;
  }
  return { current, total, done };
}

export function DeployStatusBar({
  job,
  error,
  onCancel,
  onDismiss,
}: {
  job: DeployJob | null;
  error: string | null;
  onCancel: () => void;
  onDismiss: () => void;
}) {
  const running = job !== null && job.status === "running";
  const settled = job !== null && job.status !== "running";
  const failed = settled && (job.status === "failed" || job.status === "cancelled" || (job.result && !job.result.healthy));
  const success = settled && !failed;

  // Success auto-dismisses after 5s; errors stick.
  useEffect(() => {
    if (!success) return;
    const id = window.setTimeout(onDismiss, 5000);
    return () => window.clearTimeout(id);
  }, [success, job?.id, onDismiss]);

  if (!job && !error) return null;

  const agg = job ? pullAggregate(job) : { current: 0, total: 0, done: false };
  const pct = agg.total > 0 ? Math.min(100, Math.round((agg.current / agg.total) * 100)) : null;
  const indeterminate = running && (pct === null || agg.total === 0);

  return (
    <div
      data-testid="deploy-status-bar"
      className="flex flex-col gap-2 rounded-md border p-3 text-sm"
      role={failed ? "alert" : "status"}
    >
      <div className="flex flex-wrap items-center gap-2">
        {running ? (
          <Loader2 className="size-4 animate-spin text-muted-foreground" />
        ) : success ? (
          <CheckCircle2 className="size-4 text-emerald-600 dark:text-emerald-400" />
        ) : (
          <XCircle className="size-4 text-destructive" />
        )}
        <span className="font-medium" data-testid="deploy-status-phase">
          {error ? "Update failed" : job ? (PHASE_LABEL[job.phase] ?? job.phase) : "Updating…"}
        </span>
        {job && (
          <Badge variant={success ? "default" : failed ? "destructive" : "secondary"} data-testid="deploy-status-badge">
            {job.status}
          </Badge>
        )}
        {running && (
          <span className="text-muted-foreground" data-testid="deploy-status-detail">
            {agg.total > 0
              ? `${fmtBytes(agg.current)} / ${fmtBytes(agg.total)} · ${pct}%`
              : "working…"}
          </span>
        )}
        <span className="ml-auto flex gap-2">
          {running && (
            <Button size="sm" variant="outline" onClick={onCancel} data-testid="deploy-cancel">
              Cancel
            </Button>
          )}
          <Button size="sm" variant="ghost" onClick={onDismiss} data-testid="deploy-dismiss" aria-label="Dismiss update status">
            <X className="size-4" />
          </Button>
        </span>
      </div>

      {running && job && job.phase === "pulling" && (
        <Progress value={indeterminate ? undefined : pct ?? 0} data-testid="deploy-progress" />
      )}
      {running && job && job.phase !== "pulling" && (
        <Progress value={undefined} data-testid="deploy-progress" />
      )}

      {job?.pull && job.pull.length > 0 && (
        <ul className="space-y-1" data-testid="deploy-pull-list">
          {job.pull.map((p) => {
            const layerTotal = p.layers_total ?? 0;
            const layerDone = p.layers_done ?? 0;
            const eta = fmtEta(p.eta_sec);
            const bits = [
              p.status,
              layerTotal > 0 ? `layer ${Math.min(layerDone + 1, layerTotal)}/${layerTotal}` : null,
              p.total_bytes
                ? `${fmtBytes(p.current_bytes ?? 0)} / ${fmtBytes(p.total_bytes)}`
                : null,
              p.speed_mb_s ? `${p.speed_mb_s.toFixed(1)} MB/s` : null,
              eta || null,
            ].filter(Boolean);
            return (
              <li key={p.image} className="flex flex-wrap items-baseline gap-x-2 text-xs">
                <span className="font-medium">{p.image}</span>
                <span className="text-muted-foreground">{bits.join(" · ")}</span>
                {p.layer && p.status !== "complete" && (
                  <span className="font-mono text-muted-foreground">{p.layer}</span>
                )}
              </li>
            );
          })}
        </ul>
      )}

      {error && (
        <p className="text-destructive" data-testid="deploy-status-error">
          {error}
        </p>
      )}
      {settled && job.error && !error && (
        <p className="text-destructive" data-testid="deploy-status-error">
          {job.error}
        </p>
      )}
      {success && job.result && (
        <div className="text-xs text-muted-foreground" data-testid="deploy-status-result">
          <Badge variant={job.result.healthy ? "default" : "destructive"}>
            {job.result.healthy ? "healthy" : "unhealthy"}
          </Badge>{" "}
          {job.result.services.map((s) => (
            <span key={s.name} className="mr-2">
              {s.name}: {s.running ? "running" : "not running"}
              {s.has_healthcheck ? ` · health: ${s.health}` : ""}
            </span>
          ))}
        </div>
      )}
    </div>
  );
}

import { useCallback, useState } from "react";
import { DatabaseBackup, Loader2 } from "lucide-react";
import { api } from "../api/client";
import type { BackupList } from "../api/types";
import { useLiveTopic } from "../hooks/useLiveTopic";
import { Button } from "./ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "./ui/card";

// BackupStatus is the restic backup card (ADR 0011): repo status,
// snapshot history (newest first), and the three operator actions
// — back up now (one stack or the whole node), restore (with a
// health-gated deploy), and retention pruning. The repo password
// is env/file-only on the peer and is never shown: only whether
// one is configured.
export function BackupStatus() {
  const [data, setData] = useState<BackupList | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [msg, setMsg] = useState<string | null>(null);

  const load = useCallback(async () => {
    try {
      const resp = await api.backup();
      setData(resp);
      setErr(null);
    } catch (e) {
      setErr(e instanceof Error ? e.message : String(e));
    }
  }, []);

  // WP 5.1: no Refresh button — the `backup` SSE topic refetches
  // whenever the peer runs/restores/forgets a backup.
  useLiveTopic("backup", load, { safetyNetMs: false });

  // Without a repo password every run/forget fails with 502 —
  // disable the actions and say why instead of letting the
  // operator trigger the error (session 023).
  const noPassword = data?.status !== undefined && !data.status.password_set;

  async function act(fn: () => Promise<{ detail?: string; healthy?: boolean }>, ok: string) {
    setBusy(true);
    setMsg(null);
    try {
      const r = await fn();
      setMsg(r.healthy !== undefined ? `${ok} (healthy=${r.healthy})` : ok);
      await load();
    } catch (e) {
      setMsg(`Failed: ${e instanceof Error ? e.message : String(e)}`);
    } finally {
      setBusy(false);
    }
  }

  return (
    <Card data-testid="backup-status">
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <DatabaseBackup className="size-5" />
          Backups (restic)
        </CardTitle>
        <CardDescription>
          Backups are saved copies of stacks and their data volumes. Later backups only store what's new or changed, so they are usually much smaller. The password for this store lives in the host's environment/file only — never here.
          {noPassword && " No password configured on the peer (FERRIAGE_RESTIC_PASSWORD) — backups are disabled until one is set."}
          {data?.status && !noPassword && !data.status.initialized && " No backups stored yet — back up the node to create the first backup."}
        </CardDescription>
      </CardHeader>
      <CardContent className="grid gap-3">
        {err && (
          <p data-testid="backup-error" className="text-sm text-muted-foreground">
            Could not load backup status.
          </p>
        )}
        {data?.status && !err && (
          <>
            <div className="flex flex-wrap items-baseline gap-x-3 text-sm">
              <span className="font-mono text-xs text-muted-foreground">{data.status.repo}</span>
              <span className="text-muted-foreground">{data.status.snapshots} backup{data.status.snapshots === 1 ? "" : "s"}</span>
              {data.status.last_backup_at && (
                <span className="font-mono text-xs text-muted-foreground">last backup: {data.status.last_backup_at} — {data.status.last_backup_ok ? "OK" : "failed"}</span>
              )}
            </div>
            {data.snapshots.length > 0 && (
              <div className="grid gap-1">
                {data.snapshots.map((s) => (
                  <div key={s.id} data-testid="backup-snapshot" className="flex flex-wrap items-baseline gap-x-3 text-sm">
                    <span className="font-mono text-xs">{s.id.slice(0, 12)}</span>
                    <span className="font-mono text-xs text-muted-foreground">{s.time}</span>
                    {s.tags && s.tags.length > 0 && <span className="text-xs text-muted-foreground">{s.tags.map((tg) => tg === "pre-restore" ? "safety backup" : tg).join(", ")}</span>}
                    <span className="text-xs text-muted-foreground">{s.size} bytes</span>
                  </div>
                ))}
              </div>
            )}
          </>
        )}
        {msg && (
          <p data-testid="backup-msg" className="text-sm text-muted-foreground">
            {msg}
          </p>
        )}
        <div className="flex flex-wrap gap-2">
          <Button variant="outline" size="sm" disabled={busy || noPassword} onClick={() => void act(() => api.runBackup(""), "Node backed up")} data-testid="backup-run-node">
            {busy ? <Loader2 className="size-4 animate-spin" /> : null} Back up node
          </Button>
          <Button variant="outline" size="sm" disabled={busy || noPassword} title="Keep only the newest backups on this node" onClick={() => void act(() => api.forgetBackups(), "Old backups deleted (newest kept)")} data-testid="backup-forget">
            Delete old backups
          </Button>
        </div>
      </CardContent>
    </Card>
  );
}

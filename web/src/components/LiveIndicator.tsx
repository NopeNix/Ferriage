import { useEffect, useState } from "react";
import { AlertTriangle } from "lucide-react";
import { subscribeStreamStatus } from "../api/events";

/** Grace before the stale banner appears: brief SSE blips
 *  (reconnects are routine) must not flash a warning. */
const STALE_GRACE_MS = 5_000;

/** Header liveness (WP 5.1): "● Live · updated Xs ago" while the
 *  SSE stream is up, a stale banner when it drops (after the
 *  grace). A dead stream degrades the display only — management
 *  stays reachable via the safety-net refetch and retry buttons. */
export function LiveIndicator({ lastAt }: { lastAt: number | null }) {
  const [online, setOnline] = useState(true);
  const [offlineSince, setOfflineSince] = useState<number | null>(null);
  const [now, setNow] = useState(() => Date.now());

  useEffect(
    () =>
      subscribeStreamStatus((isOnline) => {
        setOnline(isOnline);
        setOfflineSince((prev) => (isOnline ? null : (prev ?? Date.now())));
      }),
    [],
  );

  useEffect(() => {
    const id = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(id);
  }, []);

  const ago = lastAt === null ? null : Math.max(0, Math.floor((now - lastAt) / 1000));
  const label = ago === null ? "Live" : ago < 2 ? "Live · just now" : `Live · updated ${ago}s ago`;
  const stale = !online && offlineSince !== null && now - offlineSince >= STALE_GRACE_MS;

  if (stale) {
    return (
      <span
        data-testid="live-stale"
        className="flex items-center gap-1.5 rounded-md border border-destructive/50 px-2 py-1 text-xs text-destructive"
        role="status"
      >
        <AlertTriangle className="size-3.5" />
        Live updates paused — showing last known state
      </span>
    );
  }
  return (
    <span data-testid="live-indicator" className="flex items-center gap-1.5 text-xs text-muted-foreground" role="status">
      <span className="size-2 rounded-full bg-emerald-500" aria-hidden />
      {label}
    </span>
  );
}

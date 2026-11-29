import { useCallback, useEffect, useRef, useState } from "react";
import { ChevronLeft, ChevronRight, Download, History, Loader2 } from "lucide-react";
import { api } from "../api/client";
import type { AuditEntry } from "../api/types";
import { useLiveTopic } from "../hooks/useLiveTopic";
import { Button } from "./ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "./ui/card";

const PAGE_SIZE = 50;

/** Time-range presets (ROADMAP 5.2 #7): null = no lower bound. */
const RANGES = [
  { value: "all", label: "All time", hours: null },
  { value: "24h", label: "Last 24h", hours: 24 },
  { value: "7d", label: "Last 7d", hours: 24 * 7 },
  { value: "30d", label: "Last 30d", hours: 24 * 30 },
] as const;

type RangeValue = (typeof RANGES)[number]["value"];

/** since-param for a range preset (RFC 3339, UTC), or undefined. */
function sinceFor(range: RangeValue, now: Date): string | undefined {
  const def = RANGES.find((r) => r.value === range);
  if (!def || def.hours == null) return undefined;
  return new Date(now.getTime() - def.hours * 3_600_000).toISOString();
}

/**
 * Debounce hook (ROADMAP 5.2 #7): the audit filters must
 * not fire per keystroke — typing fires at most one request
 * per 300ms. Returns the debounced value.
 */
function useDebounced(value: string, delayMs = 300): string {
  const [debounced, setDebounced] = useState(value);
  useEffect(() => {
    const id = setTimeout(() => setDebounced(value), delayMs);
    return () => clearTimeout(id);
  }, [value, delayMs]);
  return debounced;
}

// AuditLog is the read-only audit card (ADR 0008): who did
// what, when. Entries come from the peer's append-only JSONL
// (one line per mutating operator action, actor reported by
// the BFF from the verified session). There is no write or
// delete UI — the log is append-only by API design. Search
// rides POST /audit/search (ADR 0039) with a server-side
// pager (total count) and an export button for the raw file.
interface FilterState {
  actor: string;
  action: string;
  range: RangeValue;
  page: number;
}

export function AuditLog() {
  const [entries, setEntries] = useState<AuditEntry[] | null>(null);
  const [total, setTotal] = useState(0);
  const [filter, setFilter] = useState<FilterState>({ actor: "", action: "", range: "all", page: 0 });
  const [loading, setLoading] = useState(true);

  const debouncedActor = useDebounced(filter.actor);
  const debouncedAction = useDebounced(filter.action);

  // Debounced filters + page in one object: a filter change
  // resets the page atomically in the same state update, so
  // `load` never fires with new filters + a stale page.
  const load = useCallback(async () => {
    setLoading(true);
    try {
      const resp = await api.auditSearch({
        limit: PAGE_SIZE,
        offset: filter.page * PAGE_SIZE,
        actor: debouncedActor.trim() || undefined,
        action: debouncedAction.trim() || undefined,
        since: sinceFor(filter.range, new Date()),
      });
      setEntries(resp.entries);
      setTotal(resp.total);
    } catch {
      setEntries(null);
    } finally {
      setLoading(false);
    }
  }, [debouncedActor, debouncedAction, filter.range, filter.page]);

  // WP 5.1: the `audit` SSE topic refetches whenever the peer
  // records a mutation; the error state keeps a Retry button
  // (recovery, not a refresh). Filter/page/range changes
  // refetch directly — the live hook only re-runs `load` on its
  // own triggers (mount, SSE, reconnect), all of which see the
  // latest filter via the refetchRef in the hook.
  const { refetch: retry } = useLiveTopic("audit", load, { safetyNetMs: false });
  const mounted = useRef(false);
  useEffect(() => {
    if (!mounted.current) {
      mounted.current = true;
      return;
    }
    void load();
  }, [load]);

  const page = filter.page;
  const pageCount = Math.max(1, Math.ceil(total / PAGE_SIZE));
  const from = total === 0 ? 0 : page * PAGE_SIZE + 1;
  const to = Math.min(total, page * PAGE_SIZE + PAGE_SIZE);
  const hasPrev = page > 0;
  const hasNext = page < pageCount - 1;

  return (
    <Card data-testid="audit-log">
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <History className="size-5" />
          Audit log
        </CardTitle>
        <CardDescription>
          Who did what, when — recorded by the peer for every mutating action (deploy, export, import, compose save, exec, onboard).
          Read-only; the peer appends, nobody edits.
        </CardDescription>
      </CardHeader>
      <CardContent className="grid gap-3">
        <div className="flex flex-wrap items-end gap-2">
          <label className="grid gap-1 text-xs text-muted-foreground">
            Actor
            <input
              className="rounded-md border border-input bg-background px-2 py-1 text-sm text-foreground"
              placeholder="any"
              value={filter.actor}
              onChange={(e) => setFilter((f) => ({ ...f, actor: e.target.value, page: 0 }))}
              data-testid="audit-actor-filter"
            />
          </label>
          <label className="grid gap-1 text-xs text-muted-foreground">
            Action
            <input
              className="rounded-md border border-input bg-background px-2 py-1 text-sm text-foreground"
              placeholder="deploy, exec, …"
              value={filter.action}
              onChange={(e) => setFilter((f) => ({ ...f, action: e.target.value, page: 0 }))}
              data-testid="audit-action-filter"
            />
          </label>
          <label className="grid gap-1 text-xs text-muted-foreground">
            Time range
            <select
              className="rounded-md border border-input bg-background px-2 py-1 text-sm text-foreground"
              value={filter.range}
              onChange={(e) => setFilter((f) => ({ ...f, range: e.target.value as RangeValue, page: 0 }))}
              data-testid="audit-range-filter"
            >
              {RANGES.map((r) => (
                <option key={r.value} value={r.value}>
                  {r.label}
                </option>
              ))}
            </select>
          </label>
          <a
            href={api.auditExportUrl}
            download="audit.jsonl"
            data-testid="audit-export"
            className="inline-flex h-9 items-center gap-2 rounded-md border border-input bg-background px-3 text-sm font-medium hover:bg-accent hover:text-accent-foreground"
          >
            <Download className="size-4" />
            Export
          </a>
          {loading && <Loader2 className="size-4 animate-spin text-muted-foreground" aria-label="Loading" />}
        </div>
        {entries === null ? (
          <div className="flex flex-wrap items-center gap-3">
            <p data-testid="audit-error" className="text-sm text-muted-foreground">
              Could not load the audit log.
            </p>
            <Button variant="outline" size="sm" onClick={() => void retry()} data-testid="audit-retry">
              Retry
            </Button>
          </div>
        ) : entries.length === 0 ? (
          <p data-testid="audit-empty" className="text-sm text-muted-foreground">
            No audit entries yet — deploy a stack or run a command and it will be recorded here.
          </p>
        ) : (
          <>
            <div className="grid gap-1">
              {entries.map((e, i) => (
                <div key={`${e.ts}-${i}`} data-testid="audit-entry" className="flex flex-wrap items-baseline gap-x-3 gap-y-0.5 text-sm">
                  <span className="font-mono text-xs text-muted-foreground">{e.ts}</span>
                  <span className="font-medium">{e.actor}</span>
                  <span className="rounded bg-muted px-1.5 py-0.5 text-xs">{e.action}</span>
                  {e.target && <span className="text-muted-foreground">{e.target}</span>}
                  <span className={e.status >= 400 ? "text-destructive" : "text-emerald-600"}>{e.status}</span>
                  {e.detail && <span className="text-xs text-muted-foreground">{e.detail}</span>}
                </div>
              ))}
            </div>
            <div className="flex flex-wrap items-center gap-2 text-sm text-muted-foreground" data-testid="audit-pager">
              <span data-testid="audit-count">
                Showing {from}–{to} of {total}
              </span>
              <Button
                variant="outline"
                size="sm"
                disabled={!hasPrev || loading}
                onClick={() => setFilter((f) => ({ ...f, page: Math.max(0, f.page - 1) }))}
                data-testid="audit-prev"
              >
                <ChevronLeft className="size-4" />
                Previous
              </Button>
              <Button
                variant="outline"
                size="sm"
                disabled={!hasNext || loading}
                onClick={() => setFilter((f) => ({ ...f, page: f.page + 1 }))}
                data-testid="audit-next"
              >
                Next
                <ChevronRight className="size-4" />
              </Button>
            </div>
          </>
        )}
      </CardContent>
    </Card>
  );
}

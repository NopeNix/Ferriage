import { useCallback, useEffect, useRef, useState } from "react";
import { ArrowRight, Pin, Terminal } from "lucide-react";
import { api } from "../api/client";
import type { ConsolePinItem } from "../api/client";
import { forgetLocalPin, joinConsoleSessions, listLocalPinned } from "../lib/pins";
import type { ConsoleSessionRow } from "../lib/pins";
import { fmtBytes } from "../nav/statsfmt";
import { cn } from "../lib/utils";
import { Badge } from "./ui/badge";
import { Button } from "./ui/button";
import { ConfirmDestructive } from "./ConfirmDestructive";
import type { ConsoleJumpTarget } from "./ServiceTools";

// WP-7 slice 3 (spec 3.4/3.5): the "All terminals" popover.
// Anchored panel inside the ServiceTools root (non-portal, so
// it composites in native fullscreen). Owns open-only 3s
// visibility-gated polling, the pins.ts join, row rendering,
// End (§3.3) and Jump dispatch (§3.3). The trigger lives in
// ServiceTools; this component renders only while open.

export interface ConsoleSessionsProps {
  open: boolean;
  onClose: () => void;
  peerNames: Record<string, string>;
  onJump: (t: ConsoleJumpTarget) => void;
  exitFullscreenFirst?: () => Promise<void> | void;
  stack: string;
  service: string;
  peer?: string;
  // Render-time stack resolvability for Jump (§3.3): returns
  // true when (peer, stack) resolves to a MeshStackRow.
  canJump?: (peer: string | undefined, stack: string) => boolean;
  // Jump-label override for adoption flows are handled by
  // ServiceTools from the target; nothing needed here.
  onAfterChange?: () => void;
}

const SOURCE_TAG: Record<ConsoleSessionRow["source"], { text: string; variant: "default" | "secondary" | "outline" }> = {
  both: { text: "held by this UI server", variant: "default" },
  "local-only": { text: "known locally only", variant: "secondary" },
  "bff-only": { text: "from another browser", variant: "outline" },
};

function fmtCreated(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  const now = new Date();
  const sameDay = d.toDateString() === now.toDateString();
  const time = d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
  if (sameDay) return time;
  const day = d.toLocaleDateString([], { month: "short", day: "numeric" });
  return `${day} ${time}`;
}

function relativeAgo(ms: number, nowTick: number): string {
  const s = Math.max(0, Math.floor((nowTick - ms) / 1000));
  if (s < 5) return "just now";
  return `${s}s ago`;
}

export function ConsoleSessions({
  open,
  onClose,
  peerNames,
  onJump,
  exitFullscreenFirst,
  stack,
  service,
  peer,
  canJump,
  onAfterChange,
}: ConsoleSessionsProps) {
  const resolvePeerDisplay = useCallback(
    (p: string | null, metaKnown: boolean) => {
      if (!metaKnown) return "Unknown peer";
      if (p === null) return "this peer";
      return peerNames[p] ?? p;
    },
    [peerNames],
  );

  const [bffPins, setBffPins] = useState<ConsolePinItem[] | null>(null);
  const [lastGood, setLastGood] = useState<ConsolePinItem[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [lastGoodAt, setLastGoodAt] = useState<number | null>(null);
  const [nowTick, setNowTick] = useState(() => Date.now());
  const [busyPin, setBusyPin] = useState<string | null>(null);
  const [confirmRow, setConfirmRow] = useState<ConsoleSessionRow | null>(null);
  const inFlightRef = useRef(false);
  const intervalRef = useRef<number | null>(null);
  const panelRef = useRef<HTMLDivElement | null>(null);
  // Timestamp of an Esc that just closed the confirm dialog, so
  // the trailing keydown (same event, handlers re-armed after the
  // dialog unmounts) does not also close the popover (474).
  const confirmEscRef = useRef(0);

  const fetchNow = useCallback(async () => {
    if (inFlightRef.current) return;
    inFlightRef.current = true;
    try {
      const pins = await api.listConsolePins();
      setBffPins(pins);
      setLastGood(pins);
      setError(null);
      setLastGoodAt(Date.now());
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      inFlightRef.current = false;
    }
  }, []);

  // Open-only polling (§3.4): immediate fetch on open, 3s
  // interval while visible, visibilitychange pauses/resumes.
  useEffect(() => {
    if (!open) return;
    void fetchNow();
    const startInterval = () => {
      if (intervalRef.current !== null) return;
      intervalRef.current = window.setInterval(() => {
        if (typeof document !== "undefined" && document.visibilityState === "hidden") return;
        void fetchNow();
      }, 3000);
    };
    const stopInterval = () => {
      if (intervalRef.current !== null) {
        window.clearInterval(intervalRef.current);
        intervalRef.current = null;
      }
    };
    startInterval();
    const tick = window.setInterval(() => setNowTick(Date.now()), 1000);
    const onVis = () => {
      if (document.visibilityState === "hidden") {
        stopInterval();
      } else {
        void fetchNow();
        startInterval();
      }
    };
    document.addEventListener("visibilitychange", onVis);
    return () => {
      stopInterval();
      window.clearInterval(tick);
      document.removeEventListener("visibilitychange", onVis);
    };
  }, [open, fetchNow]);

  // Dismiss: Esc + outside-click while open (§3.5). While the
  // End confirm is open the modal owns dismissal: the dialog
  // renders in a Radix portal at <body>, outside this panel's
  // subtree, so a plain outside-mousedown check would close the
  // popover (unmounting the dialog) on the ack click itself —
  // session 474. Suspend both handlers then, and never treat a
  // dialog-portal mousedown as "outside" either way.
  const confirmOpen = confirmRow !== null;
  // While the confirm is open, a capture-phase Esc listener
  // stamps the event; Radix uses it to close the dialog, and
  // when the effect below re-arms (confirmRow -> null) the same
  // keydown must not fall through to closing the popover.
  useEffect(() => {
    if (!confirmOpen) return;
    const stamp = (e: KeyboardEvent) => {
      if (e.key === "Escape") confirmEscRef.current = Date.now();
    };
    document.addEventListener("keydown", stamp, true);
    return () => document.removeEventListener("keydown", stamp, true);
  }, [confirmOpen]);
  useEffect(() => {
    if (!open || confirmOpen) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Escape") return;
      if (Date.now() - confirmEscRef.current < 500) return;
      onClose();
    };
    const onMouse = (e: MouseEvent) => {
      const el = panelRef.current;
      const target = e.target as Element;
      if (target.closest?.('[data-slot="dialog-content"]')) return;
      if (el && !el.contains(e.target as Node) && !target.closest?.('[data-testid="console-sessions-toggle"]')) onClose();
    };
    document.addEventListener("keydown", onKey);
    document.addEventListener("mousedown", onMouse);
    return () => {
      document.removeEventListener("keydown", onKey);
      document.removeEventListener("mousedown", onMouse);
    };
  }, [open, confirmOpen, onClose]);

  // Local truth is re-read every render (synchronous storage):
  // pins created/unpinned behind the popover appear without a
  // remount, and the 1s Updated tick keeps rows fresh (§3.4).
  const localPins = open ? listLocalPinned() : [];
  const rows = joinConsoleSessions(localPins, bffPins ?? [], resolvePeerDisplay);

  const refresh = useCallback(() => {
    void (async () => {
      // local re-read happens via listLocalPinned in render
      await fetchNow();
      onAfterChange?.();
    })();
  }, [fetchNow, onAfterChange]);

  const jumpDisabled = (row: ConsoleSessionRow): boolean => {
    if (row.dead) return true;
    if (!row.metaKnown) return true;
    if (!row.stack || !row.service) return true;
    if (busyPin === row.pinId) return true;
    if (canJump) {
      const p = row.bff ? (row.bff.peer ?? undefined) : row.local?.peer;
      // local-only peer comes from the local ref; both/bff-only
      // from BFF meta. When they disagree BFF wins (§3.2).
      const peerForJump = row.local && !row.bff ? row.local.peer : p;
      if (!canJump(peerForJump, row.stack)) return true;
    }
    return false;
  };

  const dispatchJump = (row: ConsoleSessionRow) => {
    if (jumpDisabled(row)) return;
    const targetStack = row.local && !row.bff ? row.local.stack : (row.stack ?? row.local?.stack ?? "");
    const targetService = row.local && !row.bff ? row.local.service : (row.service ?? row.local?.service ?? "");
    const targetPeer = row.local && !row.bff ? row.local.peer : row.bff ? (row.bff.peer ?? undefined) : row.local?.peer;
    const t: ConsoleJumpTarget = {
      stack: targetStack,
      service: targetService,
      peer: targetPeer,
      pinId: row.pinId,
      label: row.label,
    };
    if (row.local) t.sessionId = row.local.sessionId;
    onJump(t);
    onClose();
  };

  const endLocalOnly = (row: ConsoleSessionRow) => {
    forgetLocalPin(row.pinId);
    onAfterChange?.();
    refresh();
  };

  const requestEnd = async (row: ConsoleSessionRow) => {
    if (row.source === "local-only" || row.dead) {
      endLocalOnly(row);
      return;
    }
    if (exitFullscreenFirst) await exitFullscreenFirst();
    setConfirmRow(row);
  };

  const confirmEnd = async () => {
    const row = confirmRow;
    setConfirmRow(null);
    if (!row) return;
    setBusyPin(row.pinId);
    try {
      await api.killConsolePin(row.pinId);
    } catch (err) {
      setBusyPin(null);
      setError(err instanceof Error ? err.message : String(err));
      return;
    }
    setBusyPin(null);
    if (row.local) forgetLocalPin(row.pinId);
    onAfterChange?.();
    refresh();
  };

  if (!open) return null;

  const heldCount = rows.filter((r) => r.source !== "local-only").length;
  const localOnlyCount = rows.filter((r) => r.source === "local-only").length;
  const hasRows = rows.length > 0;
  const firstOpenError = error !== null && lastGood === null && !hasRows;
  const updatedLabel =
    lastGoodAt === null ? "not loaded yet" : `Updated ${relativeAgo(lastGoodAt, nowTick)}`;

  return (
    <div
      ref={panelRef}
      data-testid="console-sessions-popover"
      role="dialog"
      aria-label="All terminals"
      className="absolute right-2 top-full z-20 mt-1 w-[min(26rem,calc(100vw-1rem))] max-w-[26rem] overflow-hidden rounded-xl border bg-popover text-popover-foreground shadow-lg"
    >
      <div className="border-b px-3.5 pb-2.5 pt-3">
        <div className="flex items-center gap-2">
          <Terminal className="size-4 shrink-0 text-muted-foreground" aria-hidden />
          <h3 className="text-sm font-semibold">All terminals</h3>
          <span className="ml-auto text-[11px] tabular-nums text-muted-foreground" data-testid="console-sessions-updated">
            {updatedLabel}
          </span>
        </div>
        <p className="mt-1 text-xs leading-snug text-muted-foreground">
          Held by this UI server — other UI servers have their own lists
        </p>
      </div>

      <div className={cn("max-h-[min(70dvh,28rem)] overflow-y-auto", error !== null && lastGood !== null && "opacity-60")}>
        {firstOpenError ? (
          <p data-testid="console-sessions-error" role="alert" className="px-3.5 py-3 text-sm text-destructive">
            Could not load terminals from the UI server: {error}
          </p>
        ) : !hasRows ? (
          error !== null ? (
            <p data-testid="console-sessions-error" role="alert" className="px-3.5 py-3 text-sm text-destructive">
              Could not load terminals from the UI server: {error}
            </p>
          ) : (
            <p data-testid="console-sessions-empty" className="px-3.5 py-4 text-sm leading-snug text-muted-foreground">
              No pinned terminals yet. Pin a terminal in any console and it will appear here — it stays alive (held
              by this UI server) even after you leave the stack.
            </p>
          )
        ) : (
          <ul className="divide-y">
            {rows.map((row) => {
              const tag = SOURCE_TAG[row.source];
              const stackSvc =
                row.stack || row.service
                  ? `${row.stack ?? "?"} / ${row.service ?? "?"}`
                  : "unknown stack / service";
              const deadBffOnly = row.dead && row.source === "bff-only";
              const isBusy = busyPin === row.pinId;
              const unavailable =
                !row.dead &&
                row.metaKnown &&
                row.stack &&
                canJump &&
                !canJump(row.local && !row.bff ? row.local.peer : row.bff ? (row.bff.peer ?? undefined) : row.local?.peer, row.stack);
              return (
                <li key={row.pinId} data-testid={`console-session-row-${row.pinId}`} className="px-3.5 py-2.5">
                  <div className="flex items-center gap-1.5">
                    {row.source !== "bff-only" && <Pin className="size-3.5 shrink-0 text-primary" aria-hidden />}
                    <span className="min-w-0 truncate text-sm font-medium">{row.label}</span>
                    <Badge variant={tag.variant} className="ml-auto shrink-0">
                      {tag.text}
                    </Badge>
                    {row.dead && (
                      <Badge variant="outline" className="shrink-0 text-destructive">
                        ended
                      </Badge>
                    )}
                  </div>
                  <p className="mt-1 flex flex-wrap items-center gap-x-1.5 gap-y-0.5 text-xs text-muted-foreground">
                    <span className="font-medium text-foreground/80">{stackSvc}</span>
                    <span aria-hidden>·</span>
                    <span>{row.peerDisplay}</span>
                    {row.source !== "local-only" && (
                      <>
                        <span aria-hidden>·</span>
                        {row.dead ? (
                          <span>ended — will disappear shortly</span>
                        ) : row.attached ? (
                          <span className="inline-flex items-center gap-1">
                            <span className="inline-block size-1.5 rounded-full bg-emerald-500" aria-hidden />
                            attached
                          </span>
                        ) : (
                          <span className="inline-flex items-center gap-1">
                            <span className="inline-block size-1.5 rounded-full bg-amber-500" aria-hidden />
                            not attached
                          </span>
                        )}
                      </>
                    )}
                    {row.bytesSeen !== null && (
                      <>
                        <span aria-hidden>·</span>
                        <span>{fmtBytes(row.bytesSeen)} output</span>
                      </>
                    )}
                    {row.createdAt && (
                      <>
                        <span aria-hidden>·</span>
                        <span>{fmtCreated(row.createdAt)}</span>
                      </>
                    )}
                  </p>
                  {unavailable && (
                    <p className="mt-1 text-xs leading-snug text-muted-foreground">
                      This stack isn&apos;t reachable from the mesh right now — its terminal is still held by the UI
                      server.
                    </p>
                  )}
                  <div className="mt-2 flex items-center gap-1.5">
                    <Button
                      size="sm"
                      variant="secondary"
                      data-testid={`console-session-jump-${row.pinId}`}
                      aria-label={`Jump to ${row.label}`}
                      disabled={jumpDisabled(row)}
                      onClick={() => dispatchJump(row)}
                      className="h-9 [@media(pointer:coarse)]:h-10"
                    >
                      <ArrowRight className="size-3.5" aria-hidden />
                      Jump
                    </Button>
                    <Button
                      size="sm"
                      variant="ghost"
                      data-testid={`console-session-end-${row.pinId}`}
                      aria-label={`End ${row.label}`}
                      disabled={deadBffOnly || isBusy}
                      onClick={() => void requestEnd(row)}
                      className="h-9 text-destructive hover:bg-destructive/10 hover:text-destructive [@media(pointer:coarse)]:h-10"
                    >
                      End
                    </Button>
                    {isBusy && <span className="text-xs text-muted-foreground">ending…</span>}
                  </div>
                </li>
              );
            })}
          </ul>
        )}
      </div>

      {error !== null && lastGood !== null && hasRows && (
        <p data-testid="console-sessions-error" role="alert" className="border-t px-3.5 py-2 text-xs text-destructive">
          Could not load terminals from the UI server: {error} — showing the last loaded list.
        </p>
      )}
      {error !== null && lastGood === null && hasRows && (
        <p className="border-t px-3.5 py-2 text-xs text-muted-foreground">
          UI server list unavailable — showing this browser&apos;s pins only
        </p>
      )}

      <div className="border-t bg-muted/40 px-3.5 py-2 text-[11px] text-muted-foreground">
        {hasRows ? (
          <>
            {heldCount} held here · {localOnlyCount} known only in this browser
          </>
        ) : (
          "Pinned terminals stay alive on this UI server even after you leave the stack"
        )}
        <span className="sr-only">
          {stack}/{service}
          {peer ?? ""}
        </span>
      </div>

      <ConfirmDestructive
        open={confirmRow !== null}
        testId="console-session-end-confirm"
        title="End this terminal?"
        consequences={
          confirmRow
            ? [
                `${confirmRow.label} (${confirmRow.stack && confirmRow.service ? `${confirmRow.stack} / ${confirmRow.service}` : "unknown stack/service"}) on ${confirmRow.peerDisplay} is a pinned session held by the UI server`,
                ...(confirmRow.source === "bff-only" ? ["Pinned from another browser or UI instance"] : []),
                "Ending it closes the shell for every view of this terminal",
              ]
            : []
        }
        irreversible="This cannot be undone — the session history and running commands are lost."
        acknowledgeLabel={confirmRow ? `I understand ${confirmRow.label} will be ended` : ""}
        acknowledgeTestId="console-session-end-confirm-ack"
        confirmLabel="End terminal"
        confirmTestId="console-session-end-confirm-btn"
        onConfirm={() => void confirmEnd()}
        onCancel={() => setConfirmRow(null)}
      />
    </div>
  );
}

export default ConsoleSessions;

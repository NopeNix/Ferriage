import { useCallback, useEffect, useRef, useState } from "react";
import { ArrowDownToLine, Maximize, Minimize, Pin, PinOff, RotateCw, X } from "lucide-react";
import { Terminal } from "@xterm/xterm";
import "@xterm/xterm/css/xterm.css";
import { FitAddon } from "@xterm/addon-fit";
import { SearchAddon } from "@xterm/addon-search";
import { LazyLog, ScrollFollow } from "@melloware/react-logviewer";
import { api, consoleUrl, newPinId, pinProtocol } from "../api/client";
import { getPin, setPin } from "../lib/pins";
import type { ExecResult, LogLine } from "../api/types";
import { useTheme } from "../hooks/useTheme";
import { cn } from "../lib/utils";
import { appendSuffix, renderLine, trimToCap } from "./logBuffer";
import { getLogTail, setLogTail, LOG_TAILS } from "../lib/logTail";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "./ui/select";
import { Badge } from "./ui/badge";
import { Button } from "./ui/button";

export type Tool = "logs" | "exec" | "console";

interface Props {
  stack: string;
  service: string;
  // Session 123: hide a keep-alive console WITHOUT
  // unmounting its xterm. When true the xterm effect
  // skips its `{"type":"close"}` cleanup (same as pin)
  // and the WS is a detach — the BFF/console stays alive
  // invisibly. The visible slot always passes false.
  keepAlive?: boolean;
  // WP-7 standard (§2.4): visibility of this slot. Visible
  // slot passes true, hidden keep-alive slots false. Gates
  // ONLY the logs branch: while false, logs polling stops;
  // a false→true transition resets logs to latest. Console
  // keep-alive semantics (keepAlive above) are untouched.
  // Default undefined = visible (other callers/tests).
  active?: boolean;
  // Owning peer's configured URL for remote stacks (ADR
  // 0022): every call routes through the mesh proxy.
  // Undefined = the local peer.
  peer?: string;
  // Active tool. Lifted to ServicesTable (session 115)
  // so row buttons and drawer tabs drive the same state.
  tool: Tool;
  // Switch tools from inside the drawer.
  onChange: (tool: Tool) => void;
  // Collapse the drawer.
  onClose: () => void;
  // Session 120, fix 3: when set, the console WS is
  // dialled with `pinProtocol(pinId)` and the BFF holds
  // the upstream pipe as a re-attachable pin
  // (web/bff/pins.mjs) — the session survives drawer
  // close, overview navigation, and even a fresh tab
  // from the same UI origin. Unset = today's behaviour.
  pinId?: string | null;
  // Session 120, fix 3: reports pin-state transitions
  // (pin / unpin / end) so the parent can show badges.
  onPinChange?: (pinId: string | null, pinned: boolean) => void;
}

const TOOLS = ["logs", "exec", "console"] as const;

const splitCmd = (raw: string): string[] =>
  raw.trim().split(/\s+/).filter(Boolean);

const termTheme = (dark: boolean) => ({
  background: dark ? "#000000" : "#1e1e2e",
  foreground: dark ? "#d4d4d4" : "#cdd6f4",
  cursor: dark ? "#ffffff" : "#f5e0dc",
});

export function ServiceTools({ stack, service, peer, tool, onChange, onClose, pinId, onPinChange, keepAlive, active }: Props) {
  const [lines, setLines] = useState<LogLine[]>([]);
  // WP-7 standard (§2.1/§2.5): the LazyLog runs in `external`
  // mode — this component holds the buffer and appends only;
  // `text` is never passed, so the library never resets its
  // virtual list on a poll. Follow state lives in ScrollFollow.
  const logRef = useRef<InstanceType<typeof LazyLog> | null>(null);
  const logsScrollRef = useRef<HTMLDivElement | null>(null);
  const sfRef = useRef<{ startFollowing: () => void; stopFollowing: () => void } | null>(null);
  const [following, setFollowing] = useState(true);
  const followingRef = useRef(true);
  const setFollowingBoth = useCallback((v: boolean) => {
    followingRef.current = v;
    setFollowing(v);
    if (v) setNewBelow(0);
  }, []);
  // Land-at-latest (§2.4): startFollowing alone can be swallowed
  // by the library's isScrolling guard right after a clear(), so
  // nudge the real scroller to the bottom over two frames (after
  // appendLines has laid out rows). Direct scrollTop, never the
  // scrollToLine prop.
  const landPendingRef = useRef(false);
  const landAtLatest = useCallback(() => {
    // Landing latch: post-clear() layout transients fire scroll
    // ticks with gap>18 before rows settle at the bottom. Those
    // ticks must not detach the follow just engaged (§2.4). The
    // latch clears on the first tick that reports gap<=18 (the
    // browser always fires one once rows settle).
    landPendingRef.current = true;
    sfRef.current?.startFollowing();
    setFollowingBoth(true);
    requestAnimationFrame(() =>
      requestAnimationFrame(() => {
        const sc = logsScrollRef.current?.querySelector(".react-lazylog");
        if (sc) sc.scrollTop = sc.scrollHeight;
      }),
    );
  }, [setFollowingBoth]);
  const [bufferCount, setBufferCount] = useState(0);
  const [newBelow, setNewBelow] = useState(0);
  const [truncated, setTruncated] = useState(false);
  const [tail, setTail] = useState<number>(() => getLogTail(stack, peer, service));
  const tailRef = useRef(tail);
  tailRef.current = tail;
  const bufferRef = useRef<LogLine[]>([]);
  const loadedRef = useRef(false);
  const prevActiveRef = useRef<boolean | undefined>(undefined);
  const [logsErr, setLogsErr] = useState<string | null>(null);
  const [cmd, setCmd] = useState("ls -la /");
  const [execOut, setExecOut] = useState<ExecResult | null>(null);
  const [execErr, setExecErr] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [termErr, setTermErr] = useState<string | null>(null);
  const execSeq = useRef(0);
  const logsSeq = useRef(0);
  // ---- logs: append-only tail poll (WP-7 standard §2.3) ----
  // Initial / tail-change / reload: full tail → clear+append.
  // Steady poll: `since` = last buffered ts → appendSuffix dedupe.
  // Errors keep the buffer untouched (§2.3 Failure).
  const loadLogs = useCallback(async () => {
    const req = ++logsSeq.current;
    setLogsErr(null);
    try {
      const res = await api.logs(stack, service, tailRef.current, peer);
      if (req !== logsSeq.current) return;
      const fresh = Array.isArray(res.lines) ? res.lines : [];
      setTruncated(!!res.truncated);
      bufferRef.current = fresh;
      loadedRef.current = true;
      logRef.current?.clear?.();
      logRef.current?.appendLines?.(fresh.map(renderLine));
      setBufferCount(fresh.length);
      setLines(fresh);
      landAtLatest();
    } catch (err) {
      if (req !== logsSeq.current) return;
      setLogsErr(err instanceof Error ? err.message : String(err));
    }
  }, [stack, service, peer, landAtLatest]);

  const pollLogs = useCallback(async () => {
    const req = ++logsSeq.current;
    try {
      const buf = bufferRef.current;
      const lastTs = buf.length ? buf[buf.length - 1].ts : undefined;
      const res = await api.logs(stack, service, tailRef.current, peer, lastTs);
      if (req !== logsSeq.current) return;
      const fresh = Array.isArray(res.lines) ? res.lines : [];
      setLogsErr(null);
      const sinceSet = !!lastTs;
      const { lines: merged, added, reload } = appendSuffix(buf, fresh, sinceSet);
      if (reload) {
        void loadLogs();
        return;
      }
      if (added === 0) return;
      const trimmed = trimToCap(merged, tailRef.current);
      bufferRef.current = trimmed;
      if (trimmed.length !== merged.length) {
        // §2.1.3: cap exceeded → rebuild once (rare, not per-poll).
        logRef.current?.clear?.();
        logRef.current?.appendLines?.(trimmed.map(renderLine));
      } else {
        logRef.current?.appendLines?.(fresh.slice(fresh.length - added).map(renderLine));
      }
      setBufferCount(trimmed.length);
      setLines(trimmed);
      if (!followingRef.current) setNewBelow((n) => n + added);
    } catch (err) {
      if (req !== logsSeq.current) return;
      setLogsErr(err instanceof Error ? err.message : String(err));
    }
  }, [stack, service, peer, loadLogs]);

  const logsVisible = tool === "logs" && active !== false;

  // Entry paths (§2.4): tool switch to logs, keep-alive
  // resurface (active false→true), and stack/service/peer
  // change all funnel into a fresh initial load at latest.
  // ctxKey effect: a prop change discards the stale buffer.
  const ctxKey = `${stack}\u0000${service}\u0000${peer ?? ""}`;
  const prevCtx = useRef(ctxKey);
  useEffect(() => {
    if (prevCtx.current !== ctxKey) {
      prevCtx.current = ctxKey;
      bufferRef.current = [];
      loadedRef.current = false;
      setTail(getLogTail(stack, peer, service));
    }
  });

  useEffect(() => {
    const was = prevActiveRef.current;
    prevActiveRef.current = active;
    if (!logsVisible) return;
    const resurfaced = was === false;
    if (resurfaced || !loadedRef.current) {
      void loadLogs();
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [tool, active, stack, service, peer]);

  useEffect(() => {
    if (!logsVisible) return;
    const id = setInterval(() => {
      if (loadedRef.current) void pollLogs();
      else void loadLogs();
    }, 3000);
    return () => clearInterval(id);
  }, [logsVisible, pollLogs, loadLogs]);

  const onTailChange = useCallback(
    (v: string) => {
      const n = Number(v);
      if (!Number.isFinite(n)) return;
      setLogTail(stack, peer, service, n);
      tailRef.current = n;
      setTail(n);
      loadedRef.current = false;
      void loadLogs();
    },
    [stack, peer, service, loadLogs],
  );

  const jumpToBottom = useCallback(() => {
    landAtLatest();
  }, [landAtLatest]);

  const logStatus = following
    ? `Following latest · ${bufferCount} lines${truncated ? ` · showing last ${tail}` : ""}`
    : `Scrolled up — ${newBelow} new below`;

  // §2.1.2 epsilon wrapper (stateless, ~6 lines): ScrollFollow's
  // exact-equality bottom test misses by one row when
  // extraLines={1} inflates scrollHeight. Re-engage within one
  // row (18px) of the bottom; otherwise delegate verbatim.
  // NOTE: kept only if live measurement shows the miss — see
  // OPEN in the session evidence; verbatim is tried first.
  const handleSfScroll = useCallback(
    (sf: { onScroll: (a: { scrollTop: number; scrollHeight: number; clientHeight: number }) => void; startFollowing: () => void }) =>
      (args: { scrollTop: number; scrollHeight: number; clientHeight: number }) => {
        // Short log: ScrollFollow ignores scrolls (follow must
        // survive pre-fill) — delegate verbatim, mirror nothing.
        if (args.scrollHeight <= args.clientHeight) {
          sf.onScroll(args);
          return;
        }
        const gap = args.scrollHeight - args.scrollTop - args.clientHeight;
        if (gap <= 18) {
          // Within one row of the bottom: re-engage. startFollowing
          // also covers the exact-equality miss (extraLines={1}
          // inflates scrollHeight by one row, §1.2.4).
          landPendingRef.current = false;
          sf.startFollowing();
          setFollowingBoth(true);
          return;
        }
        if (landPendingRef.current) return;
        sf.onScroll(args);
        setFollowingBoth(false);
      },
    [setFollowingBoth],
  );

  // ---- exec (unchanged) ----
  const runExec = async () => {
    const req = ++execSeq.current;
    setBusy(true);
    setExecErr(null);
    setExecOut(null);
    try {
      const out = await api.exec(stack, service, splitCmd(cmd), peer);
      if (req !== execSeq.current) return;
      setExecOut(out);
    } catch (err) {
      if (req !== execSeq.current) return;
      setExecErr(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  };

  // ---- console: xterm over the WS (114 plan) ----
  const { resolved: theme } = useTheme();
  const termHostRef = useRef<HTMLDivElement | null>(null);
  const termRef = useRef<Terminal | null>(null);
  const fitRef = useRef<FitAddon | null>(null);
  const searchRef = useRef<SearchAddon | null>(null);
  const wsRef = useRef<WebSocket | null>(null);
  const [searchOpen, setSearchOpen] = useState(false);
  const [searchQ, setSearchQ] = useState("");
  const [searchIdx, setSearchIdx] = useState(0);
  // 449: true fullscreen for the tools panel (logs/console).
  // Primary path is Element.requestFullscreen() on the panel
  // root (Esc exits natively); promise rejection or a missing
  // API (iframe/permissions/jsdom) falls back to a fixed
  // inset-0 app-fullscreen class on the same element, toggled
  // by the same button. fullscreenchange is the source of
  // truth for the native path; the console refits on every
  // transition (its ResizeObserver also fires, this covers
  // the case where the host size did not change in layout).
  const rootRef = useRef<HTMLDivElement | null>(null);
  const [fsNative, setFsNative] = useState(false);
  const [fsFallback, setFsFallback] = useState(false);
  const isFs = fsNative || fsFallback;
  // 451: Radix portals to document.body by default, which native
  // fullscreen does not composite — the tail menu opened but was
  // invisible/un-clickable inside FS (finisher450). Portal into
  // this panel root while in FS (native or fallback); body
  // otherwise.
  const portalContainer = isFs ? (rootRef.current ?? undefined) : undefined;
  const refitConsole = useCallback(() => {
    requestAnimationFrame(() => {
      try {
        fitRef.current?.fit();
        const term = termRef.current;
        const ws = wsRef.current;
        if (term && ws?.readyState === WebSocket.OPEN) {
          ws.send(JSON.stringify({ type: "resize", width: term.cols, height: term.rows }));
        }
      } catch {
        /* terminal not mounted (logs/exec tool) — nothing to refit */
      }
    });
  }, []);
  useEffect(() => {
    const onFsChange = () => {
      const native = !!document.fullscreenElement;
      setFsNative(native);
      if (!native) setFsFallback(false);
      // 449: resize scroll ticks from the layout jump must
      // not detach a live follow (desktop FS enter measured
      // "Scrolled up" with gap 1233px) — re-land if following.
      if (followingRef.current) landAtLatest();
      refitConsole();
    };
    document.addEventListener("fullscreenchange", onFsChange);
    return () => document.removeEventListener("fullscreenchange", onFsChange);
  }, [refitConsole]);
  useEffect(() => {
    if (!fsFallback) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") setFsFallback(false);
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, [fsFallback]);
  const toggleFullscreen = useCallback(async () => {
    if (fsNative) {
      try {
        await document.exitFullscreen();
      } catch {
        /* already exited — fullscreenchange reconciles state */
      }
      setFsNative(false);
      refitConsole();
      return;
    }
    if (fsFallback) {
      setFsFallback(false);
      refitConsole();
      return;
    }
    const el = rootRef.current;
    if (!el || typeof el.requestFullscreen !== "function") {
      setFsFallback(true);
      refitConsole();
      return;
    }
    try {
      const p = el.requestFullscreen() as unknown as Promise<void> | undefined;
      if (p && typeof p.then === "function") await p;
      setFsNative(true);
    } catch {
      setFsFallback(true);
    }
    refitConsole();
  }, [fsNative, fsFallback, refitConsole]);
  const handleClose = useCallback(() => {
    if (fsNative) {
      try {
        void document.exitFullscreen();
      } catch {
        /* noop — unmount reconciles */
      }
    }
    setFsNative(false);
    setFsFallback(false);
    onClose();
  }, [fsNative, onClose]);
  // Session 120, fix 3: pin lifecycle is a small FSM.
  // The pin id is persisted per (stack, peer, service)
  // in localStorage (lib/pins) — NOT React state. If it
  // were component state, going back to the Stacks
  // overview (StackDetail unmount) would lose it and the
  // re-opened panel would dial a fresh empty console
  // instead of re-joining the pinned session the BFF
  // still holds (and getting its buffered replay).
  // Dialing with a stored id on mount is the join path.
  // Unpin = clear the id (persistent storage + state);
  // the next dial is plain and the BFF pin dies when its
  // upstream exec dies.
  const storedPinId = getPin(stack, peer, service);
  const [pinned, setPinned] = useState<boolean>(() => storedPinId != null);
  const [consoleKey, setConsoleKey] = useState(0);
  const pinIdRef = useRef<string | null>(storedPinId ?? pinId ?? null);
  // Keep the ref in sync if the parent changes the prop
  // (ServicesTable lifts the pin map, session 120).
  useEffect(() => {
    if (pinId !== undefined) pinIdRef.current = pinId;
  }, [pinId]);

  const togglePin = () => {
    if (pinned) {
      // Unpin: end the persistent session. The current
      // socket detaches (pinned cleanup skips the
      // `close` control frame), the id is forgotten
      // everywhere, and the next dial is a plain exec.
      // The BFF pin's upstream exec is left running — a
      // later fresh dial with the same id would have
      // joined it, but the id is gone, so it leaks until
      // the exec exits on its own (idle timeout / next
      // exec on the host). That is the pinned contract:
      // the BFF has no session-list/forget endpoint.
      setPinned(false);
      setConsoleKey((k) => k + 1);
      pinIdRef.current = null;
      setPin(stack, peer, service, null);
      onPinChange?.(null, false);
    } else {
      // Pin: mint an id, persist it, and re-dial with
      // it. The pinned exec is fresh (a new /bin/sh —
      // the old plain one dies with its socket, as
      // before); from now on every mount dials the same
      // id and the BFF joins the live pin, replaying
      // the ring buffer into a fresh xterm.
      const id = newPinId();
      pinIdRef.current = id;
      setPin(stack, peer, service, id);
      setPinned(true);
      setConsoleKey((k) => k + 1);
      onPinChange?.(id, true);
    }
  };

  useEffect(() => {
    if (tool !== "console") return;
    const host = termHostRef.current;
    if (!host) return;
    setTermErr(null);
    const term = new Terminal({
      fontSize: 13,
      fontFamily: "ui-monospace, SFMono-Regular, Menlo, monospace",
      theme: termTheme(theme === "dark"),
      cursorBlink: true,
    });
    termRef.current = term;
    term.open(host);
    const fit = new FitAddon();
    fitRef.current = fit;
    term.loadAddon(fit);
    const search = new SearchAddon();
    searchRef.current = search;
    term.loadAddon(search);
    fit.fit();

    // xterm needs real pixels both at open and whenever
    // the drawer resizes — ResizeObserver handles both.
    const ro = new ResizeObserver(() => fit.fit());
    ro.observe(host);

    let closed = false;
    // Session 120, fix 3: when pinned, dial the subprotocol
    // so the BFF holds the pipe as a re-attachable pin.
    // `pinned` initialises from the stored id, so a fresh
    // mount after an overview round-trip dials the stored
    // id and the BFF's join path replays the ring buffer
    // into this fresh xterm (the session history).
    const effectivePinId = pinned ? (pinIdRef.current ?? pinId ?? null) : null;
    const ws = effectivePinId
      ? new WebSocket(consoleUrl(stack, service, peer), pinProtocol(effectivePinId))
      : new WebSocket(consoleUrl(stack, service, peer));
    wsRef.current = ws;
    ws.binaryType = "arraybuffer";
    try {
      ws.send(JSON.stringify({ type: "resize", width: term.cols, height: term.rows }));
    } catch {
      /* not open yet — onData/onopen below covers typing */
    }
    ws.onopen = () => {
      try {
        ws.send(JSON.stringify({ type: "resize", width: term.cols, height: term.rows }));
      } catch {
        /* ignore */
      }
    };
    term.onData((d) => {
      if (ws.readyState === WebSocket.OPEN) ws.send(d);
    });
    ws.onmessage = (ev) => {
      if (closed) return;
      if (typeof ev.data === "string" && ev.data.includes('"type"')) {
        try {
          const msg = JSON.parse(ev.data) as { type?: string; message?: string };
          if (msg.type === "error") setTermErr(msg.message ?? "console error");
          return;
        } catch {
          /* fall through: plain text */
        }
      }
      const data =
        typeof ev.data === "string"
          ? ev.data
          : new Uint8Array(ev.data as ArrayBuffer);
      term.write(data);
    };
    ws.onerror = () => {
      if (!closed) setTermErr("console connection failed");
    };
    return () => {
      closed = true;
      // Session 120 fix 3 + session 123 keepAlive: when
      // pinned OR keep-alive, the socket close is a
      // detach — do NOT send the peer control frame that
      // would end the exec.
      if (!effectivePinId && !keepAlive) {
        try {
          ws.send(JSON.stringify({ type: "close" }));
        } catch {
          /* already closed */
        }
      }
      ws.close();
      wsRef.current = null;
      ro.disconnect();
      term.dispose();
      termRef.current = null;
      fitRef.current = null;
      searchRef.current = null;
    };
  }, [tool, stack, service, peer, theme, pinned, pinId, consoleKey, keepAlive]);

  // Search: find-next from the search bar (Enter = next,
  // Shift+Enter = previous — LazyLog convention).
  const runSearch = (dir: "next" | "prev", q: string) => {
    setSearchQ(q);
    if (!q) {
      searchRef.current?.clearDecorations();
      setSearchIdx(0);
      return;
    }
    const addon = searchRef.current;
    if (!addon) return;
    const ok = dir === "next" ? addon.findNext(q) : addon.findPrevious(q);
    if (ok) setSearchIdx((i) => Math.max(1, i) + (dir === "next" ? 0 : 0));
  };

  return (
    <div
      ref={rootRef}
      className={cn(
        "flex h-full min-h-0 flex-col border-t bg-background max-md:rounded-t-2xl",
        fsFallback && "fixed inset-0 z-50 h-dvh w-dvw bg-background max-md:rounded-none",
        fsNative && "h-full w-full bg-background",
      )}
      data-testid="service-tools"
    >
      <div className="sticky top-0 z-10 flex shrink-0 flex-wrap items-center gap-1 bg-background p-1.5 max-md:rounded-t-2xl max-md:px-2">
        <span className="mr-1 min-w-0 truncate text-sm font-medium">
          {service}
        </span>
        <div role="tablist" aria-label="Tools" className="order-2 flex items-center gap-1">
          {(TOOLS as readonly Tool[]).map((t) => (
            <Button
              key={t}
              size="sm"
              variant={tool === t ? "default" : "ghost"}
              onClick={() => onChange(t)}
              data-testid={`tool-${t}-btn`}
              className="h-10 shrink-0 px-2.5 max-sm:px-1.5 [@media(pointer:coarse)]:h-10"
              aria-label={`${t[0].toUpperCase()}${t.slice(1)} ${service}`}
              title={`${t[0].toUpperCase()}${t.slice(1)} ${service}`}
            >
              {t[0].toUpperCase() + t.slice(1)}
            </Button>
          ))}
        </div>
        <span className="order-4 flex min-w-0 flex-wrap items-center gap-1 max-sm:basis-full md:order-3 md:flex-1">
          {tool === "console" && pinned && (
            <Badge variant="default" data-testid="console-pin-badge">
              pinned
            </Badge>
          )}
          {tool === "logs" && (
            <>
              <span
                data-testid="logs-mode-status"
                title={logStatus}
                className={cn(
                  "inline-flex min-w-0 items-center gap-1.5 text-xs tabular-nums",
                  following ? "text-muted-foreground" : "font-medium text-foreground",
                )}
              >
                <span
                  aria-hidden
                  className={cn(
                    "size-1.5 shrink-0 rounded-full",
                    following ? "bg-emerald-500" : "bg-amber-500",
                  )}
                />
                <span className="min-w-0 truncate">{logStatus}</span>
              </span>
              <span className="inline-flex shrink-0 items-center gap-1.5">
                <span className="text-xs text-muted-foreground max-sm:hidden">Show</span>
                <Select value={String(tail)} onValueChange={onTailChange}>
                  <SelectTrigger
                    data-testid="logs-tail-select"
                    aria-label="Lines to show"
                    className="h-8 px-2.5 text-xs tabular-nums max-md:h-10 [@media(pointer:coarse)]:h-10"
                  >
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent container={portalContainer}>
                    {LOG_TAILS.map((t) => (
                      <SelectItem key={t} value={String(t)} className="tabular-nums">
                        {t}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                <span className="text-xs text-muted-foreground max-sm:hidden">lines</span>
              </span>
              {!following && (
                <Button
                  size="sm"
                  variant="secondary"
                  onClick={jumpToBottom}
                  className="shrink-0 max-md:h-10 [@media(pointer:coarse)]:h-10"
                  data-testid="logs-jump-bottom"
                  aria-label="Jump to latest"
                >
                  <ArrowDownToLine className="size-4 shrink-0" />
                  <span className="sm:hidden">Jump{newBelow > 0 ? ` (${newBelow})` : ""}</span>
                  <span className="hidden sm:inline">Jump to latest{newBelow > 0 ? ` (${newBelow} new below)` : ""}</span>
                </Button>
              )}
              <Button
                size="sm"
                variant="ghost"
                onClick={() => void loadLogs()}
                className="shrink-0 max-md:h-10 max-md:min-w-10 max-md:px-2 [@media(pointer:coarse)]:h-10 [@media(pointer:coarse)]:min-w-10"
                data-testid="logs-reload"
                aria-label="Reload logs"
                title="Reload logs"
              >
                <RotateCw className="size-3.5 shrink-0" />
                <span className="max-sm:hidden">Reload now</span>
              </Button>
            </>
          )}
          {tool === "console" && (
            <Button
              size="sm"
              variant={pinned ? "secondary" : "ghost"}
              onClick={togglePin}
              data-testid="console-pin-toggle"
              aria-label={pinned ? `Unpin console session for ${service}` : `Pin console session for ${service}`}
              title={
                pinned
                  ? "Unpin: the session keeps living in the BFF but new reconnects dial plain"
                  : "Pin: the BFF holds this console so it survives the drawer, the overview, and new tabs from this UI"
              }
            >
              {pinned ? <PinOff className="size-4" /> : <Pin className="size-4" />}
            </Button>
          )}
          <Button
            size="sm"
            variant="ghost"
            onClick={handleClose}
            className="ml-auto shrink-0 max-md:h-10 max-md:min-w-10 [@media(pointer:coarse)]:h-10 [@media(pointer:coarse)]:min-w-10"
            data-testid="tools-close"
            aria-label={`Close ${service} tools`}
            title={`Close ${service} tools`}
          >
            <X className="size-4" />
          </Button>
        </span>
        {/* 451: fullscreen at the very right of the Logs/Exec/Console
            menu line (operator spec), same 40px height as the tabs.
            Mobile: order-3 puts it on the tabs row (toolbar wraps
            below via max-sm:basis-full); desktop: order-4 makes it
            the last header item, after Close, at the panel's right
            edge. ml-auto pushes it there on the wrapped
            mobile line; on desktop the flex-1 toolbar
            group (order-3) absorbs the free space. */}
        {(tool === "logs" || tool === "console") && active !== false && (
          <Button
            size="sm"
            variant="ghost"
            onClick={() => void toggleFullscreen()}
            className="order-3 ml-auto h-10 min-w-10 shrink-0 px-2 max-md:h-10 max-md:min-w-10 md:order-4 [@media(pointer:coarse)]:h-10 [@media(pointer:coarse)]:min-w-10"
            data-testid="tools-fullscreen-btn"
            aria-label="Fullscreen"
            aria-pressed={isFs}
            title={isFs ? "Exit fullscreen" : "Fullscreen"}
          >
            {isFs ? <Minimize className="size-4" /> : <Maximize className="size-4" />}
          </Button>
        )}
      </div>

      {tool === "logs" && (
        <div className="flex min-h-0 flex-1 flex-col" data-testid="logs-view">
          {logsErr && (
            <p data-testid="logs-error" className="px-2 text-sm text-destructive">
              {logsErr}
            </p>
          )}
          <div ref={logsScrollRef} className="min-h-0 flex-1 border-t">
            {/* height="auto" + bounded container: a numeric
                height here makes LazyLog subtract a
                search-bar constant from Number(height) and
                render nothing (115 live-catch). External mode
                (§2.1): no `text`, no `scrollToLine` — ever. */}
            <ScrollFollow
              startFollowing={true}
              render={(sf) => {
                sfRef.current = sf;
                return (
                  <LazyLog
                    ref={logRef}
                    external
                    follow={sf.follow}
                    onScroll={handleSfScroll(sf)}
                    extraLines={1}
                    enableSearch
                    enableHotKeys
                    searchBarClassName="px-2 py-1"
                    height="auto"
                    rowHeight={18}
                  />
                );
              }}
            />
            {lines.length === 0 && !logsErr && (
              <p className="px-2 text-xs text-muted-foreground">No log lines yet.</p>
            )}
          </div>
        </div>
      )}

      {tool === "exec" && (
        <div className="flex min-h-0 flex-1 flex-col overflow-auto p-2" data-testid="exec-panel">
          <div className="flex gap-2">
            <input
              className="h-9 flex-1 rounded-md border bg-background px-3 font-mono text-sm"
              value={cmd}
              onChange={(e) => setCmd(e.target.value)}
              onKeyDown={(e) => e.key === "Enter" && void runExec()}
              data-testid="exec-input"
              aria-label="command"
            />
            <Button size="sm" onClick={() => void runExec()} disabled={busy} data-testid="exec-run">
              Run
            </Button>
          </div>
          {execErr && (
            <p data-testid="exec-error" className="mt-2 text-sm text-destructive">
              {execErr}
            </p>
          )}
          {execOut && (
            <div className="mt-2" data-testid="exec-output">
              <p className="flex items-center gap-2 text-sm">
                <Badge variant={execOut.exit_code === 0 ? "default" : "destructive"}>
                  exit {execOut.exit_code}
                </Badge>
                {execOut.truncated && <span className="text-muted-foreground">output truncated</span>}
              </p>
              <pre className="mt-2 max-h-64 overflow-auto whitespace-pre-wrap break-all rounded-md border bg-muted/40 p-3 font-mono text-xs">
                {execOut.output || "(no output)"}
              </pre>
            </div>
          )}
        </div>
      )}

      {tool === "console" && (
        <div className="flex min-h-0 flex-1 flex-col" data-testid="console-panel">
          {termErr && (
            <p data-testid="console-error" className="px-2 text-sm text-destructive">
              {termErr}
            </p>
          )}
          <div className="flex min-h-0 flex-1 items-stretch gap-1">
            <div
              ref={termHostRef}
              className={cn("min-w-0 flex-1", "overflow-hidden")}
              data-testid="console-view"
            />
            <div className="flex w-10 shrink-0 flex-col items-center gap-1 py-1">
              <Button
                size="sm"
                variant={searchOpen ? "secondary" : "ghost"}
                onClick={() => setSearchOpen((v) => !v)}
                data-testid="console-search-toggle"
                aria-label="Toggle console search"
                title="Console search"
              >
                <span className="text-xs font-medium">⌕</span>
              </Button>
              {searchOpen && (
                <div className="flex w-44 flex-col gap-1">
                  <input
                    className="h-8 rounded-md border bg-background px-2 font-mono text-xs"
                    value={searchQ}
                    onChange={(e) => runSearch("next", e.target.value)}
                    onKeyDown={(e) => {
                      if (e.key === "Enter") runSearch(e.shiftKey ? "prev" : "next", searchQ);
                    }}
                    placeholder="Find in terminal…"
                    data-testid="console-search-input"
                    aria-label="console search"
                  />
                  {searchQ && (
                    <span className="text-[11px] text-muted-foreground">
                      {searchIdx > 0 ? `match ${searchIdx}` : "no match"}
                    </span>
                  )}
                </div>
              )}
            </div>
          </div>
        </div>
      )}
    </div>
  );
}

import { useCallback, useEffect, useRef, useState } from "react";
import { ArrowDownToLine, Maximize, Minimize, Pin, PinOff, Plus, RotateCw, TerminalSquare, X } from "lucide-react";
import { Terminal } from "@xterm/xterm";
import "@xterm/xterm/css/xterm.css";
import { FitAddon } from "@xterm/addon-fit";
import { SearchAddon } from "@xterm/addon-search";
import { LazyLog, ScrollFollow } from "@melloware/react-logviewer";
import { api, consoleUrl, newPinId, pinProtocol } from "../api/client";
import { MAX_CONSOLE_SESSIONS, listLocalPinned, newSessionId, readConsoleEntry, writeConsoleEntry } from "../lib/pins";
import { ConsoleSessions } from "./ConsoleSessions";
import type { ConsoleEntry, ConsoleSession } from "../lib/pins";
import { ConfirmDestructive } from "./ConfirmDestructive";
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

// WP-7 slice 3 (spec 3.3): one Jump dispatch from the sessions
// list. Defined here beside Tool; App/StackDetail/ServicesTable
// import the type only. `label` carries the row label so a
// bff-only adoption can name the new tab without a lookup.
export interface ConsoleJumpTarget {
  stack: string;
  service: string;
  peer?: string; // undefined = local
  sessionId?: string; // local session id to activate; absent = adopt
  pinId: string;
  label?: string;
}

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
  // WP-7 slice 3 (spec 3.3 step 4): a Jump landed on this slot.
  jumpTarget?: ConsoleJumpTarget | null;
  onConsoleJumpConsumed?: () => void;
  onConsoleJump?: (t: ConsoleJumpTarget) => void;
  // Render-time Jump resolvability (§3.5): (peer, stack) ->
  // a mesh row exists. Absent = every meta-known row enabled.
  canConsoleJump?: (peer: string | undefined, stack: string) => boolean;
}

const TOOLS = ["logs", "exec", "console"] as const;

const splitCmd = (raw: string): string[] =>
  raw.trim().split(/\s+/).filter(Boolean);

const termTheme = (dark: boolean) => ({
  background: dark ? "#000000" : "#1e1e2e",
  foreground: dark ? "#d4d4d4" : "#cdd6f4",
  cursor: dark ? "#ffffff" : "#f5e0dc",
});


// ---- console terminal child (WP-7 slice 2, spec 3.2) ----
// One instance per session; owns its xterm/Fit/Search/WS.
// Mounted-hidden while inactive; dial effect deps exclude
// theme (live-apply effect below), so a theme flip never
// re-dials. Cleanup matrix (spec 3.2.3): plain+visible sends
// the close frame; plain+keepAlive and any pinned detach only.
// `forceCloseNonce` lets the parent force the close frame on
// explicit plain-tab close (spec 3.5) regardless of keepAlive.
interface ConsoleTerminalHandle {
  search: SearchAddon | null;
  fit: FitAddon | null;
  refit: () => void;
}

function ConsoleTerminal({
  session,
  stack,
  service,
  peer,
  isActive,
  slotKeepAlive,
  themeDark,
  forceCloseNonce,
  onError,
  register,
}: {
  session: ConsoleSession;
  stack: string;
  service: string;
  peer?: string;
  isActive: boolean;
  slotKeepAlive?: boolean;
  themeDark: boolean;
  forceCloseNonce: number;
  onError: (sessionId: string, msg: string | null) => void;
  register: (id: string, handle: ConsoleTerminalHandle | null) => void;
}) {
  const hostRef = useRef<HTMLDivElement | null>(null);
  const termRef = useRef<Terminal | null>(null);
  const fitRef = useRef<FitAddon | null>(null);
  const searchRef = useRef<SearchAddon | null>(null);
  const wsRef = useRef<WebSocket | null>(null);
  const activeRef = useRef(isActive);
  activeRef.current = isActive;
  const forceCloseRef = useRef(forceCloseNonce);
  const sendResize = useCallback(() => {
    const term = termRef.current;
    const ws = wsRef.current;
    if (term && ws?.readyState === WebSocket.OPEN) {
      try { ws.send(JSON.stringify({ type: "resize", width: term.cols, height: term.rows })); } catch { /* ignore */ }
    }
  }, []);
  const refit = useCallback(() => {
    const host = hostRef.current;
    if (!host || host.clientWidth === 0 || host.clientHeight === 0) return;
    try { fitRef.current?.fit(); } catch { return; }
    sendResize();
  }, [sendResize]);
  useEffect(() => {
    register(session.id, { get search() { return searchRef.current; }, get fit() { return fitRef.current; }, refit });
    return () => register(session.id, null);
  }, [session.id, register, refit]);
  // Live theme (3.2.5): recolour only, never re-dial.
  useEffect(() => {
    if (termRef.current) termRef.current.options.theme = termTheme(themeDark);
  }, [themeDark]);
  // Fit-on-activate (3.2.4 rule 3).
  useEffect(() => {
    if (!isActive) return;
    const raf = requestAnimationFrame(() => refit());
    return () => cancelAnimationFrame(raf);
  }, [isActive, refit]);
  // Dial effect (3.2.5 deps: no theme).
  useEffect(() => {
    const host = hostRef.current;
    if (!host) return;
    onError(session.id, null);
    const term = new Terminal({
      fontSize: 13,
      fontFamily: "ui-monospace, SFMono-Regular, Menlo, monospace",
      theme: termTheme(themeDark),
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
    if (host.clientWidth > 0 && host.clientHeight > 0) {
      try { fit.fit(); } catch { /* hidden sizing deferred to activation */ }
    }
    const ro = new ResizeObserver(() => {
      if (!activeRef.current) return;
      if (host.clientWidth === 0 || host.clientHeight === 0) return;
      try { fit.fit(); } catch { return; }
      sendResize();
    });
    ro.observe(host);
    let closed = false;
    const pinId = session.pinned ? session.pinId : null;
    const ws = pinId
      ? new WebSocket(consoleUrl(stack, service, peer), pinProtocol(pinId))
      : new WebSocket(consoleUrl(stack, service, peer));
    wsRef.current = ws;
    ws.binaryType = "arraybuffer";
    try { ws.send(JSON.stringify({ type: "resize", width: term.cols, height: term.rows })); } catch { /* onopen covers it */ }
    ws.onopen = () => {
      if (!activeRef.current) return;
      try { ws.send(JSON.stringify({ type: "resize", width: term.cols, height: term.rows })); } catch { /* ignore */ }
    };
    term.onData((d) => { if (ws.readyState === WebSocket.OPEN) ws.send(d); });
    ws.onmessage = (ev) => {
      if (closed) return;
      if (typeof ev.data === "string" && ev.data.includes('"type"')) {
        try {
          const msg = JSON.parse(ev.data) as { type?: string; message?: string };
          if (msg.type === "error") onError(session.id, msg.message ?? "console error");
          return;
        } catch { /* fall through: plain text */ }
      }
      const data = typeof ev.data === "string" ? ev.data : new Uint8Array(ev.data as ArrayBuffer);
      term.write(data);
    };
    ws.onerror = () => { if (!closed) onError(session.id, "console connection failed"); };
    return () => {
      closed = true;
      const forced = forceCloseRef.current !== forceCloseNonce;
      if (!pinId && (!slotKeepAlive || forced)) {
        try { ws.send(JSON.stringify({ type: "close" })); } catch { /* already closed */ }
      }
      ws.close();
      wsRef.current = null;
      ro.disconnect();
      term.dispose();
      termRef.current = null;
      fitRef.current = null;
      searchRef.current = null;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [session.id, session.pinId, session.pinned, stack, service, peer, slotKeepAlive]);
  // Forced close (explicit plain-tab close, 3.5): send the
  // frame now; the parent removes the session right after,
  // unmount cleanup then detaches without double-framing
  // (ws is already closing/closed there).
  const firstForceRef = useRef(true);
  useEffect(() => {
    if (firstForceRef.current) { firstForceRef.current = false; forceCloseRef.current = forceCloseNonce; return; }
    forceCloseRef.current = forceCloseNonce;
    if (session.pinned) return;
    const ws = wsRef.current;
    if (ws && ws.readyState === WebSocket.OPEN) {
      try { ws.send(JSON.stringify({ type: "close" })); } catch { /* ignore */ }
    }
  }, [forceCloseNonce, session.pinned]);
  return (
    <div
      ref={hostRef}
      className={cn("min-h-0 min-w-0 flex-1 overflow-hidden", !isActive && "hidden")}
      data-testid="console-view"
      data-session-id={session.id}
      aria-hidden={!isActive}
    />
  );
}

export function ServiceTools({ stack, service, peer, tool, onChange, onClose, keepAlive, active, jumpTarget, onConsoleJumpConsumed, onConsoleJump, canConsoleJump }: Props) {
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

  const onLogsKeyDown = useCallback(
    (e: React.KeyboardEvent) => {
      if (!logsVisible || (e.key !== "End")) return;
      const t = e.target as HTMLElement | null;
      if (t && (t.tagName === "INPUT" || t.tagName === "TEXTAREA" || t.tagName === "SELECT" || t.isContentEditable)) return;
      e.preventDefault();
      jumpToBottom();
    },
    [logsVisible, jumpToBottom],
  );
  // Body-focus End (wheel-held, never clicked the log) never
  // bubbles through logs-view, so the same guarded handler also
  // listens at window while the logs panel is visible (spec 3.2).
  useEffect(() => {
    if (!logsVisible) return;
    const onWin = (e: KeyboardEvent) => {
      if (e.key !== "End") return;
      const t = e.target as HTMLElement | null;
      if (t && (t.tagName === "INPUT" || t.tagName === "TEXTAREA" || t.tagName === "SELECT" || t.isContentEditable)) return;
      e.preventDefault();
      jumpToBottom();
    };
    window.addEventListener("keydown", onWin);
    return () => window.removeEventListener("keydown", onWin);
  }, [logsVisible, jumpToBottom]);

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
  const handlesRef = useRef<Map<string, ConsoleTerminalHandle>>(new Map());
  const activeIdRef = useRef<string | null>(null);
  const registerHandle = useCallback((id: string, h: ConsoleTerminalHandle | null) => {
    if (h) handlesRef.current.set(id, h);
    else handlesRef.current.delete(id);
  }, []);
  const refitConsole = useCallback(() => {
    requestAnimationFrame(() => {
      try {
        const id = activeIdRef.current;
        if (id) handlesRef.current.get(id)?.refit();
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
  // ---- console sessions (WP-7 slice 2, spec 3.1/3.4/3.5) ----
  // State initialises from the persisted v2 entry; null means
  // one fresh plain tab (never an empty tab bar). Storage is
  // written on every mutation EXCEPT the untouched default
  // mount (sparse, as v1 pins were). A ctx change
  // (stack/service/peer under a mounted slot) re-initialises.
  const makeFreshEntry = useCallback((): ConsoleEntry => {
    const id = newSessionId();
    return { v: 2, sessions: [{ id, label: "Terminal 1", pinned: false, pinId: null }], activeId: id, nextSeq: 2 };
  }, []);
  const initEntry = useCallback(() => readConsoleEntry(stack, peer, service) ?? makeFreshEntry(), [stack, peer, service, makeFreshEntry]);
  const [consoleEntry, setConsoleEntry] = useState<ConsoleEntry>(() => readConsoleEntry(stack, peer, service) ?? { v: 2, sessions: [{ id: newSessionId(), label: "Terminal 1", pinned: false, pinId: null }], activeId: null, nextSeq: 2 });
  // Fix activeId for the fresh case above (initializer ran before makeFreshEntry logic):
  const sessions = consoleEntry.sessions;
  const activeSession = sessions.find((s) => s.id === consoleEntry.activeId) ?? sessions[0];
  const activeId = activeSession?.id ?? null;
  activeIdRef.current = activeId;
  const [termErrs, setTermErrs] = useState<Record<string, string | null>>({});
  const termErr = activeId ? termErrs[activeId] ?? null : null;
  const setTermErrFor = useCallback((sessionId: string, msg: string | null) => {
    setTermErrs((prev) => (prev[sessionId] === msg ? prev : { ...prev, [sessionId]: msg }));
  }, []);
  const [killBusy, setKillBusy] = useState(false);
  const [closeConfirmId, setCloseConfirmId] = useState<string | null>(null);
  const [forceCloseMap, setForceCloseMap] = useState<Record<string, number>>({});
  const prevConsoleCtxRef = useRef(ctxKey);
  useEffect(() => {
    if (prevConsoleCtxRef.current !== ctxKey) {
      prevConsoleCtxRef.current = ctxKey;
      setConsoleEntry(initEntry());
      setTermErrs({});
      setCloseConfirmId(null);
    }
  });
  const persistEntry = useCallback((entry: ConsoleEntry) => {
    writeConsoleEntry(stack, peer, service, entry.sessions.length ? entry : null);
  }, [stack, peer, service]);
  const commitEntry = useCallback((entry: ConsoleEntry) => {
    setConsoleEntry(entry);
    persistEntry(entry);
  }, [persistEntry]);
  const activateTab = useCallback((id: string) => {
    setConsoleEntry((prev) => {
      if (prev.activeId === id) return prev;
      const next: ConsoleEntry = { ...prev, activeId: id };
      // switch resets search for the new active tab (3.7)
      handlesRef.current.get(prev.activeId ?? "")?.search?.clearDecorations();
      const h = handlesRef.current.get(id);
      h?.search?.clearDecorations();
      setSearchQ("");
      setSearchIdx(0);
      persistEntry(next);
      return next;
    });
  }, [persistEntry]);
  const addTab = useCallback(() => {
    setConsoleEntry((prev) => {
      if (prev.sessions.length >= MAX_CONSOLE_SESSIONS) return prev;
      const id = newSessionId();
      const session: ConsoleSession = { id, label: `Terminal ${prev.nextSeq}`, pinned: false, pinId: null };
      const next: ConsoleEntry = { v: 2, sessions: [...prev.sessions, session], activeId: id, nextSeq: prev.nextSeq + 1 };
      setSearchQ(""); setSearchIdx(0);
      persistEntry(next);
      return next;
    });
  }, [persistEntry]);
  const removeSession = useCallback((entry: ConsoleEntry, removeId: string): ConsoleEntry => {
    const idx = entry.sessions.findIndex((s) => s.id === removeId);
    if (idx < 0) return entry;
    let rest = entry.sessions.filter((s) => s.id !== removeId);
    let nextSeq = entry.nextSeq;
    if (rest.length === 0) {
      const id = newSessionId();
      rest = [{ id, label: `Terminal ${nextSeq}`, pinned: false, pinId: null }];
      nextSeq += 1;
      return { v: 2, sessions: rest, activeId: id, nextSeq };
    }
    let activeId = entry.activeId;
    if (activeId === removeId) {
      const neighbour = rest[idx] ?? rest[idx - 1] ?? rest[0];
      activeId = neighbour.id;
    }
    if (!rest.some((s) => s.id === activeId)) activeId = rest[0].id;
    return { v: 2, sessions: rest, activeId, nextSeq };
  }, []);
  const pinnedActive = !!activeSession?.pinned;
  const activeLabel = activeSession?.label ?? "Terminal 1";
  // Pin (plain -> pinned, active tab only): mint, persist,
  // re-dial that tab fresh (cleanup sends its plain close
  // frame). Unpin/close-pin kill FIRST (3.4/3.5/3.6): 404 =
  // already gone, forget locally; any throw keeps the entry
  // pinned and surfaces the error on that tab.
  const togglePin = async () => {
    const target = activeSession;
    if (!target || killBusy) return;
    if (!target.pinned) {
      const id = newPinId();
      const next: ConsoleEntry = {
        ...consoleEntry,
        sessions: consoleEntry.sessions.map((s) => s.id === target.id ? { ...s, pinned: true, pinId: id } : s),
      };
      commitEntry(next);
      return;
    }
    const pinId = target.pinId;
    if (!pinId) return;
    setKillBusy(true);
    try {
      await api.killConsolePin(pinId);
    } catch (err) {
      setKillBusy(false);
      setTermErrFor(target.id, `Could not end pinned session: ${err instanceof Error ? err.message : String(err)}`);
      return;
    }
    setKillBusy(false);
    setTermErrFor(target.id, null);
    const next: ConsoleEntry = {
      ...consoleEntry,
      sessions: consoleEntry.sessions.map((s) => s.id === target.id ? { ...s, pinned: false, pinId: null } : s),
    };
    commitEntry(next);
  };
  const exitFsKeepOpen = useCallback(async () => {
    if (fsNative) {
      try { await document.exitFullscreen(); } catch { /* reconciles via fullscreenchange */ }
      setFsNative(false);
    }
    if (fsFallback) setFsFallback(false);
    refitConsole();
  }, [fsNative, fsFallback, refitConsole]);
  const closeTab = async (session: ConsoleSession) => {
    if (session.pinned) {
      if (isFs) await exitFsKeepOpen();
      setCloseConfirmId(session.id);
      return;
    }
    setForceCloseMap((m) => ({ ...m, [session.id]: (m[session.id] ?? 0) + 1 }));
    const next = removeSession(consoleEntry, session.id);
    commitEntry(next);
    if (next.activeId !== consoleEntry.activeId) { setSearchQ(""); setSearchIdx(0); }
  };
  const confirmClosePinned = async () => {
    const target = sessions.find((s) => s.id === closeConfirmId);
    setCloseConfirmId(null);
    if (!target || !target.pinId || killBusy) return;
    setKillBusy(true);
    try {
      await api.killConsolePin(target.pinId);
    } catch (err) {
      setKillBusy(false);
      setTermErrFor(target.id, `Could not end pinned session: ${err instanceof Error ? err.message : String(err)}`);
      return;
    }
    setKillBusy(false);
    const next = removeSession(consoleEntry, target.id);
    commitEntry(next);
    if (next.activeId !== consoleEntry.activeId) { setSearchQ(""); setSearchIdx(0); }
  };
  const closeConfirmSession = sessions.find((s) => s.id === closeConfirmId) ?? null;
  // ---- WP-7 slice 3: sessions popover host + Jump consume ----
  const [sessionsOpen, setSessionsOpen] = useState(false);
  const [sessionsTick, setSessionsTick] = useState(0);
  const [peerNames, setPeerNames] = useState<Record<string, string>>({});
  // Mount fetch (§3.6): peerMeshStacks carries hostname per
  // peer (peerMesh depth-0 returns peers:[] on this fleet) —
  // name rule hostname-or-url keyed by p.url; local handled by
  // the resolver without lookup. Failure => empty map.
  useEffect(() => {
    let cancelled = false;
    (async () => {
      try {
        const mesh = await api.peerMeshStacks();
        if (cancelled) return;
        const map: Record<string, string> = {};
        for (const p of mesh.peers ?? []) {
          map[p.url] = p.hostname && p.hostname.length > 2 ? p.hostname : p.url;
        }
        setPeerNames(map);
      } catch {
        /* name map is best-effort — resolver falls back to raw URL */
      }
    })();
    return () => {
      cancelled = true;
    };
  }, []);
  // Badge count: THIS browser's pinned count (derived, no
  // fetch). sessionsTick bumps on popover close / after End so
  // the count recomputes after local mutations behind it.
  void sessionsTick;
  const localPinnedCount = listLocalPinned().length;
  const consumedJumpRef = useRef<string | null>(null);
  useEffect(() => {
    if (!jumpTarget) return;
    if (jumpTarget.service !== service) return;
    if (jumpTarget.stack !== stack) return;
    if ((jumpTarget.peer ?? undefined) !== (peer ?? undefined)) return;
    if (consumedJumpRef.current === jumpTarget.pinId) return;
    consumedJumpRef.current = jumpTarget.pinId;
    const found = jumpTarget.sessionId ? sessions.find((s) => s.id === jumpTarget.sessionId) : undefined;
    if (found) {
      activateTab(found.id);
      onConsoleJumpConsumed?.();
      return;
    }
    // Bff-only adoption (or stale local ref): append a pinned
    // session naming the row, or replace the last plain tab at
    // cap; at cap with no plain session, refuse + surface.
    const label = jumpTarget.label ?? `Terminal ${consoleEntry.nextSeq}`;
    setConsoleEntry((prev) => {
      const existing = prev.sessions.find((s) => s.pinId === jumpTarget.pinId);
      if (existing) {
        persistEntry({ ...prev, activeId: existing.id });
        return { ...prev, activeId: existing.id };
      }
      const id = newSessionId();
      const adopted: ConsoleSession = { id, label, pinned: true, pinId: jumpTarget.pinId };
      let nextSessions: ConsoleSession[];
      let nextSeq = prev.nextSeq;
      if (prev.sessions.length < MAX_CONSOLE_SESSIONS) {
        nextSessions = [...prev.sessions, adopted];
      } else {
        const lastPlain = [...prev.sessions].reverse().find((s) => !s.pinned);
        if (!lastPlain) return prev;
        nextSessions = prev.sessions.map((s) => (s.id === lastPlain.id ? adopted : s));
        nextSeq = prev.nextSeq;
      }
      const next: ConsoleEntry = { v: 2, sessions: nextSessions, activeId: id, nextSeq };
      setSearchQ("");
      setSearchIdx(0);
      persistEntry(next);
      return next;
    });
    // At-cap refusal detection reads pre-adoption state: the
    // updater above no-ops when full of pinned sessions, so
    // check the same condition here for the error surface.
    const atCapNoPlain =
      sessions.length >= MAX_CONSOLE_SESSIONS && !sessions.some((s) => !s.pinned) && !sessions.some((s) => s.pinId === jumpTarget.pinId);
    if (atCapNoPlain) {
      setTermErrFor(activeId ?? sessions[0]?.id ?? "", "Terminal limit reached — close a tab to jump here");
    }
    onConsoleJumpConsumed?.();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [jumpTarget]);


  // Search: find-next from the search bar (Enter = next,
  // Shift+Enter = previous — LazyLog convention).
  const runSearch = (dir: "next" | "prev", q: string) => {
    setSearchQ(q);
    const addon = activeId ? handlesRef.current.get(activeId)?.search : null;
    if (!q) {
      addon?.clearDecorations();
      setSearchIdx(0);
      return;
    }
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
      <div className={cn("relative sticky top-0 z-10 flex shrink-0 flex-wrap items-center gap-1 bg-background p-1.5 max-md:rounded-t-2xl max-md:px-2", tool === "console" && "max-md:flex-nowrap max-md:gap-0.5 max-md:p-1 max-md:px-1.5 [@media(max-height:500px)]:flex-nowrap [@media(max-height:500px)]:gap-0.5 [@media(max-height:500px)]:p-1")}>
        <span className={cn("mr-1 min-w-0 truncate text-sm font-medium", tool === "console" && "max-md:hidden [@media(max-height:500px)]:hidden")}>
          {service}
        </span>
        <div role="tablist" aria-label="Tools" className={cn("order-2 flex items-center gap-1", tool === "console" && "max-md:shrink-0 [@media(max-height:500px)]:shrink-0")}>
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
        <span className={cn("order-4 flex min-w-0 flex-wrap items-center gap-1 max-sm:basis-full md:order-3 md:flex-1", tool === "console" && "max-md:ml-auto max-md:flex-none max-md:flex-nowrap max-md:basis-auto max-sm:basis-auto [@media(max-height:500px)]:ml-auto [@media(max-height:500px)]:flex-none [@media(max-height:500px)]:flex-nowrap [@media(max-height:500px)]:basis-auto")}>
          {tool === "console" && pinnedActive && (
            <Badge variant="default" data-testid="console-pin-badge" className="shrink-0 max-md:hidden [@media(max-height:500px)]:hidden">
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
              variant={pinnedActive ? "secondary" : "ghost"}
              onClick={() => void togglePin()}
              disabled={killBusy}
              data-testid="console-pin-toggle"
              className="shrink-0 max-md:h-10 max-md:min-w-10 [@media(pointer:coarse)]:h-10 [@media(pointer:coarse)]:min-w-10 [@media(max-height:500px)]:h-10 [@media(max-height:500px)]:min-w-10"
              aria-label={pinnedActive ? `Unpin ${activeLabel} for ${service}` : `Pin ${activeLabel} for ${service}`}
              title={
                pinnedActive
                  ? "Unpin: ends the pinned session in the BFF, then dials a fresh plain terminal"
                  : "Pin: the BFF holds this terminal so it survives drawer, overview, and new tabs from this UI"
              }
            >
              {pinnedActive ? <PinOff className="size-4" /> : <Pin className="size-4" />}
            </Button>
          )}
          {tool === "console" && (
            <span className="inline-flex shrink-0 items-center">
              <Button
                size="sm"
                variant={sessionsOpen ? "secondary" : "ghost"}
                onClick={() => {
                  if (sessionsOpen) setSessionsTick((t) => t + 1);
                  setSessionsOpen((v) => !v);
                }}
                data-testid="console-sessions-toggle"
                aria-label={localPinnedCount > 0 ? `All terminals (${localPinnedCount} pinned in this browser)` : "All terminals"}
                aria-expanded={sessionsOpen}
                title="All terminals — pinned sessions on this UI server and in this browser"
                className="shrink-0 max-md:h-10 max-md:min-w-10 [@media(pointer:coarse)]:h-10 [@media(pointer:coarse)]:min-w-10 [@media(max-height:500px)]:h-10 [@media(max-height:500px)]:min-w-10"
              >
                <TerminalSquare className="size-4" />
                {localPinnedCount > 0 && (
                  <Badge variant="secondary" data-testid="console-sessions-badge" className="ml-0.5 px-1.5 tabular-nums">
                    {localPinnedCount}
                  </Badge>
                )}
              </Button>
              {sessionsOpen && (
                <ConsoleSessions
                  open={sessionsOpen}
                  onClose={() => {
                    setSessionsOpen(false);
                    setSessionsTick((t) => t + 1);
                  }}
                  peerNames={peerNames}
                  onJump={(t) => onConsoleJump?.(t)}
                  exitFullscreenFirst={async () => {
                    if (isFs) await exitFsKeepOpen();
                  }}
                  stack={stack}
                  service={service}
                  peer={peer}
                  canJump={canConsoleJump}
                  onAfterChange={() => setSessionsTick((t) => t + 1)}
                />
              )}
            </span>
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
        <div className="flex min-h-0 flex-1 flex-col" data-testid="logs-view" onKeyDown={onLogsKeyDown}>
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
          <div
            data-testid="console-tabs"
            role="tablist"
            aria-label="Console terminals"
            className="flex shrink-0 items-stretch gap-1 overflow-x-auto border-b px-1 py-0.5 max-md:min-w-0 max-md:py-0 [@media(max-height:500px)]:py-0"
          >
            {pinnedActive && (
              <Badge variant="default" data-testid="console-pin-badge-compact" className="hidden shrink-0 self-center max-md:inline-flex [@media(max-height:500px)]:inline-flex">
                pinned
              </Badge>
            )}
            {sessions.map((s) => {
              const isActiveTab = s.id === activeId;
              return (
                <div key={s.id} className="flex shrink-0 items-stretch gap-0.5 whitespace-nowrap">
                  <Button
                    size="sm"
                    variant={isActiveTab ? "default" : "ghost"}
                    onClick={() => activateTab(s.id)}
                    data-testid={`console-tab-${s.id}`}
                    role="tab"
                    aria-selected={isActiveTab}
                    aria-label={`${s.label}${s.pinned ? ", pinned" : ""}`}
                    className="h-10 shrink-0 whitespace-nowrap px-2.5 font-medium [@media(pointer:coarse)]:h-10"
                  >
                    <span>{s.label}</span>
                    {s.pinned && <Pin className="size-3.5 shrink-0" aria-hidden />}
                  </Button>
                  <Button
                    size="sm"
                    variant="ghost"
                    onClick={() => void closeTab(s)}
                    data-testid={`console-tab-close-${s.id}`}
                    aria-label={`Close ${s.label}${s.pinned ? " and end pinned session" : ""}`}
                    className="h-10 min-w-10 shrink-0 px-1.5 [@media(pointer:coarse)]:h-10 [@media(pointer:coarse)]:min-w-10"
                  >
                    <X className="size-4" aria-hidden />
                  </Button>
                </div>
              );
            })}
            <Button
              size="sm"
              variant="ghost"
              onClick={addTab}
              disabled={sessions.length >= MAX_CONSOLE_SESSIONS}
              data-testid="console-new-tab"
              aria-label="New terminal"
              title={sessions.length >= MAX_CONSOLE_SESSIONS ? `Maximum ${MAX_CONSOLE_SESSIONS} terminals` : "New terminal"}
              className="h-10 min-w-10 shrink-0 px-1.5 [@media(pointer:coarse)]:h-10 [@media(pointer:coarse)]:min-w-10"
            >
              <Plus className="size-4" aria-hidden />
            </Button>
          </div>
          {termErr && (
            <p data-testid="console-error" className="shrink-0 px-2 text-sm text-destructive">
              {termErr}
            </p>
          )}
          <div className="flex min-h-0 flex-1 items-stretch gap-1">
            <div className="flex min-h-0 min-w-0 flex-1 flex-col">
              {tool === "console" && sessions.map((s) => (
                <ConsoleTerminal
                  key={`${s.id}:${s.pinned ? s.pinId ?? "pinned" : "plain"}`}
                  session={s}
                  stack={stack}
                  service={service}
                  peer={peer}
                  isActive={s.id === activeId}
                  slotKeepAlive={keepAlive}
                  themeDark={theme === "dark"}
                  forceCloseNonce={forceCloseMap[s.id] ?? 0}
                  onError={setTermErrFor}
                  register={registerHandle}
                />
              ))}
            </div>
            <div className="flex w-10 shrink-0 flex-col items-center gap-1 py-1">
              <Button
                size="icon"
                variant={searchOpen ? "secondary" : "ghost"}
                onClick={() => setSearchOpen((v) => !v)}
                data-testid="console-search-toggle"
                aria-label="Toggle console search"
                title="Console search"
              >
                <span className="text-xs font-medium">⌕</span>
              </Button>
              {searchOpen && (
                <div className="relative flex w-[min(11rem,calc(100vw-2.5rem))] flex-col gap-1 self-end" data-testid="console-search-panel">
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
          <ConfirmDestructive
            open={closeConfirmSession !== null}
            testId="console-tab-close-confirm"
            title="End pinned terminal?"
            consequences={closeConfirmSession ? [
              `${closeConfirmSession.label} for ${service} is a pinned session held by the UI server`,
              "Ending it closes the shell for every view of this terminal",
            ] : []}
            irreversible="This cannot be undone — the session history and running commands are lost."
            acknowledgeLabel={closeConfirmSession ? `I understand ${closeConfirmSession.label} will be ended` : ""}
            acknowledgeTestId="console-tab-close-confirm-ack"
            confirmLabel="End terminal"
            confirmTestId="console-tab-close-confirm-btn"
            onConfirm={() => void confirmClosePinned()}
            onCancel={() => setCloseConfirmId(null)}
          />
        </div>
      )}
    </div>
  );
}

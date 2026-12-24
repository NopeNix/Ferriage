import { render, screen, waitFor, fireEvent, act } from "@testing-library/react";
import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { ConsoleSessions } from "./ConsoleSessions";
import { writeConsoleEntry } from "../lib/pins";
import type { ConsoleJumpTarget } from "./ServiceTools";

// WP-7 slice 3 (spec 3.7 ConsoleSessions cases). Fetch stub:
// /auth/me + /api/console-pins (list) + /api/console-pins/kill,
// recording kill bodies + list call count.

type PinItem = {
  id: string; stack: string | null; service: string | null; peer: string | null;
  meta_known: boolean; attached: boolean; dead: boolean; bytes_seen: number; created_at: string;
};

let listImpl: () => Promise<{ ok: boolean; status: number; statusText?: string; json: () => Promise<unknown> }>;
let listCalls = 0;
// Mutable stub BFF state: a successful kill removes the pin,
// mirroring the real BFF (killed pins are absent after settle).
let stubPins: PinItem[] = [];
const killCalls: { body: unknown; csrf: string | undefined }[] = [];
let killStatus = 200;

function stubFetch() {
  listCalls = 0;
  vi.stubGlobal("fetch", vi.fn(async (url: URL | Request | string, init?: RequestInit) => {
    const u = String(url);
    if (u.includes("/auth/me")) return { ok: true, status: 200, json: async () => ({ sub: "dev@example.com", csrf: "tok" }) };
    if (u.includes("/api/console-pins/kill")) {
      const body = init?.body ? JSON.parse(String(init.body)) : null;
      killCalls.push({ body, csrf: (init?.headers as Record<string, string> | undefined)?.["x-csrf-token"] });
      if (killStatus === 200) {
        stubPins = stubPins.filter((p) => p.id !== (body as { id: string })?.id);
        return { ok: true, status: 200, json: async () => ({ killed: "x" }) };
      }
      if (killStatus === 404) return { ok: false, status: 404, json: async () => ({ error: "pin not found" }) };
      return { ok: false, status: 500, statusText: "Server Error", json: async () => ({ error: "boom" }) };
    }
    if (u.includes("/api/console-pins")) {
      listCalls++;
      return listImpl();
    }
    return { ok: true, status: 200, json: async () => ({}) };
  }));
}

const okList = (pins: PinItem[]) => async () => { stubPins = pins; return { ok: true, status: 200, json: async () => ({ pins: stubPins }) }; };
// Default list impl reads the mutable stubPins (kill removes).
const liveList = async () => ({ ok: true, status: 200, json: async () => ({ pins: stubPins }) });
const failList = async () => ({ ok: false, status: 500, statusText: "Server Error", json: async () => ({ error: "boom" }) });

const bothPin: PinItem = { id: "pin.local", stack: "demo", service: "app", peer: null, meta_known: true, attached: true, dead: false, bytes_seen: 2048, created_at: "2026-12-23T10:00:00Z" };

function seedLocal(pinId = "pin.local") {
  writeConsoleEntry("demo", undefined, "app", {
    v: 2,
    sessions: [
      { id: "tab.1", label: "Terminal 2", pinned: true, pinId },
      { id: "tab.2", label: "Terminal 1", pinned: false, pinId: null },
    ],
    activeId: "tab.1",
    nextSeq: 3,
  });
}

function renderPanel(over: Partial<React.ComponentProps<typeof ConsoleSessions>> = {}) {
  const onJump = vi.fn();
  const onClose = vi.fn();
  const utils = render(
    <ConsoleSessions
      open
      onClose={onClose}
      peerNames={{}}
      onJump={onJump}
      stack="demo"
      service="app"
      {...over}
    />,
  );
  return { onJump, onClose, unmount: utils.unmount };
}

describe("ConsoleSessions (WP-7 slice 3, spec 3.7)", () => {
  beforeEach(() => {
    vi.unstubAllGlobals();
    window.localStorage.clear();
    killCalls.length = 0;
    killStatus = 200;
    stubPins = [bothPin];
    listImpl = liveList;
    stubFetch();
  });
  afterEach(() => {
    vi.unstubAllGlobals();
    vi.useRealTimers();
  });

  it("1 renders both/local-only/bff-only rows with source tags, fmtBytes, dead badge", async () => {
    seedLocal("pin.local");
    // second local-only pin
    writeConsoleEntry("web", undefined, "api", {
      v: 2,
      sessions: [{ id: "tab.9", label: "Terminal 1", pinned: true, pinId: "pin.only" }],
      activeId: "tab.9",
      nextSeq: 2,
    });
    listImpl = okList([
      bothPin,
      { id: "pin.remote", stack: "data", service: "db", peer: "http://unseen:8080", meta_known: true, attached: false, dead: true, bytes_seen: 12, created_at: "2026-12-23T11:00:00Z" },
    ]);
    renderPanel();
    expect(await screen.findByTestId("console-session-row-pin.local")).toHaveTextContent("held by this UI server");
    expect(screen.getByTestId("console-session-row-pin.local")).toHaveTextContent("Terminal 2");
    expect(screen.getByTestId("console-session-row-pin.local")).toHaveTextContent("2 KiB");
    expect(screen.getByTestId("console-session-row-pin.local")).toHaveTextContent("attached");
    expect(screen.getByTestId("console-session-row-pin.only")).toHaveTextContent("known locally only");
    const remote = screen.getByTestId("console-session-row-pin.remote");
    expect(remote).toHaveTextContent("from another browser");
    expect(remote).toHaveTextContent("ended");
    expect(screen.queryByTestId("console-sessions-empty")).toBeNull();
    expect(screen.queryByTestId("console-sessions-error")).toBeNull();
  });

  it("2 End both/live: ack gates confirm, kill fetch {id}+CSRF, local forgotten on 200 and 404; 500 keeps row + error", async () => {
    seedLocal();
    const first = renderPanel();
    await screen.findByTestId("console-session-row-pin.local");
    fireEvent.click(screen.getByTestId("console-session-end-pin.local"));
    const confirm = await screen.findByTestId("console-session-end-confirm");
    expect(screen.getByTestId("console-session-end-confirm-btn")).toBeDisabled();
    fireEvent.click(screen.getByTestId("console-session-end-confirm-ack"));
    expect(screen.getByTestId("console-session-end-confirm-btn")).not.toBeDisabled();
    fireEvent.click(screen.getByTestId("console-session-end-confirm-btn"));
    await waitFor(() => expect(killCalls).toHaveLength(1));
    expect(killCalls[0].body).toEqual({ id: "pin.local" });
    expect(killCalls[0].csrf).toBe("tok");
    await waitFor(() => expect(screen.queryByTestId("console-session-row-pin.local")).toBeNull());
    expect(confirm).not.toBeInTheDocument();

    // 404 path also forgets
    first.unmount();
    killCalls.length = 0;
    killStatus = 404;
    stubPins = [bothPin];
    seedLocal();
    const second = renderPanel();
    await screen.findByTestId("console-session-row-pin.local");
    fireEvent.click(screen.getByTestId("console-session-end-pin.local"));
    fireEvent.click(await screen.findByTestId("console-session-end-confirm-ack"));
    fireEvent.click(screen.getByTestId("console-session-end-confirm-btn"));
    await waitFor(() => expect(killCalls).toHaveLength(1));
    // 404 = already gone server-side, but the stub list still
    // holds the pin until modelled aged-out; forget locally is
    // the contract — assert storage, and that the row (if the
    // stub returns it) is no longer "both".
    await waitFor(() => {
      const m = JSON.parse(window.localStorage.getItem("ferriage:console-pins") ?? "{}") as Record<string, { sessions: { pinId: string | null }[] }>;
      expect(m["local::demo::app"]?.sessions.some((s) => s.pinId === "pin.local")).toBe(false);
    });

    // 500 keeps the local entry (no forget) — row may still render
    // from local truth; the error line must appear.
    second.unmount();
    killCalls.length = 0;
    killStatus = 500;
    stubPins = [bothPin];
    seedLocal();
    renderPanel();
    await screen.findByTestId("console-session-row-pin.local");
    fireEvent.click(screen.getByTestId("console-session-end-pin.local"));
    fireEvent.click(await screen.findByTestId("console-session-end-confirm-ack"));
    fireEvent.click(screen.getByTestId("console-session-end-confirm-btn"));
    await waitFor(() => expect(killCalls).toHaveLength(1));
    await waitFor(() => expect(screen.getAllByTestId("console-sessions-error").length).toBeGreaterThan(0));
    const m = JSON.parse(window.localStorage.getItem("ferriage:console-pins") ?? "{}") as Record<string, { sessions: { pinId: string | null }[] }>;
    expect(m["local::demo::app"]?.sessions.some((s) => s.pinId === "pin.local")).toBe(true);
  });

  it("3 End local-only: no fetch, no confirm, storage entry removed", async () => {
    seedLocal("pin.only");
    listImpl = okList([]);
    renderPanel();
    await screen.findByTestId("console-session-row-pin.only");
    fireEvent.click(screen.getByTestId("console-session-end-pin.only"));
    await waitFor(() => expect(screen.queryByTestId("console-session-row-pin.only")).toBeNull());
    expect(killCalls).toHaveLength(0);
    expect(screen.queryByTestId("console-session-end-confirm")).toBeNull();
  });

  it("4 End dead both: no kill fetch, local forgotten; dead bff-only End disabled", async () => {
    seedLocal("pin.dead");
    listImpl = okList([
      { id: "pin.dead", stack: "demo", service: "app", peer: null, meta_known: true, attached: false, dead: true, bytes_seen: 3, created_at: "2026-12-23T10:00:00Z" },
      { id: "pin.deadb", stack: "web", service: "api", peer: null, meta_known: true, attached: false, dead: true, bytes_seen: 3, created_at: "2026-12-23T10:01:00Z" },
    ]);
    renderPanel();
    await screen.findByTestId("console-session-row-pin.dead");
    expect(screen.getByTestId("console-session-end-pin.deadb")).toBeDisabled();
    fireEvent.click(screen.getByTestId("console-session-end-pin.dead"));
    // Local forgotten (no kill fetch); the dead BFF row itself
    // remains until it ages out — now shown as bff-only.
    await waitFor(() => expect(screen.getByTestId("console-session-row-pin.dead")).toHaveTextContent("from another browser"));
    expect(killCalls).toHaveLength(0);
    const m = JSON.parse(window.localStorage.getItem("ferriage:console-pins") ?? "{}") as Record<string, { sessions: { pinId: string | null }[] }>;
    expect(m["local::demo::app"]?.sessions.some((s) => s.pinId === "pin.dead")).toBe(false);
  });

  it("5 Jump: exact target (sessionId for both, absent for bff-only); disabled meta-unknown/dead", async () => {
    seedLocal();
    listImpl = okList([
      bothPin,
      { id: "pin.bff", stack: "web", service: "api", peer: "http://p2:8080", meta_known: true, attached: false, dead: false, bytes_seen: 0, created_at: "2026-12-23T10:02:00Z" },
      { id: "pin.unk", stack: null, service: null, peer: null, meta_known: false, attached: true, dead: false, bytes_seen: 0, created_at: "2026-12-23T10:03:00Z" },
      { id: "pin.dead", stack: "demo", service: "app", peer: null, meta_known: true, attached: false, dead: true, bytes_seen: 0, created_at: "2026-12-23T10:04:00Z" },
    ]);
    const { onJump, onClose } = renderPanel();
    await screen.findByTestId("console-session-row-pin.local");
    fireEvent.click(screen.getByTestId("console-session-jump-pin.local"));
    expect(onJump).toHaveBeenCalledTimes(1);
    const t1 = onJump.mock.calls[0][0] as ConsoleJumpTarget;
    expect(t1).toMatchObject({ stack: "demo", service: "app", pinId: "pin.local", sessionId: "tab.1" });
    expect(onClose).toHaveBeenCalled();
    fireEvent.click(screen.getByTestId("console-session-jump-pin.bff"));
    const t2 = onJump.mock.calls[1][0] as ConsoleJumpTarget;
    expect(t2).toMatchObject({ stack: "web", service: "api", peer: "http://p2:8080", pinId: "pin.bff" });
    expect(t2.sessionId).toBeUndefined();
    expect(screen.getByTestId("console-session-jump-pin.unk")).toBeDisabled();
    expect(screen.getByTestId("console-session-jump-pin.dead")).toBeDisabled();
  });

  it("6 polling: immediate + 3s tick; hidden skips; teardown stops; fail keeps last-good + error; empty-200 is empty state", async () => {
    vi.useFakeTimers();
    seedLocal();
    const { unmount } = renderPanel();
    await act(async () => { await Promise.resolve(); await Promise.resolve(); });
    expect(listCalls).toBeGreaterThanOrEqual(1);
    const c1 = listCalls;
    await act(async () => { vi.advanceTimersByTime(3000); await Promise.resolve(); });
    expect(listCalls).toBeGreaterThan(c1);
    // hidden: no fetch on tick
    Object.defineProperty(document, "visibilityState", { value: "hidden", configurable: true });
    const c2 = listCalls;
    await act(async () => { vi.advanceTimersByTime(3000); await Promise.resolve(); });
    expect(listCalls).toBe(c2);
    Object.defineProperty(document, "visibilityState", { value: "visible", configurable: true });
    // error retains last-good rows + error line (sync query —
    // findBy cannot run under fake timers)
    listImpl = failList;
    await act(async () => { vi.advanceTimersByTime(3000); await Promise.resolve(); await Promise.resolve(); });
    expect(screen.getByTestId("console-sessions-error")).toHaveTextContent("Could not load terminals from the UI server");
    expect(screen.getByTestId("console-session-row-pin.local")).toHaveTextContent("Terminal 2");
    // teardown: after unmount, advancing time fetches nothing more
    unmount();
    const c3 = listCalls;
    await act(async () => { vi.advanceTimersByTime(9000); await Promise.resolve(); });
    expect(listCalls).toBe(c3);
    vi.useRealTimers();
    // Empty-success arm in a FRESH panel (local cleared in the
    // second render's beforeEach-less flow: seed removed above
    // via unmount; clear the pin so both truths are empty).
    window.localStorage.clear();
    listImpl = okList([]);
    renderPanel();
    expect(await screen.findByTestId("console-sessions-empty")).toBeInTheDocument();
    expect(screen.queryByTestId("console-sessions-error")).toBeNull();
  });

  it("7 session 474: mousedown on the portal-rendered confirm dialog does not dismiss the popover; Esc dismisses only the dialog; true outside mousedown still dismisses", async () => {
    seedLocal();
    const { onClose } = renderPanel();
    await screen.findByTestId("console-session-row-pin.local");
    // True outside mousedown (no confirm open) still closes.
    fireEvent.mouseDown(document.body);
    expect(onClose).toHaveBeenCalledTimes(1);
    onClose.mockClear();
    // Open the End confirm: Radix portals the dialog to <body>,
    // outside the popover panel subtree. A real mouse press on
    // the ack checkbox fires mousedown FIRST — the popover's
    // outside-dismiss must not treat the dialog as "outside"
    // (that unmounted the dialog before the ack could toggle).
    fireEvent.click(screen.getByTestId("console-session-end-pin.local"));
    const ack = await screen.findByTestId("console-session-end-confirm-ack");
    expect(document.querySelector('[data-slot="dialog-content"]')?.contains(ack)).toBe(true);
    expect(screen.getByTestId("console-sessions-popover").contains(ack)).toBe(false);
    fireEvent.mouseDown(ack);
    expect(onClose).not.toHaveBeenCalled();
    fireEvent.click(ack);
    expect(screen.getByTestId("console-session-end-confirm-btn")).not.toBeDisabled();
    expect(onClose).not.toHaveBeenCalled();
    // Esc while the confirm is open dismisses ONLY the dialog:
    // Radix routes it to onCancel (-> confirmRow=null); the
    // popover stays open (onClose never called).
    fireEvent.keyDown(document, { key: "Escape" });
    await waitFor(() => expect(screen.queryByTestId("console-session-end-confirm")).toBeNull());
    expect(onClose).not.toHaveBeenCalled();
    expect(screen.getByTestId("console-sessions-popover")).toBeInTheDocument();
  });

  it("6b closed popover does not poll (open=false renders nothing, no fetch)", async () => {
    render(
      <ConsoleSessions open={false} onClose={() => {}} peerNames={{}} onJump={() => {}} stack="demo" service="app" />,
    );
    // give effects a tick
    await act(async () => { await Promise.resolve(); });
    expect(screen.queryByTestId("console-sessions-popover")).toBeNull();
    expect(listCalls).toBe(0);
  });
});

import { describe, it, expect, beforeEach } from "vitest";
import {
  readConsoleEntry,
  writeConsoleEntry,
  listAllConsoleEntries,
  newSessionId,
  MAX_CONSOLE_SESSIONS,
} from "./pins";
import type { ConsoleEntry } from "./pins";

const KEY = "ferriage:console-pins";
const rawMap = () => JSON.parse(window.localStorage.getItem(KEY) ?? "{}") as Record<string, unknown>;
const mkEntry = (over: Partial<ConsoleEntry> = {}): ConsoleEntry => ({
  v: 2,
  sessions: [
    { id: "tab.1", label: "Terminal 1", pinned: true, pinId: "pin.1" },
    { id: "tab.2", label: "Terminal 2", pinned: false, pinId: null },
  ],
  activeId: "tab.2",
  nextSeq: 3,
  ...over,
});

describe("pins v2", () => {
  beforeEach(() => window.localStorage.clear());

  it("1 v2 round-trip with activeId/nextSeq and per-key isolation", () => {
    const e = mkEntry();
    writeConsoleEntry("demo", undefined, "app", e);
    expect(readConsoleEntry("demo", undefined, "app")).toEqual(e);
    expect(readConsoleEntry("demo", "http://p1:8080", "app")).toBeNull();
    expect(readConsoleEntry("web", undefined, "app")).toBeNull();
    writeConsoleEntry("demo", "http://p1:8080", "app", mkEntry({ activeId: "tab.1" }));
    expect(readConsoleEntry("demo", "http://p1:8080", "app")?.activeId).toBe("tab.1");
    expect(readConsoleEntry("demo", undefined, "app")?.activeId).toBe("tab.2");
  });

  it("2 legacy migration is lazy: reads pinned Terminal 1, storage stays legacy until write", () => {
    window.localStorage.setItem(KEY, JSON.stringify({ "local::demo::app": "pin.legacy" }));
    const got = readConsoleEntry("demo", undefined, "app");
    expect(got?.sessions).toHaveLength(1);
    expect(got?.sessions[0].label).toBe("Terminal 1");
    expect(got?.sessions[0].pinned).toBe(true);
    expect(got?.sessions[0].pinId).toBe("pin.legacy");
    expect(got?.activeId).toBe(got?.sessions[0].id);
    expect(got?.nextSeq).toBe(2);
    // lazy: raw storage untouched by the read
    expect(rawMap()["local::demo::app"]).toBe("pin.legacy");
    writeConsoleEntry("demo", undefined, "app", got);
    const stored = rawMap()["local::demo::app"] as ConsoleEntry;
    expect(stored.v).toBe(2);
    expect(stored.sessions[0].pinId).toBe("pin.legacy");
    // empty legacy string = no entry
    window.localStorage.setItem(KEY, JSON.stringify({ "local::demo::app": "" }));
    expect(readConsoleEntry("demo", undefined, "app")).toBeNull();
  });

  it("3 corrupt storage -> null (not json, wrong v, non-array sessions)", () => {
    window.localStorage.setItem(KEY, "not json");
    expect(readConsoleEntry("demo", undefined, "app")).toBeNull();
    writeConsoleEntry("demo", undefined, "app", mkEntry());
    const m = rawMap();
    m["local::demo::app"] = { v: 1, sessions: [], activeId: null, nextSeq: 1 };
    window.localStorage.setItem(KEY, JSON.stringify(m));
    expect(readConsoleEntry("demo", undefined, "app")).toBeNull();
    m["local::demo::app"] = { v: 2, sessions: "nope", activeId: null, nextSeq: 1 };
    window.localStorage.setItem(KEY, JSON.stringify(m));
    expect(readConsoleEntry("demo", undefined, "app")).toBeNull();
  });

  it("4 per-session sanitisation: drops, demotes, regenerates, fixes activeId/nextSeq", () => {
    const dirty = {
      v: 2,
      sessions: [
        { id: "tab.a", label: "Terminal 1", pinned: true, pinId: "pin.a" },
        { id: "", label: "Terminal 2", pinned: false, pinId: null },
        { id: "tab.a", label: "dup", pinned: false, pinId: null },
        { id: "tab.b", label: "", pinned: true, pinId: 42 },
        { id: "tab.c", label: "Terminal 9", pinned: false, pinId: "pin.stray" },
      ],
      activeId: "tab.missing",
      nextSeq: "bad",
    };
    window.localStorage.setItem(KEY, JSON.stringify({ "local::demo::app": dirty }));
    const got = readConsoleEntry("demo", undefined, "app");
    expect(got?.sessions.map((s) => s.id)).toEqual(["tab.a", "tab.b", "tab.c"]);
    expect(got?.sessions[1].label).toBe("Terminal 4");
    expect(got?.sessions[1]).toMatchObject({ pinned: false, pinId: null });
    expect(got?.sessions[2]).toMatchObject({ pinned: false, pinId: null });
    expect(got?.sessions[0]).toMatchObject({ pinned: true, pinId: "pin.a" });
    expect(got?.activeId).toBe("tab.a");
    expect(got?.nextSeq).toBe(10);
  });

  it("5 oversize truncates to 8; write-null deletes; listAll returns all keys", () => {
    expect(MAX_CONSOLE_SESSIONS).toBe(8);
    const many: ConsoleEntry = {
      v: 2,
      sessions: Array.from({ length: 12 }, (_, i) => ({ id: `tab.${i}`, label: `Terminal ${i + 1}`, pinned: false as const, pinId: null })),
      activeId: "tab.0",
      nextSeq: 13,
    };
    writeConsoleEntry("demo", undefined, "app", many);
    expect(readConsoleEntry("demo", undefined, "app")?.sessions).toHaveLength(8);
    writeConsoleEntry("web", "http://p1:8080", "api", mkEntry());
    expect(Object.keys(listAllConsoleEntries())).toHaveLength(2);
    writeConsoleEntry("demo", undefined, "app", null);
    expect(readConsoleEntry("demo", undefined, "app")).toBeNull();
    expect(listAllConsoleEntries()["local::demo::app"]).toBeUndefined();
  });

  it("6 downgrade honesty: v2 object through a v1 string-only filter yields no pin", () => {
    writeConsoleEntry("demo", undefined, "app", mkEntry());
    const parsed = JSON.parse(window.localStorage.getItem(KEY) ?? "{}") as Record<string, unknown>;
    const v1View: Record<string, string> = {};
    for (const [k, v] of Object.entries(parsed)) if (typeof v === "string" && v) v1View[k] = v;
    expect(v1View["local::demo::app"]).toBeUndefined();
  });

  // ---- WP-7 slice 3 (spec 3.7): join / listLocalPinned / forget ----

  it("s3-1 both-truths row: local label, BFF bytes/created verbatim", async () => {
    const { joinConsoleSessions } = await import("./pins");
    const rows = joinConsoleSessions(
      [{ peer: undefined, stack: "demo", service: "app", sessionId: "tab.2", label: "Terminal 2", pinId: "pin.1" }],
      [{ id: "pin.1", stack: "demo", service: "app", peer: null, meta_known: true, attached: true, dead: false, bytes_seen: 2048, created_at: "2026-12-23T10:00:00Z" }],
      (p, known) => (known ? (p ?? "this peer") : "Unknown peer"),
    );
    expect(rows).toHaveLength(1);
    expect(rows[0]).toMatchObject({ source: "both", label: "Terminal 2", bytesSeen: 2048, createdAt: "2026-12-23T10:00:00Z", attached: true, dead: false });
  });

  it("s3-2 A-only: local-only, null bytes/created, peer from local key", async () => {
    const { joinConsoleSessions } = await import("./pins");
    const rows = joinConsoleSessions(
      [{ peer: "http://p1:8080", stack: "demo", service: "app", sessionId: "tab.1", label: "Terminal 1", pinId: "pin.a" }],
      [],
      (p) => p ?? "this peer",
    );
    expect(rows[0]).toMatchObject({ source: "local-only", bytesSeen: null, createdAt: null, attached: false, dead: false, peer: "http://p1:8080", peerDisplay: "http://p1:8080" });
  });

  it("s3-3 B-only: label fallback service · stack; meta_known:false => Unknown peer/terminal", async () => {
    const { joinConsoleSessions } = await import("./pins");
    const calls: unknown[][] = [];
    const resolver = (p: string | null, known: boolean) => { calls.push([p, known]); return known ? (p ?? "this peer") : "Unknown peer"; };
    const rows = joinConsoleSessions([], [
      { id: "pin.b", stack: "web", service: "api", peer: "http://p2:8080", meta_known: true, attached: false, dead: false, bytes_seen: 0, created_at: "2026-12-23T09:00:00Z" },
      { id: "pin.u", stack: null, service: null, peer: null, meta_known: false, attached: true, dead: false, bytes_seen: 10, created_at: "2026-12-23T09:05:00Z" },
    ], resolver);
    expect(rows.find((r) => r.pinId === "pin.b")).toMatchObject({ source: "bff-only", label: "api · web" });
    const u = rows.find((r) => r.pinId === "pin.u")!;
    expect(u).toMatchObject({ source: "bff-only", label: "Unknown terminal", stack: null, service: null, peerDisplay: "Unknown peer" });
    expect(calls).toContainEqual([null, false]);
  });

  it("s3-4 dead row kept (never dropped by the join)", async () => {
    const { joinConsoleSessions } = await import("./pins");
    const rows = joinConsoleSessions(
      [{ peer: undefined, stack: "demo", service: "app", sessionId: "tab.1", label: "Terminal 1", pinId: "pin.d" }],
      [{ id: "pin.d", stack: "demo", service: "app", peer: null, meta_known: true, attached: false, dead: true, bytes_seen: 5, created_at: "2026-12-23T08:00:00Z" }],
      (p) => p ?? "this peer",
    );
    expect(rows).toHaveLength(1);
    expect(rows[0]).toMatchObject({ source: "both", dead: true, attached: false });
  });

  it("s3-5 duplicates: first local and first BFF win, one row per pin id", async () => {
    const { joinConsoleSessions } = await import("./pins");
    const item = { id: "pin.x", stack: "demo", service: "app", peer: null, meta_known: true, attached: true, dead: false, bytes_seen: 1, created_at: "2026-12-23T08:00:00Z" };
    const rows = joinConsoleSessions(
      [
        { peer: undefined, stack: "demo", service: "app", sessionId: "tab.1", label: "First", pinId: "pin.x" },
        { peer: undefined, stack: "demo", service: "app", sessionId: "tab.2", label: "Second", pinId: "pin.x" },
      ],
      [item, { ...item, bytes_seen: 999 }],
      (p) => p ?? "this peer",
    );
    expect(rows).toHaveLength(1);
    expect(rows[0].label).toBe("First");
    expect(rows[0].bytesSeen).toBe(1);
  });

  it("s3-6 disagreement: BFF stack/service win, local triple retained", async () => {
    const { joinConsoleSessions } = await import("./pins");
    const rows = joinConsoleSessions(
      [{ peer: undefined, stack: "oldstack", service: "oldsvc", sessionId: "tab.1", label: "Terminal 1", pinId: "pin.g" }],
      [{ id: "pin.g", stack: "newstack", service: "newsvc", peer: null, meta_known: true, attached: true, dead: false, bytes_seen: 2, created_at: "2026-12-23T08:00:00Z" }],
      (p) => p ?? "this peer",
    );
    expect(rows[0]).toMatchObject({ stack: "newstack", service: "newsvc" });
    expect(rows[0].local).toMatchObject({ stack: "oldstack", service: "oldsvc" });
  });

  it("s3-7 sorting: created_at asc, local-only last, pinId tie-break", async () => {
    const { joinConsoleSessions } = await import("./pins");
    const mk = (id: string, ts: string) => ({ id, stack: "s", service: "v", peer: null, meta_known: true, attached: true, dead: false, bytes_seen: 0, created_at: ts });
    const rows = joinConsoleSessions(
      [{ peer: undefined, stack: "s", service: "v", sessionId: "t", label: "L", pinId: "pin.local" }],
      [mk("pin.z", "2026-12-23T10:00:00Z"), mk("pin.a", "2026-12-23T10:00:00Z"), mk("pin.m", "2026-12-23T09:00:00Z")],
      (p) => p ?? "this peer",
    );
    expect(rows.map((r) => r.pinId)).toEqual(["pin.m", "pin.a", "pin.z", "pin.local"]);
  });

  it("s3-8 listLocalPinned: URL peer, local=>undefined, stack :: rejoin, unsplittable skipped, plain excluded", async () => {
    const { listLocalPinned } = await import("./pins");
    writeConsoleEntry("demo", "http://p1:8080", "app", mkEntry());
    writeConsoleEntry("my::stack", undefined, "api", mkEntry({ sessions: [{ id: "tab.9", label: "Terminal 9", pinned: true, pinId: "pin.mid" }, { id: "tab.p", label: "Terminal 1", pinned: false, pinId: null }], activeId: "tab.9", nextSeq: 10 }));
    const m = rawMap();
    m["boguskey"] = mkEntry();
    window.localStorage.setItem(KEY, JSON.stringify(m));
    const out = listLocalPinned();
    expect(out).toContainEqual({ peer: "http://p1:8080", stack: "demo", service: "app", sessionId: "tab.1", label: "Terminal 1", pinId: "pin.1" });
    expect(out).toContainEqual({ peer: undefined, stack: "my::stack", service: "api", sessionId: "tab.9", label: "Terminal 9", pinId: "pin.mid" });
    expect(out.find((r) => r.pinId === "pin.mid")?.stack).toBe("my::stack");
    expect(out.some((r) => r.sessionId === "tab.p")).toBe(false);
    expect(out.some((r) => r.sessionId === "tab.2")).toBe(false); // plain in demo entry excluded
  });

  it("s3-9 forgetLocalPin: removes + repairs activeId; sole=>fresh plain; unknown=>false untouched", async () => {
    const { forgetLocalPin } = await import("./pins");
    writeConsoleEntry("demo", undefined, "app", mkEntry({ activeId: "tab.1" }));
    expect(forgetLocalPin("pin.1")).toBe(true);
    const after = readConsoleEntry("demo", undefined, "app")!;
    expect(after.sessions.map((s) => s.id)).toEqual(["tab.2"]);
    expect(after.activeId).toBe("tab.2");
    // sole-session
    writeConsoleEntry("web", undefined, "api", { v: 2, sessions: [{ id: "tab.solo", label: "Terminal 3", pinned: true, pinId: "pin.solo" }], activeId: "tab.solo", nextSeq: 4 });
    expect(forgetLocalPin("pin.solo")).toBe(true);
    const solo = readConsoleEntry("web", undefined, "api")!;
    expect(solo.sessions).toHaveLength(1);
    expect(solo.sessions[0]).toMatchObject({ label: "Terminal 4", pinned: false, pinId: null });
    expect(solo.activeId).toBe(solo.sessions[0].id);
    const before = window.localStorage.getItem(KEY);
    expect(forgetLocalPin("pin.nope")).toBe(false);
    expect(window.localStorage.getItem(KEY)).toBe(before);
  });

  it("s3-10 resolver contract: (null,true) passed through, return used verbatim", async () => {
    const { joinConsoleSessions } = await import("./pins");
    const calls: unknown[][] = [];
    const rows = joinConsoleSessions([], [
      { id: "pin.r", stack: "s", service: "v", peer: null, meta_known: true, attached: true, dead: false, bytes_seen: 0, created_at: "2026-12-23T08:00:00Z" },
    ], (p, known) => { calls.push([p, known]); return "CUSTOM-PEER"; });
    expect(calls).toContainEqual([null, true]);
    expect(rows[0].peerDisplay).toBe("CUSTOM-PEER");
  });

  it("newSessionId mints tab.* ids in its own namespace", () => {
    const a = newSessionId();
    expect(a.startsWith("tab.")).toBe(true);
    expect(newSessionId()).not.toBe(a);
  });
});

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

  it("newSessionId mints tab.* ids in its own namespace", () => {
    const a = newSessionId();
    expect(a.startsWith("tab.")).toBe(true);
    expect(newSessionId()).not.toBe(a);
  });
});

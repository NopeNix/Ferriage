import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { api, resetSession } from "./client";

type Body = Record<string, unknown>;

function stubFetch(body: Body) {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: URL | Request | string) => {
      const u = String(url);
      if (u.includes("/auth/me")) {
        return { ok: true, status: 200, statusText: "OK", json: async () => ({ sub: "dev@example.com", csrf: "tok" }) };
      }
      return { ok: true, status: 200, statusText: "OK", json: async () => body };
    }),
  );
}

describe("api sync execution bodies (D3)", () => {
  beforeEach(() => resetSession());
  afterEach(() => {
    vi.unstubAllGlobals();
    resetSession();
  });

  it("deploy 200+error rejects with that text", async () => {
    stubFetch({ error: "pull denied" });
    await expect(api.deploy("web")).rejects.toThrow("pull denied");
  });

  it("deploy 200 healthy:false rejects with detail", async () => {
    stubFetch({ stack: "web", services: [], healthy: false, detail: "gate timed out" });
    await expect(api.deploy("web")).rejects.toThrow("gate timed out");
  });

  it("deploy 200 healthy:true resolves", async () => {
    stubFetch({ stack: "web", services: [], healthy: true });
    await expect(api.deploy("web")).resolves.toMatchObject({ healthy: true });
  });

  it("deployServices error-body rejects", async () => {
    stubFetch({ error: "pull denied" });
    await expect(api.deployServices("web", ["app"])).rejects.toThrow("pull denied");
  });

  it("stackAction start 200+error rejects", async () => {
    stubFetch({ error: "pull denied" });
    await expect(api.stackAction("web", "start")).rejects.toThrow("pull denied");
  });

  it("stackAction stop 200 ok:true resolves, error rejects", async () => {
    stubFetch({ service: "web", action: "stop", ok: true });
    await expect(api.stackAction("web", "stop")).resolves.toMatchObject({ ok: true });
    stubFetch({ error: "cannot stop" });
    await expect(api.stackAction("web", "stop")).rejects.toThrow("cannot stop");
  });
});

describe("api listConsolePins (WP-7 slice 3, spec 3.1)", () => {
  beforeEach(() => resetSession());
  afterEach(() => {
    vi.unstubAllGlobals();
    resetSession();
  });

  it("resolves the pins array verbatim", async () => {
    const pins = [{ id: "pin.1", stack: "demo", service: "app", peer: null, meta_known: true, attached: true, dead: false, bytes_seen: 2048, created_at: "2026-12-23T10:00:00Z" }];
    stubFetch({ pins });
    await expect(api.listConsolePins()).resolves.toEqual(pins);
  });

  it("non-ok throws with status + error text", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => ({ ok: false, status: 500, statusText: "Server Error", json: async () => ({ error: "boom" }) })));
    await expect(api.listConsolePins()).rejects.toThrow("/api/console-pins: 500 boom");
  });

  it("malformed body throws the pinned message", async () => {
    stubFetch({ nope: [] });
    await expect(api.listConsolePins()).rejects.toThrow("/api/console-pins: malformed response");
  });
});

describe("api migrate preview + override (WP-7 409a)", () => {
  beforeEach(() => resetSession());
  afterEach(() => {
    vi.unstubAllGlobals();
    resetSession();
  });

  it("migratePreview posts plan inputs in the body (ADR 0033)", async () => {
    let seenBody = "";
    let seenPath = "";
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: URL | Request | string, init?: RequestInit) => {
        const u = String(url);
        if (u.includes("/auth/me")) {
          return { ok: true, status: 200, statusText: "OK", json: async () => ({ sub: "dev@example.com", csrf: "tok" }) };
        }
        seenPath = u;
        seenBody = String(init?.body ?? "");
        return {
          ok: true,
          status: 200,
          statusText: "OK",
          json: async () => ({ items: [{ stack: "web", error: "not found on source" }] }),
        };
      }),
    );
    const resp = await api.migratePreview([{ stack: "web" }], "http://peer:9443");
    expect(resp.items[0]?.error).toBe("not found on source");
    expect(seenPath).toContain("/api/peer/mesh/migrate/preview");
    const parsed = JSON.parse(seenBody) as Body;
    expect(parsed.target).toBe("http://peer:9443");
    expect(parsed.include_volumes).toBe(true);
    expect(parsed.overwrite_volumes).toBe(false);
  });

  it("startMigration carries compose_override per item when given", async () => {
    let seenBody = "";
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: URL | Request | string, init?: RequestInit) => {
        const u = String(url);
        if (u.includes("/auth/me")) {
          return { ok: true, status: 200, statusText: "OK", json: async () => ({ sub: "dev@example.com", csrf: "tok" }) };
        }
        seenBody = String(init?.body ?? "");
        return { ok: true, status: 202, statusText: "Accepted", json: async () => ({ id: "abc" }) };
      }),
    );
    await api.startMigration(
      [{ stack: "web", peer: "", origin: "state", compose_override: "services:\n  web:\n    image: nginx:1.27\n" }],
      "self",
      {} as never,
    );
    const parsed = JSON.parse(seenBody) as { items: { compose_override?: string }[] };
    expect(parsed.items[0]?.compose_override).toContain("nginx:1.27");
  });
});

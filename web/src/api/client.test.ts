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

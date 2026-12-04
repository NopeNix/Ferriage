import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { renderHook, act } from "@testing-library/react";
import { resetSession } from "../api/client";
import { useDeployJob } from "./deployJob";

function stubFetch(impl: (url: string, init?: RequestInit) => unknown) {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: URL | Request | string, init?: RequestInit) => {
      const u = String(url);
      if (u.includes("/auth/me")) {
        return { ok: true, status: 200, json: async () => ({ sub: "d", csrf: "t" }) };
      }
      return impl(u, init);
    }),
  );
}

describe("useDeployJob", () => {
  beforeEach(() => {
    vi.unstubAllGlobals();
    resetSession();
    vi.useFakeTimers();
  });
  afterEach(() => {
    vi.useRealTimers();
  });

  it("starts a job and polls to done", async () => {
    let polls = 0;
    stubFetch((u) => {
      if (u.includes("/deploy-jobs") && u.includes("/cancel")) {
        return { ok: true, status: 200, json: async () => ({ id: "job-1", status: "running", cancelled: true }) };
      }
      if (u.includes("/deploy-jobs/job-1")) {
        polls += 1;
        return {
          ok: true,
          status: 200,
          json: async () => ({
            id: "job-1",
            stack: "demo",
            phase: "done",
            status: "done",
            result: { stack: "demo", healthy: true, services: [] },
          }),
        };
      }
      if (u.includes("/deploy-jobs")) {
        return { ok: true, status: 202, json: async () => ({ id: "job-1" }) };
      }
      return { ok: true, status: 200, json: async () => ({}) };
    });
    const { result } = renderHook(() => useDeployJob("demo", undefined));
    await act(async () => {
      await result.current.start(["app"]);
    });
    expect(result.current.job?.status).toBe("done");
    expect(result.current.running).toBe(false);
    expect(polls).toBeGreaterThan(0);
  });

  it("surfaces a start error", async () => {
    stubFetch(() => ({ ok: false, status: 409, json: async () => ({ error: "deploy job job-9 already running" }) }));
    const { result } = renderHook(() => useDeployJob("demo", undefined));
    await act(async () => {
      await result.current.start(undefined);
    });
    expect(result.current.error).toContain("409");
    expect(result.current.error).toContain("already running");
    expect(result.current.job).toBeNull();
  });

  it("cancels a running job", async () => {
    stubFetch((u) => {
      if (u.includes("/cancel")) {
        return { ok: true, status: 200, json: async () => ({ id: "job-1", status: "running", cancelled: true }) };
      }
      if (u.includes("/deploy-jobs/job-1")) {
        return { ok: true, status: 200, json: async () => ({ id: "job-1", stack: "demo", phase: "pulling", status: "cancelled" }) };
      }
      if (u.includes("/deploy-jobs")) {
        return { ok: true, status: 202, json: async () => ({ id: "job-1" }) };
      }
      return { ok: true, status: 200, json: async () => ({}) };
    });
    const { result } = renderHook(() => useDeployJob("demo", undefined));
    await act(async () => {
      await result.current.start(["app"]);
    });
    // Start's immediate poll already settled it as
    // cancelled in this stub; cancel must still be safe.
    await act(async () => {
      await result.current.cancel();
    });
    expect(result.current.job?.status).toBe("cancelled");
  });
});

import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { renderHook, act } from "@testing-library/react";
import { resetSession } from "../api/client";
import { runBackupJobToSettled, useBackupJob } from "./backupJob";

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

describe("useBackupJob", () => {
  beforeEach(() => {
    vi.unstubAllGlobals();
    resetSession();
    vi.useFakeTimers();
  });
  afterEach(() => {
    vi.useRealTimers();
  });

  it("starts a backup job and polls to done", async () => {
    stubFetch((u) => {
      if (u.includes("/backup-jobs/job-1")) {
        return { ok: true, status: 200, json: async () => ({ id: "job-1", stack: "demo", kind: "backup", phase: "done", status: "done", result: { stack: "demo", snapshot: "abc123", data_added_bytes: 10, total_bytes_processed: 20 } }) };
      }
      if (u.includes("/backup-jobs")) {
        return { ok: true, status: 202, json: async () => ({ id: "job-1" }) };
      }
      return { ok: true, status: 200, json: async () => ({}) };
    });
    const { result } = renderHook(() => useBackupJob("demo", undefined));
    await act(async () => {
      await result.current.start({ include_volumes: true });
    });
    expect(result.current.job?.status).toBe("done");
    expect(result.current.running).toBe(false);
  });

  it("surfaces a start error verbatim", async () => {
    stubFetch(() => ({ ok: false, status: 409, json: async () => ({ error: "no backup password configured" }) }));
    const { result } = renderHook(() => useBackupJob("demo", undefined));
    await act(async () => {
      await result.current.start({});
    });
    expect(result.current.error).toContain("409");
    expect(result.current.error).toContain("no backup password configured");
    expect(result.current.job).toBeNull();
  });

  it("cancels a running job via the cancel route", async () => {
    const seen: string[] = [];
    stubFetch((u) => {
      seen.push(u);
      if (u.includes("/cancel")) {
        return { ok: true, status: 200, json: async () => ({ id: "job-1", status: "running", cancelled: true }) };
      }
      if (u.includes("/backup-jobs/job-1")) {
        return { ok: true, status: 200, json: async () => ({ id: "job-1", stack: "demo", kind: "backup", phase: "capturing", status: "cancelled" }) };
      }
      if (u.includes("/backup-jobs")) {
        return { ok: true, status: 202, json: async () => ({ id: "job-1" }) };
      }
      return { ok: true, status: 200, json: async () => ({}) };
    });
    const { result } = renderHook(() => useBackupJob("demo", undefined));
    await act(async () => {
      await result.current.start({});
    });
    await act(async () => {
      await result.current.cancel();
    });
    expect(seen.some((u) => u.includes("/backup-jobs/job-1/cancel"))).toBe(true);
    expect(result.current.job?.status).toBe("cancelled");
  });
});

describe("runBackupJobToSettled", () => {
  beforeEach(() => {
    vi.unstubAllGlobals();
    resetSession();
  });
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("polls through running phases to settled and reports each update", async () => {
    let polls = 0;
    const updates: string[] = [];
    stubFetch((u) => {
      if (u.includes("/backup-jobs/job-9")) {
        polls += 1;
        const status = polls < 2 ? "running" : "done";
        return { ok: true, status: 200, json: async () => ({ id: "job-9", stack: "demo", kind: "backup", phase: status === "done" ? "done" : "capturing", status, result: status === "done" ? { stack: "demo", snapshot: "snap1" } : undefined }) };
      }
      if (u.includes("/backup-jobs")) {
        return { ok: true, status: 202, json: async () => ({ id: "job-9" }) };
      }
      return { ok: true, status: 200, json: async () => ({}) };
    });
    const job = await runBackupJobToSettled("demo", "http://peer-b:8080", { include_volumes: false }, (j) => updates.push(j.status));
    expect(job.status).toBe("done");
    expect(updates).toEqual(["running", "done"]);
    expect(polls).toBe(2);
  });
});

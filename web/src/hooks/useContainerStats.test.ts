import { renderHook, act } from "@testing-library/react";
import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { useContainerStats, normContainer, rate, type StatsHist } from "./useContainerStats";

const SAMPLE = {
  stats: [
    { container: "/web-app", cpu_percent: 12.5, memory_bytes: 512, memory_limit: 1024, memory_percent: 50, net_rx_bytes: 3000, net_tx_bytes: 6000, blkio_read_bytes: 1000, blkio_write_bytes: 2000 },
  ],
};

function mockStats() {
  vi.stubGlobal("fetch", vi.fn(async (url: URL | Request | string) => {
    const u = String(url);
    if (u.includes("/auth/me")) return { ok: true, status: 200, json: async () => ({ sub: "dev@example.com", csrf: "tok" }) };
    if (u.includes("/stats")) return { ok: true, status: 200, json: async () => SAMPLE };
    return { ok: true, status: 200, json: async () => ({}) };
  }));
}

describe("useContainerStats", () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  it("strips the daemon leading slash so service joins match", () => {
    expect(normContainer("/web-app")).toBe("web-app");
    expect(normContainer("web-app")).toBe("web-app");
  });

  it("polls stats and keys by normalized container name", async () => {
    mockStats();
    const { result } = renderHook(() => useContainerStats("web", undefined, 1));
    await act(async () => {});
    expect(result.current.byContainer.get("web-app")?.cpu_percent).toBe(12.5);
    expect(result.current.history.get("web-app")).toHaveLength(1);
    await act(async () => { vi.advanceTimersByTime(3000); });
    expect(result.current.history.get("web-app")).toHaveLength(2);
  });

  it("does not poll a stopped stack", async () => {
    mockStats();
    const spy = vi.fn(async () => ({ ok: true, status: 200, json: async () => SAMPLE }));
    vi.stubGlobal("fetch", spy);
    renderHook(() => useContainerStats("web", undefined, 0));
    await act(async () => { vi.advanceTimersByTime(9000); });
    expect(spy).not.toHaveBeenCalled();
  });

  it("computes counter rates from history, null when flat", () => {
    const h: StatsHist[] = [
      { ts: 3000, cpu: 1, memPct: 1, netRx: 6000, netTx: 9000, blkioRead: 4000, blkioWrite: 5000 },
      { ts: 1000, cpu: 1, memPct: 1, netRx: 3000, netTx: 6000, blkioRead: 1000, blkioWrite: 2000 },
    ];
    expect(rate(h, "netRx")).toBe(1500);
    expect(rate(h, "blkioWrite")).toBe(1500);
    expect(rate([h[0]], "netRx")).toBeNull();
    expect(rate(undefined, "netRx")).toBeNull();
    expect(rate([{ ...h[0], netRx: 3000 }, h[1]], "netRx")).toBeNull();
  });
});

import { describe, expect, it } from "vitest";
import { fmtBytes, fmtPct, fmtRate, fmtUptime, healthOf, rates } from "./statsfmt";
import type { PeerStatsSample } from "../api/types";

describe("healthOf thresholds (70/90)", () => {
  it("green under 70, amber 70–90, red 90+", () => {
    expect(healthOf(10)).toBe("ok");
    expect(healthOf(69.9)).toBe("ok");
    expect(healthOf(70)).toBe("warn");
    expect(healthOf(89.9)).toBe("warn");
    expect(healthOf(90)).toBe("bad");
    expect(healthOf(99)).toBe("bad");
  });
  it("unknown on missing/NaN", () => {
    expect(healthOf(undefined)).toBe("unknown");
    expect(healthOf(null)).toBe("unknown");
    expect(healthOf(NaN)).toBe("unknown");
  });
});

describe("formatters", () => {
  it("fmtBytes scales", () => {
    expect(fmtBytes(0)).toBe("0 B");
    expect(fmtBytes(512)).toBe("512 B");
    expect(fmtBytes(1536)).toBe("1.5 KiB");
    expect(fmtBytes(5_000_000_000)).toBe("4.7 GiB");
  });
  it("fmtPct guards zero totals", () => {
    expect(fmtPct(1, 4)).toBe(25);
    expect(fmtPct(1, 0)).toBeNull();
  });
  it("fmtUptime buckets", () => {
    expect(fmtUptime(0)).toBe("—");
    expect(fmtUptime(30 * 60)).toBe("30m");
    expect(fmtUptime(2 * 3600 + 15 * 60)).toBe("2h 15m");
    expect(fmtUptime(3 * 86400 + 3600)).toBe("3d 1h");
  });
  it("fmtRate is honest on counter reset / flat", () => {
    expect(fmtRate(200, 100, 10)).toBe("10 B/s");
    expect(fmtRate(100, 200, 10)).toBe("—"); // counter went backwards
    expect(fmtRate(100, 100, 0)).toBe("—"); // no elapsed time
    expect(fmtRate(100, 100, 5)).toBe("—"); // no traffic in window
  });
});

describe("rates from consecutive samples", () => {
  const base = {
    ts: "2026-11-23T12:00:00Z",
    cpu_percent: 0,
    mem_used_bytes: 0,
    mem_total_bytes: 0,
    disk_used_bytes: 0,
    disk_total_bytes: 0,
    net_rx_bytes: 1000,
    net_tx_bytes: 500,
    disk_read_bytes: 2000,
    disk_write_bytes: 3000,
    containers: 0,
    load1: 0,
    uptime_sec: 0,
    docker_ok: true,
  } satisfies PeerStatsSample;
  it("derives bytes/s from the last two samples", () => {
    const a = { ...base };
    const b = { ...base, ts: "2026-11-23T12:00:05Z", net_rx_bytes: 6000, net_tx_bytes: 1000, disk_read_bytes: 2000, disk_write_bytes: 8000 };
    const r = rates([a, b]);
    expect(r.rx).toBe("1000 B/s"); // (6000-1000)/5
    expect(r.tx).toBe("100 B/s");
    expect(r.rd).toBe("—"); // no read traffic in window
    expect(r.wr).toBe("1000 B/s");
  });
  it("honest dashes under 2 samples", () => {
    expect(rates([])).toEqual({ rx: "—", tx: "—", rd: "—", wr: "—" });
    expect(rates([base]).rx).toBe("—");
  });
});

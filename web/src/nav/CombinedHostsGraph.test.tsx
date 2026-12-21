import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import type { PeerStatsSample } from "../api/types";
import { buildPerHostMinis, CombinedHostsGraph, COMBINED_MAX_POINTS, HOST_COLORS, type PerHostSeries } from "./CombinedHostsGraph";

// Session 357 operator round-7 (supersedes 355 overlay): SMALL
// MULTIPLES — one block per host with history, each block 4 labelled
// minis (CPU/MEM/IO/NET) plotting ONLY that host's own series (own
// timestamps/window, <=160 decimated points/host/metric, gaps
// skipped). Old overlay tests asserted Area/line counts per shared
// panel + shared legend — all rewritten here. No Recharts in this
// component anymore (pure SVG minis), so no sizing mock needed.

function mkSample(ts: number, over: Partial<PeerStatsSample> = {}): PeerStatsSample {
  return { ts: new Date(ts).toISOString(), cpu_percent: 10, mem_used_bytes: 2_000_000_000, mem_total_bytes: 8_000_000_000, disk_used_bytes: 50_000_000_000, disk_total_bytes: 100_000_000_000, net_rx_bytes: 1_000_000, net_tx_bytes: 500_000, disk_read_bytes: 1_000_000, disk_write_bytes: 500_000, containers: 4, load1: 0.5, uptime_sec: 3600, docker_ok: true, ...over };
}

const T0 = 1_700_000_000_000;
// 10 hosts, self first. Host5 CPU spike 95 at last sample; each host
// has a distinct base CPU (10+p) so per-block values must differ.
function fixture10(): PerHostSeries[] {
  return Array.from({ length: 10 }, (_, p) => ({
    key: p === 0 ? "self" : `p${p}`,
    label: `Host${p}`,
    isSelf: p === 0,
    history: Array.from({ length: 20 }, (_, i) =>
      mkSample(T0 + i * 10_000, {
        cpu_percent: p === 5 && i === 19 ? 95 : 10 + p,
        net_rx_bytes: 1_000_000 + i * 10_000 * (p + 1),
        disk_read_bytes: 1_000_000 + i * 10_000 * (p + 1),
      }),
    ),
  }));
}

const METRICS = ["cpu", "mem", "io", "net"] as const;

function blocks(): HTMLElement[] {
  return screen.getAllByTestId("combined-host-block");
}
function blockFor(label: string): HTMLElement {
  const b = blocks().find((el) => el.getAttribute("data-host-label") === label);
  if (!b) throw new Error(`no block for ${label}; have ${blocks().map((x) => x.getAttribute("data-host-label"))}`);
  return b;
}
function mini(block: HTMLElement, m: string): HTMLElement {
  return block.querySelector(`[data-testid="host-mini-${m}"]`) as HTMLElement;
}

describe("CombinedHostsGraph small multiples (session 357 round-7)", () => {
  it("renders 10 host blocks (names as titles), self marked, colour chip per block", () => {
    render(<CombinedHostsGraph peers={fixture10()} />);
    expect(blocks()).toHaveLength(10);
    for (let p = 0; p < 10; p++) {
      const b = blockFor(`Host${p}`);
      expect(b).toHaveTextContent(`Host${p}`);
      const chip = b.querySelector<HTMLElement>("[data-testid='combined-host-chip']")!;
      expect(chip.style.background).toBeTruthy();
    }
    expect(blockFor("Host0")).toHaveTextContent(/this peer/);
    expect(blockFor("Host1")).not.toHaveTextContent(/this peer/);
    const graph = screen.getByTestId("combined-hosts-graph");
    expect(graph).toHaveTextContent(/one mini-graph set per host/);
    expect(graph).toHaveTextContent(/gaps skipped/);
    expect(graph).not.toHaveTextContent(/mean|summed|averaged/i);
    // shared right legend superseded by block titles
    expect(screen.queryByTestId("combined-graph-legend")).toBeNull();
    expect(screen.queryByTestId("combined-legend-host")).toBeNull();
  });

  it("each block has exactly 4 labelled minis (CPU/MEM/IO/NET), host colour stroke-only, latest CPU/MEM text", () => {
    render(<CombinedHostsGraph peers={fixture10()} />);
    for (const b of blocks()) {
      for (const m of METRICS) {
        const el = mini(b, m);
        expect(el, m).toBeTruthy();
        const paths = [...el.querySelectorAll("path,polyline")];
        expect(paths.length, m).toBeGreaterThan(0);
        for (const path of paths) {
          expect(path.getAttribute("fill") ?? "none").toBe("none");
          expect(HOST_COLORS).toContain(path.getAttribute("stroke"));
        }
      }
      expect(b).toHaveTextContent(/CPU %/);
      expect(b).toHaveTextContent(/MEM %/);
      expect(b).toHaveTextContent(/IO B\/s/);
      expect(b).toHaveTextContent(/NET B\/s/);
    }
    // latest point values as text: Host5 last cpu 95, mem 25%
    expect(blockFor("Host5").querySelector("[data-testid='combined-host-latest']")).toHaveTextContent("CPU 95%");
    expect(blockFor("Host5").querySelector("[data-testid='combined-host-latest']")).toHaveTextContent("MEM 25%");
    expect(blockFor("Host0").querySelector("[data-testid='combined-host-latest']")).toHaveTextContent("CPU 10%");
  });

  it("per-host isolation: distinct CPU blocks plot distinct values (no cross-host mean/sum)", () => {
    render(<CombinedHostsGraph peers={fixture10()} />);
    const cpuVal = (label: string) => mini(blockFor(label), "cpu").getAttribute("data-values");
    expect(cpuVal("Host0")).toBe("10,10");
    expect(cpuVal("Host1")).toBe("11,11");
    expect(cpuVal("Host5")).toBe("15,95");
    const all = blocks().map((b) => mini(b, "cpu").getAttribute("data-values"));
    expect(new Set(all).size).toBe(10);
    // single host colour per block across its 4 minis
    for (const b of blocks()) {
      const strokes = METRICS.flatMap((m) => [...mini(b, m).querySelectorAll("polyline")].map((p) => p.getAttribute("stroke")));
      expect(new Set(strokes).size).toBe(1);
    }
  });

  it("host without history omitted, count stated in header", () => {
    const peers = [...fixture10(), { key: "ghost", label: "GhostHost", history: [] }];
    render(<CombinedHostsGraph peers={peers} />);
    expect(blocks()).toHaveLength(10);
    expect(screen.getByTestId("combined-hosts-graph")).toHaveTextContent(/1 host\(s\) without history omitted/);
    expect(screen.queryByText(/GhostHost/)).toBeNull();
  });

  it("empty state when no host has history", () => {
    render(<CombinedHostsGraph peers={[{ key: "x", label: "X", history: [] }]} />);
    expect(screen.queryAllByTestId("combined-host-block")).toHaveLength(0);
    expect(screen.getByTestId("combined-graph-empty")).toBeInTheDocument();
  });
});

describe("buildPerHostMinis pure helper (357 round-7; supersedes union-bucket buildPerHostGraph)", () => {
  it("per-host series equals own decimated input, never cross-host mixed; rates on own series", () => {
    const t0 = T0;
    const a = [mkSample(t0, { cpu_percent: 20, mem_used_bytes: 2_000_000_000, net_rx_bytes: 1000, net_tx_bytes: 1000, disk_read_bytes: 1000, disk_write_bytes: 1000 }),
               mkSample(t0 + 10_000, { cpu_percent: 40, mem_used_bytes: 4_000_000_000, net_rx_bytes: 11000, net_tx_bytes: 6000, disk_read_bytes: 21000, disk_write_bytes: 11000 })];
    const b = [mkSample(t0, { cpu_percent: 80, mem_used_bytes: 6_000_000_000, net_rx_bytes: 2000, net_tx_bytes: 2000, disk_read_bytes: 2000, disk_write_bytes: 2000 }),
               mkSample(t0 + 10_000, { cpu_percent: 60, mem_used_bytes: 2_000_000_000, net_rx_bytes: 12000, net_tx_bytes: 7000, disk_read_bytes: 22000, disk_write_bytes: 12000 })];
    const g = buildPerHostMinis([
      { key: "self", label: "SelfHost", isSelf: true, history: a },
      { key: "b", label: "HostB", history: b },
      { key: "empty", label: "EmptyHost", history: [] },
    ]);
    expect(g.hosts.map((h) => h.key)).toEqual(["self", "b"]);
    expect(g.omittedCount).toBe(1);
    expect(g.totalPeers).toBe(3);
    expect(g.hosts[0].cpu.points).toEqual([20, 40]);
    expect(g.hosts[1].cpu.points).toEqual([80, 60]);
    expect(g.hosts[0].mem.points).toEqual([25, 50]);
    expect(g.hosts[1].mem.points).toEqual([75, 25]);
    // io/net: first sample has no predecessor -> gap (null), second own-rate
    expect(g.hosts[0].net.points).toEqual([null, 1500]);
    expect(g.hosts[1].net.points).toEqual([null, 1500]);
    expect(g.hosts[0].io.points).toEqual([null, 3000]);
    expect(g.hosts[0].latestCpu).toBe(40);
    expect(g.hosts[0].latestMem).toBe(50);
    expect(g.hosts[1].latestCpu).toBe(60);
  });

  it("decimates <=160 points per host per metric, first+last preserved", () => {
    const mk = (cpu: number) => Array.from({ length: 1000 }, (_, i) => mkSample(T0 + i * 5000, { cpu_percent: cpu, net_rx_bytes: i * 1000, disk_read_bytes: i * 2000 }));
    const g = buildPerHostMinis([
      { key: "self", label: "S", isSelf: true, history: mk(10) },
      { key: "b", label: "B", history: mk(70) },
    ]);
    for (const h of g.hosts) {
      for (const m of METRICS) {
        expect(h[m].points.length, `${h.key}.${m}`).toBeLessThanOrEqual(COMBINED_MAX_POINTS);
        expect(h[m].points.length).toBeGreaterThan(0);
      }
      expect(h.cpu.points[0]).toBe(h.key === "self" ? 10 : 70);
      expect(h.cpu.points[h.cpu.points.length - 1]).toBe(h.key === "self" ? 10 : 70);
    }
  });

  it("own windows: short-window host keeps exactly its own points (no shared-axis stretching/fabrication)", () => {
    const long = Array.from({ length: 20 }, (_, i) => mkSample(T0 + i * 10_000, { cpu_percent: 10 }));
    const short = [mkSample(T0 + 19 * 10_000, { cpu_percent: 66 }), mkSample(T0 + 20 * 10_000, { cpu_percent: 67 })];
    const g = buildPerHostMinis([
      { key: "self", label: "Long", isSelf: true, history: long },
      { key: "short", label: "Short", history: short },
    ]);
    expect(g.hosts[0].cpu.points).toHaveLength(20);
    expect(g.hosts[1].cpu.points).toEqual([66, 67]);
  });

  it("colours stable by listed order over hosts WITH history; empty degrades", () => {
    const g = buildPerHostMinis([
      { key: "self", label: "S", isSelf: true, history: [mkSample(T0), mkSample(T0 + 5000)] },
      { key: "empty", label: "E", history: [] },
      { key: "peer", label: "P", history: [mkSample(T0), mkSample(T0 + 5000)] },
    ]);
    expect(g.hosts.map((h) => h.key)).toEqual(["self", "peer"]);
    expect(g.hosts[0].color).toBe(HOST_COLORS[0]);
    expect(g.hosts[1].color).toBe(HOST_COLORS[1]);
    expect(buildPerHostMinis([{ key: "x", history: [] }])).toEqual({ hosts: [], omittedCount: 1, totalPeers: 1 });
    expect(buildPerHostMinis([])).toEqual({ hosts: [], omittedCount: 0, totalPeers: 0 });
  });

  it("PERF: buildPerHostMinis 10 peers x 1000 points (measured, quoted not asserted flaky)", () => {
    const peers = Array.from({ length: 10 }, (_, p) =>
      Array.from({ length: 1000 }, (_, i) => mkSample(T0 + i * 5000, { cpu_percent: (p + i % 50) % 100, net_rx_bytes: i * 1000 })));
    const t0 = performance.now();
    const g = buildPerHostMinis(peers.map((h, i) => ({ key: `p${i}`, label: `H${i}`, history: h })));
    const ms = performance.now() - t0;
    console.log(`PERF buildPerHostMinis 10x1000 -> ${g.hosts.length} hosts, cpu pts ${g.hosts[0].cpu.points.length} in ${ms.toFixed(1)}ms`);
    expect(g.hosts).toHaveLength(10);
    expect(ms).toBeLessThan(5000);
  });
});

import { describe, expect, it } from "vitest";
import { render, screen } from "@testing-library/react";
import { aggregateByStack, containerPanelRows, formatGiBAxis, formatGiB, stackNameFor, topSeriesByCpu, MAX_DEFAULT_VISIBLE_SERIES, ContainerPanels, type ContainerPanelSeries } from "./statsCharts";
import { HostTooltip } from "./CombinedHostsGraph";

// Session 384 (tester-383 arms A/B + operator amendments C1/C2):
// remote DinD containers report memory 0/0 (nested daemon
// cgroup accounting reads 0B/0B — probed live via nested
// `docker stats`), so fmtPct(0,0)=null dropped the MEM line
// entirely (0 lines, empty axis). The MEM row must fall back
// to GB bytes so the line always renders; with a real limit
// it carries percent AND bytes for the shared tooltip.
const T0 = "2026-12-21T19:26:24Z";
const T1 = "2026-12-21T19:26:29Z";

function series(limit: number, bytes: number): ContainerPanelSeries[] {
  return [{
    id: "web-app", label: "web-app", color: "#6366f1",
    samples: [
      { ts: T0, cpu_percent: 0, memory_bytes: bytes, memory_limit: limit, net_rx_bytes: 100, net_tx_bytes: 50, blkio_read_bytes: 0, blkio_write_bytes: 0 },
      { ts: T1, cpu_percent: 0, memory_bytes: bytes, memory_limit: limit, net_rx_bytes: 200, net_tx_bytes: 100, blkio_read_bytes: 0, blkio_write_bytes: 0 },
    ],
  }];
}

describe("session 384 B: remote MEM 0-lines fallback", () => {
  it("limit==0 (DinD remote) still yields a mem row value (GB fallback), not undefined", () => {
    const rows = containerPanelRows(series(0, 0));
    expect(rows.length).toBe(2);
    expect(rows[0]!["web-app__mem"]).toBeDefined();
    expect(rows[0]!["web-app__mem"]).toBe(0);
    expect(rows[0]!["web-app__memBytes"]).toBe(0);
  });

  it("limit>0 (self peer) mem row carries bytes + memPct", () => {
    const rows = containerPanelRows(series(8_000_000_000, 2_000_000_000));
    expect(rows[0]!["web-app__mem"]).toBe(2_000_000_000);
    expect(rows[0]!["web-app__memBytes"]).toBe(2_000_000_000);
  });
});

describe("session 384 C1/C2: shared tooltip + GiB MEM", () => {
  it("formatGiBAxis formats GiB like IO/NET adaptive units", () => {
    expect(formatGiBAxis(0)).toBe("0");
    expect(formatGiBAxis(2_000_000_000)).toBe("1.9");
    expect(formatGiBAxis(8_000_000_000)).toBe("7.5");
  });

  it("container MEM tooltip (shared HostTooltip) shows pct+GiB when limit exists", () => {
    const byKey = new Map([["web-app", { id: "web-app", label: "web-app", color: "#6366f1" }]]);
    render(<HostTooltip active payload={[{ dataKey: "web-app__mem", name: "web-app", value: 2_000_000_000, payload: { "web-app__memPct": 25, "web-app__memBytes": 2_000_000_000 } }]} label={T0} hostsByKey={byKey} />);
    const tip = screen.getByTestId("combined-graph-tooltip");
    expect(tip).toHaveTextContent(/web-app/);
    expect(tip.textContent).toMatch(/25%/);
    expect(tip.textContent).toMatch(/1\.9\s*GiB/);
  });

  it("container MEM tooltip with limit==0 shows GiB only (no NaN/null)", () => {
    const byKey = new Map([["web-app", { id: "web-app", label: "web-app", color: "#6366f1" }]]);
    render(<HostTooltip active payload={[{ dataKey: "web-app__mem", name: "web-app", value: 0, payload: { "web-app__memBytes": 0 } }]} label={T0} hostsByKey={byKey} />);
    const tip = screen.getByTestId("combined-graph-tooltip");
    expect(tip.textContent).toMatch(/0\.0\s*GiB/);
    expect(tip.textContent).not.toMatch(/NaN|null|undefined/);
  });

  it("limit>0 rows carry memPct for the tooltip", () => {
    const rows = containerPanelRows(series(8_000_000_000, 2_000_000_000));
    expect(rows[0]!["web-app__memPct"]).toBe(25);
    expect(rows[0]!["web-app__mem"]).toBe(2_000_000_000);
  });

  it("renders MEM GiB panel header (not MEM %)", () => {
    render(<ContainerPanels series={series(8_000_000_000, 2_000_000_000)} />);
    expect(screen.getByTestId("peer-containers-mem")).toHaveTextContent(/MEM GiB/);
  });
});

// Session 391 (operator amendments): Stacks aggregation,
// grouping lookup, default-visible cap, and the 300-series
// synthetic perf check (component-level: render timing is
// quoted via console.log, the cap behaviour is asserted).
const GIB = 1024 ** 3;
function smp(ts: string, cpu: number, mem: number, rx: number, tx: number, br: number, bw: number, limit = 4 * GIB) {
  return { ts, cpu_percent: cpu, memory_bytes: mem, memory_limit: limit, net_rx_bytes: rx, net_tx_bytes: tx, blkio_read_bytes: br, blkio_write_bytes: bw };
}
const TA = "2026-12-21T19:00:00Z";
const TB = "2026-12-21T19:00:10Z";
const TC = "2026-12-21T19:00:20Z";

function stacksFixture(): ContainerPanelSeries[] {
  return [
    { id: "web-1", label: "web-1", color: "#111", stack: "deploy", samples: [smp(TA, 10, 1 * GIB, 0, 0, 0, 0), smp(TB, 20, 2 * GIB, 1000, 0, 10000, 0)] },
    { id: "db-1", label: "db-1", color: "#222", stack: "deploy", samples: [smp(TA, 30, 1 * GIB, 0, 0, 0, 0), smp(TB, 40, 1 * GIB, 3000, 0, 30000, 0)] },
    { id: "lonely-1", label: "lonely-1", color: "#333", samples: [smp(TA, 5, 0.5 * GIB, 0, 0, 0, 0), smp(TB, 6, 0.5 * GIB, 500, 0, 5000, 0)] },
  ];
}

describe("session 391: aggregateByStack math", () => {
  it("CPU sums, MEM byte-sums format to best-fit GiB, unstacked is its own group", () => {
    const agg = aggregateByStack(stacksFixture());
    const deploy = agg.find((s) => s.label === "deploy")!;
    const lonely = agg.find((s) => s.label === "(no stack)")!;
    expect(deploy.samples.map((x) => x.cpu_percent)).toEqual([40, 60]);
    expect(deploy.samples.map((x) => x.memory_bytes)).toEqual([2 * GIB, 3 * GIB]);
    expect(formatGiB(deploy.samples[1]!.memory_bytes)).toBe("3.0 GiB");
    expect(lonely.samples.map((x) => x.cpu_percent)).toEqual([5, 6]);
    // gorup ids are stable stack:<name>
    expect(deploy.id).toBe("stack:deploy");
    expect(lonely.id).toBe("stack:(no stack)");
  });

  it("IO/NET are summed per-container rates per bucket (via rebased counters -> panel rows)", () => {
    const agg = aggregateByStack(stacksFixture());
    const rows = containerPanelRows(agg);
    const rowB = rows.find((r) => r.ts === TB)!;
    // web io: 10000B/10s = 1000 B/s; db io: 30000/10 = 3000 B/s -> 4000
    expect(rowB["stack:deploy__io"]).toBeCloseTo(4000, 6);
    // web net: 1000/10 = 100; db net: 3000/10 = 300 -> 400
    expect(rowB["stack:deploy__net"]).toBeCloseTo(400, 6);
    // first bucket has no rate (no delta yet) — honest gap
    const rowA = rows.find((r) => r.ts === TA)!;
    expect(rowA["stack:deploy__io"]).toBeUndefined();
    expect(rowA["stack:deploy__cpu"]).toBe(40);
  });

  it("bucket alignment: members on disjoint stamps union; sums only present members", () => {
    const input: ContainerPanelSeries[] = [
      { id: "a", label: "a", color: "#1", stack: "s", samples: [smp(TA, 10, GIB, 0, 0, 0, 0), smp(TC, 30, GIB, 2000, 0, 20000, 0)] },
      { id: "b", label: "b", color: "#2", stack: "s", samples: [smp(TB, 20, GIB, 0, 0, 0, 0)] },
    ];
    const agg = aggregateByStack(input);
    expect(agg).toHaveLength(1);
    expect(agg[0]!.samples.map((x) => x.ts)).toEqual([TA, TB, TC]);
    expect(agg[0]!.samples.map((x) => x.cpu_percent)).toEqual([10, 20, 30]);
  });

  it("empty input -> empty output; single-series stack passes values through", () => {
    expect(aggregateByStack([])).toEqual([]);
    const one = aggregateByStack([{ id: "x", label: "x", color: "#1", stack: "only", samples: [smp(TA, 7, GIB, 0, 0, 0, 0), smp(TB, 8, GIB, 100, 0, 1000, 0)] }]);
    expect(one[0]!.samples.map((x) => x.cpu_percent)).toEqual([7, 8]);
  });
});

describe("session 391: stackNameFor grouping lookup", () => {
  const stacks = [
    { name: "deploy", services: [{ name: "web", container: "web-1", image: "i", state: "running", running: true }], running_count: 1, container_count: 1 },
    { name: "data", services: [{ name: "db", container: "db-1", image: "i", state: "running", running: true }], running_count: 1, container_count: 1 },
  ];
  it("maps container -> stack; unknown/null -> undefined (no stack)", () => {
    expect(stackNameFor("web-1", stacks)).toBe("deploy");
    expect(stackNameFor("db-1", stacks)).toBe("data");
    expect(stackNameFor("ghost-1", stacks)).toBeUndefined();
    expect(stackNameFor("web-1", null)).toBeUndefined();
    expect(stackNameFor("web-1", [])).toBeUndefined();
  });
});

describe("session 391: default-visible cap (top-N by CPU + honest line data)", () => {
  function manySeries(n: number): ContainerPanelSeries[] {
    return Array.from({ length: n }, (_, i) => ({
      id: `c${i}`, label: `c${i}`, color: "#000",
      samples: [smp(TA, i, GIB, 0, 0, 0, 0), smp(TB, i, GIB, 100, 0, 1000, 0)],
    }));
  }
  it("300 series: visible set is exactly the top-25 by window-max CPU, order preserved", () => {
    const all = manySeries(300);
    const top = topSeriesByCpu(all, MAX_DEFAULT_VISIBLE_SERIES);
    expect(top).toHaveLength(25);
    // c299..c275 have the highest max cpu (i) — all retained, in input order
    expect(top.map((s) => s.id)).toEqual(Array.from({ length: 25 }, (_, k) => `c${275 + k}`));
    // under the cap: identity (all visible)
    expect(topSeriesByCpu(manySeries(20), MAX_DEFAULT_VISIBLE_SERIES)).toHaveLength(20);
  });

  it("PERF391 synthetic 300-series: rows build is fast after the linear rewrite (quoted, budget asserted loosely)", () => {
    const big: ContainerPanelSeries[] = Array.from({ length: 300 }, (_, s) => ({
      id: `c${s}`, label: `c${s}`, color: "#000",
      samples: Array.from({ length: 160 }, (_, i) => smp(new Date(Date.parse(TA) + i * 10_000).toISOString(), (s + i) % 100, GIB, i * 100, 0, i * 1000, 0)),
    }));
    const t0 = performance.now();
    const rows = containerPanelRows(big);
    const ms = performance.now() - t0;
    console.log(`PERF391 containerPanelRows 300x160 (fixed) -> ${rows.length} rows in ${ms.toFixed(1)}ms (was 14046ms pre-fix)`);
    expect(rows.length).toBe(160);
    // Pre-fix this shape took 14.0s; the linear rewrite must be
    // orders of magnitude faster. Generous bound (CI noise).
    expect(ms).toBeLessThan(2000);
    // Aggregation at the same shape is also linear-fast.
    const withStacks = big.map((s, i) => ({ ...s, stack: `st${Math.floor(i / 10)}` }));
    const t1 = performance.now();
    const agg = aggregateByStack(withStacks);
    const aggMs = performance.now() - t1;
    console.log(`PERF391 aggregateByStack 300x160 (30 stacks) -> ${agg.length} stacks in ${aggMs.toFixed(1)}ms`);
    expect(agg).toHaveLength(30);
    expect(aggMs).toBeLessThan(2000);
  });

  it("PERF391 synthetic re-render cost: ContainerPanels 300 series capped to 25 draws fast (jsdom render quoted)", () => {
    const big: ContainerPanelSeries[] = Array.from({ length: 300 }, (_, s) => ({
      id: `c${s}`, label: `c${s}`, color: "#000",
      samples: Array.from({ length: 160 }, (_, i) => smp(new Date(Date.parse(TA) + i * 10_000).toISOString(), (s + i) % 100, GIB, i * 100, 0, i * 1000, 0)),
    }));
    const top = topSeriesByCpu(big, MAX_DEFAULT_VISIBLE_SERIES);
    const t0 = performance.now();
    render(<ContainerPanels series={top} />);
    const ms = performance.now() - t0;
    console.log(`PERF391 ContainerPanels render 25 drawn series x160pts -> ${ms.toFixed(1)}ms`);
    expect(screen.getByTestId("peer-containers-cpu")).toBeInTheDocument();
  });
});


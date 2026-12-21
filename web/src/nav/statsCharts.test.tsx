import { describe, expect, it } from "vitest";
import { render, screen } from "@testing-library/react";
import { containerPanelRows, formatGiBAxis, ContainerPanels, type ContainerPanelSeries } from "./statsCharts";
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

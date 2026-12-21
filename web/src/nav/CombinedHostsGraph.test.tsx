import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import type { PeerStatsSample } from "../api/types";
import { buildPerHostGraph, CombinedHostsGraph, COMBINED_MAX_POINTS, HOST_COLORS, type PerHostSeries } from "./CombinedHostsGraph";

// Session 355 round-6 (separate file, justified): direct component
// render with a 10-host fixture — PeerList.test.tsx cannot reach a
// 10-host DOM count without a 10-peer mesh mock, and the existing
// buildPerHostGraph pure-helper tests there already cover decimation,
// per-host values, gaps and PERF unchanged. This file asserts only
// the round-6 rendering delta: stroke-only (no area fill), self
// drawn first, 10 series/panel, legend order.

// jsdom has no layout: ResponsiveContainer reports 0x0 and Recharts
// renders nothing ("width(0) and height(0) ... should be greater
// than 0" in the PeerList suite). Mock ONLY the sizing wrapper to a
// fixed size; LineChart/Line/CartesianGrid render for real below.
vi.mock("recharts", async (importOriginal) => {
  const actual = await importOriginal<typeof import("recharts")>();
  const { cloneElement, isValidElement } = await import("react");
  const ResponsiveContainer = ({ children }: { children: React.ReactNode }) => (
    <div style={{ width: 400, height: 112 }}>
      {isValidElement(children) ? cloneElement(children as React.ReactElement, { width: 400, height: 112 } as Record<string, unknown>) : children}
    </div>
  );
  return { ...actual, ResponsiveContainer };
});

function mkSample(ts: number, over: Partial<PeerStatsSample> = {}): PeerStatsSample {
  return { ts: new Date(ts).toISOString(), cpu_percent: 10, mem_used_bytes: 2_000_000_000, mem_total_bytes: 8_000_000_000, disk_used_bytes: 50_000_000_000, disk_total_bytes: 100_000_000_000, net_rx_bytes: 1_000_000, net_tx_bytes: 500_000, disk_read_bytes: 1_000_000, disk_write_bytes: 500_000, containers: 4, load1: 0.5, uptime_sec: 3600, docker_ok: true, ...over };
}

const T0 = 1_700_000_000_000;
// 10 hosts, self first (as PeerList passes rows: self, then peers as
// listed). Host p5 carries a visible CPU spike at the last sample so
// distinct-line visibility is data-backed, not just DOM-shaped.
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

const PANELS = ["combined-graph-cpu", "combined-graph-mem", "combined-graph-io", "combined-graph-net"] as const;

function panel(id: string) {
  return document.querySelector(`[data-testid="${id}"]`)!;
}

function curvePaths(scope: Element): SVGPathElement[] {
  // Recharts Line curves are the only stroked paths carrying a
  // dataKey-named class; grid paths have no stroke colour. Collect
  // paths whose stroke is a host palette colour, in DOM order.
  return [...scope.querySelectorAll<SVGPathElement>("path")].filter((p) =>
    HOST_COLORS.includes(p.getAttribute("stroke") ?? ""),
  );
}

describe("CombinedHostsGraph rendering (session 355 round-6 stroke-only visibility)", () => {
  it("renders one stroke-only series per host per panel (10 fixture), no area fill", () => {
    render(<CombinedHostsGraph peers={fixture10()} />);
    for (const id of PANELS) {
      const paths = curvePaths(panel(id));
      expect(paths, id).toHaveLength(10);
      for (const path of paths) {
        // Area fills render as a filled path (fill != none / fillOpacity>0).
        // A Line path is stroke-only: fill none.
        const fill = path.getAttribute("fill") ?? "";
        expect(fill === "none" || fill === "", `${id} fill=${fill}`).toBe(true);
        expect(path.getAttribute("fill-opacity")).not.toBe("0.12");
        expect(path.getAttribute("stroke-width")).toBeTruthy();
      }
      // No Area layer at all in the panel.
      expect(panel(id).querySelectorAll('[class*="recharts-area"]')).toHaveLength(0);
    }
  });

  it("self series is drawn FIRST (bottom layer) in every panel even when input lists self last; remaining hosts follow listed order", () => {
    // Scrambled input: self LAST. PeerList passes self first today,
    // but the graph must not depend on caller order — rendering
    // reorders self to the bottom layer (round-6 spec point 2).
    // Colours stay pinned to buildPerHostGraph order (input order),
    // so self keeps its input-order colour and draws first with it;
    // remaining hosts paint over it in listed order.
    const peers = fixture10();
    const scrambled = [...peers.slice(1), peers[0]!];
    render(<CombinedHostsGraph peers={scrambled} />);
    const selfColor = HOST_COLORS[9]; // self is 10th input -> palette[9]
    for (const id of PANELS) {
      const strokes = curvePaths(panel(id)).map((p) => p.getAttribute("stroke"));
      expect(strokes, id).toHaveLength(10);
      expect(strokes[0], id).toBe(selfColor);
      expect(strokes.slice(1), id).toEqual(HOST_COLORS.slice(0, 9));
    }
  });

  it("legend lists exactly the hosts with history, in order, self marked this-peer; header is honest one-line-per-host", () => {
    render(<CombinedHostsGraph peers={fixture10()} />);
    const graph = screen.getByTestId("combined-hosts-graph");
    expect(graph).toHaveTextContent(/one line per host/);
    expect(graph).not.toHaveTextContent(/mean|summed|averaged/i);
    const entries = screen.getAllByTestId("combined-legend-host");
    expect(entries).toHaveLength(10);
    expect(entries[0]).toHaveTextContent("Host0");
    expect(entries[0]).toHaveTextContent(/this peer/);
    for (let p = 1; p < 10; p++) {
      expect(entries[p]).toHaveTextContent(`Host${p}`);
      expect(entries[p]).not.toHaveTextContent(/this peer/);
    }
  });

  it("same host keeps same colour across all 4 panels", () => {
    render(<CombinedHostsGraph peers={fixture10()} />);
    const byPanel = PANELS.map((id) => curvePaths(panel(id)).map((p) => p.getAttribute("stroke")));
    for (const strokes of byPanel) expect(strokes).toEqual(byPanel[0]);
  });

  it("per-host values + decimation unchanged (prep untouched): distinct cpu, spike preserved, <=160", () => {
    const g = buildPerHostGraph(fixture10());
    expect(g.hosts).toHaveLength(10);
    expect(g.rows.length).toBeLessThanOrEqual(COMBINED_MAX_POINTS);
    const first = g.rows[0]!;
    expect(first[`${g.hosts[0]!.id}__cpu`]).toBe(10);
    expect(first[`${g.hosts[5]!.id}__cpu`]).toBe(15);
    const last = g.rows[g.rows.length - 1]!;
    expect(last[`${g.hosts[5]!.id}__cpu`]).toBe(95);
    expect(last[`${g.hosts[0]!.id}__cpu`]).toBe(10);
  });
});

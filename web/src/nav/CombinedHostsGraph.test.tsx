import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import type { PeerStatsSample } from "../api/types";
import { buildPerHostGraph, CombinedHostsGraph, COMBINED_MAX_POINTS, COMBINED_PANEL_HEIGHT_PX, filterRowsByWindow, formatRate, HostTooltip, HOST_COLORS, LOAD_WINDOW_MINUTES, type PerHostSeries } from "./CombinedHostsGraph";

// Session 359 operator round-8 correction (supersedes 357 small
// multiples — tester-356 G3: only ai+snake-a colours pixel-visible
// at idle in the 355 overlay, short-window hosts were a tick at the
// right edge and hover showed only ai): ONE combined graph block,
// 4 metric panels, one visible line per host, shared RIGHT legend,
// in-window carry-forward alignment (latest sample carried forward
// only inside the host's own [first,last] window — never before
// first/after last), legend hover-isolate + click-toggle rescue.
// 357 block/mini assertions superseded: panels=4, 10 lines each.

// jsdom has no layout: mock ONLY Recharts ResponsiveContainer sizing
// (same harness as 355); LineChart/Line/Tooltip render for real.
// Session 375 retry13: also wrap (not replace) LineChart to CAPTURE its
// rendered props (syncId/syncMethod) — jsdom renders no sync DOM attr,
// so prop capture on the real component forwarded unchanged is the
// honest unit surface; tester CDP hover is the live gate.
const capturedCharts = vi.hoisted(() => ({ sync: [] as Array<{ syncId?: unknown; syncMethod?: unknown }> }));
vi.mock("recharts", async (importOriginal) => {
  const actual = await importOriginal<typeof import("recharts")>();
  const { cloneElement, createElement, isValidElement } = await import("react");
  const ResponsiveContainer = ({ children }: { children: React.ReactNode }) => (
    <div style={{ width: 400, height: 112 }}>
      {isValidElement(children) ? cloneElement(children as React.ReactElement, { width: 400, height: 112 } as Record<string, unknown>) : children}
    </div>
  );
  const ActualLineChart = actual.LineChart;
  const LineChart = (props: Record<string, unknown>) => {
    capturedCharts.sync.push({ syncId: props.syncId, syncMethod: props.syncMethod });
    return createElement(ActualLineChart as never, props as never);
  };
  return { ...actual, ResponsiveContainer, LineChart };
});

function mkSample(ts: number, over: Partial<PeerStatsSample> = {}): PeerStatsSample {
  return { ts: new Date(ts).toISOString(), cpu_percent: 10, mem_used_bytes: 2_000_000_000, mem_total_bytes: 8_000_000_000, disk_used_bytes: 50_000_000_000, disk_total_bytes: 100_000_000_000, net_rx_bytes: 1_000_000, net_tx_bytes: 500_000, disk_read_bytes: 1_000_000, disk_write_bytes: 500_000, containers: 4, load1: 0.5, uptime_sec: 3600, docker_ok: true, ...over };
}

const T0 = 1_700_000_000_000;
// 10 hosts, self first. Host5 CPU spike 95 at last sample.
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
  return [...scope.querySelectorAll<SVGPathElement>("path")].filter((p) =>
    HOST_COLORS.includes(p.getAttribute("stroke") ?? ""),
  );
}

describe("CombinedHostsGraph combined overlay visible (session 359 round-8)", () => {
  it("renders 4 panels with 10 stroke-only lines each (fill none, strokeWidth 2), no area, no small-multiple blocks", () => {
    render(<CombinedHostsGraph peers={fixture10()} />);
    expect(screen.queryAllByTestId("combined-host-block")).toHaveLength(0);
    expect(screen.queryByTestId("host-mini-cpu")).toBeNull();
    for (const id of PANELS) {
      const p = panel(id);
      expect(p, id).toBeTruthy();
      expect(p).toHaveTextContent(/CPU %|MEM %|IO B\/s|NET B\/s/);
      const paths = curvePaths(p);
      expect(paths, id).toHaveLength(10);
      for (const path of paths) {
        const fill = path.getAttribute("fill") ?? "";
        expect(fill === "none" || fill === "", `${id} fill=${fill}`).toBe(true);
        expect(path.getAttribute("stroke-width")).toBe("2");
        expect(path.getAttribute("stroke-opacity")).not.toBe("0.15");
      }
      expect(p.querySelectorAll('[class*="recharts-area"]')).toHaveLength(0);
    }
    const graph = screen.getByTestId("combined-hosts-graph");
    expect(graph).toHaveTextContent(/one line per host/);
    expect(graph).toHaveTextContent(/carry/);
    expect(graph).not.toHaveTextContent(/mean|summed|averaged/i);
  });

  it("this-peer drawn FIRST (bottom), others in listed order on top; same colour across panels", () => {
    const peers = fixture10();
    const scrambled = [...peers.slice(1), peers[0]!];
    render(<CombinedHostsGraph peers={scrambled} />);
    const selfColor = HOST_COLORS[9];
    for (const id of PANELS) {
      const strokes = curvePaths(panel(id)).map((p) => p.getAttribute("stroke"));
      expect(strokes, id).toHaveLength(10);
      expect(strokes[0], id).toBe(selfColor);
      expect(strokes.slice(1), id).toEqual(HOST_COLORS.slice(0, 9));
    }
    const byPanel = PANELS.map((id) => curvePaths(panel(id)).map((p) => p.getAttribute("stroke")));
    for (const strokes of byPanel) expect(strokes).toEqual(byPanel[0]);
  });

  it("shared RIGHT legend: name-first entries for hosts with history, self marked this-peer, chips", () => {
    render(<CombinedHostsGraph peers={fixture10()} />);
    const graph = screen.getByTestId("combined-hosts-graph");
    const legend = screen.getByTestId("combined-graph-legend");
    expect(graph.contains(legend)).toBe(true);
    // right of the panels container in DOM order
    expect(legend.compareDocumentPosition(panel(PANELS[0])) & Node.DOCUMENT_POSITION_PRECEDING).toBeTruthy();
    const entries = screen.getAllByTestId("combined-legend-host");
    expect(entries).toHaveLength(10);
    expect(entries[0]).toHaveTextContent("Host0");
    expect(entries[0]).toHaveTextContent(/this peer/);
    for (let p = 1; p < 10; p++) {
      expect(entries[p]).toHaveTextContent(`Host${p}`);
      expect(entries[p]).not.toHaveTextContent(/this peer/);
    }
    for (const e of entries) {
      expect(e.querySelector<HTMLElement>("[data-testid='combined-legend-chip']")!.style.background).toBeTruthy();
    }
    // keyboard accessible button semantics
    expect(entries[0].tagName).toBe("BUTTON");
  });

  it("legend hover isolates (others dimmed 0.15), leave restores; click toggles host off/on (excluded from graph)", () => {
    render(<CombinedHostsGraph peers={fixture10()} />);
    const entries = screen.getAllByTestId("combined-legend-host");
    const host2 = entries[2]!;
    // hover Host2 -> its 4 lines full opacity, the other 9 dimmed in every panel
    fireEvent.mouseEnter(host2);
    for (const id of PANELS) {
      const paths = curvePaths(panel(id));
      expect(paths, id).toHaveLength(10);
      const opacities = paths.map((p) => p.getAttribute("stroke-opacity") ?? "");
      // self-first draw order; Host2 is 3rd in draw order (self, H1, H2,...)
      expect(opacities[2], id).not.toBe("0.15");
      expect(opacities.filter((o) => o === "0.15")).toHaveLength(9);
    }
    fireEvent.mouseLeave(host2);
    for (const id of PANELS) {
      expect(curvePaths(panel(id)).filter((p) => p.getAttribute("stroke-opacity") === "0.15")).toHaveLength(0);
    }
    // click toggles Host2 off: 9 lines/panel, entry marked pressed/hidden
    fireEvent.click(host2);
    expect(host2).toHaveAttribute("aria-pressed", "false");
    for (const id of PANELS) {
      expect(curvePaths(panel(id)), id).toHaveLength(9);
    }
    // click again restores all 10
    fireEvent.click(host2);
    expect(host2).toHaveAttribute("aria-pressed", "true");
    for (const id of PANELS) {
      expect(curvePaths(panel(id)), id).toHaveLength(10);
    }
  });

  it("empty state when no host has history (no legend/panels crash)", () => {
    render(<CombinedHostsGraph peers={[{ key: "x", label: "X", history: [] }]} />);
    expect(screen.getByTestId("combined-graph-empty")).toBeInTheDocument();
    expect(screen.queryByTestId("combined-graph-legend")).toBeNull();
  });
});

describe("buildPerHostGraph window alignment (session 361 round-9, tester-360 V2 FAIL)", () => {
  it("window-bound: self 22d series is bounded to peers common recent window; mid-window bucket lists >=8 hosts", () => {
    const T_END = T0 + 22 * 24 * 3600_000;
    // self: time-sorted samples spanning the full 22d (cpu 11; marker 99
    // 40min before end = BEFORE the 30min peers window, 55/56/57 inside it).
    // Coarse samples end before the window so the tail markers are the
    // in-window self samples (matches the live sorted API series shape).
    const coarseEnd = T_END - 31 * 60_000;
    const selfHist = [
      ...Array.from({ length: 100 }, (_, i) => mkSample(T0 + i * (coarseEnd - T0) / 99, { cpu_percent: 11 })),
      mkSample(T_END - 40 * 60_000, { cpu_percent: 99 }),
      mkSample(T_END - 20 * 60_000, { cpu_percent: 55 }),
      mkSample(T_END - 10 * 60_000, { cpu_percent: 56 }),
      mkSample(T_END, { cpu_percent: 57 }),
    ];
    // 8 non-self hosts, last-30min only (9 samples each, 3.75min apart)
    const peersHist: PerHostSeries[] = Array.from({ length: 8 }, (_, p) => ({
      key: `peer${p}`, label: `Peer${p}`, isSelf: false,
      history: Array.from({ length: 9 }, (_, i) => mkSample(T_END - 30 * 60_000 + i * 225_000, { cpu_percent: 20 + p })),
    }));
    const g = buildPerHostGraph([
      { key: "self", label: "SelfHost", isSelf: true, history: selfHist },
      ...peersHist,
    ]);
    const winStart = T_END - 30 * 60_000;
    // prepared chart data starts at peers window start (no 22d axis)
    expect(Date.parse(g.rows[0]!.ts)).toBeGreaterThanOrEqual(winStart);
    expect(Date.parse(g.rows[0]!.ts)).toBeLessThan(winStart + 60_000);
    expect(g.rows.length).toBeLessThanOrEqual(COMBINED_MAX_POINTS);
    // Session 363 REWRITE (intersection + carry-in anchor): the 99 marker
    // (T_END-40m, latest pre-window self sample) is now the carry-in anchor
    // -- its real value fills only the first bucket(s) until the in-window
    // 55 sample arrives; it is NOT extended beyond that. Axis WINDOW is the
    // intersection [T_END-30m, T_END] (asserted in the 363 describe below).
    const selfId = g.hosts.find((h) => h.isSelf)!.id;
    expect(g.rows.some((r) => r[`${selfId}__cpu`] === 99)).toBe(true);
    expect(g.rows[0]![`${selfId}__cpu`]).toBe(99);
    expect(g.rows.some((r) => r[`${selfId}__cpu`] === 55)).toBe(true);
    expect(g.rows[g.rows.length - 1]![`${selfId}__cpu`]).toBe(57);
    // mid-window bucket carrying self's in-window 55 sample (20min before
    // end): >=8 hosts present (self + peers carried in-window). Buckets
    // before that sample honestly lack self (its first in-window point).
    const mid = g.rows.find((r) => r[`${selfId}__cpu`] === 55);
    expect(mid, "mid-window bucket exists").toBeTruthy();
    const midT = Date.parse(mid!.ts);
    expect(midT).toBeGreaterThanOrEqual(T_END - 21 * 60_000);
    expect(midT).toBeLessThanOrEqual(T_END - 19 * 60_000);
    const present = g.hosts.filter((h) => mid![`${h.id}__cpu`] !== undefined);
    expect(present.length).toBeGreaterThanOrEqual(8);
    expect(present.map((h) => h.label)).toEqual(expect.arrayContaining(["SelfHost", "Peer0", "Peer7"]));
    // never extend any host beyond its own first/last: Peer0 ends at T_END, starts at winStart
    const p0 = g.hosts.find((h) => h.key === "peer0")!.id;
    expect(Date.parse(g.rows.find((r) => r[`${p0}__cpu`] !== undefined)!.ts)).toBeGreaterThanOrEqual(winStart);
  });

  it("window-bound: self entirely before peers window is omitted (never extended), peers still render", () => {
    const T_END = T0 + 10 * 24 * 3600_000;
    const selfOld = Array.from({ length: 20 }, (_, i) => mkSample(T0 + i * 60_000, { cpu_percent: 33 }));
    const peersHist: PerHostSeries[] = Array.from({ length: 3 }, (_, p) => ({
      key: `peer${p}`, label: `Peer${p}`, isSelf: false,
      history: Array.from({ length: 5 }, (_, i) => mkSample(T_END - 5 * 60_000 + i * 60_000, { cpu_percent: 40 + p })),
    }));
    const g = buildPerHostGraph([{ key: "self", label: "OldSelf", isSelf: true, history: selfOld }, ...peersHist]);
    expect(g.hosts.map((h) => h.label)).toEqual(["Peer0", "Peer1", "Peer2"]);
    expect(g.rows.length).toBeGreaterThanOrEqual(2);
    expect(Date.parse(g.rows[0]!.ts)).toBeGreaterThanOrEqual(T_END - 5 * 60_000);
  });

  it("window-bound fallback: no non-self history uses self window as today", () => {
    const long = Array.from({ length: 20 }, (_, i) => mkSample(T0 + i * 10_000, { cpu_percent: 10 + i }));
    const g = buildPerHostGraph([{ key: "self", label: "OnlySelf", isSelf: true, history: long }]);
    expect(g.hosts).toHaveLength(1);
    expect(Date.parse(g.rows[0]!.ts)).toBe(T0);
    expect(g.rows[g.rows.length - 1]![`${g.hosts[0]!.id}__cpu`]).toBe(29);
  });

  it("header states actual computed window span (not old carry-only wording, no hardcoded 22d axis)", () => {
    const T_END = T0 + 22 * 24 * 3600_000;
    const selfHist = Array.from({ length: 101 }, (_, i) => mkSample(T0 + i * (T_END - T0) / 100, { cpu_percent: 11 }));
    const peersHist: PerHostSeries[] = Array.from({ length: 2 }, (_, p) => ({
      key: `peer${p}`, label: `Peer${p}`, isSelf: false,
      history: Array.from({ length: 9 }, (_, i) => mkSample(T_END - 30 * 60_000 + i * 225_000, { cpu_percent: 20 + p })),
    }));
    render(<CombinedHostsGraph peers={[{ key: "self", label: "SelfHost", isSelf: true, history: selfHist }, ...peersHist]} />);
    const graph = screen.getByTestId("combined-hosts-graph");
    // span computed from data: ~30min window -> header must mention the window/span in minutes/hours, not a bare carry claim alone
    expect(graph).toHaveTextContent(/last (30|0\.5|0\.6|~0)/);
    expect(graph).toHaveTextContent(/one line per host/);
    expect(graph).toHaveTextContent(/carry/);
  });
});

describe("buildPerHostGraph alignment carry rule (session 359 round-8)", () => {
  it("carry: interior bucket inside a host window carries its latest sample; before-first/after-last stays absent", () => {
    const long = Array.from({ length: 20 }, (_, i) => mkSample(T0 + i * 10_000, { cpu_percent: 10 }));
    // Short host lives only in [T0+100s, T0+110s]: cpu 66 then 67.
    const short = [mkSample(T0 + 100_000, { cpu_percent: 66 }), mkSample(T0 + 110_000, { cpu_percent: 67 })];
    // Gap host: samples at edges only, middle bucket must carry first value.
    const gapped = [mkSample(T0, { cpu_percent: 30 }), mkSample(T0 + 190_000, { cpu_percent: 31 })];
    const g = buildPerHostGraph([
      { key: "self", label: "Long", isSelf: true, history: long },
      { key: "short", label: "Short", history: short },
      { key: "gapped", label: "Gapped", history: gapped },
    ]);
    const sId = g.hosts.find((h) => h.key === "short")!.id;
    const gId = g.hosts.find((h) => h.key === "gapped")!.id;
    const first = g.rows[0]!;
    // Session 363 round-10 REWRITE (intersection window): chart now starts
    // at maxFirst = Short's T0+100s, so there is no pre-Short bucket; the
    // first bucket IS Short's first sample (66). Gapped carries its real
    // T0 sample (30) into the window (carry-in anchor, its window covers
    // winStart). Before-first absence is now proven by after-last (below).
    expect(Date.parse(first.ts)).toBe(T0 + 100_000);
    expect(first[`${sId}__cpu`]).toBe(66);
    expect(first[`${gId}__cpu`]).toBe(30);
    // interior bucket (inside both short window and gapped window): carried latest
    const interior = g.rows.find((r) => {
      const t = Date.parse(r.ts);
      return t > T0 + 102_000 && t < T0 + 108_000;
    });
    expect(interior, "interior bucket exists").toBeTruthy();
    expect(interior![`${sId}__cpu`]).toBe(66);
    expect(interior![`${gId}__cpu`]).toBe(30);
    // a bucket between short's samples carries 66 (continuous across window),
    // and the last bucket (after short's last, inside gapped window) drops short
    const last = g.rows[g.rows.length - 1]!;
    expect(last[`${sId}__cpu`]).toBeUndefined();
    expect(last[`${gId}__cpu`]).toBe(31);
  });

  it("tooltip data at a bucket includes ALL in-window hosts (prepared rows carry every host field, name-first via hosts meta)", () => {
    // Helper-level tooltip proof: at any union bucket inside a host's
    // window its prepared field is defined, so the panel tooltip
    // (which renders every Line's value at that x) lists that host.
    const long = Array.from({ length: 20 }, (_, i) => mkSample(T0 + i * 10_000, { cpu_percent: 10 + i }));
    const short = [mkSample(T0 + 100_000, { cpu_percent: 66 }), mkSample(T0 + 110_000, { cpu_percent: 67 })];
    const g = buildPerHostGraph([
      { key: "self", label: "LongHost", isSelf: true, history: long },
      { key: "short", label: "ShortHost", history: short },
    ]);
    const bucket = g.rows.find((r) => {
      const t = Date.parse(r.ts);
      return t >= T0 + 100_000 && t <= T0 + 110_000;
    })!;
    expect(bucket).toBeTruthy();
    const present = g.hosts.filter((h) => bucket[`${h.id}__cpu`] !== undefined).map((h) => h.label);
    expect(present).toEqual(expect.arrayContaining(["LongHost", "ShortHost"]));
    expect(present).toHaveLength(2);
    // Session 361 round-9 rewrite (justified, operator window fix): the
    // chart window now STARTS at the earliest non-self first-sample
    // (ShortHost's T0+100s), so there is no pre-window early bucket and
    // self samples before it are excluded by design. The first bucket
    // carries LongHost's latest in-window value (sample at T0+100s,
    // cpu 20) alongside ShortHost -- honest absence still holds for
    // non-self hosts before their own first sample (see carry test).
    const early = g.rows[0]!;
    expect(Date.parse(early.ts)).toBeGreaterThanOrEqual(T0 + 100_000);
    const longId = g.hosts.find((h) => h.label === "LongHost")!.id;
    expect(early[`${longId}__cpu`]).toBe(20);
  });

  it("decimation <=160 retained: rows and per-host defined cpu points <=160, first+last values preserved", () => {
    const mk = (cpu: number) => Array.from({ length: 1000 }, (_, i) => mkSample(T0 + i * 5000, { cpu_percent: cpu, net_rx_bytes: i * 1000, disk_read_bytes: i * 2000 }));
    const g = buildPerHostGraph([
      { key: "self", label: "S", isSelf: true, history: mk(10) },
      { key: "b", label: "B", history: mk(70) },
    ]);
    expect(g.rows.length).toBeLessThanOrEqual(COMBINED_MAX_POINTS);
    for (const h of g.hosts) {
      const n = g.rows.filter((r) => r[`${h.id}__cpu`] !== undefined).length;
      expect(n).toBeLessThanOrEqual(COMBINED_MAX_POINTS);
      expect(n).toBeGreaterThan(0);
    }
    expect(g.rows[0]![`${g.hosts[0]!.id}__cpu`]).toBe(10);
    expect(g.rows[g.rows.length - 1]![`${g.hosts[0]!.id}__cpu`]).toBe(10);
  });

  it("per-host values distinct (no mean/sum), rates on own series, empty degrades, colours by listed order", () => {
    const a = [mkSample(T0, { cpu_percent: 20, mem_used_bytes: 2_000_000_000, net_rx_bytes: 1000, net_tx_bytes: 1000, disk_read_bytes: 1000, disk_write_bytes: 1000 }),
               mkSample(T0 + 10_000, { cpu_percent: 40, mem_used_bytes: 4_000_000_000, net_rx_bytes: 11000, net_tx_bytes: 6000, disk_read_bytes: 21000, disk_write_bytes: 11000 })];
    const b = [mkSample(T0, { cpu_percent: 80, mem_used_bytes: 6_000_000_000, net_rx_bytes: 2000, net_tx_bytes: 2000, disk_read_bytes: 2000, disk_write_bytes: 2000 }),
               mkSample(T0 + 10_000, { cpu_percent: 60, mem_used_bytes: 2_000_000_000, net_rx_bytes: 12000, net_tx_bytes: 7000, disk_read_bytes: 22000, disk_write_bytes: 12000 })];
    const g = buildPerHostGraph([
      { key: "self", label: "SelfHost", isSelf: true, history: a },
      { key: "b", label: "HostB", history: b },
      { key: "empty", label: "EmptyHost", history: [] },
    ]);
    expect(g.hosts.map((h) => h.key)).toEqual(["self", "b"]);
    expect(g.hosts[0]!.color).toBe(HOST_COLORS[0]);
    expect(g.hosts[1]!.color).toBe(HOST_COLORS[1]);
    const first = g.rows[0]!;
    expect(first[`${g.hosts[0]!.id}__cpu`]).toBe(20);
    expect(first[`${g.hosts[1]!.id}__cpu`]).toBe(80);
    const last = g.rows[g.rows.length - 1]!;
    expect(last[`${g.hosts[0]!.id}__net`]).toBe(1500);
    expect(last[`${g.hosts[1]!.id}__io`]).toBe(3000);
    expect(buildPerHostGraph([{ key: "x", history: [] }])).toEqual({ hosts: [], rows: [], bucketCount: 0 });
    expect(buildPerHostGraph([])).toEqual({ hosts: [], rows: [], bucketCount: 0 });
  });

  it("PERF: buildPerHostGraph 10 peers x 1000 points (measured, quoted not asserted flaky)", () => {
    const peers = Array.from({ length: 10 }, (_, p) =>
      Array.from({ length: 1000 }, (_, i) => mkSample(T0 + i * 5000, { cpu_percent: (p + i % 50) % 100, net_rx_bytes: i * 1000 })));
    const t0 = performance.now();
    const g = buildPerHostGraph(peers.map((h, i) => ({ key: `p${i}`, label: `H${i}`, history: h })));
    const ms = performance.now() - t0;
    console.log(`PERF buildPerHostGraph 10x1000 -> ${g.rows.length} buckets, ${g.hosts.length} hosts in ${ms.toFixed(1)}ms`);
    expect(g.rows.length).toBeLessThanOrEqual(160);
    expect(g.hosts).toHaveLength(10);
    expect(ms).toBeLessThan(5000);
  });
});

describe("buildPerHostGraph intersection window (session 363 round-10, tester-362 W1/W2/W3)", () => {
  it("intersection: window==[maxFirst,maxLast] with self-long + peers-short; mid-window bucket contains ALL hosts incl self", () => {
    const T_END = T0 + 22 * 24 * 3600_000;
    const selfHist = [
      ...Array.from({ length: 100 }, (_, i) => mkSample(T0 + i * (T_END - T0) / 100, { cpu_percent: 11 })),
      mkSample(T_END - 20 * 60_000, { cpu_percent: 55 }),
      // dense fresh self samples in the intersection span (live bounded poll)
      ...Array.from({ length: 6 }, (_, i) => mkSample(T_END - 5 * 60_000 + i * 60_000, { cpu_percent: 51 + i })),
    ];
    // 8 peers: 5 long (last 30m), 3 short snake-like (last 5m, first at T_END-5m)
    const longPeers: PerHostSeries[] = Array.from({ length: 5 }, (_, p) => ({
      key: `long${p}`, label: `Long${p}`, isSelf: false,
      history: Array.from({ length: 9 }, (_, i) => mkSample(T_END - 30 * 60_000 + i * 225_000, { cpu_percent: 20 + p })),
    }));
    const shortPeers: PerHostSeries[] = Array.from({ length: 3 }, (_, p) => ({
      key: `short${p}`, label: `Short${p}`, isSelf: false,
      history: Array.from({ length: 12 }, (_, i) => mkSample(T_END - 5 * 60_000 + i * 25_000, { cpu_percent: 60 + p })),
    }));
    const g = buildPerHostGraph([{ key: "self", label: "SelfHost", isSelf: true, history: selfHist }, ...longPeers, ...shortPeers]);
    // intersection: maxFirst = T_END-5m (short), maxLast = T_END
    expect(Date.parse(g.windowStart!)).toBe(T_END - 5 * 60_000);
    expect(Date.parse(g.windowEnd!)).toBe(T_END);
    expect(g.windowSpanMs).toBe(5 * 60_000);
    expect(g.hosts).toHaveLength(9);
    // mid-window bucket (~T_END-2.5m) contains ALL 9 hosts
    const mid = g.rows.find((r) => { const t = Date.parse(r.ts); return t >= T_END - 150_000 && t <= T_END - 100_000; })!;
    expect(mid, "mid bucket exists").toBeTruthy();
    const present = g.hosts.filter((h) => mid[`${h.id}__cpu`] !== undefined).map((h) => h.label);
    expect(present).toContain("SelfHost");
    expect(present).toHaveLength(9);
    // first bucket: also all hosts (intersection start, carry within own window)
    const firstPresent = g.hosts.filter((h) => g.rows[0]![`${h.id}__cpu`] !== undefined);
    expect(firstPresent).toHaveLength(9);
  });

  it("intersection disjoint fallback: most-recent host window, never crash", () => {
    const old = Array.from({ length: 5 }, (_, i) => mkSample(T0 + i * 60_000, { cpu_percent: 33 }));
    const recent = Array.from({ length: 5 }, (_, i) => mkSample(T0 + 10 * 24 * 3600_000 + i * 60_000, { cpu_percent: 44 }));
    const g = buildPerHostGraph([
      { key: "old", label: "Old", history: old },
      { key: "recent", label: "Recent", history: recent },
    ]);
    expect(g.hosts.map((h) => h.label)).toEqual(["Recent"]);
    expect(Date.parse(g.windowStart!)).toBe(T0 + 10 * 24 * 3600_000);
  });
});

describe("CombinedHostsGraph round-9 polish (session 365 retry-11)", () => {
  it("panels 20% taller: explicit height 112px x1.2 = 134.4px", () => {
    expect(COMBINED_PANEL_HEIGHT_PX).toBeCloseTo(112 * 1.2, 6);
    render(<CombinedHostsGraph peers={fixture10()} />);
    for (const id of PANELS) {
      const wrap = panel(id).querySelector('[data-testid="combined-panel-chart"]') as HTMLElement;
      expect(wrap, id).toBeTruthy();
      expect(wrap.style.height).toBe(`${COMBINED_PANEL_HEIGHT_PX}px`);
    }
  });

  it("LOAD panel bottom full-width, switchable 1m/5m/10m (default 5m), window filter bounded by intersection", () => {
    expect(LOAD_WINDOW_MINUTES).toEqual([1, 5, 10]);
    // 20 min of 1-min-spaced samples, load1 ramp 0..19
    const hist = Array.from({ length: 21 }, (_, i) => mkSample(T0 + i * 60_000, { load1: i }));
    // Session 373 retry12 REWRITE (was: load filtered from main
    // rows): LOAD now plots on its own trailing [now-Nmin, now]
    // domain from the mesh source, so "now" is frozen at the
    // history tail (T0+20m) for this T0-anchored fixture.
    const nowSpy = vi.spyOn(Date, "now").mockReturnValue(T0 + 20 * 60_000);
    render(<CombinedHostsGraph peers={[{ key: "self", label: "SelfHost", isSelf: true, history: hist }]} />);
    const loadPanel = screen.getByTestId("combined-graph-load");
    expect(loadPanel).toBeTruthy();
    expect(loadPanel).toHaveTextContent(/LOAD/);
    // full-width: spans grid col span (class contains col-span-full/span-2/grid-column)
    expect(loadPanel.className).toMatch(/col-span|span-|w-full|grid-column/);
    // below 2x2: DOM order after net panel
    expect(loadPanel.compareDocumentPosition(panel("combined-graph-net")) & Node.DOCUMENT_POSITION_PRECEDING).toBeTruthy();
    const btn5 = screen.getByTestId("combined-load-window-5m");
    const btn1 = screen.getByTestId("combined-load-window-1m");
    const btn10 = screen.getByTestId("combined-load-window-10m");
    expect(btn5).toHaveAttribute("aria-pressed", "true");
    expect(btn1).toHaveAttribute("aria-pressed", "false");
    // same right legend governs: legend outside/above load panel intact + hover dim applies to load line too
    const legend = screen.getByTestId("combined-graph-legend");
    expect(legend).toBeTruthy();
    fireEvent.click(btn1);
    expect(btn1).toHaveAttribute("aria-pressed", "true");
    expect(btn5).toHaveAttribute("aria-pressed", "false");
    // 1m window on 20m history: line still rendered (stroke-only host colour)
    expect(curvePaths(loadPanel).length).toBeGreaterThan(0);
    fireEvent.click(btn10);
    expect(btn10).toHaveAttribute("aria-pressed", "true");
    nowSpy.mockRestore();
  });

  it("filterRowsByWindow: last-N-min from windowEnd, never exceeds intersection, honest shorter span", () => {
    const g = buildPerHostGraph([{ key: "self", label: "S", isSelf: true, history: Array.from({ length: 21 }, (_, i) => mkSample(T0 + i * 60_000, { load1: i })) }]);
    const end = Date.parse(g.windowEnd!);
    const w1 = filterRowsByWindow(g.rows, 1, g.windowSpanMs);
    expect(w1.length).toBeLessThanOrEqual(10); // bucket width ~7.5s on 20m span -> ~8 buckets/min
    expect(Date.parse(w1[0]!.ts)).toBeGreaterThan(end - 70_000);
    expect(Date.parse(w1[w1.length - 1]!.ts)).toBeLessThanOrEqual(end);
    const w10 = filterRowsByWindow(g.rows, 10, g.windowSpanMs);
    // 10m window excludes the first ~10min of a 20m span
    expect(Date.parse(w10[0]!.ts)).toBeGreaterThan(T0);
    expect(w10.length).toBeLessThan(g.rows.length);
    // intersection shorter than selected window -> show available span (all rows)
    const shortG = buildPerHostGraph([{ key: "self", label: "S", isSelf: true, history: [mkSample(T0), mkSample(T0 + 60_000)] }]);
    const wAvail = filterRowsByWindow(shortG.rows, 10, shortG.windowSpanMs);
    expect(wAvail.length).toBe(shortG.rows.length);
  });

  it("buildPerHostGraph carries load1 per host (hN__load rows), decimated", () => {
    const g = buildPerHostGraph([{ key: "self", label: "S", isSelf: true, history: [mkSample(T0, { load1: 0.25 }), mkSample(T0 + 60_000, { load1: 1.5 })] }]);
    const last = g.rows[g.rows.length - 1]!;
    expect(last[`${g.hosts[0]!.id}__load`]).toBe(1.5);
  });

  it("formatRate: 1000-based SI boundaries", () => {
    expect(formatRate(0)).toBe("0 B/s");
    expect(formatRate(999)).toBe("999 B/s");
    expect(formatRate(1000)).toBe("1 KB/s");
    expect(formatRate(999949)).toBe("999.9 KB/s");
    expect(formatRate(1_000_000)).toBe("1 MB/s");
    expect(formatRate(1_500_000)).toBe("1.5 MB/s");
    expect(formatRate(940_000)).toBe("940 KB/s");
    expect(formatRate(1_000_000_000)).toBe("1 GB/s");
    expect(formatRate(2_500_000_000)).toBe("2.5 GB/s");
  });

  it("MEM tooltip shows GB additional to %: 2e9/8e9 -> 25% (1.9 GiB)", () => {
    const hostsByKey = new Map([["h0", { id: "h0", key: "self", label: "SelfHost", isSelf: true, color: HOST_COLORS[0]! }]]);
    render(<HostTooltip active payload={[{ dataKey: "h0__mem", name: "SelfHost", value: 25, memBytes: 2_000_000_000 }]} label={new Date(T0).toISOString()} hostsByKey={hostsByKey} />);
    const tip = screen.getByTestId("combined-graph-tooltip");
    expect(tip).toHaveTextContent(/SelfHost/);
    expect(tip).toHaveTextContent(/25/);
    expect(tip.textContent).toMatch(/1\.9\s*GiB|1\.9\s*GB/);
  });

  it("IO/NET tooltip values use formatRate (no raw 1500000)", () => {
    const hostsByKey = new Map([["h0", { id: "h0", key: "self", label: "SelfHost", isSelf: true, color: HOST_COLORS[0]! }]]);
    render(<HostTooltip active payload={[{ dataKey: "h0__io", name: "SelfHost", value: 1_500_000 }]} label={new Date(T0).toISOString()} hostsByKey={hostsByKey} />);
    const tip = screen.getByTestId("combined-graph-tooltip");
    expect(tip.textContent).toContain("1.5 MB/s");
    expect(tip.textContent).not.toContain("1500000");
  });

  it("row carries hN__memBytes so live MEM tooltip can show GB (2e9 sample)", () => {
    const g = buildPerHostGraph([{ key: "self", label: "S", isSelf: true, history: [mkSample(T0, { mem_used_bytes: 2_000_000_000 }), mkSample(T0 + 60_000, { mem_used_bytes: 2_000_000_000 })] }]);
    const last = g.rows[g.rows.length - 1]!;
    expect(last[`${g.hosts[0]!.id}__memBytes`]).toBe(2_000_000_000);
  });
});

describe("session 369 time-range control (WP-7 spec 3.1-3.4)", () => {
  const NOW = new Date("2026-12-21T15:34:06.000Z");
  it("param builder: exact since/until/step per preset (spec 3.3)", async () => {
    const { combinedRangeArgs, combinedStep } = await import("./CombinedHostsGraph");
    const cases: Array<[string, number, number]> = [
      ["15m", 900, 6], ["1h", 3600, 23], ["6h", 21600, 135], ["24h", 86400, 540], ["7d", 604800, 3780],
    ];
    for (const [id, spanSec, step] of cases) {
      const a = combinedRangeArgs({ kind: "preset", id }, NOW);
      expect(a.step, id).toBe(step);
      expect(a.step, id).toBe(combinedStep(spanSec));
      expect(Date.parse(a.until), id).toBe(NOW.getTime());
      expect(Date.parse(a.until) - Date.parse(a.since), id).toBe(spanSec * 1000);
    }
    // custom span -> same formula; future end clamps to now
    const c = combinedRangeArgs({ kind: "custom", startISO: "2026-12-21T09:34:06Z", endISO: "2027-01-01T00:00:00Z" }, NOW);
    expect(c.until).toBe(NOW.toISOString());
    expect(c.step).toBe(combinedStep(6 * 3600));
  });

  it("selector renders presets+Custom, 24h default active, custom validation honest", () => {
    const onPreset = vi.fn(); const onCustom = vi.fn();
    render(<CombinedHostsGraph peers={fixture10()} range={{
      selection: { kind: "preset", id: "24h" }, onPreset, onCustom,
    }} />);
    for (const id of ["15m", "1h", "6h", "24h", "7d"]) {
      expect(screen.getByTestId(`combined-range-preset-${id}`)).toBeInTheDocument();
    }
    expect(screen.getByTestId("combined-range-preset-custom")).toBeInTheDocument();
    expect(screen.getByTestId("combined-range-preset-24h")).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByTestId("combined-range-preset-1h")).toHaveAttribute("aria-pressed", "false");
    // preset click -> handler with id
    fireEvent.click(screen.getByTestId("combined-range-preset-1h"));
    expect(onPreset).toHaveBeenCalledWith("1h");
    // Custom: end <= start rejected, no fetch (handler untouched)
    fireEvent.click(screen.getByTestId("combined-range-preset-custom"));
    const start = screen.getByTestId("combined-range-start") as HTMLInputElement;
    const end = screen.getByTestId("combined-range-end") as HTMLInputElement;
    fireEvent.change(start, { target: { value: "2026-12-21T10:00" } });
    fireEvent.change(end, { target: { value: "2026-12-21T09:00" } });
    fireEvent.click(screen.getByTestId("combined-range-apply"));
    expect(screen.getByTestId("combined-range-custom-error")).toHaveTextContent(/before/i);
    expect(onCustom).not.toHaveBeenCalled();
    // >7d rejected with the stated message
    fireEvent.change(start, { target: { value: "2026-12-01T10:00" } });
    fireEvent.change(end, { target: { value: "2026-12-21T10:00" } });
    fireEvent.click(screen.getByTestId("combined-range-apply"));
    expect(screen.getByTestId("combined-range-custom-error")).toHaveTextContent("Custom windows can span at most 7 days");
    expect(onCustom).not.toHaveBeenCalled();
    // valid apply fetches the exact typed range (local->ISO)
    fireEvent.change(start, { target: { value: "2026-12-21T08:00" } });
    fireEvent.change(end, { target: { value: "2026-12-21T14:00" } });
    fireEvent.click(screen.getByTestId("combined-range-apply"));
    expect(onCustom).toHaveBeenCalledTimes(1);
    const [sISO, eISO] = onCustom.mock.calls[0]!;
    expect(Date.parse(eISO) - Date.parse(sISO)).toBe(6 * 3600_000);
  });

  it("frame honesty: axis spans the selected frame, 1-min fallback host confined to its tail", () => {
    const T_END = T0 + 24 * 3600_000;
    const long: PerHostSeries = {
      key: "long", label: "LongHost", isSelf: false,
      history: Array.from({ length: 100 }, (_, i) => mkSample(T0 + i * (24 * 3600_000 / 99), { cpu_percent: 20 })),
    };
    const shortTail: PerHostSeries = {
      key: "snake-d", label: "snake-d", isSelf: false, fallback: true,
      history: Array.from({ length: 12 }, (_, i) => mkSample(T_END - 60_000 + i * 5000, { cpu_percent: 33 })),
    };
    const frame = { startISO: new Date(T0).toISOString(), endISO: new Date(T_END).toISOString(), label: "24h" };
    const g = buildPerHostGraph([long, shortTail], 160, frame);
    expect(Date.parse(g.windowStart!)).toBe(T0);
    expect(Date.parse(g.windowEnd!)).toBe(T_END);
    expect(g.windowSpanMs).toBe(24 * 3600_000);
    const shortId = g.hosts.find((h) => h.key === "snake-d")!.id;
    expect(g.hosts.find((h) => h.key === "snake-d")!.fallback).toBe(true);
    // first bucket: short host absent (no data that early), long present
    expect(g.rows[0]![`${shortId}__cpu`]).toBeUndefined();
    // short host present at its own tail buckets (value 33)
    // and absent from the frame's early buckets (asserted above)
    expect(g.rows.some((r) => r[`${shortId}__cpu`] === 33)).toBe(true);
    const last = g.rows[g.rows.length - 1]!;
    expect(last[`${g.hosts.find((h) => h.key === "long")!.id}__cpu`]).toBe(20);
    // no-frame call unchanged (intersection) for the same inputs
    const g2 = buildPerHostGraph([long, shortTail]);
    expect(g2.windowSpanMs).toBeLessThan(24 * 3600_000);
  });

  it("7d decimation: <=160 buckets/host through the framed builder", () => {
    const T_END = T0 + 7 * 24 * 3600_000;
    const s: PerHostSeries = {
      key: "self", label: "S", isSelf: true,
      history: Array.from({ length: 2000 }, (_, i) => mkSample(T0 + i * (7 * 24 * 3600_000 / 1999), { cpu_percent: 10 + (i % 7) })),
    };
    const frame = { startISO: new Date(T0).toISOString(), endISO: new Date(T_END).toISOString(), label: "7d" };
    const g = buildPerHostGraph([s], 160, frame);
    expect(g.rows.length).toBeLessThanOrEqual(160);
    const n = g.rows.filter((r) => r[`${g.hosts[0]!.id}__cpu`] !== undefined).length;
    expect(n).toBeLessThanOrEqual(160);
  });

  it("fallback chrome: legend suffix + caption names fallback hosts; LOAD still switches inside frame", () => {
    const peers: PerHostSeries[] = [
      { key: "self", label: "ai", isSelf: true, history: Array.from({ length: 30 }, (_, i) => mkSample(T0 + i * 60_000, { load1: 1 })) },
      { key: "snake-d", label: "snake-d", isSelf: false, fallback: true, history: Array.from({ length: 12 }, (_, i) => mkSample(T0 + 29 * 60_000 - (11 - i) * 5000, { load1: 2 })) },
    ];
    render(<CombinedHostsGraph peers={peers} range={{
      selection: { kind: "preset", id: "24h" }, onPreset: vi.fn(), onCustom: vi.fn(),
      frame: { startISO: new Date(T0).toISOString(), endISO: new Date(T0 + 24 * 3600_000).toISOString(), label: "24h" },
      fetchedAt: new Date(T0 + 30 * 60_000).toISOString(), fallbackLabels: ["snake-d"],
    }} />);
    const entries = screen.getAllByTestId("combined-legend-host");
    expect(entries[1]).toHaveTextContent(/short history/);
    const label = screen.getByTestId("combined-range-label");
    expect(label).toHaveTextContent(/snake-d: short history only/);
    expect(label).toHaveTextContent(/fetched/);
    expect(label).toHaveTextContent(/actual span/);
    // LOAD trailing zoom still works inside the frame
    fireEvent.click(screen.getByTestId("combined-load-window-1m"));
    expect(screen.getByTestId("combined-load-window-1m")).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByTestId("combined-graph-load")).toBeInTheDocument();
  });
});

// Session 373 retry12 (tester-372 FAIL datum): at the default 24h
// frame the LOAD panel was visually empty (two dots only) — 365
// filtered the RANGE series (step 540s = 9-min cadence) to a
// trailing 5m, leaving <=1 sample/host plotted on the full 24h
// axis. Fix: LOAD plots load1 from the MESH stats_history source
// on its OWN trailing [now-Nmin, now] domain, full panel width.
describe("session 373 retry12: load panel trailing mesh source (tester-372 FAIL)", () => {
  const NOW = 1_700_000_000_000; // fixed anchor; samples below are NOW-relative

  it("buildLoadPanelGraph: trailing window per host — before excluded, inside included, no-history host omitted", async () => {
    const { buildLoadPanelGraph } = await import("./CombinedHostsGraph");
    const hosts = [
      { id: "h0", key: "self", label: "SelfHost", isSelf: true, color: HOST_COLORS[0]! },
      { id: "h1", key: "peer-a", label: "PeerA", isSelf: false, color: HOST_COLORS[1]! },
      { id: "h2", key: "peer-empty", label: "EmptyHost", isSelf: false, color: HOST_COLORS[2]! },
    ];
    const series: PerHostSeries[] = [
      // self: samples from NOW-20m (1/min, load1=i) — only last 5m survive a 5m window
      { key: "self", label: "SelfHost", isSelf: true, history: [], loadHistory: Array.from({ length: 21 }, (_, i) => mkSample(NOW - 20 * 60_000 + i * 60_000, { load1: i })) },
      // peer-a: 5s cadence, only the last 55s (snake shape) — independent window
      { key: "peer-a", label: "PeerA", isSelf: false, history: [], loadHistory: Array.from({ length: 12 }, (_, i) => mkSample(NOW - 55_000 + i * 5000, { load1: 100 + i })) },
      { key: "peer-empty", label: "EmptyHost", isSelf: false, history: [], loadHistory: [] },
    ];
    const g5 = buildLoadPanelGraph(hosts, series, 5, NOW, COMBINED_MAX_POINTS);
    // trailing domain is [now-5m, now], NOT the selected range frame
    expect(g5.windowStart).toBe(new Date(NOW - 5 * 60_000).toISOString());
    expect(g5.windowEnd).toBe(new Date(NOW).toISOString());
    expect(g5.windowSpanMs).toBe(5 * 60_000);
    // empty host omitted from load lines (present in main legend hosts)
    expect(g5.hosts.map((h) => h.key)).toEqual(["self", "peer-a"]);
    const selfId = g5.hosts.find((h) => h.key === "self")!.id;
    const peerAId = g5.hosts.find((h) => h.key === "peer-a")!.id;
    // rows are confined to the trailing domain
    for (const r of g5.rows) {
      const t = Date.parse(r.ts);
      expect(t).toBeGreaterThanOrEqual(NOW - 5 * 60_000);
      expect(t).toBeLessThanOrEqual(NOW);
    }
    // self's last in-window load1 is its NOW sample (i=20); old load1=0 (NOW-20m) excluded
    const lastSelf = [...g5.rows].reverse().find((r) => r[`${selfId}__load`] !== undefined);
    expect(lastSelf?.[`${selfId}__load`]).toBe(20);
    expect(g5.rows.some((r) => r[`${selfId}__load`] === 0)).toBe(false);
    // peer-a's 55s tail included in full (load1 100..111) despite short span
    expect(g5.rows.some((r) => r[`${peerAId}__load`] === 100)).toBe(true);
    expect(g5.rows.some((r) => r[`${peerAId}__load`] === 111)).toBe(true);
    // 1m window narrows the domain to [now-1m, now]
    const g1 = buildLoadPanelGraph(hosts, series, 1, NOW, COMBINED_MAX_POINTS);
    expect(g1.windowSpanMs).toBe(60_000);
    expect(Date.parse(g1.windowStart!)).toBe(NOW - 60_000);
    // actual available span (min first .. max last inside) is honest & shorter than request
    expect(g5.availableSpanMs).toBeLessThanOrEqual(5 * 60_000);
    expect(g5.availableSpanMs).toBeGreaterThan(0);
  });

  it("buildLoadPanelGraph: decimation caps points per host at maxPoints", async () => {
    const { buildLoadPanelGraph } = await import("./CombinedHostsGraph");
    const hosts = [{ id: "h0", key: "self", label: "S", isSelf: true, color: HOST_COLORS[0]! }];
    // 1000 samples inside one 10m window (0.6s cadence) with maxPoints=160
    const series: PerHostSeries[] = [{ key: "self", label: "S", isSelf: true, history: [], loadHistory: Array.from({ length: 1000 }, (_, i) => mkSample(NOW - 600_000 + Math.floor(i * 600_000 / 999), { load1: i / 100 })) }];
    const g = buildLoadPanelGraph(hosts, series, 10, NOW, 160);
    expect(g.rows.length).toBeLessThanOrEqual(160);
    const n = g.rows.filter((r) => r[`${g.hosts[0]!.id}__load`] !== undefined).length;
    expect(n).toBeLessThanOrEqual(160);
    expect(n).toBeGreaterThan(0);
  });

  it("render at 24h frame: LOAD plots mesh-source lines across its OWN trailing domain (not step-540 range dots)", () => {
    // Range series (peers[].history) is the 24h step-540 shape: 5 samples
    // across 24h. The mesh load source (loadHistory) is dense 5s samples
    // ending at NOW — the pre-365 shape that rendered visibly in tester-366.
    const T_END = NOW;
    const rangeHist = Array.from({ length: 5 }, (_, i) => mkSample(T_END - 24 * 3600_000 + i * 6 * 3600_000, { load1: 9 }));
    const meshHist = Array.from({ length: 60 }, (_, i) => mkSample(NOW - 55 * 5000 + i * 5000 - 55_000, { load1: 1 + i / 10 }));
    const peers: PerHostSeries[] = [
      { key: "self", label: "ai", isSelf: true, history: rangeHist, loadHistory: meshHist },
      { key: "peer-b", label: "PeerB", isSelf: false, history: rangeHist.map((s) => ({ ...s })), loadHistory: meshHist.map((s) => ({ ...s, load1: 2 })) },
    ];
    // Freeze "now" at the mesh tail so the trailing domain is deterministic.
    const nowSpy = vi.spyOn(Date, "now").mockReturnValue(NOW);
    try {
      render(<CombinedHostsGraph peers={peers} range={{
        selection: { kind: "preset", id: "24h" }, onPreset: vi.fn(), onCustom: vi.fn(),
        frame: { startISO: new Date(NOW - 24 * 3600_000).toISOString(), endISO: new Date(NOW).toISOString(), label: "24h" },
      }} />);
      const loadPanel = screen.getByTestId("combined-graph-load");
      // header states the trailing window honestly (available span from mesh data)
      expect(loadPanel).toHaveTextContent(/LOAD \(load1, last 5m/);
      // mesh-source lines actually render: one stroke-only line per host with data
      const paths = curvePaths(loadPanel);
      expect(paths).toHaveLength(2);
      for (const p of paths) {
        expect(p.getAttribute("fill") === "none" || p.getAttribute("fill") === "").toBe(true);
        expect(p.getAttribute("stroke-width")).toBe("2");
      }
      // the load chart's x-axis ticks come from the trailing domain (last ~5m), not 24h frame labels
      const tickText = [...loadPanel.querySelectorAll("text")].map((t) => t.textContent ?? "").join(" ");
      expect(tickText).toMatch(/\d{1,2}:\d{2}/); // time-of-day ticks present
      // buttons switch state AND the header/domain span
      const btn1 = screen.getByTestId("combined-load-window-1m");
      const btn10 = screen.getByTestId("combined-load-window-10m");
      fireEvent.click(btn1);
      expect(btn1).toHaveAttribute("aria-pressed", "true");
      expect(loadPanel).toHaveTextContent(/LOAD \(load1, last 1m/);
      expect(curvePaths(loadPanel).length).toBe(2);
      fireEvent.click(btn10);
      expect(btn10).toHaveAttribute("aria-pressed", "true");
      expect(loadPanel).toHaveTextContent(/LOAD \(load1, last 10m/);
      expect(curvePaths(loadPanel).length).toBe(2);
      // shared legend governs load lines too: hover-isolate dims the other load line
      const entries = screen.getAllByTestId("combined-legend-host");
      fireEvent.mouseEnter(entries[0]!);
      const dimmed = curvePaths(loadPanel).filter((p) => p.getAttribute("stroke-opacity") === "0.15");
      expect(dimmed.length).toBe(1);
      // click-toggle hides that host's load line as well
      fireEvent.click(entries[0]!);
      expect(curvePaths(loadPanel).length).toBe(1);
    } finally {
      nowSpy.mockRestore();
    }
  });
});

describe("session 375 retry13: synchronized crosshair across the 4 main panels (Recharts syncId)", () => {
  it("exports one shared sync constant pair: COMBINED_SYNC_ID (string) + COMBINED_SYNC_METHOD='value'", async () => {
    const m = await import("./CombinedHostsGraph");
    expect(typeof m.COMBINED_SYNC_ID).toBe("string");
    expect(m.COMBINED_SYNC_ID.length).toBeGreaterThan(0);
    // 'value' (not default 'index'): all 4 main panels plot the SAME
    // buildPerHostGraph rows array, whose XAxis category is `ts`, so
    // syncing by the hovered category value lands on the same timestamp
    // even where a panel's rows were filtered to filled buckets.
    expect(m.COMBINED_SYNC_METHOD).toBe("value");
  });

  it("rendered: all 4 main LineCharts share syncId+syncMethod; LOAD chart has NO syncId (own trailing domain)", async () => {
    const m = await import("./CombinedHostsGraph");
    capturedCharts.sync.length = 0;
    render(<CombinedHostsGraph peers={fixture10()} />);
    // render order: CPU, MEM, IO, NET (METRICS map), then LOAD
    expect(capturedCharts.sync, "5 LineCharts captured (4 main + LOAD)").toHaveLength(5);
    console.log("SYNC_CAPTURE", JSON.stringify(capturedCharts.sync));
    for (const c of capturedCharts.sync.slice(0, 4)) {
      expect(c.syncId).toBe(m.COMBINED_SYNC_ID);
      expect(c.syncMethod).toBe("value");
    }
    // LOAD excluded this round: its trailing [now-Nmin,now] category
    // domain differs from the main frame, so sync would misalign times.
    expect(capturedCharts.sync[4]!.syncId).toBeUndefined();
    expect(capturedCharts.sync[4]!.syncMethod).toBeUndefined();
    // legend hover-isolate still works under sync (359 behaviour kept)
    const entries = screen.getAllByTestId("combined-legend-host");
    fireEvent.mouseEnter(entries[2]!);
    for (const id of PANELS) {
      expect(curvePaths(panel(id)).filter((p) => p.getAttribute("stroke-opacity") === "0.15")).toHaveLength(9);
    }
    fireEvent.mouseLeave(entries[2]!);
  });

  it("category alignment premise: buildPerHostGraph rows are ONE shared strictly-increasing ts grid for all 4 metrics", () => {
    // varied cadences/windows per host; every panel renders this same
    // rows array with XAxis dataKey="ts", so per-panel category
    // sequences are identical by construction — prove the grid shape.
    const peers: PerHostSeries[] = [
      { key: "self", label: "Self", isSelf: true, history: Array.from({ length: 30 }, (_, i) => mkSample(T0 + i * 60_000, { cpu_percent: i })) },
      { key: "fast", label: "Fast", history: Array.from({ length: 40 }, (_, i) => mkSample(T0 + 300_000 + i * 30_000, { cpu_percent: 50 + i })) },
      { key: "late", label: "Late", history: Array.from({ length: 10 }, (_, i) => mkSample(T0 + 900_000 + i * 60_000, { cpu_percent: 90 })) },
    ];
    const g = buildPerHostGraph(peers);
    const cats = g.rows.map((r) => r.ts);
    console.log("ALIGN_CATS", JSON.stringify({ n: cats.length, first: cats[0], last: cats[cats.length - 1], bucketCount: g.bucketCount }));
    expect(cats.length).toBe(g.bucketCount);
    expect(cats.length).toBeGreaterThan(1);
    for (let i = 1; i < cats.length; i++) expect(Date.parse(cats[i]!)).toBeGreaterThan(Date.parse(cats[i - 1]!));
    expect(new Set(cats).size).toBe(cats.length);
    // each host carries cpu/mem/io/net on that same grid (in-window)
    for (const m of ["cpu", "mem", "io", "net"] as const) {
      const present = g.rows.filter((r) => g.hosts.some((h) => r[`${h.id}__${m}`] !== undefined)).length;
      expect(present, m).toBeGreaterThan(0);
    }
  });
});

import { render, screen, waitFor, fireEvent, act } from "@testing-library/react";
import { describe, expect, it, vi, beforeEach } from "vitest";

const peerMeshMock = vi.fn();

vi.mock("../api/client", () => ({
  api: {
    peerMesh: () => peerMeshMock(),
  },
}));

// Session 132 probe: jsdom has no layout/d3-zoom, so
// React Flow can never actually pan or zoom in tests.
// The viewport tests below therefore observe the props
// the component wires (defaultViewport / onInit /
// onMoveEnd) instead of pixel motion. The mock records
// defaultViewport/onInit/onMoveEnd and renders a button
// to fire a simulated move end.
//
// This replaces the real <ReactFlow> only — the rest
// of the module stays real, so node rendering, node
// clicks, and position styling are still exercised.
vi.mock("@xyflow/react", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@xyflow/react")>();
  const React = await import("react");
  function ReactFlowMock(props: {
    nodes?: Array<{ id: string; position?: { x: number; y: number }; data?: Record<string, unknown> }>;
    defaultViewport?: unknown;
    fitView?: boolean;
    onInit?: (instance: unknown) => void;
    onMoveEnd?: (event: unknown, viewport: unknown) => void;
    onNodeClick?: (event: unknown, node: { id: string }) => void;
    nodeTypes?: Record<string, React.ComponentType<{ data: Record<string, unknown> }>>;
    children?: React.ReactNode;
  }) {
    const setViewport = vi.fn();
    const instance = {
      getViewport: () => ({ x: 10, y: 20, zoom: 1 }),
      setViewport,
    };
    // Fire onInit once per node set, like the real flow.
    // The transform string uses the no-space form so
    // the legacy translate(777px,555px) assertions hold.
    React.useEffect(() => {
      const savedBefore = window.localStorage.getItem("ferriage:mesh:viewport:v1");
      let parsedSaved: unknown = null;
      try {
        parsedSaved = JSON.parse(savedBefore ?? "null");
      } catch {
        parsedSaved = savedBefore;
      }
      // Fire onInit FIRST so its side effect (setViewport
      // call or storage seed) is what the probe records —
      // but keep savedBefore so tests can still tell
      // "saved before init" from "seeded by init".
      props.onInit?.(instance);
      (globalThis as unknown as { __flowProbe: Record<string, unknown> }).__flowProbe = {
        defaultViewport: props.defaultViewport,
        fitView: props.fitView,
        onInitSetViewport: setViewport.mock.calls[0]?.[0],
        onInitSaved: parsedSaved,
      };
      // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [props.nodes]);
    // Render nodes like the real flow: wrapper with
    // data-id + translate style (tests assert position
    // via that style), inner content from nodeTypes.
    const NodeView = props.nodeTypes?.peer;
    const rendered = (props.nodes ?? []).map((n) => {
      const view = NodeView && n.data ? React.createElement(NodeView, { data: n.data }) : null;
      return React.createElement(
        "div",
        {
          key: n.id,
          "data-id": n.id,
          "data-testid": "react-flow-node",
          className: "react-flow__node",
          // Object style; React serializes translate(EYES,EXpx)
          // unchanged, so the legacy no-space assertions
          // hold without a string style prop.
          style: {
            transform: `translate(${n.position?.x ?? 0}px,${n.position?.y ?? 0}px)`,
            position: "absolute",
          },
          onClick: (e: unknown) => props.onNodeClick?.(e, n as { id: string }),
        },
        view,
      );
    });
    return React.createElement(
      "div",
      { "data-testid": "react-flow-mock" },
      React.createElement("output", {
        "data-testid": "viewport-props",
        "data-json": JSON.stringify((globalThis as unknown as { __flowProbe: Record<string, unknown> }).__flowProbe ?? {}),
      }, "probe"),
      React.createElement(
        "button",
        {
          "data-testid": "move-end",
          onClick: () => props.onMoveEnd?.(null, { x: -5, y: 7, zoom: 0.75 }),
        },
        "move-end",
      ),
      rendered,
      props.children,
    );
  }
  // Background/Controls need the real provider context;
  // the mock renders them as inert children instead.
  return {
    ...actual,
    ReactFlow: ReactFlowMock,
    Background: () => React.createElement("div", { "data-testid": "rf-background" }, null),
    Controls: () => React.createElement("div", { "data-testid": "rf-controls" }, null),
    Handle: () => null,
  };
});

import { MeshMap } from "./MeshMap";
import { MockEventSource } from "../tests/setup";

const SELF = {
  self: { peer_id: "selfpeer1234567890abcdef", version: "v0.1.0", commit: "abc123", sync_peers: ["http://peer-b:8080", "http://peer-c:8080"] },
  peers: [
    {
      url: "http://peer-b:8080",
      reachable: true,
      peer_id: "peerb1234567890abcdef",
      version: "v0.1.0",
      commit: "def456",
      entries: 4,
      entries_total_bytes: 1234,
      generated_at: new Date().toISOString(),
      last_seen: new Date().toISOString(),
    },
    { url: "http://peer-c:8080", reachable: false, error: "dial tcp: connection refused" },
  ],
};

const SINGLE = {
  self: { peer_id: "onlypeer1234567890abcdef", version: "v0.1.0", commit: "abc123", sync_peers: [] },
  peers: [],
};

const RICH = {
  self: {
    peer_id: "selfpeer1234567890abcdef",
    version: "v0.1.0",
    commit: "abc123",
    sync_peers: ["http://peer-b:8080"],
    sync_status: {
      peers: [{ url: "http://peer-b:8080", consecutive_failures: 0, last_success_at: new Date().toISOString(), last_round_ms: 120 }],
      rounds_total: 7,
      ok_rounds_total: 7,
      files_pulled_total: 3,
      bytes_pulled_total: 8192,
      last_round_at: new Date().toISOString(),
    },
  },
  peers: [
    {
      url: "http://peer-b:8080",
      reachable: true,
      peer_id: "peerb1234567890abcdef",
      version: "v0.0.9",
      commit: "old999",
      entries: 4,
      entries_total_bytes: 2048,
      generated_at: new Date().toISOString(),
      last_seen: new Date().toISOString(),
      probe_ms: 42,
      stats: {
        ts: new Date().toISOString(),
        cpu_percent: 12,
        mem_used_bytes: 100,
        mem_total_bytes: 200,
        disk_used_bytes: 50,
        disk_total_bytes: 100,
        net_rx_bytes: 0,
        net_tx_bytes: 0,
        disk_read_bytes: 0,
        disk_write_bytes: 0,
        containers: 2,
        load1: 0.5,
        uptime_sec: 3600,
        docker_ok: true,
      },
    },
  ],
};

describe("MeshMap", () => {
  beforeEach(() => {
    peerMeshMock.mockReset();
    window.localStorage.clear();
  });

  it("renders self + peer + offline rows and fresh/offline edges", async () => {
    peerMeshMock.mockResolvedValue(SELF);
    const { container } = render(<MeshMap />);
    await waitFor(() => expect(screen.getByTestId("mesh-map")).toBeInTheDocument());
    // React Flow mounts nodes async (zero-rect jsdom init)
    await waitFor(() => expect(container.querySelector(".react-flow__node")).not.toBeNull());
    const nodes = screen.getAllByTestId("mesh-node");
    expect(nodes).toHaveLength(3);
    expect(nodes[0]).toHaveAttribute("data-kind", "self");
    expect(nodes[1]).toHaveAttribute("data-kind", "peer");
    expect(nodes[2]).toHaveAttribute("data-kind", "offline");
    expect(screen.getByTestId("mesh-legend")).toBeInTheDocument();
  });

  it("shows the mesh explainer (collapsed by default, expandable)", async () => {
    peerMeshMock.mockResolvedValue(SELF);
    render(<MeshMap />);
    await waitFor(() => expect(screen.getByTestId("mesh-explainer")).toBeInTheDocument());
    // Collapsed by default: header present, body hidden.
    expect(screen.getByTestId("mesh-explainer-toggle")).toHaveAttribute("aria-expanded", "false");
    expect(screen.queryByText("Peers, not clients")).toBeNull();
    fireEvent.click(screen.getByTestId("mesh-explainer-toggle"));
    expect(screen.getByTestId("mesh-explainer-toggle")).toHaveAttribute("aria-expanded", "true");
    expect(screen.getByTestId("mesh-explainer")).toHaveTextContent("Peers, not clients");
    expect(screen.getByTestId("mesh-explainer")).toHaveTextContent("State is files");
    expect(screen.getByTestId("mesh-explainer")).toHaveTextContent("What the lines mean");
    expect(screen.queryByText("Peers at a glance")).toBeNull();
  });

  it("shows incremental load status (delivered vs pending)", async () => {
    peerMeshMock.mockResolvedValue(SELF);
    render(<MeshMap />);
    await waitFor(() => expect(screen.getByTestId("mesh-load-status")).toBeInTheDocument());
    expect(screen.getByTestId("mesh-load-status")).toHaveTextContent("delivered");
    expect(screen.getByTestId("mesh-refresh")).toBeInTheDocument();
  });

  it("shows the single-peer empty state", async () => {
    peerMeshMock.mockResolvedValue(SINGLE);
    render(<MeshMap />);
    await waitFor(() => expect(screen.getByTestId("mesh-single")).toBeInTheDocument());
    expect(screen.getByTestId("mesh-single")).toHaveTextContent("Only this peer");
  });

  it("shows an error state with retry when the mesh is unreachable", async () => {
    // Two concurrent calls (direct depth=0 + full); fail both.
    peerMeshMock.mockRejectedValue(new Error("/peer/mesh: 502 peer unreachable"));
    render(<MeshMap />);
    await waitFor(() => expect(screen.getByTestId("mesh-error")).toBeInTheDocument());
    expect(screen.getByTestId("mesh-error")).toHaveTextContent("peer unreachable");
    peerMeshMock.mockResolvedValue(SINGLE);
    fireEvent.click(screen.getByRole("button", { name: /retry/i }));
    await waitFor(() => expect(screen.getByTestId("mesh-single")).toBeInTheDocument());
  });

  it("opens the details panel for a clicked peer node", async () => {
    peerMeshMock.mockResolvedValue(SELF);
    const { container } = render(<MeshMap />);
    await waitFor(() => expect(screen.getByTestId("mesh-map")).toBeInTheDocument());
    // React Flow measures node size via getBoundingClientRect
    // and only marks nodes "initialized" (visibility:visible)
    // once measured; under jsdom's zero rect it initializes
    // async — wait for the node wrapper to appear, then click
    // its content (which is where our onNodeClick handler lives).
    await waitFor(() => expect(container.querySelector(".react-flow__node")).not.toBeNull());
    const node = container.querySelector('[data-testid="mesh-node"]');
    expect(node).not.toBeNull();
    fireEvent.click(node!);
    await waitFor(() => expect(screen.getByTestId("mesh-details")).toBeInTheDocument(), { timeout: 3000 });
    expect(screen.getByTestId("mesh-details")).toHaveTextContent("This peer");
    fireEvent.click(screen.getByRole("button", { name: /close details/i }));
    await waitFor(() => expect(screen.queryByTestId("mesh-details")).toBeNull());
  });

  it("renders the ADR 0018 summary strip, skew dot and rich details", async () => {
    peerMeshMock.mockResolvedValue(RICH);
    const { container } = render(<MeshMap />);
    await waitFor(() => expect(screen.getByTestId("mesh-summary")).toBeInTheDocument());
    expect(screen.getByTestId("mesh-summary-online")).toHaveTextContent("1 online");
    expect(screen.getByTestId("mesh-summary-sync-ok")).toHaveTextContent("7 (7 ok)");
    expect(screen.getByTestId("mesh-summary-skew")).toHaveTextContent("version-skewed");
    await waitFor(() => expect(container.querySelector('[data-testid="mesh-skew-dot"]')).not.toBeNull());
    // Click the peer node (the peer node is the second mesh-node).
    const nodes = container.querySelectorAll('[data-testid="mesh-node"]');
    expect(nodes).toHaveLength(2);
    fireEvent.click(nodes[1]);
    await waitFor(() => expect(screen.getByTestId("mesh-details")).toBeInTheDocument(), { timeout: 3000 });
    const details = screen.getByTestId("mesh-details");
    expect(details).toHaveTextContent("state size");
    expect(details).toHaveTextContent("probe");
    expect(details).toHaveTextContent("cpu");
    expect(details).toHaveTextContent("warning");
  });

  it("keeps a transitive-only peer's saved position across incremental paints (session 042)", async () => {
    // A transitive-only peer (peer-c, discovered in the full
    // phase, not the direct depth=0 paint) has a saved
    // position. The node must be rendered at that position
    // under its stable identity, and the direct-phase paint
    // must not erase the saved entry.
    window.localStorage.setItem("ferriage:mesh:layout:v1", JSON.stringify({
      self: { x: 10, y: 20 },
      peerb1234567890abcdef: { x: 30, y: 40 },
      peerc1234567890abcdef: { x: 777, y: 555 },
    }));
    const DIRECT = {
      self: { peer_id: "selfpeer1234567890abcdef", version: "v0.1.0", commit: "abc", sync_peers: ["http://peer-b:8080"] },
      peers: [
        { url: "http://peer-b:8080", reachable: true, peer_id: "peerb1234567890abcdef", version: "v0.1.0", commit: "def", sync_peers: ["http://peer-c:8080"], generated_at: new Date().toISOString(), last_seen: new Date().toISOString() },
      ],
    };
    const FULL = {
      self: { peer_id: "selfpeer1234567890abcdef", version: "v0.1.0", commit: "abc", sync_peers: ["http://peer-b:8080", "http://peer-c:8080"] },
      peers: [
        { url: "http://peer-b:8080", reachable: true, peer_id: "peerb1234567890abcdef", version: "v0.1.0", commit: "def", sync_peers: ["http://peer-c:8080"], generated_at: new Date().toISOString(), last_seen: new Date().toISOString() },
        { url: "http://peer-c:8080", reachable: true, peer_id: "peerc1234567890abcdef", version: "v0.1.0", commit: "ghi", sync_peers: [], generated_at: new Date().toISOString(), last_seen: new Date().toISOString() },
      ],
    };
    // First call = direct phase, second = full phase.
    peerMeshMock.mockResolvedValueOnce(DIRECT).mockResolvedValueOnce(FULL);
    const { container } = render(<MeshMap />);
    await waitFor(() => expect(screen.getAllByTestId("mesh-node")).toHaveLength(3));
    const saved = JSON.parse(window.localStorage.getItem("ferriage:mesh:layout:v1") ?? "{}");
    expect(saved.peerc1234567890abcdef).toEqual({ x: 777, y: 555 });
    // The transitive node renders at its saved coordinates
    // under its stable identity, not a force-layout seed.
    const flowNode = container.querySelector('[data-id="peerc1234567890abcdef"]');
    expect(flowNode).not.toBeNull();
    expect(flowNode?.getAttribute("style")).toContain("translate(777px,555px)");
  });

  it("pausing auto-refresh stops SSE-driven refetches; Refresh now still works (session 046)", async () => {
    peerMeshMock.mockResolvedValue(SELF);
    render(<MeshMap />);
    await waitFor(() => expect(screen.getByTestId("mesh-load-status")).toBeInTheDocument());
    const initialCalls = peerMeshMock.mock.calls.length;
    expect(initialCalls).toBeGreaterThan(0);

    // Default: auto-refresh on.
    expect(screen.getByTestId("mesh-auto-toggle")).toHaveAttribute("aria-pressed", "true");

    // Pause it.
    fireEvent.click(screen.getByTestId("mesh-auto-toggle"));
    expect(screen.getByTestId("mesh-auto-toggle")).toHaveAttribute("aria-pressed", "false");
    // Persisted + the interval picker disables while paused.
    expect(JSON.parse(window.localStorage.getItem("ferriage:mesh:refresh:v1") ?? "{}")).toEqual({ auto: false, intervalSec: 60 });
    expect(screen.getByTestId("mesh-interval-picker")).toBeDisabled();
    expect(screen.getByTestId("mesh-load-status")).toHaveTextContent("paused");

    // SSE events must no longer trigger a refetch.
    const src = MockEventSource.instances.at(-1);
    expect(src).toBeDefined();
    await act(async () => {
      src!.emit({ topic: "stacks", rev: 99, ts: "2026-11-23T00:00:00Z" });
    });
    expect(peerMeshMock.mock.calls.length).toBe(initialCalls);

    // Manual refresh still works while paused.
    fireEvent.click(screen.getByTestId("mesh-refresh"));
    await waitFor(() => expect(peerMeshMock.mock.calls.length).toBeGreaterThan(initialCalls));

    // Resume.
    fireEvent.click(screen.getByTestId("mesh-auto-toggle"));
    expect(screen.getByTestId("mesh-auto-toggle")).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByTestId("mesh-interval-picker")).not.toBeDisabled();
  });

  it("changes the refresh interval from the picker and persists it (session 046)", async () => {
    peerMeshMock.mockResolvedValue(SELF);
    render(<MeshMap />);
    await waitFor(() => expect(screen.getByTestId("mesh-interval-picker")).toBeInTheDocument());
    expect(screen.getByTestId("mesh-interval-picker")).toHaveTextContent("60s");

    // Radix DropdownMenu opens on Enter/Space keydown in jsdom.
    const picker = screen.getByTestId("mesh-interval-picker");
    await act(async () => {
      fireEvent.keyDown(picker, { key: "Enter", code: "Enter" });
    });
    expect(screen.getByTestId("mesh-interval-menu")).toBeInTheDocument();
    await act(async () => {
      fireEvent.click(screen.getByTestId("mesh-interval-15"));
    });
    expect(screen.getByTestId("mesh-interval-picker")).toHaveTextContent("15s");
    expect(JSON.parse(window.localStorage.getItem("ferriage:mesh:refresh:v1") ?? "{}")).toEqual({ auto: true, intervalSec: 15 });
  });

  it("restores a persisted paused preference on mount (session 046)", async () => {
    window.localStorage.setItem("ferriage:mesh:refresh:v1", JSON.stringify({ auto: false, intervalSec: 30 }));
    peerMeshMock.mockResolvedValue(SELF);
    render(<MeshMap />);
    await waitFor(() => expect(screen.getByTestId("mesh-auto-toggle")).toBeInTheDocument());
    expect(screen.getByTestId("mesh-auto-toggle")).toHaveAttribute("aria-pressed", "false");
    expect(screen.getByTestId("mesh-interval-picker")).toBeDisabled();
    // Disabled live layer: nothing fetched on mount.
    expect(peerMeshMock).not.toHaveBeenCalled();
  });

  it("migrates a legacy positional (peer-i) saved layout onto stable IDs (session 042 regression)", async () => {
    // Pre-042 maps were keyed peer-0..peer-n by array index.
    // A stable-ID read alone orphans them (everyone falls
    // back to force layout — the "worse than before"
    // regression). The legacy entries must be honoured.
    window.localStorage.setItem("ferriage:mesh:layout:v1", JSON.stringify({
      self: { x: 1, y: 2 },
      "peer-0": { x: 111, y: 11 },
      "peer-1": { x: 222, y: 22 },
    }));
    const MESH = {
      self: { peer_id: "selfpeer1234567890abcdef", version: "v0.1.0", commit: "abc", sync_peers: ["http://peer-b:8080", "http://peer-c:8080"] },
      peers: [
        { url: "http://peer-b:8080", reachable: true, peer_id: "peerb1234567890abcdef", version: "v0.1.0", commit: "def", generated_at: new Date().toISOString(), last_seen: new Date().toISOString() },
        { url: "http://peer-c:8080", reachable: true, peer_id: "peerc1234567890abcdef", version: "v0.1.0", commit: "ghi", generated_at: new Date().toISOString(), last_seen: new Date().toISOString() },
      ],
    };
    peerMeshMock.mockResolvedValue(MESH);
    const { container } = render(<MeshMap />);
    await waitFor(() => expect(screen.getAllByTestId("mesh-node")).toHaveLength(3));
    const b = container.querySelector('[data-id="peerb1234567890abcdef"]');
    const c = container.querySelector('[data-id="peerc1234567890abcdef"]');
    expect(b?.getAttribute("style")).toContain("translate(111px,11px)");
    expect(c?.getAttribute("style")).toContain("translate(222px,22px)");
  });

  // Session 132: viewport (pan + zoom) persists like the
  // node layout. jsdom can't pan/zoom for real, so the
  // tests drive the ReactFlow props the component wires
  // (defaultViewport / onInit / onMoveEnd) — the only
  // seams React Flow exposes for viewport I/O.
  describe("viewport persistence", () => {
    const VIEW_KEY = "ferriage:mesh:viewport:v1";
    const SAVED = { x: 42, y: -17, zoom: 1.5 };

    async function renderFlow() {
      peerMeshMock.mockResolvedValue(SELF);
      const utils = render(<MeshMap />);
      await waitFor(() => expect(screen.getAllByTestId("mesh-node")).toHaveLength(3));
      return utils;
    }

    function flowProps() {
      return screen.getByTestId("viewport-props").getAttribute("data-json") ?? "";
    }

    it("restores a saved viewport (defaultViewport + setViewport in onInit)", async () => {
      window.localStorage.setItem(VIEW_KEY, JSON.stringify(SAVED));
      await renderFlow();
      const props = JSON.parse(flowProps());
      expect(props.defaultViewport).toEqual(SAVED);
      expect(props.onInitSetViewport).toEqual(SAVED);
      // onInit with a saved view must not re-seed storage.
      expect(props.onInitSaved).toEqual(SAVED);
    });

    it("seeds the fitted viewport into storage on first visit", async () => {
      await renderFlow();
      const props = JSON.parse(flowProps());
      expect(props.defaultViewport).toBeUndefined();
      expect(props.onInitSetViewport).toBeUndefined();
      // Nothing was saved before init; onInit seeds the
      // fitted viewport (the probe records storage as
      // seen before the seed write).
      expect(props.onInitSaved).toBeNull();
      expect(JSON.parse(window.localStorage.getItem(VIEW_KEY) ?? "{}")).toEqual({ x: 10, y: 20, zoom: 1 });
    });

    it("persists pan/zoom on move end", async () => {
      window.localStorage.setItem(VIEW_KEY, JSON.stringify(SAVED));
      await renderFlow();
      fireEvent.click(screen.getByTestId("move-end"));
      expect(JSON.parse(window.localStorage.getItem(VIEW_KEY) ?? "{}")).toEqual({ x: -5, y: 7, zoom: 0.75 });
    });

    it.each([
      ["corrupt json", "{not json"],
      ["missing field", JSON.stringify({ x: 1, y: 2 })],
      ["zoom below min", JSON.stringify({ x: 1, y: 2, zoom: 0.1 })],
      ["zoom above max", JSON.stringify({ x: 1, y: 2, zoom: 5 })],
      ["non-finite", JSON.stringify({ x: Infinity, y: 2, zoom: 1 })],
    ])("ignores a %s saved viewport", async (_label, raw) => {
      window.localStorage.setItem(VIEW_KEY, raw);
      await renderFlow();
      const props = JSON.parse(flowProps());
      expect(props.defaultViewport).toBeUndefined();
      expect(props.onInitSetViewport).toBeUndefined();
    });
  });
});
